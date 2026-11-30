// Package paymentcategory provides this package.
package paymentcategory

import (
	"time"

	"github.com/google/uuid"
)

func WithParentID(id uuid.UUID) Option {
	return func(p *paymentCategory) { p.parentID = id }
}

func WithHierarchyDetails(parentName string, hasChildren bool) Option {
	return func(p *paymentCategory) {
		p.parentName = parentName
		p.hasChildren = hasChildren
	}
}

type Option func(p *paymentCategory)

// WithID adds the payment category identifier option.
func WithID(id uuid.UUID) Option {
	return func(p *paymentCategory) {
		p.id = id
	}
}

func WithName(name string) Option {
	return func(p *paymentCategory) {
		p.name = name
	}
}

func WithDescription(description string) Option {
	return func(p *paymentCategory) {
		p.description = description
	}
}

func WithCreatedAt(createdAt time.Time) Option {
	return func(p *paymentCategory) {
		p.createdAt = createdAt
	}
}

func WithUpdatedAt(updatedAt time.Time) Option {
	return func(p *paymentCategory) {
		p.updatedAt = updatedAt
	}
}

func WithTenantID(tenantID uuid.UUID) Option {
	return func(p *paymentCategory) {
		p.tenantID = tenantID
	}
}

// PaymentCategory defines the payment category aggregate interface.
type PaymentCategory interface {
	ID() uuid.UUID
	TenantID() uuid.UUID
	ParentID() (uuid.UUID, bool)
	ParentName() string
	HasChildren() bool
	Name() string
	Description() string
	CreatedAt() time.Time
	UpdatedAt() time.Time

	UpdateName(name string) PaymentCategory
	UpdateDescription(description string) PaymentCategory
}

// New creates a new payment category instance.
func New(
	name string,
	opts ...Option,
) PaymentCategory {
	p := &paymentCategory{
		id:          uuid.New(),
		tenantID:    uuid.Nil,
		parentID:    uuid.Nil,
		parentName:  "",
		hasChildren: false,
		name:        name,
		description: "", // description is optional
		createdAt:   time.Now(),
		updatedAt:   time.Now(),
	}
	for _, opt := range opts {
		opt(p)
	}
	return p
}

type paymentCategory struct {
	id          uuid.UUID
	tenantID    uuid.UUID
	parentID    uuid.UUID
	parentName  string
	hasChildren bool
	name        string
	description string
	createdAt   time.Time
	updatedAt   time.Time
}

func (p *paymentCategory) ID() uuid.UUID {
	return p.id
}

func (p *paymentCategory) TenantID() uuid.UUID {
	return p.tenantID
}

func (p *paymentCategory) Name() string {
	return p.name
}

func (p *paymentCategory) Description() string {
	return p.description
}

func (p *paymentCategory) CreatedAt() time.Time {
	return p.createdAt
}

func (p *paymentCategory) UpdatedAt() time.Time {
	return p.updatedAt
}

func (p *paymentCategory) UpdateName(name string) PaymentCategory {
	result := *p
	result.name = name
	result.updatedAt = time.Now()
	return &result
}

func (p *paymentCategory) UpdateDescription(description string) PaymentCategory {
	result := *p
	result.description = description
	result.updatedAt = time.Now()
	return &result
}

func (p *paymentCategory) ParentID() (uuid.UUID, bool) {
	return p.parentID, p.parentID != uuid.Nil
}

func (p *paymentCategory) ParentName() string {
	return p.parentName
}

func (p *paymentCategory) HasChildren() bool {
	return p.hasChildren
}
