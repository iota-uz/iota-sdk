package persistence_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/currency"
	corepersistence "github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/expense"
	expensecategory "github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/expense_category"
	"github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/payment"
	paymentcategory "github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/payment_category"
	"github.com/iota-uz/iota-sdk/modules/finance/domain/categorytree"
	"github.com/iota-uz/iota-sdk/modules/finance/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/pkg/money"
)

func TestExpenseCategoryDescendantFilter(t *testing.T) {
	f := setupTest(t)
	require.NoError(t, corepersistence.NewCurrencyRepository().Create(f.Ctx, currency.USD))
	categories := persistence.NewExpenseCategoryRepository()
	root, err := categories.Create(f.Ctx, expensecategory.New("Office"))
	require.NoError(t, err)
	child, err := categories.Create(f.Ctx, expensecategory.New("Rent", expensecategory.WithParentID(root.ID()), expensecategory.WithIsCOGS(true)))
	require.NoError(t, err)
	require.Equal(t, root.Name(), child.ParentName())
	require.True(t, child.IsCOGS())

	_, err = categories.Create(f.Ctx, expensecategory.New("Third level", expensecategory.WithParentID(child.ID())))
	require.ErrorIs(t, err, categorytree.ErrInvalidParent)
	otherCtx := otherTenantCtx(t, f)
	_, err = categories.Create(otherCtx, expensecategory.New("Foreign tenant", expensecategory.WithParentID(root.ID())))
	require.ErrorIs(t, err, categorytree.ErrInvalidParent)
	other, err := categories.Create(f.Ctx, expensecategory.New("Other"))
	require.NoError(t, err)
	_, err = categories.Update(f.Ctx, expensecategory.New(root.Name(), expensecategory.WithID(root.ID()), expensecategory.WithParentID(other.ID())))
	require.ErrorIs(t, err, categorytree.ErrHasChildren)

	repo := newExpenseRepository()
	account := newTestAccount(t, f.Ctx)
	for _, category := range []expensecategory.ExpenseCategory{root, child, other} {
		_, err := repo.Create(f.Ctx, expense.New(money.New(200, "USD"), account, category, time.Now(), expense.WithTenantID(f.TenantID())))
		require.NoError(t, err)
	}
	params := &expense.FindParams{CategoryID: root.ID()}
	exact, err := repo.GetPaginated(f.Ctx, params)
	require.NoError(t, err)
	require.Len(t, exact, 1)
	params.IncludeDescendants = true
	expanded, err := repo.GetPaginated(f.Ctx, params)
	require.NoError(t, err)
	require.Len(t, expanded, 2)
	for _, item := range expanded {
		require.Contains(t, []string{root.Name(), child.Name()}, item.Category().Name())
	}
	count, err := repo.Count(otherCtx, params)
	require.NoError(t, err)
	require.Zero(t, count)
	require.ErrorIs(t, categories.Delete(f.Ctx, root.ID()), categorytree.ErrHasChildren)
}

func TestPaymentCategoryDescendantFilter(t *testing.T) {
	f := setupTest(t)
	require.NoError(t, corepersistence.NewCurrencyRepository().Create(f.Ctx, currency.USD))
	categories := persistence.NewPaymentCategoryRepository()
	root := newTestPaymentCategory(t, f.Ctx, "Services")
	child, err := categories.Create(f.Ctx, paymentcategory.New("Support", paymentcategory.WithParentID(root.ID())))
	require.NoError(t, err)
	require.Equal(t, root.Name(), child.ParentName())
	directPayment := newTestPayment(t, f.Ctx, root)
	childPayment, err := persistence.NewPaymentRepository().Create(f.Ctx, payment.New(
		money.New(10000, "USD"), child, payment.WithTenantID(f.TenantID()),
		payment.WithAccount(newTestAccount(t, f.Ctx)), payment.WithCounterpartyID(directPayment.CounterpartyID()),
		payment.WithTransactionDate(time.Now()), payment.WithAccountingPeriod(time.Now()),
	))
	require.NoError(t, err)
	otherCtx := otherTenantCtx(t, f)

	repo := persistence.NewPaymentRepository()
	params := &payment.FindParams{CategoryID: root.ID(), IncludeDescendants: true}
	rows, err := repo.GetPaginated(f.Ctx, params)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.ElementsMatch(t, []string{directPayment.ID().String(), childPayment.ID().String()}, []string{rows[0].ID().String(), rows[1].ID().String()})
	count, err := repo.Count(f.Ctx, params)
	require.NoError(t, err)
	require.EqualValues(t, 2, count)
	count, err = repo.Count(otherCtx, params)
	require.NoError(t, err)
	require.Zero(t, count)
	params.CategoryID = child.ID()
	count, err = repo.Count(f.Ctx, params)
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
	require.ErrorIs(t, categories.Delete(f.Ctx, root.ID()), categorytree.ErrHasChildren)
}
