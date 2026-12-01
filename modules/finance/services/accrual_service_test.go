package services_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/accrual"
	"github.com/iota-uz/iota-sdk/modules/finance/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/money"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type memoryAccrualRepo struct {
	accruals     map[uuid.UUID]accrual.Accrual
	allocations  map[uuid.UUID]accrual.Allocation
	transactions map[uuid.UUID]accrual.TransactionSummary
}

func newMemoryAccrualRepo() *memoryAccrualRepo {
	return &memoryAccrualRepo{
		accruals:     map[uuid.UUID]accrual.Accrual{},
		allocations:  map[uuid.UUID]accrual.Allocation{},
		transactions: map[uuid.UUID]accrual.TransactionSummary{},
	}
}

func (r *memoryAccrualRepo) withAllocated(entity accrual.Accrual) accrual.Accrual {
	var total int64
	for _, al := range r.allocations {
		if al.AccrualID() == entity.ID() {
			total += al.AccrualAmount()
		}
	}
	return accrual.New(
		entity.Direction(),
		entity.Amount(),
		entity.AccountingPeriod(),
		accrual.WithID(entity.ID()),
		accrual.WithTenantID(entity.TenantID()),
		accrual.WithStatus(entity.Status()),
		accrual.WithDueDate(entity.DueDate()),
		accrual.WithExpenseCategoryID(entity.ExpenseCategoryID()),
		accrual.WithPaymentCategoryID(entity.PaymentCategoryID()),
		accrual.WithCounterpartyID(entity.CounterpartyID()),
		accrual.WithEmployeeID(entity.EmployeeID()),
		accrual.WithProjectID(entity.ProjectID()),
		accrual.WithSource(entity.SourceType(), entity.SourceID()),
		accrual.WithDescription(entity.Description()),
		accrual.WithAllocatedAmount(total),
		accrual.WithCreatedAt(entity.CreatedAt()),
		accrual.WithUpdatedAt(entity.UpdatedAt()),
	)
}

func (r *memoryAccrualRepo) GetByID(_ context.Context, id uuid.UUID) (accrual.Accrual, error) {
	item, ok := r.accruals[id]
	if !ok {
		return nil, accrual.ErrNotFound
	}
	return r.withAllocated(item), nil
}

func (r *memoryAccrualRepo) GetBySource(_ context.Context, sourceType string, sourceID uuid.UUID) (accrual.Accrual, error) {
	for _, item := range r.accruals {
		if item.Status() == accrual.StatusCancelled {
			continue
		}
		if item.SourceType() == sourceType && item.SourceID() != nil && *item.SourceID() == sourceID {
			return r.withAllocated(item), nil
		}
	}
	return nil, accrual.ErrNotFound
}

func (r *memoryAccrualRepo) Find(_ context.Context, params accrual.FindParams) ([]accrual.Accrual, error) {
	out := make([]accrual.Accrual, 0, len(r.accruals))
	for _, item := range r.accruals {
		enriched := r.withAllocated(item)
		if params.Direction != "" && enriched.Direction() != params.Direction {
			continue
		}
		if params.Status != "" && enriched.Status() != params.Status {
			continue
		}
		if params.OnlyOpen && (enriched.Status() != accrual.StatusPosted || enriched.RemainingAmount() <= 0) {
			continue
		}
		out = append(out, enriched)
	}
	return out, nil
}

func (r *memoryAccrualRepo) Create(_ context.Context, entity accrual.Accrual) (accrual.Accrual, error) {
	r.accruals[entity.ID()] = entity
	return r.withAllocated(entity), nil
}

func (r *memoryAccrualRepo) Update(_ context.Context, entity accrual.Accrual) (accrual.Accrual, error) {
	if _, ok := r.accruals[entity.ID()]; !ok {
		return nil, accrual.ErrNotFound
	}
	r.accruals[entity.ID()] = entity
	return r.withAllocated(entity), nil
}

func (r *memoryAccrualRepo) Delete(_ context.Context, id uuid.UUID) error {
	if _, ok := r.accruals[id]; !ok {
		return accrual.ErrNotFound
	}
	delete(r.accruals, id)
	return nil
}

func (r *memoryAccrualRepo) Lock(_ context.Context, id uuid.UUID) error {
	if _, ok := r.accruals[id]; !ok {
		return accrual.ErrNotFound
	}
	return nil
}

func (r *memoryAccrualRepo) GetAllocationByID(_ context.Context, id uuid.UUID) (accrual.Allocation, error) {
	al, ok := r.allocations[id]
	if !ok {
		return nil, accrual.ErrAllocationNotFound
	}
	return al, nil
}

func (r *memoryAccrualRepo) ListAllocationsByAccrual(_ context.Context, accrualID uuid.UUID) ([]accrual.Allocation, error) {
	var out []accrual.Allocation
	for _, al := range r.allocations {
		if al.AccrualID() == accrualID {
			out = append(out, al)
		}
	}
	return out, nil
}

func (r *memoryAccrualRepo) ListAllocationsByTransaction(_ context.Context, txID uuid.UUID) ([]accrual.Allocation, error) {
	var out []accrual.Allocation
	for _, al := range r.allocations {
		if al.TransactionID() == txID {
			out = append(out, al)
		}
	}
	return out, nil
}

func (r *memoryAccrualRepo) SumAllocatedForAccrual(_ context.Context, accrualID uuid.UUID) (int64, error) {
	var sum int64
	for _, al := range r.allocations {
		if al.AccrualID() == accrualID {
			sum += al.AccrualAmount()
		}
	}
	return sum, nil
}

func (r *memoryAccrualRepo) SumAllocatedForTransaction(_ context.Context, txID uuid.UUID) (int64, error) {
	var sum int64
	for _, al := range r.allocations {
		if al.TransactionID() == txID {
			sum += al.PaymentAmount()
		}
	}
	return sum, nil
}

func (r *memoryAccrualRepo) LockTransaction(_ context.Context, txID uuid.UUID) (accrual.TransactionSummary, error) {
	tx, ok := r.transactions[txID]
	if !ok {
		return accrual.TransactionSummary{}, accrual.ErrTransactionNotFound
	}
	return tx, nil
}

func (r *memoryAccrualRepo) CreateAllocation(_ context.Context, alloc accrual.Allocation) (accrual.Allocation, error) {
	r.allocations[alloc.ID()] = alloc
	return alloc, nil
}

func (r *memoryAccrualRepo) DeleteAllocation(_ context.Context, id uuid.UUID) error {
	if _, ok := r.allocations[id]; !ok {
		return accrual.ErrAllocationNotFound
	}
	delete(r.allocations, id)
	return nil
}

func (r *memoryAccrualRepo) DeleteAllocationsByTransaction(_ context.Context, txID uuid.UUID) error {
	for id, al := range r.allocations {
		if al.TransactionID() == txID {
			delete(r.allocations, id)
		}
	}
	return nil
}

func testAccrualCtx() context.Context {
	ctx := composables.WithTenantID(context.Background(), uuid.New())
	return context.WithValue(ctx, constants.TxKey, struct{}{})
}

func TestAccrualService_TwoMonthlyAccrualsOnePayout(t *testing.T) {
	t.Parallel()

	ctx := testAccrualCtx()
	repo := newMemoryAccrualRepo()
	svc := services.NewAccrualService(repo, nil)

	empID := int64(7)
	octAccrual, err := svc.Create(ctx, accrual.New(
		accrual.DirectionExpense,
		money.New(10_000_000_00, "UZS"),
		time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
		accrual.WithEmployeeID(&empID),
		accrual.WithDescription("Зарплата октябрь"),
	))
	require.NoError(t, err)

	novAccrual, err := svc.Create(ctx, accrual.New(
		accrual.DirectionExpense,
		money.New(10_000_000_00, "UZS"),
		time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		accrual.WithEmployeeID(&empID),
		accrual.WithDescription("Зарплата ноябрь"),
	))
	require.NoError(t, err)

	origin := uuid.New()
	decPayoutID := uuid.New()
	repo.transactions[decPayoutID] = accrual.TransactionSummary{
		ID:              decPayoutID,
		TransactionType: "WITHDRAWAL",
		Amount:          -20_000_000_00,
		CurrencyCode:    "UZS",
		OriginAccountID: &origin,
		TransactionDate: time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC),
	}

	allocs, err := svc.AllocateBatch(ctx, decPayoutID, []services.AllocationSpec{
		{AccrualID: octAccrual.ID(), PaymentAmount: 10_000_000_00},
		{AccrualID: novAccrual.ID(), PaymentAmount: 10_000_000_00},
	})
	require.NoError(t, err)
	require.Len(t, allocs, 2)

	octAfter, err := svc.GetByID(ctx, octAccrual.ID())
	require.NoError(t, err)
	assert.Equal(t, accrual.PaymentStatusPaid, octAfter.PaymentStatus())
	assert.Equal(t, int64(0), octAfter.RemainingAmount())

	novAfter, err := svc.GetByID(ctx, novAccrual.ID())
	require.NoError(t, err)
	assert.Equal(t, accrual.PaymentStatusPaid, novAfter.PaymentStatus())
	assert.Equal(t, int64(0), novAfter.RemainingAmount())

	// Over-allocating the payout must fail.
	_, err = svc.Allocate(ctx, decPayoutID, services.AllocationSpec{
		AccrualID:     octAccrual.ID(),
		PaymentAmount: 100,
	})
	require.ErrorIs(t, err, accrual.ErrTransactionOverAllocated)
}

func TestAccrualService_PartialAndCrossCurrencyAndGuards(t *testing.T) {
	t.Parallel()

	ctx := testAccrualCtx()
	repo := newMemoryAccrualRepo()
	svc := services.NewAccrualService(repo, nil)

	usdIncome, err := svc.Create(ctx, accrual.New(
		accrual.DirectionIncome,
		money.New(1_000_00, "USD"),
		time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC),
		accrual.WithDescription("Акт #1"),
	))
	require.NoError(t, err)

	// Wrong direction (withdrawal cannot settle INCOME accrual).
	origin := uuid.New()
	badTxID := uuid.New()
	repo.transactions[badTxID] = accrual.TransactionSummary{
		ID:              badTxID,
		TransactionType: "WITHDRAWAL",
		Amount:          -1_000_00,
		CurrencyCode:    "USD",
		OriginAccountID: &origin,
	}
	_, err = svc.Allocate(ctx, badTxID, services.AllocationSpec{AccrualID: usdIncome.ID(), PaymentAmount: 500_00})
	require.ErrorIs(t, err, accrual.ErrDirectionMismatch)

	// Cross-currency deposit (UZS settling USD accrual) requires explicit AccrualAmount.
	dest := uuid.New()
	uzsDepositID := uuid.New()
	repo.transactions[uzsDepositID] = accrual.TransactionSummary{
		ID:                   uzsDepositID,
		TransactionType:      "DEPOSIT",
		Amount:               6_400_000_00,
		CurrencyCode:         "UZS",
		DestinationAccountID: &dest,
		TransactionDate:      time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC),
	}
	_, err = svc.Allocate(ctx, uzsDepositID, services.AllocationSpec{
		AccrualID:     usdIncome.ID(),
		PaymentAmount: 6_400_000_00,
	})
	require.ErrorIs(t, err, accrual.ErrCrossCurrencyAmountRequired)

	al1, err := svc.Allocate(ctx, uzsDepositID, services.AllocationSpec{
		AccrualID:     usdIncome.ID(),
		PaymentAmount: 6_400_000_00,
		AccrualAmount: 500_00,
	})
	require.NoError(t, err)

	mid, err := svc.GetByID(ctx, usdIncome.ID())
	require.NoError(t, err)
	assert.Equal(t, accrual.PaymentStatusPartial, mid.PaymentStatus())
	assert.Equal(t, int64(500_00), mid.RemainingAmount())

	// Cannot shrink accrual below allocated amount.
	_, err = svc.Update(ctx, mid.UpdateAmount(money.New(400_00, "USD")))
	require.ErrorIs(t, err, accrual.ErrAmountBelowAllocated)

	// Cannot cancel or delete while allocations exist.
	_, err = svc.Cancel(ctx, usdIncome.ID())
	require.ErrorIs(t, err, accrual.ErrHasAllocations)
	err = svc.Delete(ctx, usdIncome.ID())
	require.ErrorIs(t, err, accrual.ErrHasAllocations)

	// Cannot change currency or status while allocations exist.
	_, err = svc.Update(ctx, usdIncome.UpdateAmount(money.New(1_000_00, "UZS")))
	require.ErrorIs(t, err, accrual.ErrCurrencyChangeAllocated)
	_, err = svc.Update(ctx, usdIncome.Cancel())
	require.ErrorIs(t, err, accrual.ErrStatusChangeNotAllowed)

	// After deallocating, cancel succeeds.
	require.NoError(t, svc.Deallocate(ctx, al1.ID()))
	cancelled, err := svc.Cancel(ctx, usdIncome.ID())
	require.NoError(t, err)
	assert.Equal(t, accrual.StatusCancelled, cancelled.Status())
}

func TestAccrualService_SourceUpsertAndCancel(t *testing.T) {
	t.Parallel()

	ctx := testAccrualCtx()
	repo := newMemoryAccrualRepo()
	svc := services.NewAccrualService(repo, nil)

	actID := uuid.New()
	first, err := svc.UpsertFromSource(ctx, accrual.New(
		accrual.DirectionIncome,
		money.New(2_000_00, "USD"),
		time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC),
		accrual.WithSource(accrual.SourceProjectAct, &actID),
		accrual.WithDescription("Act #1"),
	))
	require.NoError(t, err)

	// Second upsert updates the same accrual idempotently.
	second, err := svc.UpsertFromSource(ctx, accrual.New(
		accrual.DirectionIncome,
		money.New(2_500_00, "USD"),
		time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		accrual.WithSource(accrual.SourceProjectAct, &actID),
		accrual.WithDescription("Act #1 revised"),
	))
	require.NoError(t, err)
	assert.Equal(t, first.ID(), second.ID())
	assert.Equal(t, int64(2_500_00), second.Amount().Amount())

	// Cancelling by source cancels the accrual.
	require.NoError(t, svc.CancelBySource(ctx, accrual.SourceProjectAct, actID))
	after, err := svc.GetByID(ctx, first.ID())
	require.NoError(t, err)
	assert.Equal(t, accrual.StatusCancelled, after.Status())
}
