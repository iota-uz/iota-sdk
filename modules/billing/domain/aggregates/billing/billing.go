// Package billing contains billing domain contracts and core transaction types.
package billing

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/billing/domain/aggregates/details"
)

type Status string
type Currency string

const (
	Created           Status = "created"
	Pending           Status = "pending"
	Completed         Status = "completed"
	Failed            Status = "failed"
	Canceled          Status = "canceled"
	Refunded          Status = "refunded"
	PartiallyRefunded Status = "partially-refunded"
	Expired           Status = "expired"
)

const (
	UZS Currency = "UZS"
	USD Currency = "USD"
	EUR Currency = "EUR"
	RUB Currency = "RUB"
)

func (s Status) IsActive() bool {
	return s == Created || s == Pending
}

// IsRefundable reports whether the status means money was captured and some of
// it may still be owed back. It is not the inverse of IsActive: failed, expired
// and canceled transactions are inactive too, but they never captured anything.
func (s Status) IsRefundable() bool {
	return s == Completed || s == PartiallyRefunded
}

// TransactionCallback is a function that gets invoked during transaction processing.
// It receives the transaction and returns an error.
// - If error is nil, the transaction processing continues normally
// - If error is not nil, the transaction processing is aborted and the error is handled according to gateway specifications
type TransactionCallback func(ctx context.Context, transaction Transaction) error

// ---- Interfaces ----

type Transaction interface {
	ID() uuid.UUID

	TenantID() uuid.UUID

	Status() Status
	Amount() Amount

	Gateway() Gateway
	Details() details.Details
	// Merchant is the merchant account the transaction is bound to; zero when none is recorded.
	Merchant() MerchantBinding

	CreatedAt() time.Time
	UpdatedAt() time.Time

	Events() []interface{}

	SetTenantID(tenantID uuid.UUID) Transaction
	SetStatus(status Status) Transaction
	SetAmount(quantity float64, currency Currency) Transaction
	SetDetails(details details.Details) Transaction
	// SetMerchant binds the transaction to a merchant account. It is meant for the moment a payment is
	// opened; an existing binding is never rewritten by the SDK.
	SetMerchant(binding MerchantBinding) Transaction
}

type Amount interface {
	Quantity() float64
	Currency() Currency
}
