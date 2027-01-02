package spotlight

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

type streamRowsQueryFunc func(context.Context, string, ...any) (pgx.Rows, error)

func (f streamRowsQueryFunc) Query(ctx context.Context, query string, args ...any) (pgx.Rows, error) {
	return f(ctx, query, args...)
}

type streamTestRows struct {
	pgx.Rows
	count   int
	current int
	nexts   int
	err     error
	closed  bool
}

func (r *streamTestRows) Next() bool {
	r.nexts++
	if r.current == r.count {
		return false
	}
	r.current++
	return true
}

func (r *streamTestRows) Scan(dest ...any) error {
	*dest[0].(*int) = r.current
	return nil
}

func (r *streamTestRows) Err() error { return r.err }
func (r *streamTestRows) Close()     { r.closed = true }

func TestStreamRows_Batches(t *testing.T) {
	const op serrors.Op = "test.StreamRows"
	const query = "SELECT id FROM documents WHERE tenant_id = $1"
	for _, tt := range []struct {
		name      string
		rowCount  int
		wantSizes []int
	}{
		{name: "empty"},
		{name: "exact multiple", rowCount: 2 * ProviderStreamBatchSize, wantSizes: []int{ProviderStreamBatchSize, ProviderStreamBatchSize}},
		{name: "remainder", rowCount: ProviderStreamBatchSize + 1, wantSizes: []int{ProviderStreamBatchSize, 1}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			scope := ProviderScope{TenantID: uuid.New(), Language: "uz"}
			rows := &streamTestRows{count: tt.rowCount}
			db := streamRowsQueryFunc(func(gotCtx context.Context, gotQuery string, args ...any) (pgx.Rows, error) {
				require.Same(t, ctx, gotCtx)
				require.Equal(t, query, gotQuery)
				require.Equal(t, []any{scope.TenantID}, args)
				return rows, nil
			})
			mapper := func(row pgx.Rows, gotScope ProviderScope) (SearchDocument, error) {
				require.Equal(t, scope, gotScope)
				var id int
				err := row.Scan(&id)
				return SearchDocument{ID: strconv.Itoa(id), TenantID: gotScope.TenantID, Language: gotScope.Language}, err
			}
			var batches [][]SearchDocument
			emit := func(batch []SearchDocument) error {
				batches = append(batches, batch)
				return nil
			}

			require.NoError(t, StreamRows(ctx, db, op, scope, 1, emit, mapper, query, scope.TenantID))
			require.True(t, rows.closed)
			require.Len(t, batches, len(tt.wantSizes))
			id := 1
			for i, batch := range batches {
				require.Len(t, batch, tt.wantSizes[i])
				for _, doc := range batch {
					require.Equal(t, SearchDocument{ID: strconv.Itoa(id), TenantID: scope.TenantID, Language: scope.Language}, doc)
					id++
				}
			}
		})
	}
}

func TestStreamRows_StopsOnError(t *testing.T) {
	const op serrors.Op = "test.StreamRows"
	cause := errors.New("stream failed")
	for _, tt := range []struct {
		name      string
		rowCount  int
		queryErr  error
		mapErrAt  int
		iterErr   error
		emitErrAt int
		wantNexts int
		wantEmits int
	}{
		{name: "query", queryErr: cause},
		{name: "mapper", rowCount: ProviderStreamBatchSize + 1, mapErrAt: 2, wantNexts: 2},
		{name: "iteration", rowCount: ProviderStreamBatchSize + 1, iterErr: cause, wantNexts: ProviderStreamBatchSize + 2, wantEmits: 1},
		{name: "full batch emitter", rowCount: ProviderStreamBatchSize + 1, emitErrAt: 1, wantNexts: ProviderStreamBatchSize, wantEmits: 1},
		{name: "remainder emitter", rowCount: ProviderStreamBatchSize + 1, emitErrAt: 2, wantNexts: ProviderStreamBatchSize + 2, wantEmits: 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rows := &streamTestRows{count: tt.rowCount, err: tt.iterErr}
			db := streamRowsQueryFunc(func(context.Context, string, ...any) (pgx.Rows, error) {
				if tt.queryErr != nil {
					return nil, tt.queryErr
				}
				return rows, nil
			})
			mapper := func(row pgx.Rows, _ ProviderScope) (SearchDocument, error) {
				var id int
				require.NoError(t, row.Scan(&id))
				if id == tt.mapErrAt {
					return SearchDocument{}, cause
				}
				return SearchDocument{ID: strconv.Itoa(id)}, nil
			}
			emits := 0
			emit := func([]SearchDocument) error {
				emits++
				if emits == tt.emitErrAt {
					return cause
				}
				return nil
			}

			err := StreamRows(t.Context(), db, op, ProviderScope{}, ProviderStreamBatchSize, emit, mapper, "SELECT id FROM documents")
			require.ErrorIs(t, err, cause)
			var wrapped *serrors.Error
			require.ErrorAs(t, err, &wrapped)
			require.Equal(t, string(op), wrapped.Operation())
			require.Equal(t, tt.wantNexts, rows.nexts)
			require.Equal(t, tt.wantEmits, emits)
			require.Equal(t, tt.queryErr == nil, rows.closed)
		})
	}
}
