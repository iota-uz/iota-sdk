package services_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/expense"
	expensecategory "github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/expense_category"
	moneyaccount "github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/money_account"
	"github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/payment"
	paymentcategory "github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/payment_category"
	"github.com/iota-uz/iota-sdk/modules/finance/domain/entities/transaction"
	"github.com/iota-uz/iota-sdk/modules/finance/permissions"
	"github.com/iota-uz/iota-sdk/modules/finance/services"
	"github.com/iota-uz/iota-sdk/modules/logging/history"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/eventbus"
	"github.com/iota-uz/iota-sdk/pkg/itf"
	"github.com/iota-uz/iota-sdk/pkg/money"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type nopHistoryWriter struct{}

type stubExpenseRepo struct {
	expense.Repository
	entity  expense.Expense
	deleted []uuid.UUID
}

type stubPaymentRepo struct {
	payment.Repository
	entity  payment.Payment
	deleted []uuid.UUID
}

type stubMoneyAccountRepo struct {
	moneyaccount.Repository
	created      []moneyaccount.Account
	recalculated []uuid.UUID
}

type stubTransactionRepo struct {
	transaction.Repository
	created []transaction.Transaction
}

func (nopHistoryWriter) Record(_ context.Context, _ history.Input) (uuid.UUID, error) {
	return uuid.New(), nil
}

func unitFinanceCtx(perms ...permission.Permission) context.Context {
	ctx := context.Background()
	ctx = composables.WithTenantID(ctx, uuid.New())
	ctx = composables.WithUser(ctx, itf.User(perms...))
	ctx = composables.WithSession(ctx, itf.MockSession())
	return context.WithValue(ctx, constants.TxKey, struct{}{})
}

func (r *stubExpenseRepo) GetByID(_ context.Context, _ uuid.UUID) (expense.Expense, error) {
	return r.entity, nil
}

func (r *stubExpenseRepo) Delete(_ context.Context, id uuid.UUID) error {
	r.deleted = append(r.deleted, id)
	return nil
}

func (r *stubPaymentRepo) GetByID(_ context.Context, _ uuid.UUID) (payment.Payment, error) {
	return r.entity, nil
}

func (r *stubPaymentRepo) Delete(_ context.Context, id uuid.UUID) error {
	r.deleted = append(r.deleted, id)
	return nil
}

func (r *stubMoneyAccountRepo) Create(_ context.Context, data moneyaccount.Account) (moneyaccount.Account, error) {
	r.created = append(r.created, data)
	return data, nil
}

func (r *stubMoneyAccountRepo) RecalculateBalance(_ context.Context, id uuid.UUID) error {
	r.recalculated = append(r.recalculated, id)
	return nil
}

func (r *stubTransactionRepo) Create(_ context.Context, data transaction.Transaction) (transaction.Transaction, error) {
	r.created = append(r.created, data)
	return data, nil
}

func TestExpenseService_Delete_RecalculatesBalanceAndHandlesNilAccount(t *testing.T) {
	t.Parallel()

	t.Run("recalculates account balance when expense has account", func(t *testing.T) {
		t.Parallel()
		ctx := unitFinanceCtx(permissions.ExpenseDelete)
		tenantID, err := composables.UseTenantID(ctx)
		require.NoError(t, err)

		accountID := uuid.New()
		account := moneyaccount.New(
			"Operating",
			money.New(10000, "USD"),
			moneyaccount.WithID(accountID),
			moneyaccount.WithTenantID(tenantID),
		)
		expID := uuid.New()
		txID := uuid.New()
		cat := expensecategory.New("Rent", expensecategory.WithTenantID(tenantID))
		entity := expense.New(
			money.New(3000, "USD"),
			account,
			cat,
			time.Now(),
			expense.WithID(expID),
			expense.WithTenantID(tenantID),
			expense.WithTransactionID(txID),
		)

		expRepo := &stubExpenseRepo{entity: entity}
		accRepo := &stubMoneyAccountRepo{}
		txRepo := &stubTransactionRepo{}
		pub := eventbus.NewEventPublisher(logrus.New())
		accSvc := services.NewMoneyAccountService(accRepo, txRepo, pub, nopHistoryWriter{})
		svc := services.NewExpenseService(expRepo, pub, accSvc, nil, nopHistoryWriter{})

		deleted, err := svc.Delete(ctx, expID)
		require.NoError(t, err)
		assert.Equal(t, expID, deleted.ID())
		assert.Equal(t, []uuid.UUID{expID}, expRepo.deleted)
		assert.Equal(t, []uuid.UUID{accountID}, accRepo.recalculated)
	})

	t.Run("does not panic or recalculate when expense account is nil", func(t *testing.T) {
		t.Parallel()
		ctx := unitFinanceCtx(permissions.ExpenseDelete)
		tenantID, err := composables.UseTenantID(ctx)
		require.NoError(t, err)

		expID := uuid.New()
		cat := expensecategory.New("Misc", expensecategory.WithTenantID(tenantID))
		entity := expense.New(
			money.New(1500, "USD"),
			nil,
			cat,
			time.Now(),
			expense.WithID(expID),
			expense.WithTenantID(tenantID),
		)

		expRepo := &stubExpenseRepo{entity: entity}
		accRepo := &stubMoneyAccountRepo{}
		pub := eventbus.NewEventPublisher(logrus.New())
		accSvc := services.NewMoneyAccountService(accRepo, &stubTransactionRepo{}, pub, nopHistoryWriter{})
		svc := services.NewExpenseService(expRepo, pub, accSvc, nil, nopHistoryWriter{})

		deleted, err := svc.Delete(ctx, expID)
		require.NoError(t, err)
		assert.Equal(t, expID, deleted.ID())
		assert.Equal(t, []uuid.UUID{expID}, expRepo.deleted)
		assert.Empty(t, accRepo.recalculated)
	})

	t.Run("does not recalculate when expense account ID is uuid.Nil", func(t *testing.T) {
		t.Parallel()
		ctx := unitFinanceCtx(permissions.ExpenseDelete)
		tenantID, err := composables.UseTenantID(ctx)
		require.NoError(t, err)

		expID := uuid.New()
		account := moneyaccount.New("Unassigned", money.New(0, "USD"), moneyaccount.WithID(uuid.Nil))
		cat := expensecategory.New("Misc", expensecategory.WithTenantID(tenantID))
		entity := expense.New(
			money.New(1500, "USD"),
			account,
			cat,
			time.Now(),
			expense.WithID(expID),
			expense.WithTenantID(tenantID),
		)

		expRepo := &stubExpenseRepo{entity: entity}
		accRepo := &stubMoneyAccountRepo{}
		pub := eventbus.NewEventPublisher(logrus.New())
		accSvc := services.NewMoneyAccountService(accRepo, &stubTransactionRepo{}, pub, nopHistoryWriter{})
		svc := services.NewExpenseService(expRepo, pub, accSvc, nil, nopHistoryWriter{})

		deleted, err := svc.Delete(ctx, expID)
		require.NoError(t, err)
		assert.Equal(t, expID, deleted.ID())
		assert.Equal(t, []uuid.UUID{expID}, expRepo.deleted)
		assert.Empty(t, accRepo.recalculated)
	})
}

func TestPaymentService_Delete_NilAccountSafe(t *testing.T) {
	t.Parallel()
	ctx := unitFinanceCtx(permissions.PaymentDelete)
	tenantID, err := composables.UseTenantID(ctx)
	require.NoError(t, err)

	payID := uuid.New()
	cat := paymentcategory.New("Misc", paymentcategory.WithTenantID(tenantID))
	entity := payment.New(
		money.New(2500, "USD"),
		cat,
		payment.WithID(payID),
		payment.WithTenantID(tenantID),
	)

	payRepo := &stubPaymentRepo{entity: entity}
	accRepo := &stubMoneyAccountRepo{}
	pub := eventbus.NewEventPublisher(logrus.New())
	accSvc := services.NewMoneyAccountService(accRepo, &stubTransactionRepo{}, pub, nopHistoryWriter{})
	svc := services.NewPaymentService(payRepo, pub, accSvc, nil, nopHistoryWriter{})

	deleted, err := svc.Delete(ctx, payID)
	require.NoError(t, err)
	assert.Equal(t, payID, deleted.ID())
	assert.Equal(t, []uuid.UUID{payID}, payRepo.deleted)
	assert.Empty(t, accRepo.recalculated)
}
