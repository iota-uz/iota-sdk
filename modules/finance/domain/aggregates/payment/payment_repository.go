// Package payment provides this package.
package payment

import (
	"context"

	"github.com/google/uuid"
)

type DateRange struct {
	From string
	To   string
}

type FindParams struct {
	CategoryID         uuid.UUID `form:"-"`
	IncludeDescendants bool      `form:"-"`

	Limit  int
	Offset int
	SortBy []string
	// Search matches the payment comment.
	Search    string
	CreatedAt DateRange
}

type Repository interface {
	// Count counts the payments GetPaginated would find without a limit.
	Count(ctx context.Context, params *FindParams) (int64, error)
	GetAll(ctx context.Context) ([]Payment, error)
	GetPaginated(ctx context.Context, params *FindParams) ([]Payment, error)
	GetByID(ctx context.Context, id uuid.UUID) (Payment, error)
	// Lock takes the row lock of the payment until the transaction ends, so a
	// read-modify-write of it is serialized with concurrent ones.
	Lock(ctx context.Context, id uuid.UUID) error
	Create(ctx context.Context, payment Payment) (Payment, error)
	Update(ctx context.Context, payment Payment) (Payment, error)
	Delete(ctx context.Context, id uuid.UUID) error

	// Attachment methods
	GetAttachments(ctx context.Context, paymentID uuid.UUID) ([]uint, error)
	AttachFile(ctx context.Context, paymentID uuid.UUID, uploadID uint) error
	DetachFile(ctx context.Context, paymentID uuid.UUID, uploadID uint) error
}
