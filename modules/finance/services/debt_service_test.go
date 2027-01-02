package services_test

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/currency"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/country"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/tax"
	corepersistence "github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/debt"
	"github.com/iota-uz/iota-sdk/modules/finance/domain/entities/counterparty"
	"github.com/iota-uz/iota-sdk/modules/finance/domain/entities/transaction"
	"github.com/iota-uz/iota-sdk/modules/finance/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/finance/permissions"
	"github.com/iota-uz/iota-sdk/modules/finance/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/itf"
	"github.com/iota-uz/iota-sdk/pkg/money"
	"github.com/stretchr/testify/require"
)

// committedCtx returns a context without the test transaction, so data saved
// with this context will be committed immediately and visible to InTx operations.
func committedCtx(fixtures *itf.TestEnvironment) context.Context {
	ctx := context.Background()
	ctx = composables.WithPool(ctx, fixtures.Pool)
	ctx = composables.WithTenantID(ctx, fixtures.TenantID())
	ctx = composables.WithParams(ctx, itf.DefaultParams())
	ctx = composables.WithSession(ctx, itf.MockSession())
	ctx = composables.WithUser(ctx, fixtures.User)
	return itf.TestExecution(ctx)
}

// setupDebtTestData creates necessary test data for debt tests
// It uses a committed context so data is visible to InTx operations.
func setupDebtTestData(t *testing.T, fixtures *itf.TestEnvironment) counterparty.Counterparty {
	t.Helper()

	// Use committed context for setup data so it's visible to InTx operations
	ctx := committedCtx(fixtures)

	// Create currency
	currencyRepo := corepersistence.NewCurrencyRepository()
	if err := currencyRepo.Create(ctx, currency.USD); err != nil {
		t.Fatal(err)
	}

	// Create counterparty
	counterpartyRepo := persistence.NewCounterpartyRepository()
	tin, err := tax.NewTin("123456789", country.Uzbekistan)
	require.NoError(t, err)

	// Get tenant ID from context
	testTenantID, err := composables.UseTenantID(ctx)
	require.NoError(t, err)

	createdCounterparty, err := counterpartyRepo.Create(ctx, counterparty.New(
		"Test Counterparty",
		counterparty.Customer,
		counterparty.LLC,
		counterparty.WithTenantID(testTenantID),
		counterparty.WithTin(tin),
		counterparty.WithLegalAddress("Test Address"),
	))
	require.NoError(t, err)

	return createdCounterparty
}

func TestDebtService_CRUD(t *testing.T) {
	t.Parallel()
	f := setupTest(t,
		permissions.DebtCreate,
		permissions.DebtRead,
		permissions.DebtUpdate,
		permissions.DebtDelete,
	)

	// Use committed context for setup data and operations
	ctx := committedCtx(f)
	counterparty := setupDebtTestData(t, f)
	debtService := getDebtService(f)

	// Get tenant ID from context
	tenantID, err := composables.UseTenantID(ctx)
	require.NoError(t, err)

	// Test Create
	originalAmount := money.New(100000, "USD") // $1000.00
	dueDate := time.Now().AddDate(0, 1, 0)     // 1 month from now
	debtEntity := debt.New(
		debt.DebtTypeReceivable,
		originalAmount,
		debt.WithTenantID(tenantID),
		debt.WithCounterpartyID(counterparty.ID()),
		debt.WithDescription("Test debt for services"),
		debt.WithDueDate(&dueDate),
	)

	createdDebt, err := debtService.Create(ctx, debtEntity)
	require.NoError(t, err)
	require.NotNil(t, createdDebt)
	require.Equal(t, debt.DebtTypeReceivable, createdDebt.Type())
	require.Equal(t, originalAmount.Amount(), createdDebt.OriginalAmount().Amount())
	require.Equal(t, originalAmount.Amount(), createdDebt.OutstandingAmount().Amount())
	require.Equal(t, debt.DebtStatusPending, createdDebt.Status())

	// Test GetByID
	retrievedDebt, err := debtService.GetByID(ctx, createdDebt.ID())
	require.NoError(t, err)
	require.Equal(t, createdDebt.ID(), retrievedDebt.ID())
	require.Equal(t, createdDebt.OriginalAmount().Amount(), retrievedDebt.OriginalAmount().Amount())

	// Test GetAll
	allDebts, err := debtService.GetAll(ctx)
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(allDebts), 1)

	// Test GetByCounterpartyID
	counterpartyDebts, err := debtService.GetByCounterpartyID(ctx, counterparty.ID())
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(counterpartyDebts), 1)

	// Test Update
	updatedDescription := "Updated debt description"
	updatedDebt := createdDebt.UpdateDescription(updatedDescription)
	finalUpdatedDebt, err := debtService.Update(ctx, updatedDebt)
	require.NoError(t, err)
	require.Equal(t, updatedDescription, finalUpdatedDebt.Description())

	// Test Count
	count, err := debtService.Count(ctx)
	require.NoError(t, err)
	require.GreaterOrEqual(t, count, int64(1))

	// Test Delete
	deletedDebt, err := debtService.Delete(ctx, createdDebt.ID())
	require.NoError(t, err)
	require.Equal(t, createdDebt.ID(), deletedDebt.ID())

	// Verify deletion
	_, err = debtService.GetByID(ctx, createdDebt.ID())
	require.Error(t, err)
}

func TestDebtService_Settle(t *testing.T) {
	t.Parallel()
	f := setupTest(t,
		permissions.DebtCreate,
		permissions.DebtRead,
		permissions.DebtUpdate,
	)

	// Use committed context for setup data and operations
	ctx := committedCtx(f)
	counterparty := setupDebtTestData(t, f)
	debtService := getDebtService(f)

	// Get tenant ID from context
	tenantID, err := composables.UseTenantID(ctx)
	require.NoError(t, err)

	// Create a debt
	originalAmount := money.New(100000, "USD") // $1000.00
	debtEntity := debt.New(
		debt.DebtTypeReceivable,
		originalAmount,
		debt.WithTenantID(tenantID),
		debt.WithCounterpartyID(counterparty.ID()),
		debt.WithDescription("Test debt for settlement"),
	)

	createdDebt, err := debtService.Create(ctx, debtEntity)
	require.NoError(t, err)

	// Test partial settlement
	settlementAmount := 300.0 // $300.00
	settledDebt, err := debtService.Settle(ctx, createdDebt.ID(), settlementAmount, nil)
	require.NoError(t, err)
	require.Equal(t, debt.DebtStatusPartial, settledDebt.Status())

	expectedOutstanding := money.New(70000, "USD") // $1000 - $300 = $700
	require.Equal(t, expectedOutstanding.Amount(), settledDebt.OutstandingAmount().Amount())

	// Test full settlement
	remainingAmount := settledDebt.OutstandingAmount().AsMajorUnits()
	fullySettledDebt, err := debtService.Settle(ctx, settledDebt.ID(), remainingAmount, nil)
	require.NoError(t, err)
	require.Equal(t, debt.DebtStatusSettled, fullySettledDebt.Status())
	require.Equal(t, int64(0), fullySettledDebt.OutstandingAmount().Amount())
}

// A settlement takes at most what is owed, to the minor unit, and only from an
// open debt. A refused one leaves the debt as it was.
func TestDebtService_Settle_Refused(t *testing.T) {
	t.Parallel()
	f := setupTest(t,
		permissions.DebtCreate,
		permissions.DebtRead,
		permissions.DebtUpdate,
	)
	ctx := committedCtx(f)
	counterparty := setupDebtTestData(t, f)
	debtService := getDebtService(f)
	tenantID, err := composables.UseTenantID(ctx)
	require.NoError(t, err)
	create := func(t *testing.T) debt.Debt {
		t.Helper()
		created, err := debtService.Create(ctx, debt.New(
			debt.DebtTypePayable,
			money.New(30010, "USD"),
			debt.WithTenantID(tenantID),
			debt.WithCounterpartyID(counterparty.ID()),
		))
		require.NoError(t, err)
		return created
	}

	for name, amount := range map[string]float64{"one cent more": 300.11, "far more": 500, "more than the amount type holds": 1e30} {
		t.Run(name, func(t *testing.T) {
			created := create(t)
			_, err := debtService.Settle(ctx, created.ID(), amount, nil)
			var overpayment *services.DebtOverpaymentError
			require.ErrorAs(t, err, &overpayment)
			require.EqualValues(t, 30010, overpayment.Outstanding.Amount())
			require.Contains(t, err.Error(), overpayment.Outstanding.Display())

			stored, err := debtService.GetByID(ctx, created.ID())
			require.NoError(t, err)
			require.Equal(t, debt.DebtStatusPending, stored.Status())
			require.EqualValues(t, 30010, stored.OutstandingAmount().Amount())
		})
	}

	for name, amount := range map[string]float64{"negative": -1, "less than a cent": 0.001, "infinite": math.Inf(1), "not a number": math.NaN()} {
		t.Run(name, func(t *testing.T) {
			created := create(t)
			_, err := debtService.Settle(ctx, created.ID(), amount, nil)
			require.ErrorIs(t, err, services.ErrDebtSettlementAmount)
			stored, err := debtService.GetByID(ctx, created.ID())
			require.NoError(t, err)
			require.Equal(t, debt.DebtStatusPending, stored.Status())
			require.EqualValues(t, 30010, stored.OutstandingAmount().Amount())
		})
	}

	t.Run("exactly what is owed", func(t *testing.T) {
		settled, err := debtService.Settle(ctx, create(t).ID(), 300.10, nil)
		require.NoError(t, err)
		require.Equal(t, debt.DebtStatusSettled, settled.Status())
		require.Zero(t, settled.OutstandingAmount().Amount())
	})

	for name, closeDebt := range map[debt.DebtStatus]func(id uuid.UUID) (debt.Debt, error){
		debt.DebtStatusSettled:    func(id uuid.UUID) (debt.Debt, error) { return debtService.Settle(ctx, id, 300.10, nil) },
		debt.DebtStatusWrittenOff: func(id uuid.UUID) (debt.Debt, error) { return debtService.WriteOff(ctx, id) },
		debt.DebtStatusCancelled:  func(id uuid.UUID) (debt.Debt, error) { return debtService.Cancel(ctx, id) },
	} {
		t.Run(string(name), func(t *testing.T) {
			closed, err := closeDebt(create(t).ID())
			require.NoError(t, err)
			_, err = debtService.Settle(ctx, closed.ID(), 1, nil)
			require.ErrorIs(t, err, services.ErrDebtNotOpen)
			stored, err := debtService.GetByID(ctx, closed.ID())
			require.NoError(t, err)
			require.Equal(t, name, stored.Status())
		})
	}
}

// An edit made from a debt read before a settlement keeps what was paid since,
// also when the settlement commits while the edit runs.
func TestDebtService_Update_KeepsSettlementMadeMeanwhile(t *testing.T) {
	f := newFinanceEventsFixture(t)
	transfer, err := itf.GetService[services.TransactionService](f.env).Create(f.ctx, transaction.New(
		money.New(10000, "USD"), transaction.Withdrawal,
		transaction.WithTenantID(f.env.TenantID()), transaction.WithOriginAccountID(f.newAccount(t).ID()),
	))
	require.NoError(t, err)
	transferID := transfer.ID()
	stale := f.newDebt(t) // 500.00 USD = 50000 minor units
	f.env.CommitTx(t)
	ctx := committedCtx(f.env)

	updated := make(chan error, 1)
	err = composables.InTx(ctx, func(txCtx context.Context) error {
		if _, err := f.debts.Settle(txCtx, stale.ID(), 100, &transferID); err != nil {
			return err
		}
		go func() {
			_, err := f.debts.Update(ctx, stale.UpdateDescription("Corrected"))
			updated <- err
		}()
		select {
		case err := <-updated:
			t.Errorf("the edit did not wait for the settlement: %v", err)
		case <-time.After(300 * time.Millisecond):
		}
		return nil
	})
	require.NoError(t, err)
	require.NoError(t, <-updated)

	stored, err := f.debts.GetByID(ctx, stale.ID())
	require.NoError(t, err)
	require.Equal(t, "Corrected", stored.Description())
	require.EqualValues(t, 40000, stored.OutstandingAmount().Amount())
	require.Equal(t, debt.DebtStatusPartial, stored.Status())
	require.Equal(t, &transferID, stored.SettlementTransactionID())

	_, err = f.debts.Update(ctx, stored.UpdateOriginalAmount(money.New(900000, "UZS")))
	require.ErrorIs(t, err, services.ErrDebtCurrencyChange)
}

func TestDebtService_WriteOff(t *testing.T) {
	t.Parallel()
	f := setupTest(t,
		permissions.DebtCreate,
		permissions.DebtRead,
		permissions.DebtUpdate,
	)

	// Use committed context for setup data and operations
	ctx := committedCtx(f)
	counterparty := setupDebtTestData(t, f)
	debtService := getDebtService(f)

	// Get tenant ID from context
	tenantID, err := composables.UseTenantID(ctx)
	require.NoError(t, err)

	// Create a debt
	originalAmount := money.New(100000, "USD") // $1000.00
	debtEntity := debt.New(
		debt.DebtTypeReceivable,
		originalAmount,
		debt.WithTenantID(tenantID),
		debt.WithCounterpartyID(counterparty.ID()),
		debt.WithDescription("Test debt for write-off"),
	)

	createdDebt, err := debtService.Create(ctx, debtEntity)
	require.NoError(t, err)

	// Test write-off
	writtenOffDebt, err := debtService.WriteOff(ctx, createdDebt.ID())
	require.NoError(t, err)
	require.Equal(t, debt.DebtStatusWrittenOff, writtenOffDebt.Status())
	require.Equal(t, int64(0), writtenOffDebt.OutstandingAmount().Amount())
}
