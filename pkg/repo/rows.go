package repo

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Querier runs queries through a pgx connection, pool, or transaction such as Tx.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// All scans rows into structs in query order using pgx.RowToStructByName.
// Untagged field names match case-insensitively with underscores ignored.
// A db tag specifies an exact column name, and db:"-" skips a field.
// Every column and every mapped field must have a match.
// An empty result is a non-nil empty slice. Errors are returned unwrapped.
func All[T any](ctx context.Context, q Querier, sql string, args ...any) ([]T, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByName[T])
}

// AllPtr works like All and returns a pointer to each struct.
func AllPtr[T any](ctx context.Context, q Querier, sql string, args ...any) ([]*T, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToAddrOfStructByName[T])
}

// One scans the first row using the same field mapping as All.
// It ignores additional rows and returns pgx.ErrNoRows for an empty result.
// Errors are returned unwrapped.
func One[T any](ctx context.Context, q Querier, sql string, args ...any) (T, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		var zero T
		return zero, err
	}
	return pgx.CollectOneRow(rows, pgx.RowToStructByName[T])
}

// ScanColumn scans a single column into a slice in query order.
// An empty result is a non-nil empty slice. Errors are returned unwrapped.
func ScanColumn[T any](ctx context.Context, q Querier, sql string, args ...any) ([]T, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[T])
}
