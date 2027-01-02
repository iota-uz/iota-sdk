package services_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	moneyaccount "github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/money_account"
	"github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/payment"
	paymentcategory "github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/payment_category"
	"github.com/iota-uz/iota-sdk/modules/finance/permissions"
	"github.com/iota-uz/iota-sdk/modules/finance/presentation/controllers/dtos"
	"github.com/iota-uz/iota-sdk/modules/finance/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/eventbus"
	"github.com/iota-uz/iota-sdk/pkg/itf"
	"github.com/iota-uz/iota-sdk/pkg/money"
	"github.com/iota-uz/iota-sdk/pkg/repo"
	"github.com/iota-uz/iota-sdk/pkg/shared"
)

type updatePaymentRepo struct {
	stubPaymentRepo
}

type nopOutboxTx struct {
	repo.Tx
}

func (r *updatePaymentRepo) Lock(_ context.Context, _ uuid.UUID) error {
	return nil
}

func (r *updatePaymentRepo) Update(_ context.Context, p payment.Payment) (payment.Payment, error) {
	return p, nil
}

func (nopOutboxTx) Exec(_ context.Context, _ string, _ ...any) (pgconn.CommandTag, error) {
	return pgconn.NewCommandTag("INSERT 0 1"), nil
}

func paymentUpdateUnitCtx() context.Context {
	ctx := context.Background()
	ctx = composables.WithTenantID(ctx, uuid.New())
	ctx = composables.WithUser(ctx, itf.User(permissions.PaymentUpdate))
	ctx = composables.WithSession(ctx, itf.MockSession())
	return context.WithValue(ctx, constants.TxKey, nopOutboxTx{})
}

func TestPaymentService_Update_RecalculatesAccountBalances(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 10, 28, 0, 0, 0, 0, time.UTC)

	makePayment := func(id, tenantID uuid.UUID, cat paymentcategory.PaymentCategory, account moneyaccount.Account) payment.Payment {
		opts := []payment.Option{
			payment.WithID(id),
			payment.WithTenantID(tenantID),
			payment.WithCounterpartyID(uuid.New()),
			payment.WithTransactionDate(day),
			payment.WithAccountingPeriod(day),
		}
		if account != nil {
			opts = append(opts, payment.WithAccount(account))
		}
		return payment.New(money.New(3000, "USD"), cat, opts...)
	}

	t.Run("recalculates both old and new accounts when account changes via DTO", func(t *testing.T) {
		ctx := paymentUpdateUnitCtx()
		tenantID, err := composables.UseTenantID(ctx)
		require.NoError(t, err)

		payID := uuid.New()
		oldAccountID := uuid.New()
		newAccountID := uuid.New()
		cat := paymentcategory.New("Sales", paymentcategory.WithTenantID(tenantID))
		oldAccount := moneyaccount.New("Old", money.New(0, "USD"), moneyaccount.WithID(oldAccountID), moneyaccount.WithTenantID(tenantID))
		before := makePayment(payID, tenantID, cat, oldAccount)

		after, err := (&dtos.PaymentUpdateDTO{
			Amount:           45,
			AccountID:        newAccountID.String(),
			CounterpartyID:   before.CounterpartyID().String(),
			TransactionDate:  shared.DateOnly(day),
			AccountingPeriod: shared.DateOnly(day),
		}).Apply(before, cat, itf.User())
		require.NoError(t, err)

		payRepo := &updatePaymentRepo{stubPaymentRepo: stubPaymentRepo{entity: before}}
		accRepo := &stubMoneyAccountRepo{}
		pub := eventbus.NewEventPublisher(logrus.New())
		accSvc := services.NewMoneyAccountService(accRepo, &stubTransactionRepo{}, pub, nopHistoryWriter{})
		svc := services.NewPaymentService(payRepo, pub, accSvc, nil, nopHistoryWriter{})

		updated, err := svc.Update(ctx, after)
		require.NoError(t, err)
		require.NotNil(t, updated.Account())
		assert.Equal(t, newAccountID, updated.Account().ID())
		assert.ElementsMatch(t, []uuid.UUID{oldAccountID, newAccountID}, accRepo.recalculated)
	})

	t.Run("recalculates both old and new accounts on direct service update", func(t *testing.T) {
		ctx := paymentUpdateUnitCtx()
		tenantID, err := composables.UseTenantID(ctx)
		require.NoError(t, err)

		payID := uuid.New()
		oldAccountID := uuid.New()
		newAccountID := uuid.New()
		cat := paymentcategory.New("Sales", paymentcategory.WithTenantID(tenantID))
		oldAccount := moneyaccount.New("Old", money.New(0, "USD"), moneyaccount.WithID(oldAccountID), moneyaccount.WithTenantID(tenantID))
		newAccount := moneyaccount.New("New", money.New(0, "USD"), moneyaccount.WithID(newAccountID), moneyaccount.WithTenantID(tenantID))
		before := makePayment(payID, tenantID, cat, oldAccount)
		after := makePayment(payID, tenantID, cat, newAccount)

		payRepo := &updatePaymentRepo{stubPaymentRepo: stubPaymentRepo{entity: before}}
		accRepo := &stubMoneyAccountRepo{}
		pub := eventbus.NewEventPublisher(logrus.New())
		accSvc := services.NewMoneyAccountService(accRepo, &stubTransactionRepo{}, pub, nopHistoryWriter{})
		svc := services.NewPaymentService(payRepo, pub, accSvc, nil, nopHistoryWriter{})

		_, err = svc.Update(ctx, after)
		require.NoError(t, err)
		assert.ElementsMatch(t, []uuid.UUID{oldAccountID, newAccountID}, accRepo.recalculated)
	})

	t.Run("recalculates once when account is unchanged", func(t *testing.T) {
		ctx := paymentUpdateUnitCtx()
		tenantID, err := composables.UseTenantID(ctx)
		require.NoError(t, err)

		payID := uuid.New()
		accountID := uuid.New()
		cat := paymentcategory.New("Sales", paymentcategory.WithTenantID(tenantID))
		account := moneyaccount.New("Operating", money.New(0, "USD"), moneyaccount.WithID(accountID), moneyaccount.WithTenantID(tenantID))
		before := makePayment(payID, tenantID, cat, account)
		after := before.UpdateComment("updated")

		payRepo := &updatePaymentRepo{stubPaymentRepo: stubPaymentRepo{entity: before}}
		accRepo := &stubMoneyAccountRepo{}
		pub := eventbus.NewEventPublisher(logrus.New())
		accSvc := services.NewMoneyAccountService(accRepo, &stubTransactionRepo{}, pub, nopHistoryWriter{})
		svc := services.NewPaymentService(payRepo, pub, accSvc, nil, nopHistoryWriter{})

		_, err = svc.Update(ctx, after)
		require.NoError(t, err)
		assert.Equal(t, []uuid.UUID{accountID}, accRepo.recalculated)
	})

	t.Run("handles nil or uuid.Nil before account without panicking", func(t *testing.T) {
		for name, beforeAccount := range map[string]moneyaccount.Account{
			"nil":      nil,
			"uuid.Nil": moneyaccount.New("Unassigned", money.New(0, "USD"), moneyaccount.WithID(uuid.Nil)),
		} {
			t.Run(name, func(t *testing.T) {
				ctx := paymentUpdateUnitCtx()
				tenantID, err := composables.UseTenantID(ctx)
				require.NoError(t, err)

				payID := uuid.New()
				newAccountID := uuid.New()
				cat := paymentcategory.New("Sales", paymentcategory.WithTenantID(tenantID))
				newAccount := moneyaccount.New("New", money.New(0, "USD"), moneyaccount.WithID(newAccountID), moneyaccount.WithTenantID(tenantID))
				before := makePayment(payID, tenantID, cat, beforeAccount)
				after := makePayment(payID, tenantID, cat, newAccount)

				payRepo := &updatePaymentRepo{stubPaymentRepo: stubPaymentRepo{entity: before}}
				accRepo := &stubMoneyAccountRepo{}
				pub := eventbus.NewEventPublisher(logrus.New())
				accSvc := services.NewMoneyAccountService(accRepo, &stubTransactionRepo{}, pub, nopHistoryWriter{})
				svc := services.NewPaymentService(payRepo, pub, accSvc, nil, nopHistoryWriter{})

				_, err = svc.Update(ctx, after)
				require.NoError(t, err)
				assert.Equal(t, []uuid.UUID{newAccountID}, accRepo.recalculated)
			})
		}
	})

	t.Run("handles nil updated account by recalculating previous account", func(t *testing.T) {
		ctx := paymentUpdateUnitCtx()
		tenantID, err := composables.UseTenantID(ctx)
		require.NoError(t, err)

		payID := uuid.New()
		oldAccountID := uuid.New()
		cat := paymentcategory.New("Sales", paymentcategory.WithTenantID(tenantID))
		oldAccount := moneyaccount.New("Old", money.New(0, "USD"), moneyaccount.WithID(oldAccountID), moneyaccount.WithTenantID(tenantID))
		before := makePayment(payID, tenantID, cat, oldAccount)
		after := makePayment(payID, tenantID, cat, nil)

		payRepo := &updatePaymentRepo{stubPaymentRepo: stubPaymentRepo{entity: before}}
		accRepo := &stubMoneyAccountRepo{}
		pub := eventbus.NewEventPublisher(logrus.New())
		accSvc := services.NewMoneyAccountService(accRepo, &stubTransactionRepo{}, pub, nopHistoryWriter{})
		svc := services.NewPaymentService(payRepo, pub, accSvc, nil, nopHistoryWriter{})

		_, err = svc.Update(ctx, after)
		require.NoError(t, err)
		assert.Equal(t, []uuid.UUID{oldAccountID}, accRepo.recalculated)
	})
}
