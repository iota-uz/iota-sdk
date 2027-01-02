package changes_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/mcp/changes"
)

func testPrincipal() mcp.Principal {
	return mcp.Principal{
		TenantID: uuid.New(),
		UserID:   42,
		ClientID: "claude-desktop",
		Channel:  "mcp",
		Scopes:   mcp.AllScopes(),
	}
}

func TestPolicyEngine_DefaultAutoGuarded(t *testing.T) {
	t.Parallel()
	engine := changes.DefaultAutoGuardedPolicy()
	p := testPrincipal()
	now := time.Now().UTC()

	safeItem := func(entity, op string) changes.PolicyEvalItem {
		return changes.PolicyEvalItem{
			Change:  changes.Change{Entity: entity, Op: op},
			Profile: changes.RiskProfile{Reversibility: changes.ReversibilityReversible, Category: "crm"},
		}
	}

	t.Run("safe reversible change auto-applies", func(t *testing.T) {
		dec := engine.Evaluate(p, []changes.PolicyEvalItem{safeItem("client", "create")}, nil, nil, now)
		assert.Equal(t, changes.ModeAuto, dec.Mode)
		assert.False(t, dec.RequireApproval)
		assert.Empty(t, dec.Reasons)
	})

	t.Run("default draft mode resolves to draft", func(t *testing.T) {
		it := safeItem("invoice", "create")
		it.Profile.DefaultMode = changes.ModeDraft
		dec := engine.Evaluate(p, []changes.PolicyEvalItem{it}, nil, nil, now)
		assert.Equal(t, changes.ModeDraft, dec.Mode)
		assert.False(t, dec.RequireApproval)
	})

	cases := []struct {
		name   string
		items  func() []changes.PolicyEvalItem
		substr string
	}{
		{
			name: "destructive requires approval",
			items: func() []changes.PolicyEvalItem {
				it := safeItem("client", "archive")
				it.Profile.Destructive = true
				return []changes.PolicyEvalItem{it}
			},
			substr: "destructive",
		},
		{
			name: "irreversible requires approval",
			items: func() []changes.PolicyEvalItem {
				it := safeItem("payment", "post")
				it.Profile.Reversibility = changes.ReversibilityIrreversible
				return []changes.PolicyEvalItem{it}
			},
			substr: "irreversible",
		},
		{
			name: "external side effect requires approval",
			items: func() []changes.PolicyEvalItem {
				it := safeItem("message", "send")
				it.Profile.ExternalSideEffect = true
				return []changes.PolicyEvalItem{it}
			},
			substr: "external side effect",
		},
		{
			name: "closed period requires approval",
			items: func() []changes.PolicyEvalItem {
				it := safeItem("payment", "create")
				it.Facts.PeriodClosed = true
				return []changes.PolicyEvalItem{it}
			},
			substr: "closed",
		},
		{
			name: "rbac category requires approval",
			items: func() []changes.PolicyEvalItem {
				it := safeItem("role", "patch")
				it.Profile.Category = "rbac"
				return []changes.PolicyEvalItem{it}
			},
			substr: "rbac",
		},
		{
			name: "delete op requires approval",
			items: func() []changes.PolicyEvalItem {
				return []changes.PolicyEvalItem{safeItem("note", "delete")}
			},
			substr: "delete",
		},
		{
			name: "batch over 100 requires approval",
			items: func() []changes.PolicyEvalItem {
				out := make([]changes.PolicyEvalItem, changes.DefaultAutoGuardedMaxBatch+1)
				for i := range out {
					out[i] = safeItem("client", "create")
				}
				return out
			},
			substr: "batch size 101",
		},
		{
			name: "UZS over 10M minor units requires approval",
			items: func() []changes.PolicyEvalItem {
				it := safeItem("payment", "create")
				it.Facts.Currency = "UZS"
				it.Facts.AmountMinor = changes.DefaultAutoGuardedMaxUZSMinor + 1
				return []changes.PolicyEvalItem{it}
			},
			substr: "UZS",
		},
		{
			name: "USD over 1000 minor units requires approval",
			items: func() []changes.PolicyEvalItem {
				it := safeItem("payment", "create")
				it.Facts.Currency = "usd"
				it.Facts.AmountMinor = changes.DefaultAutoGuardedMaxUSDMinor + 1
				return []changes.PolicyEvalItem{it}
			},
			substr: "USD",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dec := engine.Evaluate(p, tc.items(), nil, nil, now)
			assert.Equal(t, changes.ModeApprove, dec.Mode)
			assert.True(t, dec.RequireApproval)
			require.NotEmpty(t, dec.Reasons)
			assert.Contains(t, dec.Reasons[0], tc.substr)
		})
	}

	t.Run("UZS at exact limit auto-applies", func(t *testing.T) {
		it := safeItem("payment", "create")
		it.Facts.Currency = "UZS"
		it.Facts.AmountMinor = changes.DefaultAutoGuardedMaxUZSMinor
		dec := engine.Evaluate(p, []changes.PolicyEvalItem{it}, nil, nil, now)
		assert.Equal(t, changes.ModeAuto, dec.Mode)
		assert.False(t, dec.RequireApproval)
	})
}

func TestPolicyEngine_CELRulesAndPriority(t *testing.T) {
	t.Parallel()
	engine, err := changes.NewPolicyEngine()
	require.NoError(t, err)
	p := testPrincipal()
	now := time.Now().UTC()

	require.NoError(t, engine.ValidateExpression(`amount_minor > 500000 && currency == "UZS"`))
	require.Error(t, engine.ValidateExpression(`amount_minor + 1`))
	require.Error(t, engine.ValidateExpression(`unknown_var == 1`))

	rules := []changes.PolicyRule{
		{
			ID:          "r-low-priority",
			ScopeType:   "tenant",
			Entity:      "payment",
			Op:          "create",
			Mode:        changes.ModeAuto,
			Expression:  `amount_minor <= 100000000`,
			Priority:    200,
			Description: "allow large payments",
			Enabled:     true,
		},
		{
			ID:          "r-high-priority",
			ScopeType:   "client",
			ScopeID:     "claude-desktop",
			Entity:      "payment",
			Op:          "create",
			Mode:        changes.ModeApprove,
			Expression:  `amount_minor > 500000 && attributes["channel_risk"] == "high"`,
			Priority:    10,
			Description: "high-risk client payments need review",
			Enabled:     true,
		},
		{
			ID:          "r-disabled",
			ScopeType:   "tenant",
			Entity:      "*",
			Op:          "*",
			Mode:        changes.ModeApprove,
			Priority:    1,
			Description: "disabled global block",
			Enabled:     false,
		},
	}

	item := changes.PolicyEvalItem{
		Change: changes.Change{Entity: "payment", Op: "create"},
		Facts: changes.RiskFacts{
			AmountMinor: 900_000,
			Currency:    "UZS",
			Attributes:  map[string]any{"channel_risk": "high"},
		},
	}

	dec := engine.Evaluate(p, []changes.PolicyEvalItem{item}, rules, nil, now)
	assert.Equal(t, changes.ModeApprove, dec.Mode)
	assert.True(t, dec.RequireApproval)
	assert.Equal(t, "r-high-priority", dec.MatchedRuleID)
	assert.Equal(t, []string{"high-risk client payments need review"}, dec.Reasons)

	// Different client skips the client-scoped high-priority rule and hits r-low-priority (auto).
	otherClient := p
	otherClient.ClientID = "internal-cli"
	dec2 := engine.Evaluate(otherClient, []changes.PolicyEvalItem{item}, rules, nil, now)
	assert.Equal(t, changes.ModeAuto, dec2.Mode)
	assert.False(t, dec2.RequireApproval)
	assert.Equal(t, "r-low-priority", dec2.MatchedRuleID)
}

func TestPolicyEngine_StandingGrantsPrecedence(t *testing.T) {
	t.Parallel()
	engine := changes.DefaultAutoGuardedPolicy()
	p := testPrincipal()
	now := time.Now().UTC()
	future := now.Add(time.Hour)
	past := now.Add(-time.Minute)
	revoked := now.Add(-time.Second)
	maxAmt := int64(50_000_000_00)

	bigPayment := changes.PolicyEvalItem{
		Change: changes.Change{Entity: "payment", Op: "create"},
		Facts:  changes.RiskFacts{Currency: "UZS", AmountMinor: 25_000_000_00},
	}

	// Without grant: escalates to approval.
	dec := engine.Evaluate(p, []changes.PolicyEvalItem{bigPayment}, nil, nil, now)
	require.True(t, dec.RequireApproval)

	// Expired or revoked grants do not match.
	inactive := []changes.PolicyGrant{
		{ID: "g-expired", Subject: p.Subject(), Entity: "payment", Op: "create", MaxAmountMinor: &maxAmt, Currency: "UZS", MaxBatch: 10, ExpiresAt: &past},
		{ID: "g-revoked", Subject: p.Subject(), Entity: "payment", Op: "create", MaxAmountMinor: &maxAmt, Currency: "UZS", MaxBatch: 10, ExpiresAt: &future, RevokedAt: &revoked},
		{ID: "g-wrong-currency", Subject: p.Subject(), Entity: "payment", Op: "create", MaxAmountMinor: &maxAmt, Currency: "USD", MaxBatch: 10, ExpiresAt: &future},
	}
	dec = engine.Evaluate(p, []changes.PolicyEvalItem{bigPayment}, nil, inactive, now)
	assert.True(t, dec.RequireApproval)

	// Active matching grant overrides both CEL rule and default auto_guarded limit.
	blockingRule := []changes.PolicyRule{{
		ID: "r-block", ScopeType: "tenant", Entity: "payment", Op: "create", Mode: changes.ModeApprove, Priority: 1, Enabled: true,
	}}
	active := []changes.PolicyGrant{
		{ID: "g-active", Subject: p.Subject(), Entity: "payment", Op: "create", MaxAmountMinor: &maxAmt, Currency: "UZS", MaxBatch: 10, ExpiresAt: &future},
	}
	dec = engine.Evaluate(p, []changes.PolicyEvalItem{bigPayment}, blockingRule, active, now)
	assert.Equal(t, changes.ModeAuto, dec.Mode)
	assert.False(t, dec.RequireApproval)
	assert.Equal(t, "g-active", dec.MatchedGrantID)

	// Amount exceeding grant cap still requires approval.
	hugePayment := bigPayment
	hugePayment.Facts.AmountMinor = maxAmt + 1
	dec = engine.Evaluate(p, []changes.PolicyEvalItem{hugePayment}, nil, active, now)
	assert.True(t, dec.RequireApproval)
}

func TestPolicyEngine_TenantDefaultsOverride(t *testing.T) {
	t.Parallel()

	engine := changes.DefaultAutoGuardedPolicy()
	p := testPrincipal()
	now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)

	makeBatch := func(n int) []changes.PolicyEvalItem {
		out := make([]changes.PolicyEvalItem, n)
		for i := range out {
			out[i] = changes.PolicyEvalItem{
				Change: changes.Change{Entity: "client", Op: "create"},
			}
		}
		return out
	}

	// Stored tenant_defaults row (as persisted by modules/mcp UI with Enabled=false)
	// overrides MaxBatchSize and MaxAmountMinorByCurrency.
	tenantDefaults := []changes.PolicyRule{{
		ID:          "defaults-1",
		ScopeType:   changes.PolicyDefaultsScopeType,
		Entity:      "*",
		Op:          "*",
		Mode:        changes.ModeAutoGuarded,
		Description: `{"mode":"auto_guarded","max_batch_size":150,"max_amount_minor_by_currency":{"USD":500000}}`,
		Enabled:     false,
	}}

	dec := engine.Evaluate(p, makeBatch(120), tenantDefaults, nil, now)
	assert.Equal(t, changes.ModeAuto, dec.Mode)
	assert.False(t, dec.RequireApproval)

	dec = engine.Evaluate(p, makeBatch(151), tenantDefaults, nil, now)
	assert.Equal(t, changes.ModeApprove, dec.Mode)
	assert.True(t, dec.RequireApproval)
	assert.Contains(t, dec.Reasons[0], "limit of 150")

	// Amount override: 3,000 USD passes under 5,000 USD override, 6,000 USD escalates.
	usdPayment := changes.PolicyEvalItem{
		Change: changes.Change{Entity: "payment", Op: "create"},
		Facts:  changes.RiskFacts{Currency: "USD", AmountMinor: 3_000_00},
	}
	dec = engine.Evaluate(p, []changes.PolicyEvalItem{usdPayment}, tenantDefaults, nil, now)
	assert.False(t, dec.RequireApproval)

	usdPayment.Facts.AmountMinor = 6_000_00
	dec = engine.Evaluate(p, []changes.PolicyEvalItem{usdPayment}, tenantDefaults, nil, now)
	assert.True(t, dec.RequireApproval)
}
