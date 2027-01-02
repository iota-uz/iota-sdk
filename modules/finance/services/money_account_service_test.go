package services_test

import (
	"testing"

	moneyaccount "github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/money_account"
	"github.com/iota-uz/iota-sdk/modules/finance/services"
	"github.com/iota-uz/iota-sdk/pkg/eventbus"
	"github.com/iota-uz/iota-sdk/pkg/money"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMoneyAccountService_Create_ZeroBalanceSkipsInitialTransaction(t *testing.T) {
	t.Parallel()
	ctx := unitFinanceCtx()

	t.Run("zero balance creates no initial transaction", func(t *testing.T) {
		t.Parallel()
		accRepo := &stubMoneyAccountRepo{}
		txRepo := &stubTransactionRepo{}
		svc := services.NewMoneyAccountService(accRepo, txRepo, eventbus.NewEventPublisher(logrus.New()), nopHistoryWriter{})

		created, err := svc.Create(ctx, moneyaccount.New(
			"Zero Cash",
			money.New(0, "USD"),
			moneyaccount.WithAccountNumber("zero-acc-1"),
		))
		require.NoError(t, err)
		assert.Equal(t, "Zero Cash", created.Name())
		assert.Empty(t, txRepo.created, "zero-balance account must not create a phantom initial transaction")
	})

	t.Run("non-zero balance creates initial transaction", func(t *testing.T) {
		t.Parallel()
		accRepo := &stubMoneyAccountRepo{}
		txRepo := &stubTransactionRepo{}
		svc := services.NewMoneyAccountService(accRepo, txRepo, eventbus.NewEventPublisher(logrus.New()), nopHistoryWriter{})

		created, err := svc.Create(ctx, moneyaccount.New(
			"Funded Cash",
			money.New(5000, "USD"),
			moneyaccount.WithAccountNumber("funded-acc-1"),
		))
		require.NoError(t, err)
		assert.Equal(t, "Funded Cash", created.Name())
		require.Len(t, txRepo.created, 1)
		assert.Equal(t, int64(5000), txRepo.created[0].Amount().Amount())
		assert.Equal(t, created.ID(), txRepo.created[0].DestinationAccountID())
	})
}
