package services_test

import (
	"testing"
	"time"

	"github.com/gabriel-vasile/mimetype"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/currency"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	corepersistence "github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/expense"
	"github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/payment"
	"github.com/iota-uz/iota-sdk/modules/finance/permissions"
	"github.com/iota-uz/iota-sdk/modules/finance/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/itf"
	"github.com/iota-uz/iota-sdk/pkg/money"
)

func TestAttachFile_UploadOfAnotherTenantIsNotFound(t *testing.T) {
	t.Parallel()
	env := setupTest(t, permissions.Permissions...)
	require.NoError(t, corepersistence.NewCurrencyRepository().Create(env.Ctx, currency.USD))
	other, err := itf.CreateTestTenant(env.Ctx, env.Pool)
	require.NoError(t, err)
	foreign, err := corepersistence.NewUploadRepository().Create(composables.WithTenantID(env.Ctx, other.ID),
		upload.New("foreign", "static/foreign.pdf", "foreign.pdf", "foreign", 10, mimetype.Lookup("application/pdf")))
	require.NoError(t, err)

	f := financeHistoryFixture{
		env:               env,
		accounts:          getAccountService(env),
		counterparties:    itf.GetService[services.CounterpartyService](env),
		expenseCategories: itf.GetService[services.ExpenseCategoryService](env),
		paymentCategories: getPaymentCategoryService(env),
	}
	day := time.Date(2026, 10, 28, 0, 0, 0, 0, time.UTC)
	payments, expenses := getPaymentService(env), itf.GetService[services.ExpenseService](env)
	p, err := payments.Create(env.Ctx, payment.New(money.New(1500, "USD"), f.newPaymentCategory(t),
		payment.WithTenantID(env.TenantID()), payment.WithAccount(f.newAccount(t)), payment.WithCounterpartyID(f.newCounterparty(t).ID()),
		payment.WithTransactionDate(day), payment.WithAccountingPeriod(day)))
	require.NoError(t, err)
	e, err := expenses.Create(env.Ctx, expense.New(money.New(700, "USD"), f.newAccount(t), f.newExpenseCategory(t), day,
		expense.WithTenantID(env.TenantID()), expense.WithAccountingPeriod(day)))
	require.NoError(t, err)

	require.ErrorIs(t, payments.AttachFileToPayment(env.Ctx, p.ID(), foreign.ID()), corepersistence.ErrUploadNotFound)
	require.ErrorIs(t, expenses.AttachFileToExpense(env.Ctx, e.ID(), foreign.ID()), corepersistence.ErrUploadNotFound)
}
