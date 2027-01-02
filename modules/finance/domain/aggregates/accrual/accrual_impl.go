package accrual

import (
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/pkg/money"
)

func WithID(id uuid.UUID) Option {
	return func(a *accrual) { a.id = id }
}

func WithTenantID(id uuid.UUID) Option {
	return func(a *accrual) { a.tenantID = id }
}

func WithStatus(status Status) Option {
	return func(a *accrual) { a.status = status }
}

func WithDueDate(dueDate *time.Time) Option {
	return func(a *accrual) { a.dueDate = cloneTime(dueDate) }
}

func WithExpenseCategoryID(id *uuid.UUID) Option {
	return func(a *accrual) { a.expenseCategoryID = cloneUUID(id) }
}

func WithPaymentCategoryID(id *uuid.UUID) Option {
	return func(a *accrual) { a.paymentCategoryID = cloneUUID(id) }
}

func WithCounterpartyID(id *uuid.UUID) Option {
	return func(a *accrual) { a.counterpartyID = cloneUUID(id) }
}

func WithEmployeeID(id *int64) Option {
	return func(a *accrual) { a.employeeID = cloneInt64(id) }
}

func WithProjectID(id *uuid.UUID) Option {
	return func(a *accrual) { a.projectID = cloneUUID(id) }
}

func WithSource(sourceType string, sourceID *uuid.UUID) Option {
	return func(a *accrual) {
		if s := strings.TrimSpace(sourceType); s != "" {
			a.sourceType = s
		}
		a.sourceID = cloneUUID(sourceID)
	}
}

func WithDescription(desc string) Option {
	return func(a *accrual) { a.description = strings.TrimSpace(desc) }
}

func WithAllocatedAmount(amount int64) Option {
	return func(a *accrual) { a.allocatedAmount = amount }
}

func WithCreatedAt(t time.Time) Option {
	return func(a *accrual) { a.createdAt = t }
}

func WithUpdatedAt(t time.Time) Option {
	return func(a *accrual) { a.updatedAt = t }
}

func New(direction Direction, amount *money.Money, accountingPeriod time.Time, opts ...Option) Accrual {
	now := time.Now().UTC()
	a := &accrual{
		id:                uuid.New(),
		tenantID:          uuid.Nil,
		direction:         direction,
		status:            StatusPosted,
		accountingPeriod:  accountingPeriod,
		dueDate:           nil,
		amount:            amount,
		allocatedAmount:   0,
		expenseCategoryID: nil,
		paymentCategoryID: nil,
		counterpartyID:    nil,
		employeeID:        nil,
		projectID:         nil,
		sourceType:        SourceManual,
		sourceID:          nil,
		description:       "",
		createdAt:         now,
		updatedAt:         now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(a)
		}
	}
	return a
}

type accrual struct {
	id                uuid.UUID
	tenantID          uuid.UUID
	direction         Direction
	status            Status
	accountingPeriod  time.Time
	dueDate           *time.Time
	amount            *money.Money
	allocatedAmount   int64
	expenseCategoryID *uuid.UUID
	paymentCategoryID *uuid.UUID
	counterpartyID    *uuid.UUID
	employeeID        *int64
	projectID         *uuid.UUID
	sourceType        string
	sourceID          *uuid.UUID
	description       string
	createdAt         time.Time
	updatedAt         time.Time
}

func (a *accrual) clone() *accrual {
	c := *a
	c.dueDate = cloneTime(a.dueDate)
	c.expenseCategoryID = cloneUUID(a.expenseCategoryID)
	c.paymentCategoryID = cloneUUID(a.paymentCategoryID)
	c.counterpartyID = cloneUUID(a.counterpartyID)
	c.employeeID = cloneInt64(a.employeeID)
	c.projectID = cloneUUID(a.projectID)
	c.sourceID = cloneUUID(a.sourceID)
	return &c
}

func (a *accrual) ID() uuid.UUID               { return a.id }
func (a *accrual) TenantID() uuid.UUID         { return a.tenantID }
func (a *accrual) Direction() Direction        { return a.direction }
func (a *accrual) Status() Status              { return a.status }
func (a *accrual) AccountingPeriod() time.Time { return a.accountingPeriod }
func (a *accrual) DueDate() *time.Time         { return cloneTime(a.dueDate) }
func (a *accrual) Amount() *money.Money        { return a.amount }
func (a *accrual) AllocatedAmount() int64      { return a.allocatedAmount }

func (a *accrual) RemainingAmount() int64 {
	if a.amount == nil {
		return 0
	}
	rem := a.amount.Amount() - a.allocatedAmount
	if rem < 0 {
		return 0
	}
	return rem
}

func (a *accrual) PaymentStatus() PaymentStatus {
	if a.allocatedAmount <= 0 {
		return PaymentStatusUnpaid
	}
	if a.amount != nil && a.allocatedAmount >= a.amount.Amount() {
		return PaymentStatusPaid
	}
	return PaymentStatusPartial
}

func (a *accrual) ExpenseCategoryID() *uuid.UUID { return cloneUUID(a.expenseCategoryID) }
func (a *accrual) PaymentCategoryID() *uuid.UUID { return cloneUUID(a.paymentCategoryID) }
func (a *accrual) CounterpartyID() *uuid.UUID    { return cloneUUID(a.counterpartyID) }
func (a *accrual) EmployeeID() *int64            { return cloneInt64(a.employeeID) }
func (a *accrual) ProjectID() *uuid.UUID         { return cloneUUID(a.projectID) }
func (a *accrual) SourceType() string            { return a.sourceType }
func (a *accrual) SourceID() *uuid.UUID          { return cloneUUID(a.sourceID) }
func (a *accrual) Description() string           { return a.description }
func (a *accrual) CreatedAt() time.Time          { return a.createdAt }
func (a *accrual) UpdatedAt() time.Time          { return a.updatedAt }

func (a *accrual) UpdateAmount(amount *money.Money) Accrual {
	c := a.clone()
	c.amount = amount
	c.updatedAt = time.Now().UTC()
	return c
}

func (a *accrual) UpdateAccountingPeriod(period time.Time) Accrual {
	c := a.clone()
	c.accountingPeriod = period
	c.updatedAt = time.Now().UTC()
	return c
}

func (a *accrual) UpdateDueDate(dueDate *time.Time) Accrual {
	c := a.clone()
	c.dueDate = cloneTime(dueDate)
	c.updatedAt = time.Now().UTC()
	return c
}

func (a *accrual) UpdateExpenseCategoryID(id *uuid.UUID) Accrual {
	c := a.clone()
	c.expenseCategoryID = cloneUUID(id)
	c.updatedAt = time.Now().UTC()
	return c
}

func (a *accrual) UpdatePaymentCategoryID(id *uuid.UUID) Accrual {
	c := a.clone()
	c.paymentCategoryID = cloneUUID(id)
	c.updatedAt = time.Now().UTC()
	return c
}

func (a *accrual) UpdateCounterpartyID(id *uuid.UUID) Accrual {
	c := a.clone()
	c.counterpartyID = cloneUUID(id)
	c.updatedAt = time.Now().UTC()
	return c
}

func (a *accrual) UpdateEmployeeID(id *int64) Accrual {
	c := a.clone()
	c.employeeID = cloneInt64(id)
	c.updatedAt = time.Now().UTC()
	return c
}

func (a *accrual) UpdateProjectID(id *uuid.UUID) Accrual {
	c := a.clone()
	c.projectID = cloneUUID(id)
	c.updatedAt = time.Now().UTC()
	return c
}

func (a *accrual) UpdateDescription(desc string) Accrual {
	c := a.clone()
	c.description = strings.TrimSpace(desc)
	c.updatedAt = time.Now().UTC()
	return c
}

func (a *accrual) Post() Accrual {
	c := a.clone()
	c.status = StatusPosted
	c.updatedAt = time.Now().UTC()
	return c
}

func (a *accrual) Cancel() Accrual {
	c := a.clone()
	c.status = StatusCancelled
	c.updatedAt = time.Now().UTC()
	return c
}

type AllocationOption func(*allocation)

func WithAllocationID(id uuid.UUID) AllocationOption {
	return func(al *allocation) { al.id = id }
}

func WithAllocationTenantID(id uuid.UUID) AllocationOption {
	return func(al *allocation) { al.tenantID = id }
}

func WithAllocatedAt(t time.Time) AllocationOption {
	return func(al *allocation) { al.allocatedAt = t }
}

func WithAllocationNote(note string) AllocationOption {
	return func(al *allocation) { al.note = strings.TrimSpace(note) }
}

func WithAllocationCreatedAt(t time.Time) AllocationOption {
	return func(al *allocation) { al.createdAt = t }
}

func NewAllocation(transactionID, accrualID uuid.UUID, paymentAmount, accrualAmount int64, opts ...AllocationOption) Allocation {
	now := time.Now().UTC()
	al := &allocation{
		id:            uuid.New(),
		tenantID:      uuid.Nil,
		transactionID: transactionID,
		accrualID:     accrualID,
		paymentAmount: paymentAmount,
		accrualAmount: accrualAmount,
		allocatedAt:   now,
		note:          "",
		createdAt:     now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(al)
		}
	}
	return al
}

type allocation struct {
	id            uuid.UUID
	tenantID      uuid.UUID
	transactionID uuid.UUID
	accrualID     uuid.UUID
	paymentAmount int64
	accrualAmount int64
	allocatedAt   time.Time
	note          string
	createdAt     time.Time
}

func (al *allocation) ID() uuid.UUID            { return al.id }
func (al *allocation) TenantID() uuid.UUID      { return al.tenantID }
func (al *allocation) TransactionID() uuid.UUID { return al.transactionID }
func (al *allocation) AccrualID() uuid.UUID     { return al.accrualID }
func (al *allocation) PaymentAmount() int64     { return al.paymentAmount }
func (al *allocation) AccrualAmount() int64     { return al.accrualAmount }
func (al *allocation) AllocatedAt() time.Time   { return al.allocatedAt }
func (al *allocation) Note() string             { return al.note }
func (al *allocation) CreatedAt() time.Time     { return al.createdAt }

func cloneUUID(id *uuid.UUID) *uuid.UUID {
	if id == nil || *id == uuid.Nil {
		return nil
	}
	v := *id
	return &v
}

func cloneTime(t *time.Time) *time.Time {
	if t == nil || t.IsZero() {
		return nil
	}
	v := *t
	return &v
}

func cloneInt64(v *int64) *int64 {
	if v == nil {
		return nil
	}
	x := *v
	return &x
}
