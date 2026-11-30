package controllers_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/iota-uz/go-i18n/v2/i18n"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/language"

	"github.com/iota-uz/iota-sdk/components/sidebar"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/role"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/mcp/permissions"
	"github.com/iota-uz/iota-sdk/modules/mcp/presentation"
	"github.com/iota-uz/iota-sdk/modules/mcp/presentation/controllers"
	"github.com/iota-uz/iota-sdk/modules/mcp/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/fielddiff"
	"github.com/iota-uz/iota-sdk/pkg/intl"
	"github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/mcp/changes"
	"github.com/iota-uz/iota-sdk/pkg/mcp/problems"
	"github.com/iota-uz/iota-sdk/pkg/mcp/spec"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	"github.com/iota-uz/iota-sdk/pkg/types"
)

// --- In-memory changes.Store + UndoableKind for fast controller tests without Postgres ---

type memChangesStore struct {
	mu        sync.Mutex
	plans     map[string]changes.Plan
	approvals map[string]changes.Approval
	ops       map[string]changes.Operation
	opsByKey  map[string]string
	rules     map[string]changes.PolicyRule
	grants    map[string]changes.PolicyGrant
	audit     []changes.AuditRecord
}

func newMemChangesStore() *memChangesStore {
	return &memChangesStore{
		plans:     make(map[string]changes.Plan),
		approvals: make(map[string]changes.Approval),
		ops:       make(map[string]changes.Operation),
		opsByKey:  make(map[string]string),
		rules:     make(map[string]changes.PolicyRule),
		grants:    make(map[string]changes.PolicyGrant),
	}
}

func (m *memChangesStore) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

func (m *memChangesStore) SavePlan(_ context.Context, p changes.Plan) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.plans[p.TenantID+"|"+p.ID] = p
	return nil
}

func (m *memChangesStore) UpdatePlan(_ context.Context, p changes.Plan) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.plans[p.TenantID+"|"+p.ID] = p
	return nil
}

func (m *memChangesStore) Plan(_ context.Context, tenantID, planID string) (changes.Plan, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.plans[tenantID+"|"+planID]
	if !ok {
		return changes.Plan{}, serrors.New(serrors.NotFound, "plan not found")
	}
	return p, nil
}

func (m *memChangesStore) ListPlans(_ context.Context, tenantID string, filter changes.PlanFilter) ([]changes.Plan, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]changes.Plan, 0, len(m.plans))
	for _, p := range m.plans {
		if p.TenantID != tenantID {
			continue
		}
		if filter.Status != "" && p.Status != filter.Status {
			continue
		}
		out = append(out, p)
	}
	return out, nil
}

func (m *memChangesStore) SaveApproval(_ context.Context, a changes.Approval) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.approvals[a.TenantID+"|"+a.RefHash] = a
	return nil
}

func (m *memChangesStore) Approval(_ context.Context, tenantID, refHash string) (changes.Approval, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.approvals[tenantID+"|"+refHash]
	if !ok {
		return changes.Approval{}, serrors.New(serrors.NotFound, "approval not found")
	}
	return a, nil
}

func (m *memChangesStore) PlanApproval(_ context.Context, tenantID, planID, planHash, subject string, at time.Time) (changes.Approval, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.approvals {
		if a.TenantID == tenantID && a.PlanID == planID && a.PlanHash == planHash && a.Subject == subject && at.Before(a.ExpiresAt) {
			return a, nil
		}
	}
	return changes.Approval{}, serrors.New(serrors.NotFound, "approval not found")
}

func (m *memChangesStore) ClaimOperation(_ context.Context, op changes.Operation) (changes.Operation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := op.TenantID + "|" + op.Subject + "|" + op.IdempotencyKey
	if existingID, ok := m.opsByKey[k]; ok {
		return m.ops[existingID], nil
	}
	op.Status = changes.OperationPending
	op.ExternalEffects = changes.EffectsNone
	op.CreatedAt = time.Now().UTC()
	op.UpdatedAt = op.CreatedAt
	m.ops[op.ID] = op
	m.opsByKey[k] = op.ID
	return op, nil
}

func (m *memChangesStore) Operation(_ context.Context, tenantID, subject, operationID string) (changes.Operation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	op, ok := m.ops[operationID]
	if !ok || op.TenantID != tenantID || op.Subject != subject {
		return changes.Operation{}, serrors.New(serrors.NotFound, "operation not found")
	}
	return op, nil
}

func (m *memChangesStore) OperationByID(_ context.Context, tenantID, operationID string) (changes.Operation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	op, ok := m.ops[operationID]
	if !ok || op.TenantID != tenantID {
		return changes.Operation{}, serrors.New(serrors.NotFound, "operation not found")
	}
	return op, nil
}

func (m *memChangesStore) OperationByKey(_ context.Context, tenantID, subject, key string) (changes.Operation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.opsByKey[tenantID+"|"+subject+"|"+key]
	if !ok {
		return changes.Operation{}, serrors.New(serrors.NotFound, "operation not found")
	}
	return m.ops[id], nil
}

func (m *memChangesStore) ListOperations(_ context.Context, tenantID string, _ changes.OperationFilter) ([]changes.Operation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []changes.Operation
	for _, op := range m.ops {
		if op.TenantID == tenantID {
			out = append(out, op)
		}
	}
	return out, nil
}

func (m *memChangesStore) LockOperation(_ context.Context, operationID string) (changes.Operation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	op, ok := m.ops[operationID]
	if !ok {
		return changes.Operation{}, serrors.New(serrors.NotFound, "operation not found")
	}
	return op, nil
}

func (m *memChangesStore) CompleteOperation(_ context.Context, operationID string, receipt changes.Receipt, _ []changes.Effect) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	op := m.ops[operationID]
	r := receipt
	op.Receipt = &r
	op.Status = changes.OperationSucceeded
	op.ExternalEffects = changes.EffectsNone
	op.UpdatedAt = time.Now().UTC()
	m.ops[operationID] = op
	return nil
}

func (m *memChangesStore) SaveOperationUndo(_ context.Context, operationID string, undoPayload json.RawMessage, undoable bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	op := m.ops[operationID]
	op.UndoPayload = append(json.RawMessage(nil), undoPayload...)
	op.Undoable = undoable
	m.ops[operationID] = op
	return nil
}

func (m *memChangesStore) MarkOperationUndone(_ context.Context, operationID, undoneBy, undoOperationID string, undoneAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	op := m.ops[operationID]
	t := undoneAt
	op.UndoneAt = &t
	op.UndoneBy = undoneBy
	op.UndoOperationID = undoOperationID
	m.ops[operationID] = op
	return nil
}

func (m *memChangesStore) FailOperation(_ context.Context, operationID string, receipt *changes.Receipt, effects string, f *mcp.Failure) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	op := m.ops[operationID]
	op.Receipt = receipt
	op.Status = changes.OperationFailed
	op.ExternalEffects = effects
	op.Error = f
	m.ops[operationID] = op
	return nil
}

func (m *memChangesStore) PendingEffects(context.Context, int) ([]changes.PendingEffect, error) {
	return nil, nil
}
func (m *memChangesStore) FinishEffect(context.Context, string, bool, int, string, bool) error {
	return nil
}
func (m *memChangesStore) SettleEffects(context.Context, string) error { return nil }
func (m *memChangesStore) SaveAudit(_ context.Context, records []changes.AuditRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.audit = append(m.audit, records...)
	return nil
}
func (m *memChangesStore) UndeliveredAudit(context.Context, string, int) ([]changes.AuditRecord, error) {
	return nil, nil
}
func (m *memChangesStore) MarkAudited(context.Context, string, int) error { return nil }
func (m *memChangesStore) DeferAudit(context.Context, string, int) error  { return nil }

func (m *memChangesStore) ListPolicyRules(_ context.Context, tenantID string) ([]changes.PolicyRule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []changes.PolicyRule
	for _, r := range m.rules {
		if r.TenantID == tenantID {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *memChangesStore) UpsertPolicyRule(_ context.Context, rule changes.PolicyRule) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rules[rule.TenantID+"|"+rule.ID] = rule
	return nil
}

func (m *memChangesStore) DeletePolicyRule(_ context.Context, tenantID, ruleID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := tenantID + "|" + ruleID
	if _, ok := m.rules[k]; !ok {
		return serrors.New(serrors.NotFound, "policy rule not found")
	}
	delete(m.rules, k)
	return nil
}

func (m *memChangesStore) ListPolicyGrants(_ context.Context, tenantID string, activeOnly bool, at time.Time) ([]changes.PolicyGrant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]changes.PolicyGrant, 0, len(m.grants))
	for _, g := range m.grants {
		if g.TenantID != tenantID {
			continue
		}
		if activeOnly && (g.RevokedAt != nil || (g.ExpiresAt != nil && !at.Before(*g.ExpiresAt))) {
			continue
		}
		out = append(out, g)
	}
	return out, nil
}

func (m *memChangesStore) CreatePolicyGrant(_ context.Context, grant changes.PolicyGrant) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.grants[grant.TenantID+"|"+grant.ID] = grant
	return nil
}

func (m *memChangesStore) RevokePolicyGrant(_ context.Context, tenantID, grantID string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := tenantID + "|" + grantID
	g, ok := m.grants[k]
	if !ok {
		return serrors.New(serrors.NotFound, "policy grant not found")
	}
	t := at
	g.RevokedAt = &t
	m.grants[k] = g
	return nil
}

// --- Fake undoable invoice kind ---

type fakeInvoice struct {
	ID     string
	Status string
	Rev    int
}

type invoiceUpdateKind struct {
	mu       sync.Mutex
	invoices map[string]*fakeInvoice
}

func newInvoiceUpdateKind() *invoiceUpdateKind {
	return &invoiceUpdateKind{
		invoices: map[string]*fakeInvoice{
			"inv-1": {ID: "inv-1", Status: "draft", Rev: 1},
			"inv-2": {ID: "inv-2", Status: "draft", Rev: 1},
		},
	}
}

func (k *invoiceUpdateKind) Entity() string      { return "invoice" }
func (k *invoiceUpdateKind) Op() string          { return "update" }
func (k *invoiceUpdateKind) Description() string { return "Update invoice status" }
func (k *invoiceUpdateKind) Fields() *jsonschema.Schema {
	return &jsonschema.Schema{
		Type: "object",
		Properties: map[string]*jsonschema.Schema{
			"status": {Type: "string"},
		},
	}
}
func (k *invoiceUpdateKind) Policy() mcp.Policy { return mcp.Policy{} }
func (k *invoiceUpdateKind) Existing() bool     { return true }
func (k *invoiceUpdateKind) RecordURL(id string) string {
	return "/finance/invoices/" + id
}
func (k *invoiceUpdateKind) RiskProfile() changes.RiskProfile {
	return changes.RiskProfile{
		Reversibility: changes.ReversibilityReversible,
		DefaultMode:   changes.ModeApprove,
	}
}

func (k *invoiceUpdateKind) Plan(_ context.Context, c changes.Change) (changes.Planned, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	inv, ok := k.invoices[c.ID]
	if !ok {
		return changes.Planned{}, serrors.New(serrors.NotFound, "invoice not found")
	}
	var fields struct {
		Status string `json:"status"`
	}
	_ = json.Unmarshal(c.Fields, &fields)
	before, err := json.Marshal(inv.Status)
	if err != nil {
		return changes.Planned{}, err
	}
	after, err := json.Marshal(fields.Status)
	if err != nil {
		return changes.Planned{}, err
	}
	return changes.Planned{
		Revision:      strconv.Itoa(inv.Rev),
		NeedsApproval: true,
		Diff: []fielddiff.Diff{{
			Field:  "status",
			Before: fielddiff.Present(before),
			After:  fielddiff.Present(after),
		}},
	}, nil
}

func (k *invoiceUpdateKind) Revision(_ context.Context, id string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	inv, ok := k.invoices[id]
	if !ok {
		return "", serrors.New(serrors.NotFound, "invoice not found")
	}
	return strconv.Itoa(inv.Rev), nil
}

func (k *invoiceUpdateKind) Apply(ctx context.Context, c changes.Change) (changes.Applied, error) {
	applied, _, err := k.ApplyWithUndo(ctx, c)
	return applied, err
}

func (k *invoiceUpdateKind) ApplyWithUndo(_ context.Context, c changes.Change) (changes.Applied, json.RawMessage, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	inv, ok := k.invoices[c.ID]
	if !ok {
		return changes.Applied{}, nil, serrors.New(serrors.NotFound, "invoice not found")
	}
	var fields struct {
		Status string `json:"status"`
	}
	_ = json.Unmarshal(c.Fields, &fields)
	undoRaw, err := json.Marshal(map[string]string{"id": inv.ID, "status": inv.Status})
	if err != nil {
		return changes.Applied{}, nil, err
	}
	inv.Status = fields.Status
	inv.Rev++
	return changes.Applied{
		ID:       inv.ID,
		Revision: strconv.Itoa(inv.Rev),
	}, undoRaw, nil
}

func (k *invoiceUpdateKind) Undo(_ context.Context, payload json.RawMessage) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	var prev struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(payload, &prev); err != nil {
		return err
	}
	inv, ok := k.invoices[prev.ID]
	if !ok {
		return serrors.New(serrors.NotFound, "invoice not found")
	}
	inv.Status = prev.Status
	inv.Rev++
	return nil
}

type allowAllAuthz struct{}

func (allowAllAuthz) Authorize(ctx context.Context, _ mcp.Principal, _ mcp.Policy) (context.Context, error) {
	return ctx, nil
}

// --- Test harness ---

type testEnv struct {
	tenantID    uuid.UUID
	user        user.User
	router      *mux.Router
	ctrl        *controllers.MCPController
	tokens      *services.TokenService
	connections *services.ConnectionService
	connStore   *services.MemoryConnectionStore
	sseHub      *services.SSEHub
	changesSvc  *changes.Service
	kind        *invoiceUpdateKind
	problems    *problems.Journal
}

func newTestUser(t *testing.T, tenantID uuid.UUID, perms ...permission.Permission) user.User {
	t.Helper()
	email, err := internet.NewEmail("admin@example.com")
	require.NoError(t, err)
	r := role.New("mcp-admin", role.WithID(1), role.WithPermissions(perms), role.WithTenantID(tenantID))
	return user.New("Admin", "User", email, user.UILanguageEN, user.WithID(10), user.WithTenantID(tenantID), user.WithRoles([]role.Role{r}))
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	tenantID := uuid.New()
	u := newTestUser(t, tenantID, permissions.MCPManage)

	tokenStore := services.NewMemoryTokenStore()
	tokenSvc := services.NewTokenService(tokenStore, func(_ context.Context, _ uuid.UUID, _ uint) (user.User, error) {
		return u, nil
	})
	connStore := services.NewMemoryConnectionStore()
	connSvc := services.NewConnectionService(connStore)
	sseHub := services.NewSSEHub()
	kind := newInvoiceUpdateKind()
	changeStore := newMemChangesStore()
	changesSvc, err := changes.NewService(changes.Config{
		Store:        changeStore,
		Authorizer:   allowAllAuthz{},
		Kinds:        []changes.Kind{kind},
		ApprovalURL:  func(id string) string { return "/mcp-ui/plans/" + id },
		PolicyEngine: changes.DefaultAutoGuardedPolicy(),
		Notifier:     changes.NewPlanNotifier(),
	})
	require.NoError(t, err)

	journal := problems.NewJournal(problems.NewMemoryStore())
	t.Cleanup(func() {
		_ = journal.Close(context.Background())
	})

	cat := spec.NewCatalog()
	require.NoError(t, cat.Register(spec.EntitySpec{
		Name:         "invoice",
		DefaultLabel: "Invoice",
		Fields: []spec.FieldMeta{
			{Name: "status", DefaultLabel: "Invoice Status"},
		},
		Ops: []spec.OpSpec{
			{Name: "update", DefaultLabel: "Update"},
		},
	}))
	presenter := spec.NewPlanPresenter(spec.PresenterConfig{Catalog: cat})

	ctrl, err := controllers.NewMCPController(controllers.Config{
		BasePath:           "/mcp-ui",
		ResourceURL:        "https://erp.example.com/mcp",
		ServerName:         "iota",
		OAuthDCREnabled:    true,
		Tokens:             tokenSvc,
		Connections:        connSvc,
		SSE:                sseHub,
		ChangesService:     changesSvc,
		Problems:           journal,
		Presenter:          presenter,
		SSEHeartbeat:       50 * time.Millisecond,
		SkipAuthMiddleware: true,
	})
	require.NoError(t, err)

	r := mux.NewRouter()
	ctrl.Register(r)

	return &testEnv{
		tenantID:    tenantID,
		user:        u,
		router:      r,
		ctrl:        ctrl,
		tokens:      tokenSvc,
		connections: connSvc,
		connStore:   connStore,
		sseHub:      sseHub,
		changesSvc:  changesSvc,
		kind:        kind,
		problems:    journal,
	}
}

func (e *testEnv) doJSON(t *testing.T, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	return e.doJSONAs(t, e.tenantID, e.user, method, path, body)
}

func (e *testEnv) doJSONAs(t *testing.T, tenantID uuid.UUID, u user.User, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		rdr = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, rdr)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	ctx := req.Context()
	if tenantID != uuid.Nil {
		ctx = composables.WithTenantID(ctx, tenantID)
	}
	if u != nil {
		ctx = composables.WithUser(ctx, u)
	}
	req = req.WithContext(ctx)
	rr := httptest.NewRecorder()
	e.router.ServeHTTP(rr, req)
	return rr
}

func (e *testEnv) preparePlan(t *testing.T, ch []changes.Change, reason string) changes.Prepared {
	t.Helper()
	ctx := mcp.WithPrincipal(context.Background(), mcp.Principal{
		TenantID: e.tenantID,
		UserID:   e.user.ID(),
		ClientID: "claude-code",
		Scopes:   mcp.AllScopes(),
		Channel:  "mcp",
	})
	prep, err := e.changesSvc.Prepare(ctx, ch, reason)
	require.NoError(t, err)
	require.Equal(t, changes.StatusReady, prep.Status)
	return prep
}

func TestController_ConnectionsAndTokensAPI(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)

	now := time.Now().UTC()
	env.connStore.Seed(services.ClientConnection{
		TenantID:     env.tenantID,
		UserID:       env.user.ID(),
		ClientID:     "cursor-mcp",
		Name:         "Cursor",
		Software:     "native",
		Scopes:       []string{"mcp:read"},
		AutonomyMode: changes.ModeAutoGuarded,
		ConnectedAt:  &now,
	})

	// Create token
	days := 30
	res := env.doJSON(t, http.MethodPost, "/mcp-ui/api/tokens", map[string]any{
		"name":            "CI Script",
		"scopes":          []string{"mcp:read", "mcp:write"},
		"autonomy_mode":   "approve",
		"expires_in_days": days,
	})
	require.Equal(t, http.StatusCreated, res.Code)
	var created struct {
		Token  string `json:"token"`
		Record struct {
			ID           string   `json:"id"`
			Name         string   `json:"name"`
			Prefix       string   `json:"prefix"`
			AutonomyMode string   `json:"autonomy_mode"`
			Scopes       []string `json:"scopes"`
		} `json:"record"`
	}
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &created))
	assert.True(t, strings.HasPrefix(created.Token, "iota_"))
	assert.Equal(t, "CI Script", created.Record.Name)
	assert.Equal(t, "approve", created.Record.AutonomyMode)

	// List connections returns clients + tokens + resource_url
	res = env.doJSON(t, http.MethodGet, "/mcp-ui/api/connections", nil)
	require.Equal(t, http.StatusOK, res.Code)
	var list struct {
		ResourceURL     string `json:"resource_url"`
		OAuthDCREnabled bool   `json:"oauth_dcr_enabled"`
		Clients         []struct {
			ClientID     string `json:"client_id"`
			AutonomyMode string `json:"autonomy_mode"`
		} `json:"clients"`
		Tokens []struct {
			ID string `json:"id"`
		} `json:"tokens"`
		AvailableScopes []controllers.ScopeInfo `json:"available_scopes"`
	}
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &list))
	assert.Equal(t, "https://erp.example.com/mcp", list.ResourceURL)
	assert.True(t, list.OAuthDCREnabled)
	require.Len(t, list.Clients, 1)
	assert.Equal(t, "cursor-mcp", list.Clients[0].ClientID)
	require.Len(t, list.Tokens, 1)
	assert.Equal(t, created.Record.ID, list.Tokens[0].ID)
	assert.NotEmpty(t, list.AvailableScopes)

	// Patch client autonomy mode
	res = env.doJSON(t, http.MethodPatch, "/mcp-ui/api/connections/cursor-mcp", map[string]any{"autonomy_mode": "draft"})
	require.Equal(t, http.StatusOK, res.Code)

	// Revoke client & token
	res = env.doJSON(t, http.MethodPost, "/mcp-ui/api/connections/cursor-mcp/revoke", nil)
	require.Equal(t, http.StatusOK, res.Code)
	res = env.doJSON(t, http.MethodDelete, "/mcp-ui/api/tokens/"+created.Record.ID, nil)
	require.Equal(t, http.StatusOK, res.Code)

	// List now empty
	res = env.doJSON(t, http.MethodGet, "/mcp-ui/api/connections", nil)
	require.Equal(t, http.StatusOK, res.Code)
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &list))
	assert.Empty(t, list.Clients)
	assert.Empty(t, list.Tokens)
}

func TestController_ApprovalsApplyExcludeRememberGrantAndUndoWithSSE(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)

	sseCh, unsub := env.sseHub.Subscribe(env.tenantID)
	defer unsub()

	prep := env.preparePlan(t, []changes.Change{
		{Op: "update", Entity: "invoice", ID: "inv-1", ExpectedRevision: "1", Fields: json.RawMessage(`{"status":"paid"}`)},
		{Op: "update", Entity: "invoice", ID: "inv-2", ExpectedRevision: "1", Fields: json.RawMessage(`{"status":"paid"}`)},
	}, "Mark batch paid")

	// List pending plans
	res := env.doJSON(t, http.MethodGet, "/mcp-ui/api/plans?status=pending_approval", nil)
	require.Equal(t, http.StatusOK, res.Code)
	var plansResp struct {
		Plans []struct {
			ID       string `json:"id"`
			Status   string `json:"status"`
			PlanHash string `json:"plan_hash"`
			Items    []struct {
				EntityLabel string `json:"entity_label"`
				Diff        []struct {
					Field string `json:"field"`
					Label string `json:"label"`
				} `json:"diff"`
			} `json:"items"`
		} `json:"plans"`
	}
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &plansResp))
	require.Len(t, plansResp.Plans, 1)
	assert.Equal(t, prep.PlanID, plansResp.Plans[0].ID)
	assert.Equal(t, "Invoice", plansResp.Plans[0].Items[0].EntityLabel)
	assert.Equal(t, "Invoice Status", plansResp.Plans[0].Items[0].Diff[0].Label)

	// Get single plan
	res = env.doJSON(t, http.MethodGet, "/mcp-ui/api/plans/"+prep.PlanID, nil)
	require.Equal(t, http.StatusOK, res.Code)

	// Stale plan_hash yields 409 Conflict
	res = env.doJSON(t, http.MethodPost, "/mcp-ui/api/plans/"+prep.PlanID+"/approve", map[string]any{
		"plan_hash": "wrong-hash",
	})
	require.Equal(t, http.StatusConflict, res.Code)

	// Approve with excluded_indices=[1] and remember_grant
	res = env.doJSON(t, http.MethodPost, "/mcp-ui/api/plans/"+prep.PlanID+"/approve", map[string]any{
		"plan_hash":        prep.PlanHash,
		"excluded_indices": []int{1},
		"remember_grant": map[string]any{
			"ttl_hours": 24,
			"entity":    "invoice",
			"op":        "update",
			"client_id": "claude-code",
			"max_batch": 1,
		},
	})
	require.Equal(t, http.StatusOK, res.Code)
	var approveResp struct {
		Status      string `json:"status"`
		OperationID string `json:"operation_id"`
		Receipt     struct {
			Applied int `json:"applied"`
			Skipped int `json:"skipped"`
			Links   []struct {
				Href string `json:"href"`
			} `json:"links"`
		} `json:"receipt"`
	}
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &approveResp))
	assert.Equal(t, "applied", approveResp.Status)
	assert.NotEmpty(t, approveResp.OperationID)
	assert.Equal(t, 1, approveResp.Receipt.Applied)
	assert.Equal(t, 1, approveResp.Receipt.Skipped)
	require.Len(t, approveResp.Receipt.Links, 1)
	assert.Equal(t, "/finance/invoices/inv-1", approveResp.Receipt.Links[0].Href)

	// Only inv-1 was updated; inv-2 remained draft.
	assert.Equal(t, "paid", env.kind.invoices["inv-1"].Status)
	assert.Equal(t, "draft", env.kind.invoices["inv-2"].Status)

	// Verify SSE events emitted for plan_updated and operation_applied.
	ev1 := <-sseCh
	ev2 := <-sseCh
	assert.Equal(t, services.EventPlanUpdated, ev1.Type)
	assert.Equal(t, services.EventOperationApplied, ev2.Type)

	// Standing grant created by remember_grant appears in GET /api/policies.
	res = env.doJSON(t, http.MethodGet, "/mcp-ui/api/policies", nil)
	require.Equal(t, http.StatusOK, res.Code)
	var polResp struct {
		Grants []struct {
			ID     string `json:"id"`
			Entity string `json:"entity"`
			Op     string `json:"op"`
		} `json:"grants"`
	}
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &polResp))
	require.Len(t, polResp.Grants, 1)
	assert.Equal(t, "invoice", polResp.Grants[0].Entity)

	// Activity endpoint lists the operation as undoable.
	res = env.doJSON(t, http.MethodGet, "/mcp-ui/api/activity?limit=10", nil)
	require.Equal(t, http.StatusOK, res.Code)
	var actResp struct {
		Operations []struct {
			ID       string `json:"id"`
			Status   string `json:"status"`
			Undoable bool   `json:"undoable"`
		} `json:"operations"`
	}
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &actResp))
	require.Len(t, actResp.Operations, 1)
	assert.Equal(t, approveResp.OperationID, actResp.Operations[0].ID)
	assert.Equal(t, "applied", actResp.Operations[0].Status)
	assert.True(t, actResp.Operations[0].Undoable)

	// 1-click Undo reverses inv-1 back to draft and publishes operation_undone SSE event.
	res = env.doJSON(t, http.MethodPost, "/mcp-ui/api/operations/"+approveResp.OperationID+"/undo", nil)
	require.Equal(t, http.StatusOK, res.Code)
	var undoResp struct {
		Status          string `json:"status"`
		UndoOperationID string `json:"undo_operation_id"`
	}
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &undoResp))
	assert.Equal(t, "undone", undoResp.Status)
	assert.NotEmpty(t, undoResp.UndoOperationID)
	assert.Equal(t, "draft", env.kind.invoices["inv-1"].Status)

	ev3 := <-sseCh
	assert.Equal(t, services.EventOperationUndone, ev3.Type)
}

func TestController_RejectPlan(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	sseCh, unsub := env.sseHub.Subscribe(env.tenantID)
	defer unsub()

	prep := env.preparePlan(t, []changes.Change{
		{Op: "update", Entity: "invoice", ID: "inv-1", ExpectedRevision: "1", Fields: json.RawMessage(`{"status":"void"}`)},
	}, "Void invoice")

	res := env.doJSON(t, http.MethodPost, "/mcp-ui/api/plans/"+prep.PlanID+"/reject", map[string]any{
		"note": "Wrong invoice selected",
	})
	require.Equal(t, http.StatusOK, res.Code)
	assert.Contains(t, res.Body.String(), `"rejected"`)

	ev := <-sseCh
	assert.Equal(t, services.EventPlanUpdated, ev.Type)

	res = env.doJSON(t, http.MethodGet, "/mcp-ui/api/plans/"+prep.PlanID, nil)
	require.Equal(t, http.StatusOK, res.Code)
	assert.Contains(t, res.Body.String(), "Wrong invoice selected")
}

func TestController_PoliciesAndGrantsCRUD(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)

	// Invalid CEL expression rejected with 400.
	res := env.doJSON(t, http.MethodPost, "/mcp-ui/api/policies", map[string]any{
		"rule": map[string]any{
			"description": "Broken",
			"expression":  "1 + + +",
			"mode":        "approve",
		},
	})
	require.Equal(t, http.StatusBadRequest, res.Code)

	// Save valid rule.
	res = env.doJSON(t, http.MethodPost, "/mcp-ui/api/policies", map[string]any{
		"rule": map[string]any{
			"description": "Large invoices need approval",
			"expression":  `entity == "invoice" && amount_minor > 50000`,
			"mode":        "approve",
			"entity":      "invoice",
			"op":          "update",
			"priority":    50,
		},
	})
	require.Equal(t, http.StatusCreated, res.Code)
	var savedRule struct {
		Rule struct {
			ID          string `json:"id"`
			Description string `json:"description"`
			Mode        string `json:"mode"`
		} `json:"rule"`
	}
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &savedRule))
	require.NotEmpty(t, savedRule.Rule.ID)
	assert.Equal(t, "Large invoices need approval", savedRule.Rule.Description)

	// Save defaults preset & thresholds.
	res = env.doJSON(t, http.MethodPost, "/mcp-ui/api/policies", map[string]any{
		"defaults": map[string]any{
			"mode":                         "auto_guarded",
			"max_batch_size":               25,
			"max_amount_minor_by_currency": map[string]int64{"USD": 250000},
			"approval_ops":                 []string{"delete"},
		},
	})
	require.Equal(t, http.StatusOK, res.Code)

	// Create a standing grant directly and list everything via GET /api/policies.
	grant, err := env.changesSvc.CreatePolicyGrant(context.Background(), changes.PolicyGrant{
		TenantID: env.tenantID.String(),
		Entity:   "invoice",
		Op:       "update",
		MaxBatch: 5,
	})
	require.NoError(t, err)

	res = env.doJSON(t, http.MethodGet, "/mcp-ui/api/policies", nil)
	require.Equal(t, http.StatusOK, res.Code)
	var pol struct {
		Rules []struct {
			ID string `json:"id"`
		} `json:"rules"`
		Grants []struct {
			ID string `json:"id"`
		} `json:"grants"`
		Defaults struct {
			Mode         string           `json:"mode"`
			MaxBatchSize int              `json:"max_batch_size"`
			Amounts      map[string]int64 `json:"max_amount_minor_by_currency"`
		} `json:"defaults"`
	}
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &pol))
	require.Len(t, pol.Rules, 1)
	assert.Equal(t, savedRule.Rule.ID, pol.Rules[0].ID)
	require.Len(t, pol.Grants, 1)
	assert.Equal(t, grant.ID, pol.Grants[0].ID)
	assert.Equal(t, "auto_guarded", pol.Defaults.Mode)
	assert.Equal(t, 25, pol.Defaults.MaxBatchSize)
	assert.Equal(t, int64(250000), pol.Defaults.Amounts["USD"])

	// Delete rule and revoke grant.
	res = env.doJSON(t, http.MethodDelete, "/mcp-ui/api/policies/"+savedRule.Rule.ID, nil)
	require.Equal(t, http.StatusOK, res.Code)
	res = env.doJSON(t, http.MethodDelete, "/mcp-ui/api/grants/"+grant.ID, nil)
	require.Equal(t, http.StatusOK, res.Code)

	res = env.doJSON(t, http.MethodGet, "/mcp-ui/api/policies", nil)
	require.Equal(t, http.StatusOK, res.Code)
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &pol))
	assert.Empty(t, pol.Rules)
	assert.Empty(t, pol.Grants)
}

func TestController_ProblemsAPI(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)

	prob, err := env.problems.Report(context.Background(), mcp.Principal{
		TenantID: env.tenantID,
		UserID:   env.user.ID(),
		ClientID: "claude-code",
		Scopes:   mcp.AllScopes(),
	}, problems.ReportInput{
		Summary:   "Invoice list returned 500",
		Attempted: "invoice_list({})",
		Kind:      problems.KindError,
		Method:    "invoice_list",
		ErrorCode: "internal",
	})
	require.NoError(t, err)

	res := env.doJSON(t, http.MethodGet, "/mcp-ui/api/problems?resolved=false", nil)
	require.Equal(t, http.StatusOK, res.Code)
	var list struct {
		Problems []struct {
			ID      string `json:"id"`
			Summary string `json:"summary"`
			Origin  string `json:"origin"`
		} `json:"problems"`
	}
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &list))
	require.Len(t, list.Problems, 1)
	assert.Equal(t, prob.ID.String(), list.Problems[0].ID)
	assert.Equal(t, "agent", list.Problems[0].Origin)

	res = env.doJSON(t, http.MethodPost, "/mcp-ui/api/problems/"+prob.ID.String()+"/resolve", nil)
	require.Equal(t, http.StatusOK, res.Code)

	res = env.doJSON(t, http.MethodGet, "/mcp-ui/api/problems?resolved=false", nil)
	require.Equal(t, http.StatusOK, res.Code)
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &list))
	assert.Empty(t, list.Problems)

	res = env.doJSON(t, http.MethodGet, "/mcp-ui/api/problems?resolved=true", nil)
	require.Equal(t, http.StatusOK, res.Code)
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &list))
	require.Len(t, list.Problems, 1)
}

func TestController_SSEEndpointStreamsAndDisconnects(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := composables.WithTenantID(r.Context(), env.tenantID)
		ctx = composables.WithUser(ctx, env.user)
		env.router.ServeHTTP(w, r.WithContext(ctx))
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/mcp-ui/api/events", nil)
	require.NoError(t, err)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Contains(t, resp.Header.Get("Content-Type"), "text/event-stream")

	reader := bufio.NewReader(resp.Body)
	firstLine, err := reader.ReadString('\n')
	require.NoError(t, err)
	assert.Equal(t, ": connected\n", firstLine)
	_, _ = reader.ReadString('\n')

	env.sseHub.Publish(env.tenantID, services.EventOperationUndone, map[string]any{
		"operation_id":      "op-1",
		"undo_operation_id": "undo-1",
	})

	var eventLine, dataLine string
	for {
		line, err := reader.ReadString('\n')
		require.NoError(t, err)
		if strings.HasPrefix(line, "event: ") {
			eventLine = strings.TrimSpace(line)
			dataLine, err = reader.ReadString('\n')
			require.NoError(t, err)
			dataLine = strings.TrimSpace(dataLine)
			break
		}
	}
	assert.Equal(t, "event: operation_undone", eventLine)
	assert.Contains(t, dataLine, `"operation_id":"op-1"`)

	cancel()
	require.Eventually(t, func() bool {
		return env.sseHub.SubscriberCount(env.tenantID) == 0
	}, time.Second, 10*time.Millisecond)
}

func TestController_AuthRBACAndOriginGuard(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)

	// Unauthenticated -> 401
	res := env.doJSONAs(t, uuid.Nil, nil, http.MethodGet, "/mcp-ui/api/connections", nil)
	assert.Equal(t, http.StatusUnauthorized, res.Code)

	// User without MCP permissions -> 403
	noPermUser := newTestUser(t, env.tenantID)
	res = env.doJSONAs(t, env.tenantID, noPermUser, http.MethodGet, "/mcp-ui/api/connections", nil)
	assert.Equal(t, http.StatusForbidden, res.Code)

	// Cross-site POST refused by originguard -> 403
	req := httptest.NewRequest(http.MethodPost, "/mcp-ui/api/tokens", strings.NewReader(`{"name":"x","scopes":["mcp:read"]}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	ctx := composables.WithUser(composables.WithTenantID(req.Context(), env.tenantID), env.user)
	rr := httptest.NewRecorder()
	env.router.ServeHTTP(rr, req.WithContext(ctx))
	assert.Equal(t, http.StatusForbidden, rr.Code)
}

func TestController_HTMLShellAndEmbeddedAssets(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)

	// Render authenticated HTML shell for /mcp-ui/plans/plan-42
	req := httptest.NewRequest(http.MethodGet, "/mcp-ui/plans/plan-42", nil)
	bundle := i18n.NewBundle(language.English)
	bundle.RegisterUnmarshalFunc("json", json.Unmarshal)
	_, err := bundle.LoadMessageFile("../../../core/presentation/locales/en.json")
	require.NoError(t, err)
	_, err = bundle.LoadMessageFile("../locales/en.json")
	require.NoError(t, err)
	localizer := i18n.NewLocalizer(bundle, "en")
	ctx := req.Context()
	ctx = composables.WithTenantID(ctx, env.tenantID)
	ctx = composables.WithUser(ctx, env.user)
	ctx = intl.WithLocalizer(ctx, localizer)
	ctx = composables.WithPageCtx(ctx, types.NewPageContext(language.English, req.URL, localizer))
	ctx = context.WithValue(ctx, constants.HeadKey, templ.NopComponent)
	ctx = context.WithValue(ctx, constants.SidebarPropsKey, sidebar.Props{})

	rr := httptest.NewRecorder()
	env.router.ServeHTTP(rr, req.WithContext(ctx))
	require.Equal(t, http.StatusOK, rr.Code)
	html := rr.Body.String()
	assert.Contains(t, html, `<iota-mcp-app`)
	assert.Contains(t, html, `view="plan"`)
	assert.Contains(t, html, `plan-id="plan-42"`)
	assert.Contains(t, html, `base-path="/mcp-ui"`)
	assert.Contains(t, html, `route-base="/mcp-ui"`)
	assert.Contains(t, html, `server-name="iota"`)

	// Verify bundle.HeadTags() script & stylesheet were injected into <head> and are servable.
	defaultBundle, err := presentation.DefaultBundle()
	require.NoError(t, err)
	assert.Contains(t, html, defaultBundle.Script)
	for _, styleURL := range defaultBundle.Styles {
		assert.Contains(t, html, styleURL)
	}

	assetReq := httptest.NewRequest(http.MethodGet, defaultBundle.Script, nil)
	assetRR := httptest.NewRecorder()
	env.router.ServeHTTP(assetRR, assetReq)
	require.Equal(t, http.StatusOK, assetRR.Code)
	assert.Contains(t, assetRR.Header().Get("Cache-Control"), "immutable")
	assert.NotEmpty(t, assetRR.Body.Bytes())
}
