package controllers

import (
	"testing"
	"time"

	paymeapi "github.com/iota-uz/payme"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/billing/infrastructure/credentials"
)

func TestTokenBucket_BoundsAuthenticationsPerPeriod(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	b := newTokenBucket(2, time.Minute)
	b.now = func() time.Time { return now }

	assert.True(t, b.allow())
	assert.True(t, b.allow())
	assert.False(t, b.allow(), "the budget is spent")

	now = now.Add(30 * time.Second)
	assert.True(t, b.allow(), "half a period refills one")
	assert.False(t, b.allow())
}

func TestPaymeStatement_RefusedPastTheBudget(t *testing.T) {
	t.Parallel()
	h := newRotationHarness(t, nil)
	ctx, _ := newOutboxCtx()
	ctrl := h.paymeController()
	ctrl.statementAuth = newTokenBucket(1, time.Hour)

	first := h.paymeWith(ctx, t, ctrl, "any-key", "GetStatement", map[string]any{"from": 0, "to": 1})
	second := h.paymeWith(ctx, t, ctrl, "any-key", "GetStatement", map[string]any{"from": 0, "to": 1})
	assert.NotNil(t, first.Error)
	assert.NotNil(t, second.Error)
	assert.Equal(t, int32(-32400), second.Error.Code, "past the budget a statement is a system error")
}

// Invalid keys spend the shared budget; a cashbox whose key authenticated keeps reconciling, and a key
// rotated out stops working at once.
func TestPaymeStatement_KnownKeyIsNotStarvedByInvalidKeys(t *testing.T) {
	t.Parallel()
	src := credentials.NewMemorySource()
	putPayme(t, src, companyA, "payme-a", "merchant-a", "key-a")
	h := newRotationHarness(t, src)
	ctx, _ := newOutboxCtx()
	ctrl := h.paymeController()
	ctrl.statementAuth = newTokenBucket(2, time.Hour)
	period := map[string]any{"from": 0, "to": 100}

	res := h.paymeWith(ctx, t, ctrl, "key-a", "GetStatement", period)
	require.Nil(t, res.Error, "the first statement spends a token")

	res = h.paymeWith(ctx, t, ctrl, "wrong-1", "GetStatement", period)
	require.NotNil(t, res.Error)
	assert.Equal(t, paymeapi.InsufficientPrivilegesError().Code, res.Error.Code)
	res = h.paymeWith(ctx, t, ctrl, "wrong-2", "GetStatement", period)
	require.NotNil(t, res.Error)
	assert.Equal(t, paymeapi.InternalSystemError().Code, res.Error.Code, "the budget is spent")

	res = h.paymeWith(ctx, t, ctrl, "key-a", "GetStatement", period)
	assert.Nil(t, res.Error, "the cashbox that authenticated is not starved")

	putPayme(t, src, companyA, "payme-a", "merchant-a", "key-a2")
	res = h.paymeWith(ctx, t, ctrl, "key-a", "GetStatement", period)
	require.NotNil(t, res.Error, "a rotated-out key is not let through by the cache")
}
