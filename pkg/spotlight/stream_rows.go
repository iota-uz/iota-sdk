package spotlight

import (
	"context"

	"github.com/iota-uz/iota-sdk/pkg/serrors"
	"github.com/jackc/pgx/v5"
)

// RowMapper scans the current row and maps it to one document.
type RowMapper func(rows pgx.Rows, scope ProviderScope) (SearchDocument, error)

// StreamRows queries db and emits mapped documents in ProviderStreamBatchSize
// batches, followed by any remainder. capacity is the initial capacity of the
// first batch. The emitter may retain each batch. Errors are wrapped with op.
func StreamRows(
	ctx context.Context,
	db Queryer,
	op serrors.Op,
	scope ProviderScope,
	capacity int,
	emit DocumentBatchEmitter,
	mapRow RowMapper,
	query string,
	args ...any,
) error {
	rows, err := db.Query(ctx, query, args...)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	defer rows.Close()

	var batch []SearchDocument
	for rows.Next() {
		doc, err := mapRow(rows, scope)
		if err != nil {
			return serrors.Wrap(op, err)
		}
		if batch == nil {
			batch = make([]SearchDocument, 0, max(0, capacity))
		}
		batch = append(batch, doc)
		if len(batch) == ProviderStreamBatchSize {
			if err := emit(batch); err != nil {
				return serrors.Wrap(op, err)
			}
			batch = nil
			capacity = ProviderStreamBatchSize
		}
	}
	if err := rows.Err(); err != nil {
		return serrors.Wrap(op, err)
	}
	if len(batch) > 0 {
		return serrors.Wrap(op, emit(batch))
	}
	return nil
}
