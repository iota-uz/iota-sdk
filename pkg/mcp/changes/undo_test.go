package changes_test

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/logging/domain/aggregates/businessevent"
	"github.com/iota-uz/iota-sdk/modules/logging/history"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/fielddiff"
	"github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/mcp/changes"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

// memoryStore is a thread-safe in-memory changes.Store for unit tests.
type memoryStore struct {
	mu        sync.Mutex
	plans     map[string]changes.Plan
	approvals map[string]changes.Approval
	ops       map[string]changes.Operation
	opsByKey  map[string]string
	effects   map[string]changes.PendingEffect
	audit     []changes.AuditRecord
	rules     map[string]changes.PolicyRule
	grants    map[string]changes.PolicyGrant
}

func newMemoryStore() *memoryStore {
	return &memoryStore{
		plans:     make(map[string]changes.Plan),
		approvals: make(map[string]changes.Approval),
		ops:       make(map[string]changes.Operation),
		opsByKey:  make(map[string]string),
		effects:   make(map[string]changes.PendingEffect),
		rules:     make(map[string]changes.PolicyRule),
		grants:    make(map[string]changes.PolicyGrant),
	}
}

type memTxKey struct{}

func (m *memoryStore) withLock(ctx context.Context, fn func()) {
	if _, inTx := ctx.Value(memTxKey{}).(bool); inTx {
		fn()
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	fn()
}

func (m *memoryStore) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	snapPlans := maps.Clone(m.plans)
	snapOps := maps.Clone(m.ops)
	snapKeys := maps.Clone(m.opsByKey)
	snapEffects := maps.Clone(m.effects)
	snapAudit := slices.Clone(m.audit)
	err := fn(context.WithValue(ctx, memTxKey{}, true))
	if err != nil {
		m.plans = snapPlans
		m.ops = snapOps
		m.opsByKey = snapKeys
		m.effects = snapEffects
		m.audit = snapAudit
		return err
	}
	return nil
}

func clonePlan(p changes.Plan) changes.Plan {
	p.Changes = slices.Clone(p.Changes)
	p.Items = slices.Clone(p.Items)
	p.Warnings = slices.Clone(p.Warnings)
	p.PolicyReasons = slices.Clone(p.PolicyReasons)
	p.ExcludedIndices = slices.Clone(p.ExcludedIndices)
	if p.RejectedAt != nil {
		t := *p.RejectedAt
		p.RejectedAt = &t
	}
	return p
}

func cloneOp(o changes.Operation) changes.Operation {
	if o.Receipt != nil {
		r := *o.Receipt
		r.Items = slices.Clone(o.Receipt.Items)
		o.Receipt = &r
	}
	if o.Error != nil {
		e := *o.Error
		o.Error = &e
	}
	if o.UndoPayload != nil {
		o.UndoPayload = append(json.RawMessage(nil), o.UndoPayload...)
	}
	if o.UndoneAt != nil {
		t := *o.UndoneAt
		o.UndoneAt = &t
	}
	return o
}

func (m *memoryStore) SavePlan(ctx context.Context, p changes.Plan) error {
	m.withLock(ctx, func() {
		m.plans[p.ID] = clonePlan(p)
	})
	return nil
}

func (m *memoryStore) UpdatePlan(ctx context.Context, p changes.Plan) error {
	m.withLock(ctx, func() {
		m.plans[p.ID] = clonePlan(p)
	})
	return nil
}

func (m *memoryStore) Plan(ctx context.Context, tenantID, planID string) (changes.Plan, error) {
	var p changes.Plan
	var ok bool
	m.withLock(ctx, func() {
		p, ok = m.plans[planID]
		if ok && p.TenantID != tenantID {
			ok = false
		}
		if ok {
			p = clonePlan(p)
		}
	})
	if !ok {
		return changes.Plan{}, serrors.New(serrors.NotFound, "not found")
	}
	return p, nil
}

func (m *memoryStore) ListPlans(ctx context.Context, tenantID string, filter changes.PlanFilter) ([]changes.Plan, error) {
	var out []changes.Plan
	m.withLock(ctx, func() {
		for _, p := range m.plans {
			if p.TenantID != tenantID {
				continue
			}
			if filter.Status != "" && p.Status != filter.Status {
				continue
			}
			if filter.Subject != "" && p.Subject != filter.Subject {
				continue
			}
			if filter.ClientID != "" && p.ClientID != filter.ClientID {
				continue
			}
			out = append(out, clonePlan(p))
		}
	})
	slices.SortFunc(out, func(a, b changes.Plan) int {
		if a.CreatedAt.After(b.CreatedAt) {
			return -1
		}
		if a.CreatedAt.Before(b.CreatedAt) {
			return 1
		}
		return 0
	})
	return out, nil
}

func (m *memoryStore) SaveApproval(ctx context.Context, a changes.Approval) error {
	m.withLock(ctx, func() {
		m.approvals[a.RefHash] = a
	})
	return nil
}

func (m *memoryStore) Approval(ctx context.Context, tenantID, refHash string) (changes.Approval, error) {
	var a changes.Approval
	var ok bool
	m.withLock(ctx, func() {
		a, ok = m.approvals[refHash]
		if ok && a.TenantID != tenantID {
			ok = false
		}
	})
	if !ok {
		return changes.Approval{}, serrors.New(serrors.NotFound, "not found")
	}
	return a, nil
}

func (m *memoryStore) PlanApproval(ctx context.Context, tenantID, planID, planHash, subject string, at time.Time) (changes.Approval, error) {
	var found changes.Approval
	var ok bool
	m.withLock(ctx, func() {
		for _, a := range m.approvals {
			if a.TenantID == tenantID && a.PlanID == planID && a.PlanHash == planHash && a.Subject == subject && a.ExpiresAt.After(at) {
				found, ok = a, true
				break
			}
		}
	})
	if !ok {
		return changes.Approval{}, serrors.New(serrors.NotFound, "not found")
	}
	return found, nil
}

func opKey(tenantID, subject, key string) string { return tenantID + "|" + subject + "|" + key }

func (m *memoryStore) ClaimOperation(ctx context.Context, op changes.Operation) (changes.Operation, error) {
	var out changes.Operation
	m.withLock(ctx, func() {
		k := opKey(op.TenantID, op.Subject, op.IdempotencyKey)
		if id, exists := m.opsByKey[k]; exists {
			out = cloneOp(m.ops[id])
			return
		}
		op.Status = changes.OperationPending
		op.ExternalEffects = changes.EffectsNone
		op.CreatedAt = time.Now().UTC()
		op.UpdatedAt = op.CreatedAt
		m.ops[op.ID] = cloneOp(op)
		m.opsByKey[k] = op.ID
		out = cloneOp(op)
	})
	return out, nil
}

func (m *memoryStore) Operation(ctx context.Context, tenantID, subject, operationID string) (changes.Operation, error) {
	var out changes.Operation
	var ok bool
	m.withLock(ctx, func() {
		o, exists := m.ops[operationID]
		if exists && o.TenantID == tenantID && o.Subject == subject {
			out, ok = cloneOp(o), true
		}
	})
	if !ok {
		return changes.Operation{}, serrors.New(serrors.NotFound, "not found")
	}
	return out, nil
}

func (m *memoryStore) OperationByID(ctx context.Context, tenantID, operationID string) (changes.Operation, error) {
	var out changes.Operation
	var ok bool
	m.withLock(ctx, func() {
		o, exists := m.ops[operationID]
		if exists && o.TenantID == tenantID {
			out, ok = cloneOp(o), true
		}
	})
	if !ok {
		return changes.Operation{}, serrors.New(serrors.NotFound, "not found")
	}
	return out, nil
}

func (m *memoryStore) OperationByKey(ctx context.Context, tenantID, subject, key string) (changes.Operation, error) {
	var out changes.Operation
	var ok bool
	m.withLock(ctx, func() {
		if id, exists := m.opsByKey[opKey(tenantID, subject, key)]; exists {
			out, ok = cloneOp(m.ops[id]), true
		}
	})
	if !ok {
		return changes.Operation{}, serrors.New(serrors.NotFound, "not found")
	}
	return out, nil
}

func (m *memoryStore) ListOperations(ctx context.Context, tenantID string, filter changes.OperationFilter) ([]changes.Operation, error) {
	var out []changes.Operation
	m.withLock(ctx, func() {
		for _, o := range m.ops {
			if o.TenantID != tenantID {
				continue
			}
			if filter.Status != "" && o.Status != filter.Status {
				continue
			}
			if filter.Subject != "" && o.Subject != filter.Subject {
				continue
			}
			if filter.ClientID != "" && o.ClientID != filter.ClientID {
				continue
			}
			if filter.Undoable != nil && o.Undoable != *filter.Undoable {
				continue
			}
			out = append(out, cloneOp(o))
		}
	})
	return out, nil
}

func (m *memoryStore) LockOperation(ctx context.Context, operationID string) (changes.Operation, error) {
	var out changes.Operation
	var ok bool
	m.withLock(ctx, func() {
		o, exists := m.ops[operationID]
		if exists {
			out, ok = cloneOp(o), true
		}
	})
	if !ok {
		return changes.Operation{}, serrors.New(serrors.NotFound, "not found")
	}
	return out, nil
}

func (m *memoryStore) CompleteOperation(ctx context.Context, operationID string, receipt changes.Receipt, effects []changes.Effect) error {
	m.withLock(ctx, func() {
		o := m.ops[operationID]
		r := receipt
		r.Items = slices.Clone(receipt.Items)
		o.Receipt = &r
		if len(effects) > 0 {
			o.Status = changes.OperationPending
			o.ExternalEffects = changes.EffectsPending
		} else {
			o.Status = changes.OperationSucceeded
			o.ExternalEffects = changes.EffectsNone
		}
		o.UpdatedAt = time.Now().UTC()
		m.ops[operationID] = o
		for _, e := range effects {
			eid := uuid.NewString()
			m.effects[eid] = changes.PendingEffect{ID: eid, OperationID: operationID, TenantID: o.TenantID, Effect: e}
		}
	})
	return nil
}

func (m *memoryStore) SaveOperationUndo(ctx context.Context, operationID string, undoPayload json.RawMessage, undoable bool) error {
	m.withLock(ctx, func() {
		o := m.ops[operationID]
		o.UndoPayload = append(json.RawMessage(nil), undoPayload...)
		o.Undoable = undoable
		if o.Receipt != nil {
			o.Receipt.Undoable = undoable
		}
		m.ops[operationID] = o
	})
	return nil
}

func (m *memoryStore) MarkOperationUndone(ctx context.Context, operationID, undoneBy, undoOperationID string, undoneAt time.Time) error {
	m.withLock(ctx, func() {
		o := m.ops[operationID]
		t := undoneAt
		o.UndoneAt = &t
		o.UndoneBy = undoneBy
		o.UndoOperationID = undoOperationID
		if o.Receipt != nil {
			o.Receipt.UndoOperationID = undoOperationID
		}
		m.ops[operationID] = o
	})
	return nil
}

func (m *memoryStore) FailOperation(ctx context.Context, operationID string, receipt *changes.Receipt, effects string, f *mcp.Failure) error {
	m.withLock(ctx, func() {
		o := m.ops[operationID]
		o.Status = changes.OperationFailed
		o.ExternalEffects = effects
		o.Receipt = receipt
		o.Error = f
		m.ops[operationID] = o
	})
	return nil
}

func (m *memoryStore) PendingEffects(ctx context.Context, limit int) ([]changes.PendingEffect, error) {
	var out []changes.PendingEffect
	m.withLock(ctx, func() {
		for _, e := range m.effects {
			out = append(out, e)
			if limit > 0 && len(out) >= limit {
				break
			}
		}
	})
	return out, nil
}

func (m *memoryStore) FinishEffect(ctx context.Context, effectID string, delivered bool, attempts int, _ string, final bool) error {
	m.withLock(ctx, func() {
		if delivered || final {
			delete(m.effects, effectID)
		} else if e, ok := m.effects[effectID]; ok {
			e.Attempts = attempts
			m.effects[effectID] = e
		}
	})
	return nil
}

func (m *memoryStore) SettleEffects(ctx context.Context, operationID string) error {
	m.withLock(ctx, func() {
		pending := 0
		for _, e := range m.effects {
			if e.OperationID == operationID {
				pending++
			}
		}
		if pending == 0 {
			if o, ok := m.ops[operationID]; ok && o.ExternalEffects == changes.EffectsPending {
				o.Status = changes.OperationSucceeded
				o.ExternalEffects = changes.EffectsSucceeded
				m.ops[operationID] = o
			}
		}
	})
	return nil
}

func (m *memoryStore) SaveAudit(ctx context.Context, records []changes.AuditRecord) error {
	m.withLock(ctx, func() {
		m.audit = append(m.audit, records...)
	})
	return nil
}

func (m *memoryStore) UndeliveredAudit(ctx context.Context, operationID string, _ int) ([]changes.AuditRecord, error) {
	var out []changes.AuditRecord
	m.withLock(ctx, func() {
		for _, r := range m.audit {
			if operationID == "" || r.OperationID == operationID {
				out = append(out, r)
			}
		}
	})
	return out, nil
}

func (m *memoryStore) MarkAudited(ctx context.Context, operationID string, item int) error {
	m.withLock(ctx, func() {
		m.audit = slices.DeleteFunc(m.audit, func(r changes.AuditRecord) bool {
			return r.OperationID == operationID && r.Item == item
		})
	})
	return nil
}

func (m *memoryStore) DeferAudit(context.Context, string, int) error { return nil }

func (m *memoryStore) ListPolicyRules(ctx context.Context, tenantID string) ([]changes.PolicyRule, error) {
	var out []changes.PolicyRule
	m.withLock(ctx, func() {
		for _, r := range m.rules {
			if r.TenantID == tenantID {
				out = append(out, r)
			}
		}
	})
	return out, nil
}

func (m *memoryStore) UpsertPolicyRule(ctx context.Context, rule changes.PolicyRule) error {
	m.withLock(ctx, func() {
		m.rules[rule.ID] = rule
	})
	return nil
}

func (m *memoryStore) DeletePolicyRule(ctx context.Context, tenantID, ruleID string) error {
	m.withLock(ctx, func() {
		if r, ok := m.rules[ruleID]; ok && r.TenantID == tenantID {
			delete(m.rules, ruleID)
		}
	})
	return nil
}

func (m *memoryStore) ListPolicyGrants(ctx context.Context, tenantID string, activeOnly bool, at time.Time) ([]changes.PolicyGrant, error) {
	var out []changes.PolicyGrant
	m.withLock(ctx, func() {
		for _, g := range m.grants {
			if g.TenantID != tenantID {
				continue
			}
			if activeOnly && (g.RevokedAt != nil || (g.ExpiresAt != nil && !g.ExpiresAt.After(at))) {
				continue
			}
			out = append(out, g)
		}
	})
	return out, nil
}

func (m *memoryStore) CreatePolicyGrant(ctx context.Context, grant changes.PolicyGrant) error {
	m.withLock(ctx, func() {
		m.grants[grant.ID] = grant
	})
	return nil
}

func (m *memoryStore) RevokePolicyGrant(ctx context.Context, tenantID, grantID string, at time.Time) error {
	m.withLock(ctx, func() {
		if g, ok := m.grants[grantID]; ok && g.TenantID == tenantID && g.RevokedAt == nil {
			t := at
			g.RevokedAt = &t
			m.grants[grantID] = g
		}
	})
	return nil
}

// memRecord represents a simple domain entity for unit tests.
type memRecord struct {
	ID       string
	Body     string
	Amount   int64
	Currency string
	Rev      int
}

type memDomain struct {
	mu           sync.Mutex
	records      map[string]memRecord
	undoOrder    []string
	seenExecOps  []history.Execution
	draftMode    bool
	destructive  bool
	periodClosed bool
}

func newMemDomain() *memDomain {
	return &memDomain{records: make(map[string]memRecord)}
}

func (d *memDomain) recordExec(ctx context.Context) {
	if exec, ok := history.UseExecution(ctx); ok {
		d.mu.Lock()
		d.seenExecOps = append(d.seenExecOps, exec)
		d.mu.Unlock()
	}
}

func (d *memDomain) get(id string) (memRecord, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	r, ok := d.records[id]
	return r, ok
}

func (d *memDomain) set(r memRecord) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.records[r.ID] = r
}

func (d *memDomain) del(id string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.records, id)
}

func (d *memDomain) count() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.records)
}

type memCreateKind struct {
	d        *memDomain
	undoable bool
}

func (k memCreateKind) Entity() string      { return "payment" }
func (k memCreateKind) Op() string          { return "create" }
func (k memCreateKind) Description() string { return "Create a payment." }
func (k memCreateKind) Policy() mcp.Policy  { return mcp.Policy{Permissions: []string{"Payment.Write"}} }
func (k memCreateKind) Existing() bool      { return false }
func (k memCreateKind) Fields() *jsonschema.Schema {
	return &jsonschema.Schema{
		Type:                 "object",
		AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}},
		Properties: map[string]*jsonschema.Schema{
			"body":     {Type: "string", MinLength: jsonschema.Ptr(1)},
			"amount":   {Type: "integer"},
			"currency": {Type: "string"},
		},
	}
}
func (k memCreateKind) RiskProfile() changes.RiskProfile {
	mode := changes.ExecutionMode("")
	if k.d.draftMode {
		mode = changes.ModeDraft
	}
	return changes.RiskProfile{
		Reversibility: changes.ReversibilityReversible,
		Category:      "finance",
		Destructive:   k.d.destructive,
		DefaultMode:   mode,
	}
}
func (k memCreateKind) RecordURL(id string) string { return "/finance/payments/" + id }

func (k memCreateKind) Revision(_ context.Context, id string) (string, error) {
	r, ok := k.d.get(id)
	if !ok {
		return "", serrors.New(serrors.NotFound, "payment not found")
	}
	return strconv.Itoa(r.Rev), nil
}

type memFields struct {
	Body     string `json:"body"`
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
}

func (k memCreateKind) Plan(ctx context.Context, c changes.Change) (changes.Planned, error) {
	p, _, err := k.PlanWithFacts(ctx, c)
	return p, err
}

func (k memCreateKind) PlanWithFacts(_ context.Context, c changes.Change) (changes.Planned, changes.RiskFacts, error) {
	var f memFields
	if err := json.Unmarshal(c.Fields, &f); err != nil {
		return changes.Planned{}, changes.RiskFacts{}, err
	}
	raw, err := json.Marshal(f.Body)
	if err != nil {
		return changes.Planned{}, changes.RiskFacts{}, err
	}
	return changes.Planned{
			Diff: []fielddiff.Diff{{Field: "body", Before: fielddiff.Absent(), After: fielddiff.Present(raw)}},
		}, changes.RiskFacts{
			AmountMinor:  f.Amount,
			Currency:     f.Currency,
			PeriodClosed: k.d.periodClosed,
			RecordCount:  1,
		}, nil
}

func (k memCreateKind) Apply(ctx context.Context, c changes.Change) (changes.Applied, error) {
	a, _, err := k.ApplyWithUndo(ctx, c)
	return a, err
}

func (k memCreateKind) ApplyWithUndo(ctx context.Context, c changes.Change) (changes.Applied, json.RawMessage, error) {
	k.d.recordExec(ctx)
	var f memFields
	if err := json.Unmarshal(c.Fields, &f); err != nil {
		return changes.Applied{}, nil, err
	}
	id := uuid.NewString()
	k.d.set(memRecord{ID: id, Body: f.Body, Amount: f.Amount, Currency: f.Currency, Rev: 1})
	var undo json.RawMessage
	if k.undoable {
		var err error
		undo, err = json.Marshal(map[string]string{"id": id, "body": f.Body})
		if err != nil {
			return changes.Applied{}, nil, err
		}
	}
	return changes.Applied{ID: id, Revision: "1"}, undo, nil
}

func (k memCreateKind) Undo(ctx context.Context, undoPayload json.RawMessage) error {
	k.d.recordExec(ctx)
	var p struct {
		ID   string `json:"id"`
		Body string `json:"body"`
	}
	if err := json.Unmarshal(undoPayload, &p); err != nil {
		return err
	}
	k.d.del(p.ID)
	k.d.mu.Lock()
	k.d.undoOrder = append(k.d.undoOrder, p.Body)
	k.d.mu.Unlock()
	return nil
}

type memDeleteKind struct{ d *memDomain }

func (k memDeleteKind) Entity() string      { return "payment" }
func (k memDeleteKind) Op() string          { return "delete" }
func (k memDeleteKind) Description() string { return "Delete a payment." }
func (k memDeleteKind) Fields() *jsonschema.Schema {
	return &jsonschema.Schema{Type: "object", AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}}}
}
func (k memDeleteKind) Policy() mcp.Policy {
	return mcp.Policy{Permissions: []string{"Payment.Delete"}}
}
func (k memDeleteKind) Existing() bool { return true }
func (k memDeleteKind) RiskProfile() changes.RiskProfile {
	return changes.RiskProfile{Reversibility: changes.ReversibilityIrreversible, Category: "finance", Destructive: true}
}
func (k memDeleteKind) Revision(_ context.Context, id string) (string, error) {
	r, ok := k.d.get(id)
	if !ok {
		return "", serrors.New(serrors.NotFound, "not found")
	}
	return strconv.Itoa(r.Rev), nil
}
func (k memDeleteKind) Plan(_ context.Context, c changes.Change) (changes.Planned, error) {
	r, ok := k.d.get(c.ID)
	if !ok {
		return changes.Planned{}, serrors.New(serrors.NotFound, "not found")
	}
	return changes.Planned{Revision: strconv.Itoa(r.Rev)}, nil
}
func (k memDeleteKind) Apply(_ context.Context, c changes.Change) (changes.Applied, error) {
	k.d.del(c.ID)
	return changes.Applied{ID: c.ID, Revision: "deleted"}, nil
}

type memHarness struct {
	store   *memoryStore
	domain  *memDomain
	svc     *changes.Service
	engine  *mcp.Engine
	tenant  uuid.UUID
	ctx     context.Context
	allowed *atomic.Bool
	denied  map[string]bool
	mu      sync.Mutex
	now     time.Time
}

func newMemHarness(t *testing.T, undoable bool, opts ...func(*changes.Config)) *memHarness {
	t.Helper()
	store := newMemoryStore()
	domain := newMemDomain()
	tenant := uuid.New()
	allowed := &atomic.Bool{}
	allowed.Store(true)
	h := &memHarness{
		store:   store,
		domain:  domain,
		tenant:  tenant,
		allowed: allowed,
		denied:  make(map[string]bool),
		now:     time.Now().UTC().Truncate(time.Second),
		ctx: mcp.WithPrincipal(context.Background(), mcp.Principal{
			TenantID: tenant, UserID: 42, ClientID: "test-client", Channel: "mcp", Scopes: mcp.AllScopes(),
		}),
	}
	authz := mcp.AuthorizerFunc(func(ctx context.Context, p mcp.Principal, policy mcp.Policy) (context.Context, error) {
		if !h.allowed.Load() && len(policy.Permissions) > 0 {
			return nil, mcp.Fail(mcp.CodeForbidden, mcp.RecoveryRequestAccess, "missing permission")
		}
		h.mu.Lock()
		for _, perm := range policy.Permissions {
			if h.denied[perm] {
				h.mu.Unlock()
				return nil, mcp.Fail(mcp.CodeForbidden, mcp.RecoveryRequestAccess, "missing "+perm)
			}
		}
		h.mu.Unlock()
		return composables.WithTenantID(ctx, p.TenantID), nil
	})
	cfg := changes.Config{
		Store:        store,
		Authorizer:   authz,
		Kinds:        []changes.Kind{memCreateKind{d: domain, undoable: undoable}, memDeleteKind{d: domain}},
		ApprovalURL:  func(id string) string { return "https://erp.test/mcp/plans/" + id },
		PolicyEngine: changes.DefaultAutoGuardedPolicy(),
		Now:          func() time.Time { return h.now },
	}
	for _, opt := range opts {
		opt(&cfg)
	}
	svc, err := changes.NewService(cfg)
	require.NoError(t, err)
	reg := mcp.NewRegistry()
	require.NoError(t, reg.Register(svc.Tools()...))
	engine, err := mcp.NewEngine(reg, authz)
	require.NoError(t, err)
	h.svc, h.engine = svc, engine
	return h
}

func TestUndo_ReverseOrderAndHistoryExecution(t *testing.T) {
	t.Parallel()
	h := newMemHarness(t, true)

	res, f := call[changes.ApplyDirectResult](t, h.engine, h.ctx, changes.ToolApply, map[string]any{
		"changes": []any{
			map[string]any{"op": "create", "entity": "payment", "fields": map[string]any{"body": "first", "amount": 1000, "currency": "UZS"}},
			map[string]any{"op": "create", "entity": "payment", "fields": map[string]any{"body": "second", "amount": 2000, "currency": "UZS"}},
		},
		"reason":          "create two small payments",
		"idempotency_key": "undo-batch-1",
	})
	require.Nil(t, f)
	require.Equal(t, changes.DirectStatusApplied, res.Status)
	require.True(t, res.Undoable)
	require.NotNil(t, res.Receipt)
	require.True(t, res.Receipt.Undoable)
	require.Len(t, res.Receipt.Items, 2)
	assert.Equal(t, "/finance/payments/"+res.Receipt.Items[0].ID, res.Receipt.Items[0].URL)
	assert.Equal(t, 2, h.domain.count())

	// Verify history.WithExecution was set with ChannelMCP and stable OperationID.
	require.Len(t, h.domain.seenExecOps, 2)
	assert.Equal(t, businessevent.ChannelMCP, h.domain.seenExecOps[0].Channel)
	assert.Equal(t, res.OperationID, h.domain.seenExecOps[0].OperationID)

	undoRec, f := call[changes.UndoReceipt](t, h.engine, h.ctx, changes.ToolUndoOperation, map[string]any{
		"operation_id": res.OperationID,
	})
	require.Nil(t, f)
	assert.Equal(t, res.OperationID, undoRec.OperationID)
	assert.NotEmpty(t, undoRec.UndoOperationID)
	assert.Equal(t, 2, undoRec.UndoneItems)
	assert.Equal(t, 0, h.domain.count())
	assert.Equal(t, []string{"second", "first"}, h.domain.undoOrder, "undo must execute in reverse item order")

	// History execution was also attached to undo calls with UndoOperationID.
	require.Len(t, h.domain.seenExecOps, 4)
	assert.Equal(t, undoRec.UndoOperationID, h.domain.seenExecOps[2].OperationID)

	// Double undo is rejected.
	_, f = call[changes.UndoReceipt](t, h.engine, h.ctx, changes.ToolUndoOperation, map[string]any{
		"operation_id": res.OperationID,
	})
	require.NotNil(t, f)
	assert.Equal(t, mcp.CodeConflict, f.Code)
	assert.Equal(t, undoRec.UndoOperationID, f.OperationID)
}

func TestUndo_RevisionConflictAbortsWithoutPartialUndo(t *testing.T) {
	t.Parallel()
	h := newMemHarness(t, true)

	res, f := call[changes.ApplyDirectResult](t, h.engine, h.ctx, changes.ToolApply, map[string]any{
		"changes": []any{
			map[string]any{"op": "create", "entity": "payment", "fields": map[string]any{"body": "a", "amount": 100, "currency": "UZS"}},
			map[string]any{"op": "create", "entity": "payment", "fields": map[string]any{"body": "b", "amount": 200, "currency": "UZS"}},
		},
		"idempotency_key": "undo-conflict-1",
	})
	require.Nil(t, f)
	require.Equal(t, 2, h.domain.count())

	// Simulate a human editing the second record after the MCP operation.
	rec, ok := h.domain.get(res.Receipt.Items[1].ID)
	require.True(t, ok)
	rec.Rev++
	rec.Body = "edited by human"
	h.domain.set(rec)

	_, f = call[changes.UndoReceipt](t, h.engine, h.ctx, changes.ToolUndoOperation, map[string]any{
		"operation_id": res.OperationID,
	})
	require.NotNil(t, f)
	assert.Equal(t, mcp.CodeUndoConflict, f.Code)
	assert.Equal(t, 2, h.domain.count(), "conflict must abort before undoing any item")
	assert.Empty(t, h.domain.undoOrder)
}

func TestUndo_NonUndoableAndUnauthorized(t *testing.T) {
	t.Parallel()

	t.Run("non-undoable operation cannot be undone", func(t *testing.T) {
		h := newMemHarness(t, false)
		res, f := call[changes.ApplyDirectResult](t, h.engine, h.ctx, changes.ToolApply, map[string]any{
			"changes":         []any{map[string]any{"op": "create", "entity": "payment", "fields": map[string]any{"body": "plain", "amount": 100, "currency": "UZS"}}},
			"idempotency_key": "no-undo-1",
		})
		require.Nil(t, f)
		assert.False(t, res.Undoable)

		_, f = call[changes.UndoReceipt](t, h.engine, h.ctx, changes.ToolUndoOperation, map[string]any{
			"operation_id": res.OperationID,
		})
		require.NotNil(t, f)
		assert.Equal(t, mcp.CodeConflict, f.Code)
	})

	t.Run("revoked permission prevents undo", func(t *testing.T) {
		h := newMemHarness(t, true)
		res, f := call[changes.ApplyDirectResult](t, h.engine, h.ctx, changes.ToolApply, map[string]any{
			"changes":         []any{map[string]any{"op": "create", "entity": "payment", "fields": map[string]any{"body": "guarded", "amount": 100, "currency": "UZS"}}},
			"idempotency_key": "auth-undo-1",
		})
		require.Nil(t, f)
		h.allowed.Store(false)

		_, f = call[changes.UndoReceipt](t, h.engine, h.ctx, changes.ToolUndoOperation, map[string]any{
			"operation_id": res.OperationID,
		})
		require.NotNil(t, f)
		assert.Equal(t, mcp.CodeForbidden, f.Code)
		assert.Equal(t, 1, h.domain.count())
	})
}
