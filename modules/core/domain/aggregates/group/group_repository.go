// Package group provides this package.
package group

import (
	"context"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/role"
	"github.com/iota-uz/iota-sdk/pkg/repo"
)

type Field = int

const (
	CreatedAtField Field = iota
	UpdatedAtField
	TenantIDField
	NameField
)

type SortBy = repo.SortBy[Field]
type Filter = repo.FieldFilter[Field]

type FindParams struct {
	Limit   int
	Offset  int
	SortBy  SortBy
	Search  string
	Filters []Filter
}

func (f *FindParams) FilterBy(field Field, filter repo.Filter) *FindParams {
	res := *f
	res.Filters = append(res.Filters, Filter{
		Column: field,
		Filter: filter,
	})
	return &res
}

// Access is what membership in a group gives: its type and roles. It carries no
// members, so it is cheap for a group of any size and cannot be saved.
type Access struct {
	ID    uuid.UUID
	Name  string
	Type  Type
	Roles []role.Role
}

type Repository interface {
	Count(ctx context.Context, params *FindParams) (int64, error)
	GetPaginated(ctx context.Context, params *FindParams) ([]Group, error)
	// GetByID loads the group with every member.
	GetByID(ctx context.Context, id uuid.UUID) (Group, error)
	GetAccess(ctx context.Context, id uuid.UUID) (Access, error)
	Save(ctx context.Context, group Group) (Group, error)
	Exists(ctx context.Context, id uuid.UUID) (bool, error)
	Delete(ctx context.Context, id uuid.UUID) error
}
