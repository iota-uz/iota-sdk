package controllers

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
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
