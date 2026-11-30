// Package category provides this package.
package category

import (
	"time"

	"github.com/google/uuid"
)

func WithParentID(id uuid.UUID) Option {
	return func(e *expenseCategory) { e.parentID = id }
}

func WithHierarchyDetails(parentName string, hasChildren bool) Option {
	return func(e *expenseCategory) {
		e.parentName = parentName
		e.hasChildren = hasChildren
	}
}

type Option func(e *expenseCategory)

// WithID adds the expense category identifier option.
func WithID(id uuid.UUID) Option {
	return func(e *expenseCategory) {
		e.id = id
	}
}

func WithName(name string) Option {
	return func(e *expenseCategory) {
		e.name = name
	}
}

func WithDescription(description string) Option {
	return func(e *expenseCategory) {
		e.description = description
	}
}

func WithCreatedAt(createdAt time.Time) Option {
	return func(e *expenseCategory) {
		e.createdAt = createdAt
	}
}

func WithUpdatedAt(updatedAt time.Time) Option {
	return func(e *expenseCategory) {
		e.updatedAt = updatedAt
	}
}

func WithTenantID(tenantID uuid.UUID) Option {
	return func(e *expenseCategory) {
		e.tenantID = tenantID
	}
}

func WithIsCOGS(isCOGS bool) Option {
	return func(e *expenseCategory) {
		e.isCogs = isCOGS
	}
}

// ExpenseCategory defines expense category domain behavior.
type ExpenseCategory interface {
	ID() uuid.UUID
	TenantID() uuid.UUID
	ParentID() (uuid.UUID, bool)
	ParentName() string
	HasChildren() bool
	Name() string
	Description() string
	IsCOGS() bool
	CreatedAt() time.Time
	UpdatedAt() time.Time
	UpdateName(name string) ExpenseCategory
	UpdateDescription(description string) ExpenseCategory
}

// New creates a new expense category aggregate.
func New(
	name string,
	opts ...Option,
) ExpenseCategory {
	e := &expenseCategory{
		id:          uuid.New(),
		tenantID:    uuid.Nil,
		parentID:    uuid.Nil,
		parentName:  "",
		hasChildren: false,
		name:        name,
		description: "", // description is optional
		isCogs:      false,
		createdAt:   time.Now(),
		updatedAt:   time.Now(),
	}
	for _, opt := range opts {
		opt(e)
	}
	return e
}

type expenseCategory struct {
	id          uuid.UUID
	tenantID    uuid.UUID
	parentID    uuid.UUID
	parentName  string
	hasChildren bool
	name        string
	description string
	isCogs      bool
	createdAt   time.Time
	updatedAt   time.Time
}

func (e *expenseCategory) ID() uuid.UUID {
	return e.id
}

func (e *expenseCategory) TenantID() uuid.UUID {
	return e.tenantID
}

func (e *expenseCategory) Name() string {
	return e.name
}

func (e *expenseCategory) Description() string {
	return e.description
}

func (e *expenseCategory) IsCOGS() bool {
	return e.isCogs
}

func (e *expenseCategory) CreatedAt() time.Time {
	return e.createdAt
}

func (e *expenseCategory) UpdatedAt() time.Time {
	return e.updatedAt
}

// Update methods
func (e *expenseCategory) UpdateName(name string) ExpenseCategory {
	result := *e
	result.name = name
	result.updatedAt = time.Now()
	return &result
}

func (e *expenseCategory) UpdateDescription(description string) ExpenseCategory {
	result := *e
	result.description = description
	result.updatedAt = time.Now()
	return &result
}

func (e *expenseCategory) ParentID() (uuid.UUID, bool) {
	return e.parentID, e.parentID != uuid.Nil
}

func (e *expenseCategory) ParentName() string {
	return e.parentName
}

func (e *expenseCategory) HasChildren() bool {
	return e.hasChildren
}
