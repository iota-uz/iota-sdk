package services_test

import (
	"context"
	"testing"
	"time"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/currency"
	coreServices "github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/expense"
	expensecategory "github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/expense_category"
	moneyaccount "github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/money_account"
	"github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/payment"
	paymentcategory "github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/payment_category"
	"github.com/iota-uz/iota-sdk/modules/finance/domain/entities/counterparty"
	"github.com/iota-uz/iota-sdk/modules/finance/domain/entities/transaction"
	"github.com/iota-uz/iota-sdk/modules/finance/infrastructure/query"
	"github.com/iota-uz/iota-sdk/modules/finance/permissions"
	"github.com/iota-uz/iota-sdk/modules/finance/presentation/mappers"
	"github.com/iota-uz/iota-sdk/modules/finance/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/itf"
	"github.com/iota-uz/iota-sdk/pkg/money"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// reportCommittedCtx returns a context without the test transaction, so data saved
// with this context will be committed immediately and visible to InTx operations.
func reportCommittedCtx(fixtures *itf.TestEnvironment) context.Context {
	ctx := context.Background()
	ctx = composables.WithPool(ctx, fixtures.Pool)
	ctx = composables.WithTenantID(ctx, fixtures.TenantID())
	ctx = composables.WithParams(ctx, itf.DefaultParams())
	ctx = composables.WithSession(ctx, itf.MockSession())
	ctx = composables.WithUser(ctx, fixtures.User)
	return itf.TestExecution(ctx)
}

// Helper functions to get services
func getExpenseService(env *itf.TestEnvironment) *services.ExpenseService {
	return itf.GetService[services.ExpenseService](env)
}

func getExpenseCategoryService(env *itf.TestEnvironment) *services.ExpenseCategoryService {
	return itf.GetService[services.ExpenseCategoryService](env)
}

func getCounterpartyService(env *itf.TestEnvironment) *services.CounterpartyService {
	return itf.GetService[services.CounterpartyService](env)
}

func TestFinancialReportService_CashflowStatement_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test")
	}

	t.Run("Basic cashflow calculation with real database", func(t *testing.T) {
		// Setup test environment with permissions
		env := setupTest(t, permissions.PaymentRead, permissions.ExpenseRead, permissions.PaymentCreate, permissions.ExpenseCreate)
		// Use committed context for all operations so data is visible to InTx operations
		ctx := reportCommittedCtx(env)

		// Create USD currency first
		currencyService := itf.GetService[coreServices.CurrencyService](env)
		currencyDTO := &currency.CreateDTO{
			Code:   string(currency.USD.Code()),
			Name:   currency.USD.Name(),
			Symbol: string(currency.USD.Symbol()),
		}
		err := currencyService.Create(ctx, currencyDTO)
		require.NoError(t, err)

		// Get services
		moneyAccountService := getAccountService(env)
		paymentService := getPaymentService(env)
		expenseService := getExpenseService(env)
		paymentCategoryService := getPaymentCategoryService(env)
		expenseCategoryService := getExpenseCategoryService(env)
		counterpartyService := getCounterpartyService(env)
		reportService := getFinancialReportService(env)

		// Get tenant ID
		tenantID, err := composables.UseTenantID(ctx)
		require.NoError(t, err)

		// Create a counterparty for payments
		testCounterparty := counterparty.New(
			"Test Customer",
			counterparty.Customer,
			counterparty.Individual,
			counterparty.WithTenantID(tenantID),
		)
		testCounterparty, err = counterpartyService.Create(ctx, testCounterparty)
		require.NoError(t, err)

		// Create a money account starting with zero
		account := moneyaccount.New(
			"Test Cash Account",
			money.New(0, "USD"),
		)
		account, err = moneyAccountService.Create(ctx, account)
		require.NoError(t, err)

		// Create categories
		paymentCat := paymentcategory.New("Sales Revenue", paymentcategory.WithTenantID(tenantID))
		paymentCat, err = paymentCategoryService.Create(ctx, paymentCat)
		require.NoError(t, err)

		expenseCat := expensecategory.New("Office Expenses", expensecategory.WithTenantID(tenantID))
		expenseCat, err = expenseCategoryService.Create(ctx, expenseCat)
		require.NoError(t, err)

		// Define test period
		startDate := time.Date(2024, 6, 1, 0, 0, 0, 0, time.UTC)
		endDate := time.Date(2024, 7, 31, 23, 59, 59, 0, time.UTC)

		// Create transactions WITHIN the period
		// June: $5,000 inflow
		payment1 := payment.New(
			money.New(500000, "USD"), // $5,000.00
			paymentCat,
			payment.WithTenantID(tenantID),
			payment.WithAccount(account),
			payment.WithCounterpartyID(testCounterparty.ID()),
			payment.WithTransactionDate(time.Date(2024, 6, 15, 10, 0, 0, 0, time.UTC)),
			payment.WithAccountingPeriod(time.Date(2024, 6, 15, 10, 0, 0, 0, time.UTC)),
		)
		_, err = paymentService.Create(ctx, payment1)
		require.NoError(t, err)

		// July: $3,000 outflow
		expense1 := expense.New(
			money.New(300000, "USD"), // $3,000.00
			account,
			expenseCat,
			time.Date(2024, 7, 10, 10, 0, 0, 0, time.UTC),
			expense.WithTenantID(tenantID),
			expense.WithAccountingPeriod(time.Date(2024, 7, 10, 10, 0, 0, 0, time.UTC)),
			expense.WithComment("July Rent"),
		)
		_, err = expenseService.Create(ctx, expense1)
		require.NoError(t, err)

		// Create transaction AFTER the period (should not affect ending balance)
		payment2 := payment.New(
			money.New(1320000, "USD"), // $13,200.00
			paymentCat,
			payment.WithTenantID(tenantID),
			payment.WithAccount(account),
			payment.WithCounterpartyID(testCounterparty.ID()),
			payment.WithTransactionDate(time.Date(2024, 8, 5, 10, 0, 0, 0, time.UTC)),
			payment.WithAccountingPeriod(time.Date(2024, 8, 5, 10, 0, 0, 0, time.UTC)),
		)
		_, err = paymentService.Create(ctx, payment2)
		require.NoError(t, err)

		currentAccount, err := moneyAccountService.GetByID(ctx, account.ID())
		require.NoError(t, err)
		require.EqualValues(t, 1520000, currentAccount.Balance().Amount())

		queryRepo := query.NewPgFinancialReportsQueryRepository()
		stmt, err := reportService.GenerateCashflowStatement(ctx, account.ID(), startDate, endDate)
		require.NoError(t, err)
		require.EqualValues(t, 0, stmt.StartingBalance.Amount())
		require.EqualValues(t, 500000, stmt.TotalInflows.Amount())
		require.EqualValues(t, -300000, stmt.TotalOutflows.Amount())
		require.EqualValues(t, 200000, stmt.NetCashFlow.Amount())
		require.EqualValues(t, 200000, stmt.EndingBalance.Amount())

		balanceAtEnd, err := queryRepo.GetAccountBalanceAtDate(ctx, account.ID(), endDate)
		require.NoError(t, err)
		require.Equal(t, stmt.EndingBalance.Amount(), balanceAtEnd.Amount())

		// Verify categories appear correctly
		assert.Len(t, stmt.OperatingActivities.Inflows, 1)
		if len(stmt.OperatingActivities.Inflows) > 0 {
			assert.Equal(t, "Sales Revenue", stmt.OperatingActivities.Inflows[0].CategoryName)
			assert.Equal(t, int64(500000), stmt.OperatingActivities.Inflows[0].Amount.Amount())
		}

		assert.Len(t, stmt.OperatingActivities.Outflows, 1)
		if len(stmt.OperatingActivities.Outflows) > 0 {
			assert.Equal(t, "Office Expenses", stmt.OperatingActivities.Outflows[0].CategoryName)
			assert.Equal(t, int64(-300000), stmt.OperatingActivities.Outflows[0].Amount.Amount())
		}

		filteredExpenseFlow := query.WithReportCategoryFilters(ctx, query.ReportCategoryFilters{
			Payment: query.ReportCategoryFilter{CategoryID: paymentCat.ID(), IncludeDescendants: true},
		})
		filteredStatement, err := reportService.GenerateCashflowStatement(filteredExpenseFlow, account.ID(), startDate, endDate)
		require.NoError(t, err)
		require.EqualValues(t, 500000, filteredStatement.TotalInflows.Amount())
		require.EqualValues(t, -300000, filteredStatement.TotalOutflows.Amount())
		require.EqualValues(t, 200000, filteredStatement.NetCashFlow.Amount())

		monthlyInflows, monthlyOutflows, err := queryRepo.GetMonthlyCashflowByCategory(ctx, account.ID(), startDate, endDate)
		require.NoError(t, err)
		require.Len(t, monthlyOutflows, 1)
		require.EqualValues(t, -300000, monthlyOutflows[0].MonthlyAmounts["2024-07"].Amount())
		monthly := mappers.ToCashflowStatementViewModelWithMonthlyData(stmt, account.Name(), monthlyInflows, monthlyOutflows)
		require.Equal(t, "5000.00", monthly.MonthlyNetCashFlow[0].Amount)
		require.Equal(t, "-3000.00", monthly.MonthlyNetCashFlow[1].Amount)

		filteredAccount, err := moneyAccountService.Create(ctx, moneyaccount.New("Filtered cash account", money.New(0, "USD"), moneyaccount.WithAccountNumber("filtered-cash")))
		require.NoError(t, err)
		child, err := paymentCategoryService.Create(ctx, paymentcategory.New("Support",
			paymentcategory.WithTenantID(tenantID), paymentcategory.WithParentID(paymentCat.ID()),
		))
		require.NoError(t, err)
		excluded, err := paymentCategoryService.Create(ctx, paymentcategory.New("Other", paymentcategory.WithTenantID(tenantID)))
		require.NoError(t, err)

		previousDay := startDate.AddDate(0, 0, -1)
		_, err = paymentService.Create(ctx, payment.New(money.New(100000, "USD"), paymentCat,
			payment.WithTenantID(tenantID), payment.WithAccount(filteredAccount), payment.WithCounterpartyID(testCounterparty.ID()),
			payment.WithTransactionDate(previousDay), payment.WithAccountingPeriod(previousDay),
		))
		require.NoError(t, err)

		date := startDate.AddDate(0, 0, 5)
		for _, deposit := range []struct {
			category paymentcategory.PaymentCategory
			amount   int64
			date     time.Time
		}{
			{child, 10000, startDate},
			{child, 20000, date},
			{excluded, 30000, date},
		} {
			_, err = paymentService.Create(ctx, payment.New(money.New(deposit.amount, "USD"), deposit.category,
				payment.WithTenantID(tenantID), payment.WithAccount(filteredAccount), payment.WithCounterpartyID(testCounterparty.ID()),
				payment.WithTransactionDate(deposit.date), payment.WithAccountingPeriod(deposit.date),
			))
			require.NoError(t, err)
		}

		expenseChild, err := expenseCategoryService.Create(ctx, expensecategory.New("Rent",
			expensecategory.WithTenantID(tenantID), expensecategory.WithParentID(expenseCat.ID()),
		))
		require.NoError(t, err)
		firstDayExpense, err := expenseService.Create(ctx, expense.New(money.New(5000, "USD"), filteredAccount, expenseChild, startDate,
			expense.WithTenantID(tenantID), expense.WithAccountingPeriod(startDate),
		))
		require.NoError(t, err)
		transfers := itf.GetService[services.TransactionService](env)
		_, err = transfers.Create(ctx, transaction.New(money.New(7500, "USD"), transaction.Transfer,
			transaction.WithOriginAccountID(account.ID()), transaction.WithDestinationAccountID(filteredAccount.ID()),
			transaction.WithTransactionDate(date), transaction.WithAccountingPeriod(date),
		))
		require.NoError(t, err)
		require.NoError(t, moneyAccountService.RecalculateBalance(ctx, account.ID()))
		require.NoError(t, moneyAccountService.RecalculateBalance(ctx, filteredAccount.ID()))

		filtered := query.WithReportCategoryFilters(ctx, query.ReportCategoryFilters{
			Expense: query.ReportCategoryFilter{CategoryID: expenseCat.ID(), IncludeDescendants: true},
			Payment: query.ReportCategoryFilter{CategoryID: paymentCat.ID(), IncludeDescendants: true},
		})
		checkCashflow := func(t *testing.T) {
			t.Helper()
			stmt, err := reportService.GenerateCashflowStatement(filtered, filteredAccount.ID(), startDate, endDate)
			require.NoError(t, err)
			require.EqualValues(t, 100000, stmt.StartingBalance.Amount())
			require.EqualValues(t, 162500, stmt.EndingBalance.Amount())
			require.EqualValues(t, 67500, stmt.TotalInflows.Amount())
			require.EqualValues(t, -5000, stmt.TotalOutflows.Amount())
			require.EqualValues(t, 62500, stmt.NetCashFlow.Amount())
			require.Equal(t, stmt.EndingBalance.Amount(), stmt.StartingBalance.Amount()+stmt.NetCashFlow.Amount())
			require.EqualValues(t, 25000, stmt.OperatingActivities.NetCashFlow.Amount())
			require.Len(t, stmt.OperatingActivities.Inflows, 1)
			require.Len(t, stmt.OperatingActivities.Inflows[0].Children, 1)
			require.Equal(t, child.ID(), stmt.OperatingActivities.Inflows[0].Children[0].CategoryID)

			inflows, outflows, err := queryRepo.GetMonthlyCashflowByCategory(filtered, filteredAccount.ID(), startDate, endDate)
			require.NoError(t, err)
			require.Len(t, stmt.OperatingActivities.Outflows, 1)
			require.EqualValues(t, -5000, stmt.OperatingActivities.Outflows[0].Amount.Amount())
			require.Len(t, stmt.OperatingActivities.Outflows[0].Children, 1)
			require.EqualValues(t, -5000, stmt.OperatingActivities.Outflows[0].Children[0].Amount.Amount())
			_, periodOutflows, err := queryRepo.GetCashflowByCategory(filtered, filteredAccount.ID(), startDate, endDate)
			require.NoError(t, err)
			require.Len(t, periodOutflows, 1)
			require.InDelta(t, 100.0, periodOutflows[0].Percentage, 1e-9)
			require.Len(t, outflows, 1)
			require.EqualValues(t, -5000, outflows[0].MonthlyAmounts["2024-06"].Amount())
			vm := mappers.ToCashflowStatementViewModelWithMonthlyData(stmt, filteredAccount.Name(), inflows, outflows)
			require.Equal(t, "250.00", vm.MonthlyNetCashFlow[0].Amount)
		}
		t.Run("signed withdrawal", checkCashflow)
		t.Run("legacy positive withdrawal", func(t *testing.T) {
			_, err := env.Pool.Exec(ctx, "UPDATE transactions SET amount = ABS(amount) WHERE id = $1 AND tenant_id = $2",
				firstDayExpense.TransactionID(), tenantID)
			require.NoError(t, err)
			require.NoError(t, moneyAccountService.RecalculateBalance(ctx, filteredAccount.ID()))
			checkCashflow(t)
		})
	})

	t.Run("Historical balance calculation", func(t *testing.T) {
		env := setupTest(t, permissions.PaymentRead, permissions.ExpenseRead, permissions.PaymentCreate, permissions.ExpenseCreate)
		// Use committed context for all operations so data is visible to InTx operations
		ctx := reportCommittedCtx(env)

		// Create USD currency first
		currencyService := itf.GetService[coreServices.CurrencyService](env)
		currencyDTO := &currency.CreateDTO{
			Code:   string(currency.USD.Code()),
			Name:   currency.USD.Name(),
			Symbol: string(currency.USD.Symbol()),
		}
		err := currencyService.Create(ctx, currencyDTO)
		require.NoError(t, err)

		moneyAccountService := getAccountService(env)
		paymentService := getPaymentService(env)
		expenseService := getExpenseService(env)
		expenseCategoryService := getExpenseCategoryService(env)
		counterpartyService := getCounterpartyService(env)
		reportService := getFinancialReportService(env)

		// Get tenant ID
		tenantID, err := composables.UseTenantID(ctx)
		require.NoError(t, err)

		// Create a counterparty for payments
		testCounterparty := counterparty.New(
			"Historical Test Customer",
			counterparty.Customer,
			counterparty.Individual,
			counterparty.WithTenantID(tenantID),
		)
		testCounterparty, err = counterpartyService.Create(ctx, testCounterparty)
		require.NoError(t, err)

		// Create account
		account := moneyaccount.New(
			"Historical Test Account",
			money.New(0, "USD"),
		)
		account, err = moneyAccountService.Create(ctx, account)
		require.NoError(t, err)

		// Create expense category
		expenseCat := expensecategory.New("General Expenses", expensecategory.WithTenantID(tenantID))
		expenseCat, err = expenseCategoryService.Create(ctx, expenseCat)
		require.NoError(t, err)

		// Create transactions BEFORE the reporting period
		historicalPayment := payment.New(
			money.New(1000000, "USD"), // $10,000
			nil,                       // No category
			payment.WithTenantID(tenantID),
			payment.WithAccount(account),
			payment.WithCounterpartyID(testCounterparty.ID()),
			payment.WithTransactionDate(time.Date(2023, 12, 15, 0, 0, 0, 0, time.UTC)),
			payment.WithAccountingPeriod(time.Date(2023, 12, 15, 0, 0, 0, 0, time.UTC)),
		)
		_, err = paymentService.Create(ctx, historicalPayment)
		require.NoError(t, err)

		// Create expense before period
		historicalExpense := expense.New(
			money.New(300000, "USD"), // $3,000
			account,
			expenseCat,
			time.Date(2023, 12, 20, 0, 0, 0, 0, time.UTC),
			expense.WithTenantID(tenantID),
			expense.WithAccountingPeriod(time.Date(2023, 12, 20, 0, 0, 0, 0, time.UTC)),
			expense.WithComment("Historical expense"),
		)
		_, err = expenseService.Create(ctx, historicalExpense)
		require.NoError(t, err)

		// Now test a period in 2024
		startDate := time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC)
		endDate := time.Date(2024, 3, 31, 23, 59, 59, 0, time.UTC)

		// Add one transaction in the period
		marchPayment := payment.New(
			money.New(200000, "USD"), // $2,000
			nil,
			payment.WithTenantID(tenantID),
			payment.WithAccount(account),
			payment.WithCounterpartyID(testCounterparty.ID()),
			payment.WithTransactionDate(time.Date(2024, 3, 15, 0, 0, 0, 0, time.UTC)),
			payment.WithAccountingPeriod(time.Date(2024, 3, 15, 0, 0, 0, 0, time.UTC)),
		)
		_, err = paymentService.Create(ctx, marchPayment)
		require.NoError(t, err)

		// Generate report
		stmt, err := reportService.GenerateCashflowStatement(ctx, account.ID(), startDate, endDate)
		require.NoError(t, err)

		// Log for debugging
		t.Logf("Historical transactions: +$10,000 -$3,000 = $7,000 before March")
		t.Logf("Starting Balance (March 1): %s", stmt.StartingBalance.Display())
		t.Logf("March Cashflow: %s", stmt.NetCashFlow.Display())
		t.Logf("Ending Balance (March 31): %s", stmt.EndingBalance.Display())

		// Verify that starting balance includes historical transactions
		assert.Positive(t, stmt.StartingBalance.Amount(), "Starting balance should include historical transactions")

		// Only March transaction should be in the cashflow
		assert.Equal(t, int64(200000), stmt.TotalInflows.Amount())
		assert.Equal(t, int64(0), stmt.TotalOutflows.Amount())
		assert.Equal(t, int64(200000), stmt.NetCashFlow.Amount())

		// Ending balance should be greater than starting balance (we added $2,000)
		assert.Greater(t, stmt.EndingBalance.Amount(), stmt.StartingBalance.Amount(), "Ending balance should be greater than starting")
	})

	t.Run("Edge case - transactions on period boundaries", func(t *testing.T) {
		env := setupTest(t, permissions.PaymentRead, permissions.PaymentCreate)
		// Use committed context for all operations so data is visible to InTx operations
		ctx := reportCommittedCtx(env)

		// Create USD currency first
		currencyService := itf.GetService[coreServices.CurrencyService](env)
		currencyDTO := &currency.CreateDTO{
			Code:   string(currency.USD.Code()),
			Name:   currency.USD.Name(),
			Symbol: string(currency.USD.Symbol()),
		}
		err := currencyService.Create(ctx, currencyDTO)
		require.NoError(t, err)

		moneyAccountService := getAccountService(env)
		paymentService := getPaymentService(env)
		counterpartyService := getCounterpartyService(env)
		reportService := getFinancialReportService(env)

		// Get tenant ID
		tenantID, err := composables.UseTenantID(ctx)
		require.NoError(t, err)

		// Create a counterparty for payments
		testCounterparty := counterparty.New(
			"Boundary Test Customer",
			counterparty.Customer,
			counterparty.Individual,
			counterparty.WithTenantID(tenantID),
		)
		testCounterparty, err = counterpartyService.Create(ctx, testCounterparty)
		require.NoError(t, err)

		account := moneyaccount.New(
			"Boundary Test Account",
			money.New(0, "USD"),
		)
		account, err = moneyAccountService.Create(ctx, account)
		require.NoError(t, err)

		startDate := time.Date(2024, 4, 1, 0, 0, 0, 0, time.UTC)
		endDate := time.Date(2024, 4, 30, 23, 59, 59, 0, time.UTC)

		// Transaction exactly at start of period
		startPayment := payment.New(
			money.New(100000, "USD"),
			nil,
			payment.WithTenantID(tenantID),
			payment.WithAccount(account),
			payment.WithCounterpartyID(testCounterparty.ID()),
			payment.WithTransactionDate(startDate),
			payment.WithAccountingPeriod(startDate),
		)
		_, err = paymentService.Create(ctx, startPayment)
		require.NoError(t, err)

		// Transaction exactly at end of period
		endPayment := payment.New(
			money.New(200000, "USD"),
			nil,
			payment.WithTenantID(tenantID),
			payment.WithAccount(account),
			payment.WithCounterpartyID(testCounterparty.ID()),
			payment.WithTransactionDate(endDate),
			payment.WithAccountingPeriod(endDate),
		)
		_, err = paymentService.Create(ctx, endPayment)
		require.NoError(t, err)

		// Transaction one second after period
		afterPayment := payment.New(
			money.New(300000, "USD"),
			nil,
			payment.WithTenantID(tenantID),
			payment.WithAccount(account),
			payment.WithCounterpartyID(testCounterparty.ID()),
			payment.WithTransactionDate(endDate.Add(time.Second)),
			payment.WithAccountingPeriod(endDate.Add(time.Second)),
		)
		_, err = paymentService.Create(ctx, afterPayment)
		require.NoError(t, err)

		stmt, err := reportService.GenerateCashflowStatement(ctx, account.ID(), startDate, endDate)
		require.NoError(t, err)

		// Should include start and end boundary transactions only
		assert.Equal(t, int64(300000), stmt.TotalInflows.Amount()) // $1,000 + $2,000
		assert.Equal(t, int64(300000), stmt.NetCashFlow.Amount())
		assert.Equal(t, int64(300000), stmt.EndingBalance.Amount())

		// The transaction after the period should not be included
		currentAccount, _ := moneyAccountService.GetByID(ctx, account.ID())
		assert.Equal(t, int64(600000), currentAccount.Balance().Amount()) // Current balance includes all
	})

	t.Run("Cashflow statement with query debug", func(t *testing.T) {
		env := setupTest(t, permissions.PaymentRead, permissions.PaymentCreate)
		// Use committed context for all operations so data is visible to InTx operations
		ctx := reportCommittedCtx(env)

		// Create USD currency first
		currencyService := itf.GetService[coreServices.CurrencyService](env)
		currencyDTO := &currency.CreateDTO{
			Code:   string(currency.USD.Code()),
			Name:   currency.USD.Name(),
			Symbol: string(currency.USD.Symbol()),
		}
		err := currencyService.Create(ctx, currencyDTO)
		require.NoError(t, err)

		moneyAccountService := getAccountService(env)
		paymentService := getPaymentService(env)
		counterpartyService := getCounterpartyService(env)
		reportService := getFinancialReportService(env)

		// Get tenant ID
		tenantID, err := composables.UseTenantID(ctx)
		require.NoError(t, err)

		// Create a counterparty for payments
		testCounterparty := counterparty.New(
			"Debug Test Customer",
			counterparty.Customer,
			counterparty.Individual,
			counterparty.WithTenantID(tenantID),
		)
		testCounterparty, err = counterpartyService.Create(ctx, testCounterparty)
		require.NoError(t, err)

		// Create account with specific start date
		account := moneyaccount.New(
			"Debug Test Account",
			money.New(0, "USD"),
		)
		account, err = moneyAccountService.Create(ctx, account)
		require.NoError(t, err)

		// Transaction timeline:
		// May 15: +$1,000 (before period)
		// June 1-30: Period start/end
		// June 15: +$500 (in period)
		// July 15: +$2,000 (after period)

		// Before period
		beforePayment := payment.New(
			money.New(100000, "USD"), // $1,000
			nil,
			payment.WithTenantID(tenantID),
			payment.WithAccount(account),
			payment.WithCounterpartyID(testCounterparty.ID()),
			payment.WithTransactionDate(time.Date(2024, 5, 15, 0, 0, 0, 0, time.UTC)),
			payment.WithAccountingPeriod(time.Date(2024, 5, 15, 0, 0, 0, 0, time.UTC)),
		)
		_, err = paymentService.Create(ctx, beforePayment)
		require.NoError(t, err)

		// In period
		inPayment := payment.New(
			money.New(50000, "USD"), // $500
			nil,
			payment.WithTenantID(tenantID),
			payment.WithAccount(account),
			payment.WithCounterpartyID(testCounterparty.ID()),
			payment.WithTransactionDate(time.Date(2024, 6, 15, 0, 0, 0, 0, time.UTC)),
			payment.WithAccountingPeriod(time.Date(2024, 6, 15, 0, 0, 0, 0, time.UTC)),
		)
		_, err = paymentService.Create(ctx, inPayment)
		require.NoError(t, err)

		// After period
		afterPayment := payment.New(
			money.New(200000, "USD"), // $2,000
			nil,
			payment.WithTenantID(tenantID),
			payment.WithAccount(account),
			payment.WithCounterpartyID(testCounterparty.ID()),
			payment.WithTransactionDate(time.Date(2024, 7, 15, 0, 0, 0, 0, time.UTC)),
			payment.WithAccountingPeriod(time.Date(2024, 7, 15, 0, 0, 0, 0, time.UTC)),
		)
		_, err = paymentService.Create(ctx, afterPayment)
		require.NoError(t, err)

		// Check current balance
		currentAccount, _ := moneyAccountService.GetByID(ctx, account.ID())
		t.Logf("Current account balance (all transactions): %s", currentAccount.Balance().Display())
		assert.Equal(t, int64(350000), currentAccount.Balance().Amount()) // $3,500 total

		// Generate report for June
		startDate := time.Date(2024, 6, 1, 0, 0, 0, 0, time.UTC)
		endDate := time.Date(2024, 6, 30, 23, 59, 59, 0, time.UTC)

		stmt, err := reportService.GenerateCashflowStatement(ctx, account.ID(), startDate, endDate)
		require.NoError(t, err)

		// Expected values:
		// Starting balance (June 1): $1,000 (from May transaction)
		// Cashflow in June: +$500
		// Ending balance (June 30): $1,500
		// Current balance: $3,500 (includes July transaction)

		t.Logf("\n=== Cashflow Debug ===")
		t.Logf("Period: %s to %s", startDate.Format("2006-01-02"), endDate.Format("2006-01-02"))
		t.Logf("Starting Balance (June 1): %s (expected: $1,000)", stmt.StartingBalance.Display())
		t.Logf("Inflows in June: %s (expected: $500)", stmt.TotalInflows.Display())
		t.Logf("Outflows in June: %s (expected: $0)", stmt.TotalOutflows.Display())
		t.Logf("Net Cash Flow: %s (expected: $500)", stmt.NetCashFlow.Display())
		t.Logf("Ending Balance (June 30): %s (expected: $1,500)", stmt.EndingBalance.Display())
		t.Logf("Current Balance (today): %s (expected: $3,500)", currentAccount.Balance().Display())

		assert.Equal(t, int64(100000), stmt.StartingBalance.Amount(), "Starting balance should be $1,000")
		assert.Equal(t, int64(50000), stmt.TotalInflows.Amount(), "Inflows should be $500")
		assert.Equal(t, int64(50000), stmt.NetCashFlow.Amount(), "Net cashflow should be $500")
		assert.Equal(t, int64(150000), stmt.EndingBalance.Amount(), "Ending balance should be $1,500")
	})
}

// TestFinancialReportService_IncomeStatement_COGS_Separation tests that COGS and operating expenses are separated correctly
func TestFinancialReportService_IncomeStatement_COGS_Separation(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test")
	}

	// Note: NOT parallel - these tests share committed database state for currency
	env := setupTest(t,
		permissions.PaymentCreate, permissions.PaymentRead,
		permissions.ExpenseCreate, permissions.ExpenseRead,
		permissions.ExpenseCategoryCreate, permissions.ExpenseCategoryRead,
	)
	// Use committed context for all operations so data is visible to InTx operations
	ctx := committedCtx(env)

	// Create USD currency with committed context
	currencyService := itf.GetService[coreServices.CurrencyService](env)
	currencyDTO := &currency.CreateDTO{
		Code:   string(currency.USD.Code()),
		Name:   currency.USD.Name(),
		Symbol: string(currency.USD.Symbol()),
	}
	err := currencyService.Create(ctx, currencyDTO)
	require.NoError(t, err)

	// Get services
	paymentService := getPaymentService(env)
	expenseService := getExpenseService(env)
	expenseCategoryService := getExpenseCategoryService(env)
	counterpartyService := getCounterpartyService(env)
	reportService := getFinancialReportService(env)
	accountService := getAccountService(env)

	// Get tenant ID
	tenantID, err := composables.UseTenantID(ctx)
	require.NoError(t, err)

	// Create counterparty
	testCounterparty := counterparty.New(
		"COGS Test Customer",
		counterparty.Customer,
		counterparty.Individual,
		counterparty.WithTenantID(tenantID),
	)
	testCounterparty, err = counterpartyService.Create(ctx, testCounterparty)
	require.NoError(t, err)

	// Create account
	account := moneyaccount.New(
		"COGS Test Account",
		money.New(0, "USD"),
	)
	account, err = accountService.Create(ctx, account)
	require.NoError(t, err)

	// Create COGS category (Raw Materials)
	cogsCategory := expensecategory.New(
		"Raw Materials",
		expensecategory.WithTenantID(tenantID),
		expensecategory.WithIsCOGS(true),
	)
	cogsCategory, err = expenseCategoryService.Create(ctx, cogsCategory)
	require.NoError(t, err)

	// Create operating expense category (Office Rent)
	operatingCategory := expensecategory.New(
		"Office Rent",
		expensecategory.WithTenantID(tenantID),
		expensecategory.WithIsCOGS(false),
	)
	operatingCategory, err = expenseCategoryService.Create(ctx, operatingCategory)
	require.NoError(t, err)

	// Create payment category for revenue
	paymentCat := paymentcategory.New("Sales Revenue", paymentcategory.WithTenantID(tenantID))
	paymentCat, err = getPaymentCategoryService(env).Create(ctx, paymentCat)
	require.NoError(t, err)

	// Create revenue transaction
	period := time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC)
	revenuePayment := payment.New(
		money.New(10000000, "USD"), // $100,000
		paymentCat,
		payment.WithTenantID(tenantID),
		payment.WithAccount(account),
		payment.WithCounterpartyID(testCounterparty.ID()),
		payment.WithTransactionDate(period),
		payment.WithAccountingPeriod(period),
	)
	_, err = paymentService.Create(ctx, revenuePayment)
	require.NoError(t, err)

	// Create COGS expense
	cogsExpense := expense.New(
		money.New(4000000, "USD"), // $40,000
		account,
		cogsCategory,
		period,
		expense.WithTenantID(tenantID),
		expense.WithAccountingPeriod(period),
		expense.WithComment("Raw materials purchased"),
	)
	_, err = expenseService.Create(ctx, cogsExpense)
	require.NoError(t, err)

	// Create operating expense
	operatingExpense := expense.New(
		money.New(2000000, "USD"), // $20,000
		account,
		operatingCategory,
		period,
		expense.WithTenantID(tenantID),
		expense.WithAccountingPeriod(period),
		expense.WithComment("Monthly office rent"),
	)
	_, err = expenseService.Create(ctx, operatingExpense)
	require.NoError(t, err)

	// Generate income statement
	startDate := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	endDate := time.Date(2024, 1, 31, 23, 59, 59, 0, time.UTC)

	stmt, err := reportService.GenerateIncomeStatement(ctx, startDate, endDate)
	require.NoError(t, err)
	require.NotNil(t, stmt)

	// Assert COGS section contains Raw Materials (expenses are negative in accounting)
	assert.NotEmpty(t, stmt.COGSSection.LineItems, "COGS section should have items")
	assert.Len(t, stmt.COGSSection.LineItems, 1, "COGS section should have exactly 1 item")
	if len(stmt.COGSSection.LineItems) > 0 {
		assert.Equal(t, "Raw Materials", stmt.COGSSection.LineItems[0].Name)
		assert.Equal(t, int64(-4000000), stmt.COGSSection.LineItems[0].Amount.Amount())
	}

	// Assert operating expense section contains Office Rent (expenses are negative in accounting)
	assert.NotEmpty(t, stmt.OperatingExpenseSection.LineItems, "Operating expense section should have items")
	assert.Len(t, stmt.OperatingExpenseSection.LineItems, 1, "Operating expense section should have exactly 1 item")
	if len(stmt.OperatingExpenseSection.LineItems) > 0 {
		assert.Equal(t, "Office Rent", stmt.OperatingExpenseSection.LineItems[0].Name)
		assert.Equal(t, int64(-2000000), stmt.OperatingExpenseSection.LineItems[0].Amount.Amount())
	}

	// Assert COGS totals (negative as expenses)
	assert.Equal(t, int64(-4000000), stmt.COGSSection.Subtotal.Amount(), "COGS subtotal should be -$40,000")

	// Assert operating expense totals (negative as expenses)
	assert.Equal(t, int64(-2000000), stmt.OperatingExpenseSection.Subtotal.Amount(), "Operating expense subtotal should be -$20,000")

	child, err := expenseCategoryService.Create(ctx, expensecategory.New("Internet",
		expensecategory.WithTenantID(tenantID), expensecategory.WithParentID(operatingCategory.ID()),
	))
	require.NoError(t, err)
	_, err = expenseService.Create(ctx, expense.New(money.New(300000, "USD"), account, child, period,
		expense.WithTenantID(tenantID), expense.WithAccountingPeriod(period),
	))
	require.NoError(t, err)

	filtered := query.WithReportCategoryFilters(ctx, query.ReportCategoryFilters{
		Expense: query.ReportCategoryFilter{CategoryID: operatingCategory.ID(), IncludeDescendants: true},
	})
	rolledUp, err := reportService.GenerateIncomeStatement(filtered, startDate, endDate)
	require.NoError(t, err)
	require.Empty(t, rolledUp.COGSSection.LineItems)
	require.Len(t, rolledUp.ExpenseSection.LineItems, 1)
	row := rolledUp.ExpenseSection.LineItems[0]
	require.Equal(t, operatingCategory.ID(), row.ID)
	require.EqualValues(t, -2300000, row.Amount.Amount())
	require.Len(t, row.Children, 2)
	require.True(t, row.Children[0].Direct)
	require.EqualValues(t, -2000000, row.Children[0].Amount.Amount())
	require.Equal(t, child.ID(), row.Children[1].ID)

	monthly, err := query.NewPgFinancialReportsQueryRepository().GetMonthlyExpensesByCategory(filtered, startDate, endDate)
	require.NoError(t, err)
	view := mappers.ToIncomeStatementViewModelWithMonthlyData(rolledUp, nil, monthly)
	require.Equal(t, "-23000.00", view.ExpenseSection.LineItems[0].MonthlyAmounts[0].Amount)
	require.Equal(t, "-20000.00", view.ExpenseSection.LineItems[0].Children[0].MonthlyAmounts[0].Amount)
	require.Equal(t, "-3000.00", view.ExpenseSection.LineItems[0].Children[1].MonthlyAmounts[0].Amount)
}

// TestFinancialReportService_IncomeStatement_GrossProfit tests gross profit calculation
func TestFinancialReportService_IncomeStatement_GrossProfit(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test")
	}

	// Note: NOT parallel - these tests share committed database state for currency
	env := setupTest(t,
		permissions.PaymentCreate, permissions.PaymentRead,
		permissions.ExpenseCreate, permissions.ExpenseRead,
		permissions.ExpenseCategoryCreate, permissions.ExpenseCategoryRead,
	)
	// Use committed context for all operations so data is visible to InTx operations
	ctx := committedCtx(env)

	// Create USD currency
	currencyService := itf.GetService[coreServices.CurrencyService](env)
	currencyDTO := &currency.CreateDTO{
		Code:   string(currency.USD.Code()),
		Name:   currency.USD.Name(),
		Symbol: string(currency.USD.Symbol()),
	}
	err := currencyService.Create(ctx, currencyDTO)
	require.NoError(t, err)

	// Get services
	paymentService := getPaymentService(env)
	expenseService := getExpenseService(env)
	expenseCategoryService := getExpenseCategoryService(env)
	counterpartyService := getCounterpartyService(env)
	reportService := getFinancialReportService(env)
	accountService := getAccountService(env)

	// Get tenant ID
	tenantID, err := composables.UseTenantID(ctx)
	require.NoError(t, err)

	// Create counterparty
	testCounterparty := counterparty.New(
		"Gross Profit Test Customer",
		counterparty.Customer,
		counterparty.Individual,
		counterparty.WithTenantID(tenantID),
	)
	testCounterparty, err = counterpartyService.Create(ctx, testCounterparty)
	require.NoError(t, err)

	// Create account
	account := moneyaccount.New(
		"Gross Profit Test Account",
		money.New(0, "USD"),
	)
	account, err = accountService.Create(ctx, account)
	require.NoError(t, err)

	// Create COGS category
	cogsCategory := expensecategory.New(
		"Cost of Materials",
		expensecategory.WithTenantID(tenantID),
		expensecategory.WithIsCOGS(true),
	)
	cogsCategory, err = expenseCategoryService.Create(ctx, cogsCategory)
	require.NoError(t, err)

	// Create payment category for revenue
	paymentCat := paymentcategory.New("Sales Revenue", paymentcategory.WithTenantID(tenantID))
	paymentCat, err = getPaymentCategoryService(env).Create(ctx, paymentCat)
	require.NoError(t, err)

	// Setup: Revenue $100,000, COGS $40,000
	period := time.Date(2024, 2, 15, 10, 0, 0, 0, time.UTC)

	// Create revenue
	revenuePayment := payment.New(
		money.New(10000000, "USD"), // $100,000
		paymentCat,
		payment.WithTenantID(tenantID),
		payment.WithAccount(account),
		payment.WithCounterpartyID(testCounterparty.ID()),
		payment.WithTransactionDate(period),
		payment.WithAccountingPeriod(period),
	)
	_, err = paymentService.Create(ctx, revenuePayment)
	require.NoError(t, err)

	// Create COGS expense
	cogsExpense := expense.New(
		money.New(4000000, "USD"), // $40,000
		account,
		cogsCategory,
		period,
		expense.WithTenantID(tenantID),
		expense.WithAccountingPeriod(period),
	)
	_, err = expenseService.Create(ctx, cogsExpense)
	require.NoError(t, err)

	// Generate income statement
	startDate := time.Date(2024, 2, 1, 0, 0, 0, 0, time.UTC)
	endDate := time.Date(2024, 2, 29, 23, 59, 59, 0, time.UTC)

	stmt, err := reportService.GenerateIncomeStatement(ctx, startDate, endDate)
	require.NoError(t, err)

	// Assert: Gross Profit = Revenue - COGS = $100,000 - $40,000 = $60,000
	expectedGrossProfit := int64(6000000)
	assert.Equal(t, expectedGrossProfit, stmt.GrossProfit.Amount(), "Gross Profit should be $60,000")

	// Assert: Gross Profit Ratio = 60%
	expectedRatio := 60.0
	assert.InDelta(t, expectedRatio, stmt.GrossProfitRatio, 0.01, "Gross Profit Ratio should be 60%")
}

// TestFinancialReportService_IncomeStatement_OperatingProfit tests operating profit calculation with three-tier structure
func TestFinancialReportService_IncomeStatement_OperatingProfit(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test")
	}

	// Note: NOT parallel - these tests share committed database state for currency
	env := setupTest(t,
		permissions.PaymentCreate, permissions.PaymentRead,
		permissions.ExpenseCreate, permissions.ExpenseRead,
		permissions.ExpenseCategoryCreate, permissions.ExpenseCategoryRead,
	)
	// Use committed context for all operations so data is visible to InTx operations
	ctx := committedCtx(env)

	// Create USD currency
	currencyService := itf.GetService[coreServices.CurrencyService](env)
	currencyDTO := &currency.CreateDTO{
		Code:   string(currency.USD.Code()),
		Name:   currency.USD.Name(),
		Symbol: string(currency.USD.Symbol()),
	}
	err := currencyService.Create(ctx, currencyDTO)
	require.NoError(t, err)

	// Get services
	paymentService := getPaymentService(env)
	expenseService := getExpenseService(env)
	expenseCategoryService := getExpenseCategoryService(env)
	counterpartyService := getCounterpartyService(env)
	reportService := getFinancialReportService(env)
	accountService := getAccountService(env)

	// Get tenant ID
	tenantID, err := composables.UseTenantID(ctx)
	require.NoError(t, err)

	// Create counterparty
	testCounterparty := counterparty.New(
		"Operating Profit Test Customer",
		counterparty.Customer,
		counterparty.Individual,
		counterparty.WithTenantID(tenantID),
	)
	testCounterparty, err = counterpartyService.Create(ctx, testCounterparty)
	require.NoError(t, err)

	// Create account
	account := moneyaccount.New(
		"Operating Profit Test Account",
		money.New(0, "USD"),
	)
	account, err = accountService.Create(ctx, account)
	require.NoError(t, err)

	// Create COGS category
	cogsCategory := expensecategory.New(
		"Cost of Materials",
		expensecategory.WithTenantID(tenantID),
		expensecategory.WithIsCOGS(true),
	)
	cogsCategory, err = expenseCategoryService.Create(ctx, cogsCategory)
	require.NoError(t, err)

	// Create operating expense category
	operatingCategory := expensecategory.New(
		"Salaries",
		expensecategory.WithTenantID(tenantID),
		expensecategory.WithIsCOGS(false),
	)
	operatingCategory, err = expenseCategoryService.Create(ctx, operatingCategory)
	require.NoError(t, err)

	// Create payment category for revenue
	paymentCat := paymentcategory.New("Sales Revenue", paymentcategory.WithTenantID(tenantID))
	paymentCat, err = getPaymentCategoryService(env).Create(ctx, paymentCat)
	require.NoError(t, err)

	// Setup: Revenue $100,000, COGS $40,000, Operating Expenses $30,000
	period := time.Date(2024, 3, 15, 10, 0, 0, 0, time.UTC)

	// Create revenue
	revenuePayment := payment.New(
		money.New(10000000, "USD"), // $100,000
		paymentCat,
		payment.WithTenantID(tenantID),
		payment.WithAccount(account),
		payment.WithCounterpartyID(testCounterparty.ID()),
		payment.WithTransactionDate(period),
		payment.WithAccountingPeriod(period),
	)
	_, err = paymentService.Create(ctx, revenuePayment)
	require.NoError(t, err)

	// Create COGS expense
	cogsExpense := expense.New(
		money.New(4000000, "USD"), // $40,000
		account,
		cogsCategory,
		period,
		expense.WithTenantID(tenantID),
		expense.WithAccountingPeriod(period),
	)
	_, err = expenseService.Create(ctx, cogsExpense)
	require.NoError(t, err)

	// Create operating expense
	operatingExpense := expense.New(
		money.New(3000000, "USD"), // $30,000
		account,
		operatingCategory,
		period,
		expense.WithTenantID(tenantID),
		expense.WithAccountingPeriod(period),
	)
	_, err = expenseService.Create(ctx, operatingExpense)
	require.NoError(t, err)

	// Generate income statement
	startDate := time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC)
	endDate := time.Date(2024, 3, 31, 23, 59, 59, 0, time.UTC)

	stmt, err := reportService.GenerateIncomeStatement(ctx, startDate, endDate)
	require.NoError(t, err)

	// Assert three-tier profit calculation
	// Gross Profit = Revenue - COGS = $100,000 - $40,000 = $60,000
	expectedGrossProfit := int64(6000000)
	assert.Equal(t, expectedGrossProfit, stmt.GrossProfit.Amount(), "Gross Profit should be $60,000")

	// Operating Profit = Gross Profit - Operating Expenses = $60,000 - $30,000 = $30,000
	expectedOperatingProfit := int64(3000000)
	assert.Equal(t, expectedOperatingProfit, stmt.OperatingProfit.Amount(), "Operating Profit should be $30,000")

	// Verify gross profit ratio
	expectedGrossRatio := 60.0 // 60,000 / 100,000 = 60%
	assert.InDelta(t, expectedGrossRatio, stmt.GrossProfitRatio, 0.01, "Gross Profit Ratio should be 60%")

	// Verify operating profit ratio
	expectedOperatingRatio := 30.0 // 30,000 / 100,000 = 30%
	assert.InDelta(t, expectedOperatingRatio, stmt.OperatingProfitRatio, 0.01, "Operating Profit Ratio should be 30%")
}

// TestFinancialReportService_IncomeStatement_NoCOGS tests income statement with only operating expenses
func TestFinancialReportService_IncomeStatement_NoCOGS(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test")
	}

	// Note: NOT parallel - these tests share committed database state for currency
	env := setupTest(t,
		permissions.PaymentCreate, permissions.PaymentRead,
		permissions.ExpenseCreate, permissions.ExpenseRead,
		permissions.ExpenseCategoryCreate, permissions.ExpenseCategoryRead,
	)
	// Use committed context for all operations so data is visible to InTx operations
	ctx := committedCtx(env)

	// Create USD currency
	currencyService := itf.GetService[coreServices.CurrencyService](env)
	currencyDTO := &currency.CreateDTO{
		Code:   string(currency.USD.Code()),
		Name:   currency.USD.Name(),
		Symbol: string(currency.USD.Symbol()),
	}
	err := currencyService.Create(ctx, currencyDTO)
	require.NoError(t, err)

	// Get services
	paymentService := getPaymentService(env)
	expenseService := getExpenseService(env)
	expenseCategoryService := getExpenseCategoryService(env)
	counterpartyService := getCounterpartyService(env)
	reportService := getFinancialReportService(env)
	accountService := getAccountService(env)

	// Get tenant ID
	tenantID, err := composables.UseTenantID(ctx)
	require.NoError(t, err)

	// Create counterparty
	testCounterparty := counterparty.New(
		"No COGS Test Customer",
		counterparty.Customer,
		counterparty.Individual,
		counterparty.WithTenantID(tenantID),
	)
	testCounterparty, err = counterpartyService.Create(ctx, testCounterparty)
	require.NoError(t, err)

	// Create account
	account := moneyaccount.New(
		"No COGS Test Account",
		money.New(0, "USD"),
	)
	account, err = accountService.Create(ctx, account)
	require.NoError(t, err)

	// Create operating expense category (no COGS category)
	operatingCategory := expensecategory.New(
		"Consulting Fees",
		expensecategory.WithTenantID(tenantID),
		expensecategory.WithIsCOGS(false),
	)
	operatingCategory, err = expenseCategoryService.Create(ctx, operatingCategory)
	require.NoError(t, err)

	// Create payment category for revenue
	paymentCat := paymentcategory.New("Service Revenue", paymentcategory.WithTenantID(tenantID))
	paymentCat, err = getPaymentCategoryService(env).Create(ctx, paymentCat)
	require.NoError(t, err)

	// Setup: Revenue $80,000, Operating Expenses $25,000, No COGS
	period := time.Date(2024, 4, 15, 10, 0, 0, 0, time.UTC)

	// Create revenue
	revenuePayment := payment.New(
		money.New(8000000, "USD"), // $80,000
		paymentCat,
		payment.WithTenantID(tenantID),
		payment.WithAccount(account),
		payment.WithCounterpartyID(testCounterparty.ID()),
		payment.WithTransactionDate(period),
		payment.WithAccountingPeriod(period),
	)
	_, err = paymentService.Create(ctx, revenuePayment)
	require.NoError(t, err)

	// Create only operating expense
	operatingExpense := expense.New(
		money.New(2500000, "USD"), // $25,000
		account,
		operatingCategory,
		period,
		expense.WithTenantID(tenantID),
		expense.WithAccountingPeriod(period),
	)
	_, err = expenseService.Create(ctx, operatingExpense)
	require.NoError(t, err)

	// Generate income statement
	startDate := time.Date(2024, 4, 1, 0, 0, 0, 0, time.UTC)
	endDate := time.Date(2024, 4, 30, 23, 59, 59, 0, time.UTC)

	stmt, err := reportService.GenerateIncomeStatement(ctx, startDate, endDate)
	require.NoError(t, err)

	// Assert COGS section is empty or zero
	assert.Empty(t, stmt.COGSSection.LineItems, "COGS section should be empty when no COGS categories exist")
	assert.Equal(t, int64(0), stmt.COGSSection.Subtotal.Amount(), "COGS subtotal should be $0")

	// Assert: Gross Profit = Revenue (no COGS deduction)
	expectedGrossProfit := int64(8000000)
	assert.Equal(t, expectedGrossProfit, stmt.GrossProfit.Amount(), "Gross Profit should equal Revenue when no COGS")

	// Assert: Operating Profit = Revenue - Operating Expenses = $80,000 - $25,000 = $55,000
	expectedOperatingProfit := int64(5500000)
	assert.Equal(t, expectedOperatingProfit, stmt.OperatingProfit.Amount(), "Operating Profit should be $55,000")

	// Verify gross profit ratio should be 100% (no COGS)
	expectedGrossRatio := 100.0
	assert.InDelta(t, expectedGrossRatio, stmt.GrossProfitRatio, 0.01, "Gross Profit Ratio should be 100% with no COGS")
}

// TestFinancialReportService_IncomeStatement_COGS_Percentage tests COGS percentage calculation
func TestFinancialReportService_IncomeStatement_COGS_Percentage(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test")
	}

	// Note: NOT parallel - these tests share committed database state for currency
	env := setupTest(t,
		permissions.PaymentCreate, permissions.PaymentRead,
		permissions.ExpenseCreate, permissions.ExpenseRead,
		permissions.ExpenseCategoryCreate, permissions.ExpenseCategoryRead,
	)
	// Use committed context for all operations so data is visible to InTx operations
	ctx := committedCtx(env)

	// Create USD currency
	currencyService := itf.GetService[coreServices.CurrencyService](env)
	currencyDTO := &currency.CreateDTO{
		Code:   string(currency.USD.Code()),
		Name:   currency.USD.Name(),
		Symbol: string(currency.USD.Symbol()),
	}
	err := currencyService.Create(ctx, currencyDTO)
	require.NoError(t, err)

	// Get services
	paymentService := getPaymentService(env)
	expenseService := getExpenseService(env)
	expenseCategoryService := getExpenseCategoryService(env)
	counterpartyService := getCounterpartyService(env)
	reportService := getFinancialReportService(env)
	accountService := getAccountService(env)

	// Get tenant ID
	tenantID, err := composables.UseTenantID(ctx)
	require.NoError(t, err)

	// Create counterparty
	testCounterparty := counterparty.New(
		"COGS Percentage Test Customer",
		counterparty.Customer,
		counterparty.Individual,
		counterparty.WithTenantID(tenantID),
	)
	testCounterparty, err = counterpartyService.Create(ctx, testCounterparty)
	require.NoError(t, err)

	// Create account
	account := moneyaccount.New(
		"COGS Percentage Test Account",
		money.New(0, "USD"),
	)
	account, err = accountService.Create(ctx, account)
	require.NoError(t, err)

	// Create COGS category
	cogsCategory := expensecategory.New(
		"Raw Materials",
		expensecategory.WithTenantID(tenantID),
		expensecategory.WithIsCOGS(true),
	)
	cogsCategory, err = expenseCategoryService.Create(ctx, cogsCategory)
	require.NoError(t, err)

	// Create payment category for revenue
	paymentCat := paymentcategory.New("Product Sales", paymentcategory.WithTenantID(tenantID))
	paymentCat, err = getPaymentCategoryService(env).Create(ctx, paymentCat)
	require.NoError(t, err)

	// Setup: Revenue $100,000, COGS $25,000 (25% of revenue)
	period := time.Date(2024, 5, 15, 10, 0, 0, 0, time.UTC)

	// Create revenue
	revenuePayment := payment.New(
		money.New(10000000, "USD"), // $100,000
		paymentCat,
		payment.WithTenantID(tenantID),
		payment.WithAccount(account),
		payment.WithCounterpartyID(testCounterparty.ID()),
		payment.WithTransactionDate(period),
		payment.WithAccountingPeriod(period),
	)
	_, err = paymentService.Create(ctx, revenuePayment)
	require.NoError(t, err)

	// Create COGS expense (25% of revenue)
	cogsExpense := expense.New(
		money.New(2500000, "USD"), // $25,000
		account,
		cogsCategory,
		period,
		expense.WithTenantID(tenantID),
		expense.WithAccountingPeriod(period),
	)
	_, err = expenseService.Create(ctx, cogsExpense)
	require.NoError(t, err)

	// Generate income statement
	startDate := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
	endDate := time.Date(2024, 5, 31, 23, 59, 59, 0, time.UTC)

	stmt, err := reportService.GenerateIncomeStatement(ctx, startDate, endDate)
	require.NoError(t, err)

	// Assert COGS percentage = 25% of revenue
	expectedCOGSPercentage := 25.0 // $25,000 / $100,000 = 25%
	assert.InDelta(t, expectedCOGSPercentage, stmt.COGSSection.Percentage, 0.01, "COGS percentage should be 25% of revenue")

	// Assert Gross Profit Ratio = 75% (100% - 25%)
	expectedGrossProfitRatio := 75.0
	assert.InDelta(t, expectedGrossProfitRatio, stmt.GrossProfitRatio, 0.01, "Gross Profit Ratio should be 75%")

	// Log for debugging
	t.Logf("Revenue: %s", stmt.RevenueSection.Subtotal.Display())
	t.Logf("COGS: %s (%.2f%% of revenue)", stmt.COGSSection.Subtotal.Display(), stmt.COGSSection.Percentage)
	t.Logf("Gross Profit: %s (%.2f%% of revenue)", stmt.GrossProfit.Display(), stmt.GrossProfitRatio)
}
