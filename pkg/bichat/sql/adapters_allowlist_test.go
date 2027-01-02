package sql_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	bichatsql "github.com/iota-uz/iota-sdk/pkg/bichat/sql"
	"github.com/stretchr/testify/require"
)

// validatingExecutor validates every query with a real SafeQueryExecutor
// built from BIChatDefaults (using the context the caller passed), records it
// and answers like the catalog would: SchemaList and the table lookup return
// only relations in the bound allowlist.
type validatingExecutor struct {
	validator *bichatsql.SafeQueryExecutor
	relations [][]any // schema, name, approximate_row_count, description, relkind

	mu      sync.Mutex
	queries []string
	args    [][]any
	refused []error
}

func newValidatingExecutor(relations ...[]any) *validatingExecutor {
	return &validatingExecutor{
		validator: bichatsql.NewSafeQueryExecutor(nil, bichatsql.BIChatDefaults(nil)...),
		relations: relations,
	}
}

func (e *validatingExecutor) ExecuteQuery(ctx context.Context, query string, args []any, _ time.Duration) (*bichatsql.QueryResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.validator.ValidateQuery(ctx, query); err != nil {
		e.refused = append(e.refused, err)
		return nil, err
	}
	e.queries = append(e.queries, query)
	e.args = append(e.args, args)

	switch {
	case strings.Contains(query, "approximate_row_count"):
		schemas, _ := args[0].([]string)
		result := &bichatsql.QueryResult{Columns: []string{"schema", "name", "approximate_row_count", "description", "relkind"}}
		for _, rel := range e.relations {
			if slices.Contains(schemas, rel[0].(string)) {
				result.Rows = append(result.Rows, rel)
			}
		}
		return result, nil
	case strings.Contains(query, "count(*)::bigint AS cnt"):
		result := &bichatsql.QueryResult{Columns: []string{"name", "cnt"}}
		for _, rel := range e.relations {
			if strings.Contains(query, `"`+rel[0].(string)+`"."`+rel[1].(string)+`"`) {
				result.Rows = append(result.Rows, []any{rel[1], int64(len(rel[0].(string)))})
			}
		}
		return result, nil
	case strings.Contains(query, "AS description") && strings.Contains(query, "LIMIT 1"):
		name, _ := args[0].(string)
		var schemas []string
		if len(args) > 1 {
			schemas, _ = args[1].([]string)
		}
		for _, s := range schemas {
			for _, rel := range e.relations {
				if rel[0] == s && rel[1] == name {
					return &bichatsql.QueryResult{Rows: [][]any{{s, ""}}}, nil
				}
			}
		}
		return &bichatsql.QueryResult{}, nil
	case strings.Contains(query, "column_name"):
		return &bichatsql.QueryResult{Rows: [][]any{{"id", "integer", false, nil, ""}}}, nil
	default:
		return &bichatsql.QueryResult{Columns: []string{"id"}, Rows: [][]any{{1}}}, nil
	}
}

func (e *validatingExecutor) reset() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.queries, e.args, e.refused = nil, nil, nil
}

func TestSchemaAdapters_CatalogSQLPassesSystemCatalogGuard(t *testing.T) {
	t.Parallel()

	exec := newValidatingExecutor(
		[]any{"sales", "orders", int64(10), "", "r"},
		[]any{"sales", "orders_summary", int64(0), "", "v"},
	)
	ctx := context.Background()

	lister := bichatsql.NewQueryExecutorSchemaLister(exec,
		bichatsql.WithSchemaAllowlist([]string{"sales"}),
		bichatsql.WithCacheKeyFunc(func(context.Context) (string, error) { return "tenant", nil }),
	)
	tables, err := lister.SchemaList(ctx)
	require.NoError(t, err)
	require.Len(t, tables, 2)

	describer := bichatsql.NewQueryExecutorSchemaDescriber(exec,
		bichatsql.WithDescribeSchemaAllowlist([]string{"sales"}),
		bichatsql.WithDescribeSampleRows(2),
	)
	desc, err := describer.SchemaDescribe(ctx, "orders")
	require.NoError(t, err)
	require.NotEmpty(t, desc.SampleRows)

	require.Empty(t, exec.refused)
	// list, view counts, table lookup, columns, sample rows.
	require.Len(t, exec.queries, 5)

	// The same SQL without the SDK's marker is refused.
	catalogSQL := []string{exec.queries[0], exec.queries[2], exec.queries[3]}
	for _, q := range catalogSQL {
		require.ErrorIs(t, exec.validator.ValidateQuery(ctx, q), bichatsql.ErrSystemCatalogAccess, q)
	}
}

func TestSchemaLister_AllowlistFuncScopesEachCaller(t *testing.T) {
	t.Parallel()

	type callerKey struct{}
	exec := newValidatingExecutor(
		[]any{"sales", "orders", int64(10), "", "r"},
		[]any{"sales", "summary", int64(0), "", "v"},
		[]any{"finance", "postings", int64(20), "", "r"},
		[]any{"finance", "summary", int64(0), "", "v"},
	)
	allowlist := func(ctx context.Context) ([]string, error) {
		if ctx.Value(callerKey{}) == "privileged" {
			return []string{"finance"}, nil
		}
		return []string{"sales"}, nil
	}
	lister := bichatsql.NewQueryExecutorSchemaLister(exec,
		bichatsql.WithSchemaAllowlist([]string{"sales", "finance"}),
		bichatsql.WithAllSchemas(),
		bichatsql.WithSchemaAllowlistFunc(allowlist),
		bichatsql.WithCacheKeyFunc(func(context.Context) (string, error) { return "same-tenant", nil }),
	)
	privileged := context.WithValue(context.Background(), callerKey{}, "privileged")
	ordinary := context.WithValue(context.Background(), callerKey{}, "ordinary")

	tables, err := lister.SchemaList(privileged)
	require.NoError(t, err)
	require.Equal(t, []string{"finance"}, exec.args[0][0])
	require.Equal(t, int64(len("finance")), rowCount(tables, "summary"))

	exec.reset()
	tables, err = lister.SchemaList(ordinary)
	require.NoError(t, err)
	require.Equal(t, []string{"sales"}, exec.args[0][0])
	for _, ti := range tables {
		require.Equal(t, "sales", ti.Schema)
	}
	// The ordinary caller gets counts for its own schema, not the cached
	// counts computed for the privileged caller.
	require.Len(t, exec.queries, 2, "view counts must be fetched again for a different allowlist")
	require.Contains(t, exec.queries[1], `"sales"."summary"`)
	require.Equal(t, int64(len("sales")), rowCount(tables, "summary"))
}

func rowCount(tables []bichatsql.TableInfo, name string) int64 {
	for _, ti := range tables {
		if ti.Name == name {
			return ti.RowCount
		}
	}
	return -1
}

func TestSchemaAdapters_AllowlistFuncErrorFailsClosed(t *testing.T) {
	t.Parallel()

	exec := newValidatingExecutor([]any{"sales", "orders", int64(1), "", "r"})
	boom := errors.New("no permission service")
	failing := func(context.Context) ([]string, error) { return nil, boom }

	lister := bichatsql.NewQueryExecutorSchemaLister(exec,
		bichatsql.WithAllSchemas(),
		bichatsql.WithSchemaAllowlistFunc(failing),
	)
	_, err := lister.SchemaList(context.Background())
	require.ErrorIs(t, err, boom)

	describer := bichatsql.NewQueryExecutorSchemaDescriber(exec,
		bichatsql.WithDescribeAllSchemas(),
		bichatsql.WithDescribeSchemaAllowlistFunc(failing),
	)
	_, err = describer.SchemaDescribe(context.Background(), "orders")
	require.ErrorIs(t, err, boom)
	require.Empty(t, exec.queries, "no query may reach the database")
}

func TestSchemaDescriber_AllowlistFuncScopesQualifiedAndBareLookups(t *testing.T) {
	t.Parallel()

	type callerKey struct{}
	exec := newValidatingExecutor(
		[]any{"sales", "orders", int64(1), "", "r"},
		[]any{"finance", "postings", int64(1), "", "r"},
	)
	describer := bichatsql.NewQueryExecutorSchemaDescriber(exec,
		bichatsql.WithDescribeSchemaAllowlist([]string{"sales", "finance"}),
		bichatsql.WithDescribeSchemaAllowlistFunc(func(ctx context.Context) ([]string, error) {
			if ctx.Value(callerKey{}) == "privileged" {
				return []string{"sales", "finance"}, nil
			}
			return []string{"sales"}, nil
		}),
	)
	privileged := context.WithValue(context.Background(), callerKey{}, "privileged")
	ordinary := context.WithValue(context.Background(), callerKey{}, "ordinary")

	got, err := describer.SchemaDescribe(privileged, "postings")
	require.NoError(t, err)
	require.Equal(t, "finance", got.Schema)
	_, err = describer.SchemaDescribe(privileged, "finance.postings")
	require.NoError(t, err)

	exec.reset()
	_, err = describer.SchemaDescribe(ordinary, "postings")
	require.Error(t, err)
	require.Equal(t, []string{"sales"}, exec.args[0][1], "bare lookups are bound to the caller's allowlist")

	exec.reset()
	_, err = describer.SchemaDescribe(ordinary, "finance.postings")
	require.Error(t, err)
	require.Empty(t, exec.queries, "a qualified lookup outside the allowlist must not reach the database")
}

// cappedCatalogExecutor answers the SchemaList catalog query like PostgreSQL
// behind an executor with a row cap: it validates the query with the real
// guard, honors the keyset (schema, name) bound when one is passed, and
// returns at most limit rows with Truncated set when more remain.
type cappedCatalogExecutor struct {
	validator *bichatsql.SafeQueryExecutor
	relations [][]any // sorted by schema, name
	limit     int
	calls     int
}

func (e *cappedCatalogExecutor) ExecuteQuery(ctx context.Context, query string, args []any, _ time.Duration) (*bichatsql.QueryResult, error) {
	if err := e.validator.ValidateQuery(ctx, query); err != nil {
		return nil, err
	}
	e.calls++
	schemas, _ := args[0].([]string)
	var after []string
	if len(args) == 3 {
		after = []string{args[1].(string), args[2].(string)}
	}
	result := &bichatsql.QueryResult{Columns: []string{"schema", "name", "approximate_row_count", "description", "relkind"}}
	for _, rel := range e.relations {
		schema, name := rel[0].(string), rel[1].(string)
		if !slices.Contains(schemas, schema) {
			continue
		}
		if after != nil && (schema < after[0] || (schema == after[0] && name <= after[1])) {
			continue
		}
		if len(result.Rows) == e.limit {
			result.Truncated = true
			break
		}
		result.Rows = append(result.Rows, rel)
	}
	return result, nil
}

func TestSchemaLister_ListsEveryRelationPastTheExecutorRowCap(t *testing.T) {
	t.Parallel()

	var relations [][]any
	for _, schema := range []string{"alpha", "beta", "gamma"} {
		for i := range 90 {
			relations = append(relations, []any{schema, fmt.Sprintf("t%03d", i), int64(1), "", "r"})
		}
	}
	schemas := []string{"alpha", "beta", "gamma"}

	for name, opt := range map[string]bichatsql.SchemaListerOption{
		"static allowlist": bichatsql.WithSchemaAllowlist(schemas),
		"allowlist func": bichatsql.WithSchemaAllowlistFunc(func(context.Context) ([]string, error) {
			return schemas, nil
		}),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			exec := &cappedCatalogExecutor{
				validator: bichatsql.NewSafeQueryExecutor(nil, bichatsql.BIChatDefaults(nil)...),
				relations: relations,
				limit:     100,
			}
			tables, err := bichatsql.NewQueryExecutorSchemaLister(exec, opt).SchemaList(context.Background())
			require.NoError(t, err)
			require.Len(t, tables, len(relations))
			require.Equal(t, 3, exec.calls)
			for i, ti := range tables {
				require.Equal(t, relations[i][0], ti.Schema)
				require.Equal(t, relations[i][1], ti.Name)
			}
		})
	}
}

// countingExecutor lists views and fails the count query that reads failOn
// while failing is set.
type countingExecutor struct {
	views   []string
	failOn  string
	failing bool
}

func (e *countingExecutor) ExecuteQuery(_ context.Context, query string, _ []any, _ time.Duration) (*bichatsql.QueryResult, error) {
	result := &bichatsql.QueryResult{}
	if !strings.Contains(query, "count(*)::bigint AS cnt") {
		for _, name := range e.views {
			result.Rows = append(result.Rows, []any{"analytics", name, int64(0), "", "v"})
		}
		return result, nil
	}
	if e.failing && strings.Contains(query, "'"+e.failOn+"'") {
		return nil, errors.New("view failed")
	}
	for _, name := range e.views {
		if strings.Contains(query, "'"+name+"'") {
			result.Rows = append(result.Rows, []any{name, int64(7)})
		}
	}
	return result, nil
}

func TestSchemaLister_FailedCountBatchKeepsTheOthersAndIsRetried(t *testing.T) {
	t.Parallel()

	exec := &countingExecutor{failOn: "v000", failing: true}
	for i := range 90 {
		exec.views = append(exec.views, fmt.Sprintf("v%03d", i))
	}
	lister := bichatsql.NewQueryExecutorSchemaLister(exec,
		bichatsql.WithSchemaAllowlist([]string{"analytics"}),
		bichatsql.WithCacheKeyFunc(func(context.Context) (string, error) { return "tenant", nil }),
	)
	counted := func() int {
		tables, err := lister.SchemaList(context.Background())
		require.NoError(t, err)
		require.Len(t, tables, len(exec.views))
		n := 0
		for _, ti := range tables {
			if ti.RowCount == 7 {
				n++
			}
		}
		return n
	}

	require.Equal(t, 50, counted())
	exec.failing = false
	require.Equal(t, 90, counted())
}
