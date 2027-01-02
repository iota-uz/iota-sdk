// Package accrual defines the accrual and payment allocation domain aggregates.
package accrual

import (
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/pkg/money"
)

type Direction string

const (
	DirectionIncome  Direction = "INCOME"
	DirectionExpense Direction = "EXPENSE"
)

func (d Direction) IsValid() bool {
	return d == DirectionIncome || d == DirectionExpense
}

type Status string

const (
	StatusDraft     Status = "DRAFT"
	StatusPosted    Status = "POSTED"
	StatusCancelled Status = "CANCELLED"
)

func (s Status) IsValid() bool {
	return s == StatusDraft || s == StatusPosted || s == StatusCancelled
}

func (s Status) IsOpen() bool {
	return s == StatusDraft || s == StatusPosted
}

type PaymentStatus string

const (
	PaymentStatusUnpaid  PaymentStatus = "UNPAID"
	PaymentStatusPartial PaymentStatus = "PARTIAL"
	PaymentStatusPaid    PaymentStatus = "PAID"
)

const (
	SourceManual     = "manual"
	SourceProjectAct = "project_act"
	SourceExpense    = "expense"
	SourcePayment    = "payment"
	SourcePayroll    = "payroll"
)

var (
	ErrNotFound                    = errors.New("accrual not found")
	ErrAllocationNotFound          = errors.New("payment allocation not found")
	ErrTransactionNotFound         = errors.New("transaction not found")
	ErrInvalidDirection            = errors.New("invalid accrual direction")
	ErrInvalidStatus               = errors.New("invalid accrual status")
	ErrInvalidAmount               = errors.New("accrual amount must be positive")
	ErrInvalidAccountingPeriod     = errors.New("accounting period is required")
	ErrCategoryDirectionMismatch   = errors.New("category does not match accrual direction")
	ErrNotOpen                     = errors.New("accrual is cancelled")
	ErrNotPosted                   = errors.New("only posted accruals can be settled")
	ErrAmountBelowAllocated        = errors.New("accrual amount cannot be less than already allocated")
	ErrCurrencyChangeAllocated     = errors.New("accrual currency cannot be changed while allocations exist")
	ErrStatusChangeNotAllowed      = errors.New("accrual status cannot be changed via update; use Post or Cancel")
	ErrHasAllocations              = errors.New("accrual has active payment allocations")
	ErrDirectionMismatch           = errors.New("transaction direction does not match accrual direction")
	ErrTransactionOverAllocated    = errors.New("allocation exceeds remaining transaction amount")
	ErrAccrualOverAllocated        = errors.New("allocation exceeds remaining accrual amount")
	ErrCrossCurrencyAmountRequired = errors.New("accrual_amount is required when transaction and accrual currencies differ")
)

type Option func(*accrual)

type Accrual interface {
	ID() uuid.UUID
	TenantID() uuid.UUID
	Direction() Direction
	Status() Status
	AccountingPeriod() time.Time
	DueDate() *time.Time
	Amount() *money.Money
	AllocatedAmount() int64
	RemainingAmount() int64
	PaymentStatus() PaymentStatus
	ExpenseCategoryID() *uuid.UUID
	PaymentCategoryID() *uuid.UUID
	CounterpartyID() *uuid.UUID
	EmployeeID() *int64
	ProjectID() *uuid.UUID
	SourceType() string
	SourceID() *uuid.UUID
	Description() string
	CreatedAt() time.Time
	UpdatedAt() time.Time

	UpdateAmount(amount *money.Money) Accrual
	UpdateAccountingPeriod(period time.Time) Accrual
	UpdateDueDate(dueDate *time.Time) Accrual
	UpdateExpenseCategoryID(id *uuid.UUID) Accrual
	UpdatePaymentCategoryID(id *uuid.UUID) Accrual
	UpdateCounterpartyID(id *uuid.UUID) Accrual
	UpdateEmployeeID(id *int64) Accrual
	UpdateProjectID(id *uuid.UUID) Accrual
	UpdateDescription(desc string) Accrual
	Post() Accrual
	Cancel() Accrual
}

type Allocation interface {
	ID() uuid.UUID
	TenantID() uuid.UUID
	TransactionID() uuid.UUID
	AccrualID() uuid.UUID
	PaymentAmount() int64
	AccrualAmount() int64
	AllocatedAt() time.Time
	Note() string
	CreatedAt() time.Time
}
