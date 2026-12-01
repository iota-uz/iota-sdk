package accrual_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/accrual"
	"github.com/iota-uz/iota-sdk/pkg/money"
	"github.com/stretchr/testify/assert"
)

func TestAccrual_PaymentStatusAndRemaining(t *testing.T) {
	t.Parallel()

	period := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name      string
		amount    int64
		allocated int64
		wantRem   int64
		wantStat  accrual.PaymentStatus
	}{
		{name: "unpaid", amount: 10_000_00, allocated: 0, wantRem: 10_000_00, wantStat: accrual.PaymentStatusUnpaid},
		{name: "partial", amount: 10_000_00, allocated: 4_000_00, wantRem: 6_000_00, wantStat: accrual.PaymentStatusPartial},
		{name: "paid exact", amount: 10_000_00, allocated: 10_000_00, wantRem: 0, wantStat: accrual.PaymentStatusPaid},
		{name: "clamped over", amount: 10_000_00, allocated: 12_000_00, wantRem: 0, wantStat: accrual.PaymentStatusPaid},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := accrual.New(
				accrual.DirectionExpense,
				money.New(tc.amount, "UZS"),
				period,
				accrual.WithAllocatedAmount(tc.allocated),
			)
			assert.Equal(t, tc.wantRem, a.RemainingAmount())
			assert.Equal(t, tc.wantStat, a.PaymentStatus())
		})
	}
}

func TestAccrual_ImmutableUpdates(t *testing.T) {
	t.Parallel()

	period := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	nextPeriod := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	empID := int64(42)
	catID := uuid.New()

	orig := accrual.New(accrual.DirectionExpense, money.New(5_000_00, "UZS"), period, accrual.WithStatus(accrual.StatusDraft))
	updated := orig.
		UpdateAmount(money.New(7_500_00, "UZS")).
		UpdateAccountingPeriod(nextPeriod).
		UpdateExpenseCategoryID(&catID).
		UpdateEmployeeID(&empID).
		UpdateDescription("October salary").
		Post()

	assert.Equal(t, int64(5_000_00), orig.Amount().Amount())
	assert.Equal(t, accrual.StatusDraft, orig.Status())
	assert.Nil(t, orig.EmployeeID())

	assert.Equal(t, int64(7_500_00), updated.Amount().Amount())
	assert.Equal(t, nextPeriod, updated.AccountingPeriod())
	assert.Equal(t, accrual.StatusPosted, updated.Status())
	assert.Equal(t, catID, *updated.ExpenseCategoryID())
	assert.Equal(t, empID, *updated.EmployeeID())
	assert.Equal(t, "October salary", updated.Description())
}
