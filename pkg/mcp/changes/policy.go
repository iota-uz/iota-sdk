package changes

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"cel.dev/cel-go/cel"

	"github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

const (
	// PolicyDefaultsScopeType identifies the stored policy_rules row carrying
	// per-tenant auto_guarded threshold overrides encoded as JSON in Description.
	PolicyDefaultsScopeType = "tenant_defaults"

	// DefaultAutoGuardedMaxBatch is the maximum batch size allowed without
	// explicit approval under the default auto_guarded profile.
	DefaultAutoGuardedMaxBatch = 100

	// DefaultAutoGuardedMaxUZSMinor is 10,000,000 UZS expressed in tiyin (minor units).
	DefaultAutoGuardedMaxUZSMinor int64 = 10_000_000_00

	// DefaultAutoGuardedMaxUSDMinor is 1,000 USD expressed in cents (minor units).
	DefaultAutoGuardedMaxUSDMinor int64 = 1_000_00
)

// AutoGuardedConfig holds the thresholds used by the built-in auto_guarded
// autonomy policy. Monetary limits are keyed by uppercase ISO currency code
// and expressed in minor currency units (tiyin for UZS, cents for USD).
type AutoGuardedConfig struct {
	MaxBatchSize             int
	MaxAmountMinorByCurrency map[string]int64
	ApprovalCategories       []string
	ApprovalOps              []string
}

// DefaultAutoGuardedConfig returns the built-in auto_guarded policy defaults.
func DefaultAutoGuardedConfig() AutoGuardedConfig {
	return AutoGuardedConfig{
		MaxBatchSize: DefaultAutoGuardedMaxBatch,
		MaxAmountMinorByCurrency: map[string]int64{
			"UZS": DefaultAutoGuardedMaxUZSMinor,
			"USD": DefaultAutoGuardedMaxUSDMinor,
		},
		ApprovalCategories: []string{"rbac"},
		ApprovalOps:        []string{"delete"},
	}
}

// PolicyEvalItem is one planned change with its static risk profile and runtime
// facts ready for autonomy evaluation.
type PolicyEvalItem struct {
	Index   int
	Change  Change
	Profile RiskProfile
	Facts   RiskFacts
	Planned Planned
}

// PolicyDecision is the outcome of evaluating a batch against standing grants,
// CEL policy rules, and the built-in auto_guarded defaults.
type PolicyDecision struct {
	Mode            ExecutionMode
	RequireApproval bool
	Reasons         []string
	MatchedRuleID   string
	MatchedGrantID  string
}

// PolicyOption configures a PolicyEngine.
type PolicyOption func(*PolicyEngine)

// WithAutoGuardedConfig overrides the built-in auto_guarded thresholds.
func WithAutoGuardedConfig(cfg AutoGuardedConfig) PolicyOption {
	return func(e *PolicyEngine) {
		c := cfg
		if cfg.MaxAmountMinorByCurrency != nil {
			c.MaxAmountMinorByCurrency = make(map[string]int64, len(cfg.MaxAmountMinorByCurrency))
			for k, v := range cfg.MaxAmountMinorByCurrency {
				c.MaxAmountMinorByCurrency[strings.ToUpper(strings.TrimSpace(k))] = v
			}
		}
		c.ApprovalCategories = slices.Clone(cfg.ApprovalCategories)
		c.ApprovalOps = slices.Clone(cfg.ApprovalOps)
		e.autoGuarded = c
	}
}

// WithDefaultMode sets the fallback execution mode when no grant or rule matches.
func WithDefaultMode(mode ExecutionMode) PolicyOption {
	return func(e *PolicyEngine) {
		if mode.Valid() {
			e.defaultMode = mode
		}
	}
}

// WithStaticRules registers static CEL policy rules evaluated alongside
// store-backed tenant rules.
func WithStaticRules(rules ...PolicyRule) PolicyOption {
	return func(e *PolicyEngine) {
		e.staticRules = append(e.staticRules, rules...)
	}
}

// PolicyEngine evaluates planned change batches against standing grants,
// CEL policy rules, and the built-in auto_guarded profile.
type PolicyEngine struct {
	env         *cel.Env
	autoGuarded AutoGuardedConfig
	defaultMode ExecutionMode
	staticRules []PolicyRule

	mu       sync.RWMutex
	programs map[string]cel.Program
}

// NewPolicyEngine creates a CEL-backed autonomy policy engine.
func NewPolicyEngine(opts ...PolicyOption) (*PolicyEngine, error) {
	const op serrors.Op = "changes.NewPolicyEngine"
	env, err := cel.NewEnv(
		cel.Variable("entity", cel.StringType),
		cel.Variable("op", cel.StringType),
		cel.Variable("category", cel.StringType),
		cel.Variable("reversibility", cel.StringType),
		cel.Variable("destructive", cel.BoolType),
		cel.Variable("external_side_effect", cel.BoolType),
		cel.Variable("amount_minor", cel.IntType),
		cel.Variable("currency", cel.StringType),
		cel.Variable("period_closed", cel.BoolType),
		cel.Variable("record_count", cel.IntType),
		cel.Variable("batch_size", cel.IntType),
		cel.Variable("attributes", cel.MapType(cel.StringType, cel.DynType)),
		cel.Variable("subject", cel.StringType),
		cel.Variable("client_id", cel.StringType),
		cel.Variable("channel", cel.StringType),
		cel.Variable("needs_approval", cel.BoolType),
	)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	e := &PolicyEngine{
		env:         env,
		autoGuarded: DefaultAutoGuardedConfig(),
		defaultMode: ModeAutoGuarded,
		programs:    make(map[string]cel.Program),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(e)
		}
	}
	for _, r := range e.staticRules {
		if strings.TrimSpace(r.Expression) != "" {
			if err := e.ValidateExpression(r.Expression); err != nil {
				return nil, serrors.Wrap(op, err)
			}
		}
	}
	return e, nil
}

// DefaultAutoGuardedPolicy builds a PolicyEngine with DefaultAutoGuardedConfig.
func DefaultAutoGuardedPolicy() *PolicyEngine {
	e, err := NewPolicyEngine()
	if err != nil {
		panic("changes.DefaultAutoGuardedPolicy: " + err.Error())
	}
	return e
}

// ValidateExpression compiles expr and confirms it evaluates to a boolean.
func (e *PolicyEngine) ValidateExpression(expr string) error {
	const op serrors.Op = "changes.PolicyEngine.ValidateExpression"
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return nil
	}
	if _, err := e.program(expr); err != nil {
		return serrors.Wrap(op, err)
	}
	return nil
}

func (e *PolicyEngine) program(expr string) (cel.Program, error) {
	e.mu.RLock()
	prg, ok := e.programs[expr]
	e.mu.RUnlock()
	if ok {
		return prg, nil
	}
	ast, issues := e.env.Compile(expr)
	if issues != nil && issues.Err() != nil {
		return nil, serrors.New(serrors.Invalid, "invalid policy expression: "+issues.Err().Error())
	}
	if ast.OutputType() != cel.BoolType && ast.OutputType() != cel.DynType {
		return nil, serrors.New(serrors.Invalid, "policy expression must evaluate to bool")
	}
	prg, err := e.env.Program(ast)
	if err != nil {
		return nil, serrors.New(serrors.Invalid, "failed to build policy program: "+err.Error())
	}
	e.mu.Lock()
	e.programs[expr] = prg
	e.mu.Unlock()
	return prg, nil
}

// Evaluate determines the execution mode and approval reasons for a batch of
// planned items. Precedence per item:
//  1. Active standing grants (PolicyGrant) if matching and not expired/revoked.
//  2. Enabled CEL PolicyRules ordered by priority ascending.
//  3. Built-in default profile (auto_guarded by default).
func (e *PolicyEngine) Evaluate(p mcp.Principal, items []PolicyEvalItem, rules []PolicyRule, grants []PolicyGrant, now time.Time) PolicyDecision {
	allRules := make([]PolicyRule, 0, len(e.staticRules)+len(rules))
	allRules = append(allRules, e.staticRules...)
	allRules = append(allRules, rules...)
	slices.SortStableFunc(allRules, func(a, b PolicyRule) int {
		if a.Priority != b.Priority {
			if a.Priority < b.Priority {
				return -1
			}
			return 1
		}
		if a.CreatedAt.Before(b.CreatedAt) {
			return -1
		}
		if a.CreatedAt.After(b.CreatedAt) {
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})

	batchSize := len(items)
	autoGuardedCfg := resolveAutoGuardedConfig(e.autoGuarded, allRules)
	var reasons []string
	reasonSeen := make(map[string]bool)
	addReason := func(r string) {
		r = strings.TrimSpace(r)
		if r != "" && !reasonSeen[r] {
			reasonSeen[r] = true
			reasons = append(reasons, r)
		}
	}

	batchMode := ModeAuto
	var matchedRuleID, matchedGrantID string

	for _, item := range items {
		itemMode, itemReasons, ruleID, grantID := e.evaluateItem(p, item, batchSize, autoGuardedCfg, allRules, grants, now)
		if grantID != "" && matchedGrantID == "" {
			matchedGrantID = grantID
		}
		if ruleID != "" && matchedRuleID == "" {
			matchedRuleID = ruleID
		}
		for _, r := range itemReasons {
			addReason(r)
		}
		if itemMode == ModeApprove {
			batchMode = ModeApprove
		} else if itemMode == ModeDraft && batchMode != ModeApprove {
			batchMode = ModeDraft
		}
	}

	return PolicyDecision{
		Mode:            batchMode,
		RequireApproval: batchMode == ModeApprove,
		Reasons:         reasons,
		MatchedRuleID:   matchedRuleID,
		MatchedGrantID:  matchedGrantID,
	}
}

func (e *PolicyEngine) evaluateItem(p mcp.Principal, item PolicyEvalItem, batchSize int, cfg AutoGuardedConfig, rules []PolicyRule, grants []PolicyGrant, now time.Time) (ExecutionMode, []string, string, string) {
	// 1. Active standing grants.
	for _, g := range grants {
		if matchGrant(g, p, item, batchSize, now) {
			return ModeAuto, nil, "", g.ID
		}
	}

	// 2. Ordered CEL policy rules.
	vars := evalVars(p, item, batchSize)
	for _, r := range rules {
		if !r.Enabled {
			continue
		}
		if !matchRuleScope(r, p) || !matchWildcard(r.Entity, item.Change.Entity) || !matchWildcard(r.Op, item.Change.Op) {
			continue
		}
		matched, err := e.matchRuleExpr(r.Expression, vars)
		if err != nil {
			// Fail safe on malformed stored rules: escalate to approval.
			return ModeApprove, []string{"policy rule evaluation failed: " + r.ID}, r.ID, ""
		}
		if !matched {
			continue
		}
		switch r.Mode {
		case ModeApprove:
			reason := strings.TrimSpace(r.Description)
			if reason == "" {
				reason = fmt.Sprintf("matched policy rule for %s.%s", item.Change.Entity, item.Change.Op)
			}
			return ModeApprove, []string{reason}, r.ID, ""
		case ModeAuto:
			return ModeAuto, nil, r.ID, ""
		case ModeDraft:
			return ModeDraft, nil, r.ID, ""
		case ModeAutoGuarded:
			mode, reasons := e.evalAutoGuarded(item, batchSize, cfg)
			return mode, reasons, r.ID, ""
		}
	}

	// 3. Built-in default mode.
	switch e.defaultMode {
	case ModeApprove:
		return ModeApprove, []string{"default autonomy policy requires approval"}, "", ""
	case ModeAuto:
		if item.Planned.NeedsApproval {
			return ModeApprove, []string{"change requires approval"}, "", ""
		}
		return ModeAuto, nil, "", ""
	case ModeDraft:
		return ModeDraft, nil, "", ""
	case ModeAutoGuarded:
		mode, reasons := e.evalAutoGuarded(item, batchSize, cfg)
		return mode, reasons, "", ""
	default:
		mode, reasons := e.evalAutoGuarded(item, batchSize, cfg)
		return mode, reasons, "", ""
	}
}

type storedTenantDefaults struct {
	MaxBatchSize             *int             `json:"max_batch_size,omitempty"`
	MaxAmountMinorByCurrency map[string]int64 `json:"max_amount_minor_by_currency,omitempty"`
	ApprovalOps              []string         `json:"approval_ops,omitempty"`
	ApprovalCategories       []string         `json:"approval_categories,omitempty"`
}

func resolveAutoGuardedConfig(base AutoGuardedConfig, rules []PolicyRule) AutoGuardedConfig {
	cfg := AutoGuardedConfig{
		MaxBatchSize:             base.MaxBatchSize,
		MaxAmountMinorByCurrency: make(map[string]int64, len(base.MaxAmountMinorByCurrency)),
		ApprovalCategories:       slices.Clone(base.ApprovalCategories),
		ApprovalOps:              slices.Clone(base.ApprovalOps),
	}
	maps.Copy(cfg.MaxAmountMinorByCurrency, base.MaxAmountMinorByCurrency)

	for _, r := range rules {
		if r.ScopeType != PolicyDefaultsScopeType {
			continue
		}
		raw := strings.TrimSpace(r.Description)
		if raw == "" {
			continue
		}
		var parsed storedTenantDefaults
		if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
			continue
		}
		if parsed.MaxBatchSize != nil && *parsed.MaxBatchSize >= 0 {
			cfg.MaxBatchSize = *parsed.MaxBatchSize
		}
		if len(parsed.MaxAmountMinorByCurrency) > 0 {
			for k, v := range parsed.MaxAmountMinorByCurrency {
				if kk := strings.ToUpper(strings.TrimSpace(k)); kk != "" {
					cfg.MaxAmountMinorByCurrency[kk] = v
				}
			}
		}
		if parsed.ApprovalOps != nil {
			cfg.ApprovalOps = slices.Clone(parsed.ApprovalOps)
		}
		if parsed.ApprovalCategories != nil {
			cfg.ApprovalCategories = slices.Clone(parsed.ApprovalCategories)
		}
	}
	return cfg
}

func (e *PolicyEngine) evalAutoGuarded(item PolicyEvalItem, batchSize int, cfg AutoGuardedConfig) (ExecutionMode, []string) {
	var reasons []string

	if item.Profile.Destructive {
		reasons = append(reasons, fmt.Sprintf("%s.%s is a destructive operation", item.Change.Entity, item.Change.Op))
	}
	if item.Profile.Reversibility == ReversibilityIrreversible {
		reasons = append(reasons, fmt.Sprintf("%s.%s is irreversible", item.Change.Entity, item.Change.Op))
	}
	if item.Profile.ExternalSideEffect {
		reasons = append(reasons, fmt.Sprintf("%s.%s triggers an external side effect", item.Change.Entity, item.Change.Op))
	}
	if item.Facts.PeriodClosed {
		reasons = append(reasons, "target accounting period is closed")
	}
	if item.Profile.Category != "" && slices.Contains(cfg.ApprovalCategories, item.Profile.Category) {
		reasons = append(reasons, fmt.Sprintf("category %q requires approval", item.Profile.Category))
	}
	if slices.Contains(cfg.ApprovalOps, item.Change.Op) {
		reasons = append(reasons, fmt.Sprintf("operation %q requires approval", item.Change.Op))
	}
	if cfg.MaxBatchSize > 0 && batchSize > cfg.MaxBatchSize {
		reasons = append(reasons, fmt.Sprintf("batch size %d exceeds auto-approval limit of %d", batchSize, cfg.MaxBatchSize))
	}
	if cur := strings.ToUpper(strings.TrimSpace(item.Facts.Currency)); cur != "" {
		if limit, ok := cfg.MaxAmountMinorByCurrency[cur]; ok && item.Facts.AmountMinor > limit {
			reasons = append(reasons, fmt.Sprintf("amount %d %s (minor units) exceeds auto-approval limit of %d", item.Facts.AmountMinor, cur, limit))
		}
	}
	if item.Profile.DefaultMode == ModeApprove {
		reasons = append(reasons, fmt.Sprintf("%s.%s requires approval by default", item.Change.Entity, item.Change.Op))
	} else if item.Planned.NeedsApproval {
		reasons = append(reasons, fmt.Sprintf("%s.%s requires approval", item.Change.Entity, item.Change.Op))
	}

	if len(reasons) > 0 {
		return ModeApprove, reasons
	}
	if item.Profile.DefaultMode == ModeDraft {
		return ModeDraft, nil
	}
	return ModeAuto, nil
}

func (e *PolicyEngine) matchRuleExpr(expr string, vars map[string]any) (bool, error) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return true, nil
	}
	prg, err := e.program(expr)
	if err != nil {
		return false, err
	}
	out, _, err := prg.Eval(vars)
	if err != nil {
		return false, err
	}
	matched, ok := out.Value().(bool)
	if !ok {
		return false, fmt.Errorf("policy expression returned %T, want bool", out.Value())
	}
	return matched, nil
}

func evalVars(p mcp.Principal, item PolicyEvalItem, batchSize int) map[string]any {
	attrs := map[string]any{}
	if len(item.Facts.Attributes) > 0 {
		attrs = maps.Clone(item.Facts.Attributes)
	}
	return map[string]any{
		"entity":               item.Change.Entity,
		"op":                   item.Change.Op,
		"category":             item.Profile.Category,
		"reversibility":        string(item.Profile.Reversibility),
		"destructive":          item.Profile.Destructive,
		"external_side_effect": item.Profile.ExternalSideEffect,
		"amount_minor":         item.Facts.AmountMinor,
		"currency":             strings.ToUpper(strings.TrimSpace(item.Facts.Currency)),
		"period_closed":        item.Facts.PeriodClosed,
		"record_count":         int64(item.Facts.RecordCount),
		"batch_size":           int64(batchSize),
		"attributes":           attrs,
		"subject":              p.Subject(),
		"client_id":            p.ClientID,
		"channel":              p.Channel,
		"needs_approval":       item.Planned.NeedsApproval,
	}
}

func matchGrant(g PolicyGrant, p mcp.Principal, item PolicyEvalItem, batchSize int, now time.Time) bool {
	if g.RevokedAt != nil {
		return false
	}
	if g.ExpiresAt != nil && !now.Before(*g.ExpiresAt) {
		return false
	}
	if g.Subject != "" && g.Subject != p.Subject() {
		return false
	}
	if g.ClientID != "" && g.ClientID != p.ClientID {
		return false
	}
	if !matchWildcard(g.Entity, item.Change.Entity) || !matchWildcard(g.Op, item.Change.Op) {
		return false
	}
	if g.MaxBatch > 0 && batchSize > g.MaxBatch {
		return false
	}
	if g.MaxAmountMinor != nil {
		if g.Currency != "" && item.Facts.Currency != "" && !strings.EqualFold(g.Currency, item.Facts.Currency) {
			return false
		}
		if item.Facts.AmountMinor > *g.MaxAmountMinor {
			return false
		}
	}
	return true
}

func matchRuleScope(r PolicyRule, p mcp.Principal) bool {
	switch strings.ToLower(strings.TrimSpace(r.ScopeType)) {
	case "", "tenant":
		return true
	case "client":
		return r.ScopeID == "" || r.ScopeID == p.ClientID
	case "subject", "user":
		return r.ScopeID == "" || r.ScopeID == p.Subject()
	case "channel":
		return r.ScopeID == "" || r.ScopeID == p.Channel
	default:
		return false
	}
}

func matchWildcard(pattern, value string) bool {
	pattern = strings.TrimSpace(pattern)
	return pattern == "" || pattern == "*" || pattern == value
}
