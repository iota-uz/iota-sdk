package accrual

import (
	"context"
	"time"

	"github.com/google/uuid"
)

type FindParams struct {
	Direction      Direction
	Status         Status
	PeriodFrom     *time.Time
	PeriodTo       *time.Time
	CounterpartyID *uuid.UUID
	EmployeeID     *int64
	ProjectID      *uuid.UUID
	SourceType     string
	OnlyOpen       bool
	Limit          int
	Offset         int
}

type TransactionSummary struct {
	ID                   uuid.UUID
	TenantID             uuid.UUID
	TransactionType      string
	Amount               int64
	CurrencyCode         string
	OriginAccountID      *uuid.UUID
	DestinationAccountID *uuid.UUID
	TransactionDate      time.Time
}

type Repository interface {
	GetByID(ctx context.Context, id uuid.UUID) (Accrual, error)
	GetBySource(ctx context.Context, sourceType string, sourceID uuid.UUID) (Accrual, error)
	Find(ctx context.Context, params FindParams) ([]Accrual, error)
	Create(ctx context.Context, entity Accrual) (Accrual, error)
	Update(ctx context.Context, entity Accrual) (Accrual, error)
	Delete(ctx context.Context, id uuid.UUID) error
	Lock(ctx context.Context, id uuid.UUID) error

	GetAllocationByID(ctx context.Context, id uuid.UUID) (Allocation, error)
	ListAllocationsByAccrual(ctx context.Context, accrualID uuid.UUID) ([]Allocation, error)
	ListAllocationsByTransaction(ctx context.Context, transactionID uuid.UUID) ([]Allocation, error)
	SumAllocatedForAccrual(ctx context.Context, accrualID uuid.UUID) (int64, error)
	SumAllocatedForTransaction(ctx context.Context, transactionID uuid.UUID) (int64, error)
	LockTransaction(ctx context.Context, transactionID uuid.UUID) (TransactionSummary, error)
	CreateAllocation(ctx context.Context, alloc Allocation) (Allocation, error)
	DeleteAllocation(ctx context.Context, id uuid.UUID) error
	DeleteAllocationsByTransaction(ctx context.Context, transactionID uuid.UUID) error
}
