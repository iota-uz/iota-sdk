// Package position provides this package.
package position

import (
	"context"
)

type FindParams struct {
	ID     int64
	Limit  int
	Offset int
	SortBy []string
}

type Repository interface {
	Count(ctx context.Context) (int64, error)
	GetAll(ctx context.Context) ([]*Position, error)
	GetPaginated(ctx context.Context, params *FindParams) ([]*Position, error)
	GetByID(ctx context.Context, id int64) (*Position, error)
	// FindOrCreate returns the position of the current tenant with the given
	// name and whether it was created. Concurrent calls return one position.
	FindOrCreate(ctx context.Context, name string) (*Position, bool, error)
	Create(ctx context.Context, upload *Position) error
	Update(ctx context.Context, upload *Position) error
	Delete(ctx context.Context, id int64) error
}
