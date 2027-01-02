package dtos

import (
	"testing"
	"time"

	"github.com/google/uuid"
	moneyaccount "github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/money_account"
	"github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/payment"
	paymentcategory "github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/payment_category"
	"github.com/iota-uz/iota-sdk/pkg/itf"
	"github.com/iota-uz/iota-sdk/pkg/money"
	"github.com/iota-uz/iota-sdk/pkg/shared"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPaymentUpdateDTO_Apply_AccountID(t *testing.T) {
	t.Parallel()

	oldAccountID := uuid.New()
	newAccountID := uuid.New()
	cat := paymentcategory.New("Sales")
	day := shared.DateOnly(time.Date(2026, 10, 28, 0, 0, 0, 0, time.UTC))

	newPayment := func(account moneyaccount.Account) payment.Payment {
		opts := []payment.Option{
			payment.WithID(uuid.New()),
			payment.WithCounterpartyID(uuid.New()),
			payment.WithTransactionDate(time.Time(day)),
			payment.WithAccountingPeriod(time.Time(day)),
		}
		if account != nil {
			opts = append(opts, payment.WithAccount(account))
		}
		return payment.New(money.New(3000, "USD"), cat, opts...)
	}

	t.Run("changes account when AccountID is set", func(t *testing.T) {
		oldAccount := moneyaccount.New("Operating", money.New(10000, "USD"), moneyaccount.WithID(oldAccountID))
		before := newPayment(oldAccount)

		dto := &PaymentUpdateDTO{
			Amount:           45,
			AccountID:        newAccountID.String(),
			TransactionDate:  day,
			AccountingPeriod: day,
		}

		after, err := dto.Apply(before, cat, itf.User())
		require.NoError(t, err)
		require.NotNil(t, after.Account())
		assert.Equal(t, newAccountID, after.Account().ID())
		assert.Equal(t, oldAccountID, before.Account().ID())
	})

	t.Run("keeps existing account when AccountID is empty", func(t *testing.T) {
		oldAccount := moneyaccount.New("Operating", money.New(10000, "USD"), moneyaccount.WithID(oldAccountID))
		before := newPayment(oldAccount)

		dto := &PaymentUpdateDTO{
			Amount:           45,
			AccountID:        "",
			TransactionDate:  day,
			AccountingPeriod: day,
		}

		after, err := dto.Apply(before, cat, itf.User())
		require.NoError(t, err)
		require.NotNil(t, after.Account())
		assert.Equal(t, oldAccountID, after.Account().ID())
		assert.Equal(t, "Operating", after.Account().Name())
	})

	t.Run("keeps existing account when AccountID is unchanged", func(t *testing.T) {
		oldAccount := moneyaccount.New("Operating", money.New(10000, "USD"), moneyaccount.WithID(oldAccountID))
		before := newPayment(oldAccount)

		dto := &PaymentUpdateDTO{
			Amount:           45,
			AccountID:        oldAccountID.String(),
			TransactionDate:  day,
			AccountingPeriod: day,
		}

		after, err := dto.Apply(before, cat, itf.User())
		require.NoError(t, err)
		require.NotNil(t, after.Account())
		assert.Equal(t, oldAccountID, after.Account().ID())
		assert.Equal(t, "Operating", after.Account().Name())
	})

	t.Run("sets account when existing payment has nil account", func(t *testing.T) {
		before := newPayment(nil)

		dto := &PaymentUpdateDTO{
			Amount:           45,
			AccountID:        newAccountID.String(),
			TransactionDate:  day,
			AccountingPeriod: day,
		}

		after, err := dto.Apply(before, cat, itf.User())
		require.NoError(t, err)
		require.NotNil(t, after.Account())
		assert.Equal(t, newAccountID, after.Account().ID())
	})

	t.Run("returns error for invalid AccountID", func(t *testing.T) {
		oldAccount := moneyaccount.New("Operating", money.New(10000, "USD"), moneyaccount.WithID(oldAccountID))
		before := newPayment(oldAccount)

		dto := &PaymentUpdateDTO{
			Amount:           45,
			AccountID:        "not-a-uuid",
			TransactionDate:  day,
			AccountingPeriod: day,
		}

		_, err := dto.Apply(before, cat, itf.User())
		require.ErrorContains(t, err, "invalid account ID")
	})
}
