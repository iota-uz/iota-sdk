package services_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/accrual"
	financeservices "github.com/iota-uz/iota-sdk/modules/finance/services"
	"github.com/iota-uz/iota-sdk/modules/projects/domain/aggregates/acceptance"
	"github.com/iota-uz/iota-sdk/modules/projects/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/money"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubAccrualRepo struct {
	items map[uuid.UUID]accrual.Accrual
}

func (r *stubAccrualRepo) GetByID(_ context.Context, id uuid.UUID) (accrual.Accrual, error) {
	it, ok := r.items[id]
	if !ok {
		return nil, accrual.ErrNotFound
	}
	return it, nil
}
func (r *stubAccrualRepo) GetBySource(_ context.Context, sourceType string, sourceID uuid.UUID) (accrual.Accrual, error) {
	for _, it := range r.items {
		if it.Status() != accrual.StatusCancelled && it.SourceType() == sourceType && it.SourceID() != nil && *it.SourceID() == sourceID {
			return it, nil
		}
	}
	return nil, accrual.ErrNotFound
}
func (r *stubAccrualRepo) Find(context.Context, accrual.FindParams) ([]accrual.Accrual, error) {
	return nil, nil
}
func (r *stubAccrualRepo) Create(_ context.Context, e accrual.Accrual) (accrual.Accrual, error) {
	r.items[e.ID()] = e
	return e, nil
}
func (r *stubAccrualRepo) Update(_ context.Context, e accrual.Accrual) (accrual.Accrual, error) {
	r.items[e.ID()] = e
	return e, nil
}
func (r *stubAccrualRepo) Delete(_ context.Context, id uuid.UUID) error {
	delete(r.items, id)
	return nil
}
func (r *stubAccrualRepo) Lock(_ context.Context, id uuid.UUID) error {
	if _, ok := r.items[id]; !ok {
		return accrual.ErrNotFound
	}
	return nil
}
func (r *stubAccrualRepo) GetAllocationByID(context.Context, uuid.UUID) (accrual.Allocation, error) {
	return nil, accrual.ErrAllocationNotFound
}
func (r *stubAccrualRepo) ListAllocationsByAccrual(context.Context, uuid.UUID) ([]accrual.Allocation, error) {
	return nil, nil
}
func (r *stubAccrualRepo) ListAllocationsByTransaction(context.Context, uuid.UUID) ([]accrual.Allocation, error) {
	return nil, nil
}
func (r *stubAccrualRepo) SumAllocatedForAccrual(context.Context, uuid.UUID) (int64, error) {
	return 0, nil
}
func (r *stubAccrualRepo) SumAllocatedForTransaction(context.Context, uuid.UUID) (int64, error) {
	return 0, nil
}
func (r *stubAccrualRepo) LockTransaction(context.Context, uuid.UUID) (accrual.TransactionSummary, error) {
	return accrual.TransactionSummary{}, accrual.ErrTransactionNotFound
}
func (r *stubAccrualRepo) CreateAllocation(context.Context, accrual.Allocation) (accrual.Allocation, error) {
	return nil, accrual.ErrAllocationNotFound
}
func (r *stubAccrualRepo) DeleteAllocation(context.Context, uuid.UUID) error { return nil }
func (r *stubAccrualRepo) DeleteAllocationsByTransaction(context.Context, uuid.UUID) error {
	return nil
}

func TestFinanceAcceptanceAccrualHook_SignAndCancel(t *testing.T) {
	t.Parallel()

	tenantID := uuid.New()
	ctx := composables.WithTenantID(context.Background(), tenantID)
	ctx = context.WithValue(ctx, constants.TxKey, struct{}{})

	repo := &stubAccrualRepo{items: map[uuid.UUID]accrual.Accrual{}}
	accrualSvc := financeservices.NewAccrualService(repo, nil)
	hook := services.NewFinanceAcceptanceAccrualHook(accrualSvc, nil)

	projectID := uuid.New()
	signedOn := time.Date(2026, 10, 28, 0, 0, 0, 0, time.UTC)
	doc := acceptance.New(
		projectID,
		acceptance.KindAct,
		"ACT-42",
		time.Date(2026, 10, 25, 0, 0, 0, 0, time.UTC),
		money.New(5_000_00, "USD"),
		acceptance.WithTenantID(tenantID),
		acceptance.WithStatus(acceptance.StatusSigned),
		acceptance.WithSignedOn(signedOn),
		acceptance.WithDescription("Stage 1"),
	)

	require.NoError(t, hook.SyncSigned(ctx, doc))

	created, err := accrualSvc.GetBySource(ctx, accrual.SourceProjectAct, doc.ID())
	require.NoError(t, err)
	assert.Equal(t, accrual.DirectionIncome, created.Direction())
	assert.Equal(t, accrual.StatusPosted, created.Status())
	assert.Equal(t, int64(5_000_00), created.Amount().Amount())
	assert.Equal(t, "USD", created.Amount().Currency().Code)
	assert.Equal(t, signedOn, created.AccountingPeriod())
	assert.Equal(t, projectID, *created.ProjectID())
	assert.Equal(t, "ACT-42: Stage 1", created.Description())

	// Revising signed amount to zero cancels the previously posted accrual.
	zeroDoc := acceptance.New(
		projectID,
		acceptance.KindAct,
		"ACT-42",
		time.Date(2026, 10, 25, 0, 0, 0, 0, time.UTC),
		money.New(0, "USD"),
		acceptance.WithID(doc.ID()),
		acceptance.WithTenantID(tenantID),
		acceptance.WithStatus(acceptance.StatusSigned),
		acceptance.WithSignedOn(signedOn),
	)
	require.NoError(t, hook.SyncSigned(ctx, zeroDoc))
	_, err = accrualSvc.GetBySource(ctx, accrual.SourceProjectAct, doc.ID())
	require.ErrorIs(t, err, accrual.ErrNotFound)

	// Re-sign and then explicitly unrecognize.
	require.NoError(t, hook.SyncSigned(ctx, doc))
	require.NoError(t, hook.OnUnrecognized(ctx, doc))
	_, err = accrualSvc.GetBySource(ctx, accrual.SourceProjectAct, doc.ID())
	require.ErrorIs(t, err, accrual.ErrNotFound)
}
