package controllers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/mcp/permissions"
	"github.com/iota-uz/iota-sdk/modules/mcp/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/originguard"
	"github.com/iota-uz/iota-sdk/pkg/fielddiff"
	"github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/mcp/changes"
	"github.com/iota-uz/iota-sdk/pkg/mcp/problems"
	"github.com/iota-uz/iota-sdk/pkg/mcp/spec"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

const (
	policyDefaultsScopeType  = "tenant_defaults"
	policyDefaultModeScopeID = "__default_mode__"
	policyDefaultPriority    = 100000
)

// --- JSON wire types matching modules/mcp/presentation/web/src/api.ts ---

type apiOAuthClient struct {
	ClientID     string   `json:"client_id"`
	Name         string   `json:"name"`
	Scopes       []string `json:"scopes"`
	AutonomyMode string   `json:"autonomy_mode"`
	Software     *string  `json:"software,omitempty"`
	ConnectedAt  *string  `json:"connected_at,omitempty"`
	ExpiresAt    *string  `json:"expires_at,omitempty"`
	LastUsedAt   *string  `json:"last_used_at,omitempty"`
	LastIP       *string  `json:"last_ip,omitempty"`
}

type apiTokenRecord struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Prefix       *string  `json:"prefix,omitempty"`
	Scopes       []string `json:"scopes"`
	AutonomyMode string   `json:"autonomy_mode"`
	CreatedAt    string   `json:"created_at"`
	ExpiresAt    *string  `json:"expires_at,omitempty"`
	LastUsedAt   *string  `json:"last_used_at,omitempty"`
	LastIP       *string  `json:"last_ip,omitempty"`
}

type apiConnectionsResponse struct {
	ResourceURL     string           `json:"resource_url"`
	OAuthDCREnabled bool             `json:"oauth_dcr_enabled"`
	Clients         []apiOAuthClient `json:"clients"`
	Tokens          []apiTokenRecord `json:"tokens"`
	AvailableScopes []ScopeInfo      `json:"available_scopes"`
}

type apiCreateTokenRequest struct {
	Name          string   `json:"name"`
	TokenClass    string   `json:"token_class,omitempty"`
	Scopes        []string `json:"scopes"`
	AutonomyMode  string   `json:"autonomy_mode"`
	ExpiresInDays *int     `json:"expires_in_days"`
}

type apiCreateTokenResponse struct {
	Token  string         `json:"token"`
	Record apiTokenRecord `json:"record"`
}

type apiPatchClientRequest struct {
	AutonomyMode string `json:"autonomy_mode"`
}

type apiLink struct {
	Label string `json:"label"`
	Href  string `json:"href"`
}

type apiFieldChange struct {
	Field  string               `json:"field"`
	Label  string               `json:"label,omitempty"`
	Before fielddiff.FieldValue `json:"before"`
	After  fielddiff.FieldValue `json:"after"`
}

type apiPlanChange struct {
	Index       int              `json:"index"`
	Op          string           `json:"op"`
	Entity      string           `json:"entity"`
	ID          *string          `json:"id,omitempty"`
	Ref         *string          `json:"ref,omitempty"`
	URL         *string          `json:"url,omitempty"`
	Diff        []apiFieldChange `json:"diff"`
	EntityLabel string           `json:"entity_label,omitempty"`
	Title       *string          `json:"title,omitempty"`
	Problems    []string         `json:"problems,omitempty"`
}

type apiReceipt struct {
	OperationID string    `json:"operation_id"`
	Applied     *int      `json:"applied,omitempty"`
	Skipped     *int      `json:"skipped,omitempty"`
	Links       []apiLink `json:"links,omitempty"`
}

type apiPlan struct {
	ID              string          `json:"id"`
	Status          string          `json:"status"`
	Title           *string         `json:"title,omitempty"`
	Summary         *string         `json:"summary,omitempty"`
	Tool            *string         `json:"tool,omitempty"`
	ClientID        *string         `json:"client_id,omitempty"`
	ClientName      *string         `json:"client_name,omitempty"`
	SessionID       *string         `json:"session_id,omitempty"`
	CreatedAt       string          `json:"created_at"`
	ExpiresAt       *string         `json:"expires_at,omitempty"`
	PlanHash        string          `json:"plan_hash"`
	PolicyReasons   []string        `json:"policy_reasons,omitempty"`
	PolicyTriggers  []string        `json:"policy_triggers,omitempty"`
	Items           []apiPlanChange `json:"items"`
	ExecutionMode   *string         `json:"execution_mode,omitempty"`
	ExcludedIndices []int           `json:"excluded_indices,omitempty"`
	OperationID     *string         `json:"operation_id,omitempty"`
	Receipt         *apiReceipt     `json:"receipt,omitempty"`
	RejectionNote   *string         `json:"rejection_note,omitempty"`
	RejectedBy      *string         `json:"rejected_by,omitempty"`
	RejectedAt      *string         `json:"rejected_at,omitempty"`
	Error           *string         `json:"error,omitempty"`
}

type apiRememberGrant struct {
	TTLHours       int    `json:"ttl_hours"`
	Entity         string `json:"entity,omitempty"`
	Op             string `json:"op,omitempty"`
	ClientID       string `json:"client_id,omitempty"`
	MaxBatch       int    `json:"max_batch,omitempty"`
	MaxAmountMinor *int64 `json:"max_amount_minor,omitempty"`
	Currency       string `json:"currency,omitempty"`
}

type apiApproveRequest struct {
	PlanHash        string            `json:"plan_hash"`
	ExcludedIndices []int             `json:"excluded_indices,omitempty"`
	RememberGrant   *apiRememberGrant `json:"remember_grant,omitempty"`
}

type apiApproveResponse struct {
	Status      string      `json:"status"`
	OperationID string      `json:"operation_id"`
	Receipt     *apiReceipt `json:"receipt,omitempty"`
	Error       *string     `json:"error,omitempty"`
}

type apiRejectRequest struct {
	Note string `json:"note"`
}

type apiOperation struct {
	ID              string            `json:"id"`
	PlanID          *string           `json:"plan_id,omitempty"`
	Tool            *string           `json:"tool,omitempty"`
	ClientID        *string           `json:"client_id,omitempty"`
	ClientName      *string           `json:"client_name,omitempty"`
	ByAgent         *bool             `json:"by_agent,omitempty"`
	Actor           *string           `json:"actor,omitempty"`
	Summary         string            `json:"summary"`
	SummaryI18n     map[string]string `json:"summary_i18n,omitempty"`
	Status          string            `json:"status"`
	CreatedAt       string            `json:"created_at"`
	Items           []apiPlanChange   `json:"items,omitempty"`
	Links           []apiLink         `json:"links,omitempty"`
	Undoable        *bool             `json:"undoable,omitempty"`
	UndoOperationID *string           `json:"undo_operation_id,omitempty"`
}

type apiActivityResponse struct {
	Operations []apiOperation `json:"operations"`
	Sessions   []MCPSession   `json:"sessions"`
}

type apiUndoResponse struct {
	Status          string `json:"status"`
	UndoOperationID string `json:"undo_operation_id"`
}

type apiPolicyRule struct {
	ID          string  `json:"id"`
	ScopeType   *string `json:"scope_type,omitempty"`
	ScopeID     *string `json:"scope_id,omitempty"`
	Entity      *string `json:"entity,omitempty"`
	Op          *string `json:"op,omitempty"`
	Mode        string  `json:"mode"`
	Expression  string  `json:"expression"`
	Priority    *int    `json:"priority,omitempty"`
	Description *string `json:"description,omitempty"`
	Enabled     *bool   `json:"enabled,omitempty"`
	CreatedBy   *string `json:"created_by,omitempty"`
	CreatedAt   *string `json:"created_at,omitempty"`
}

type apiPolicyRuleInput struct {
	Description string `json:"description"`
	Expression  string `json:"expression"`
	Mode        string `json:"mode"`
	Entity      string `json:"entity,omitempty"`
	Op          string `json:"op,omitempty"`
	Priority    int    `json:"priority,omitempty"`
}

type apiPolicyDefaults struct {
	Mode                     string           `json:"mode"`
	MaxBatchSize             *int             `json:"max_batch_size,omitempty"`
	MaxAmountMinorByCurrency map[string]int64 `json:"max_amount_minor_by_currency,omitempty"`
	ApprovalOps              []string         `json:"approval_ops,omitempty"`
	ApprovalCategories       []string         `json:"approval_categories,omitempty"`
}

type apiStandingGrant struct {
	ID             string  `json:"id"`
	Subject        *string `json:"subject,omitempty"`
	ClientID       *string `json:"client_id,omitempty"`
	ClientName     *string `json:"client_name,omitempty"`
	Entity         *string `json:"entity,omitempty"`
	Op             *string `json:"op,omitempty"`
	MaxAmountMinor *int64  `json:"max_amount_minor,omitempty"`
	Currency       *string `json:"currency,omitempty"`
	MaxBatch       *int    `json:"max_batch,omitempty"`
	ExpiresAt      *string `json:"expires_at,omitempty"`
	CreatedBy      *string `json:"created_by,omitempty"`
	CreatedAt      string  `json:"created_at"`
}

type apiPoliciesResponse struct {
	Rules    []apiPolicyRule    `json:"rules"`
	Grants   []apiStandingGrant `json:"grants"`
	Defaults apiPolicyDefaults  `json:"defaults"`
}

type apiSavePolicyRequest struct {
	Rule     *apiPolicyRuleInput `json:"rule,omitempty"`
	Defaults *apiPolicyDefaults  `json:"defaults,omitempty"`
}

type apiProblem struct {
	ID          string                `json:"id"`
	Origin      string                `json:"origin"`
	Kind        *string               `json:"kind,omitempty"`
	Method      *string               `json:"method,omitempty"`
	ErrorCode   *string               `json:"error_code,omitempty"`
	Summary     string                `json:"summary"`
	Details     any                   `json:"details,omitempty"`
	ClientID    *string               `json:"client_id,omitempty"`
	ClientName  *string               `json:"client_name,omitempty"`
	RecentCalls []problems.RecentCall `json:"recent_calls,omitempty"`
	Occurrences int                   `json:"occurrences"`
	TotalMS     *int64                `json:"total_ms,omitempty"`
	MaxMS       *int64                `json:"max_ms,omitempty"`
	FirstSeenAt *string               `json:"first_seen_at,omitempty"`
	LastSeenAt  *string               `json:"last_seen_at,omitempty"`
	ResolvedAt  *string               `json:"resolved_at,omitempty"`
}

type apiProblemsResponse struct {
	Problems []apiProblem `json:"problems"`
}

func (c *MCPController) registerAPI(r *mux.Router) {
	api := r.PathPrefix(c.cfg.BasePath + "/api").Subrouter()
	if !c.cfg.SkipAuthMiddleware {
		api.Use(middleware.Authorize(), middleware.ProvideUser())
	}
	api.Use(c.originGuardMiddleware)

	api.HandleFunc("/connections", c.handleListConnections).Methods(http.MethodGet)
	api.HandleFunc("/connections/{clientId}/revoke", c.handleRevokeClient).Methods(http.MethodPost)
	api.HandleFunc("/connections/{clientId}", c.handlePatchClient).Methods(http.MethodPatch)

	api.HandleFunc("/tokens", c.handleCreateToken).Methods(http.MethodPost)
	api.HandleFunc("/tokens/{id}", c.handleRevokeToken).Methods(http.MethodDelete)

	api.HandleFunc("/plans", c.handleListPlans).Methods(http.MethodGet)
	api.HandleFunc("/plans/{id}", c.handleGetPlan).Methods(http.MethodGet)
	api.HandleFunc("/plans/{id}/approve", c.handleApprovePlan).Methods(http.MethodPost)
	api.HandleFunc("/plans/{id}/reject", c.handleRejectPlan).Methods(http.MethodPost)

	api.HandleFunc("/activity", c.handleListActivity).Methods(http.MethodGet)
	api.HandleFunc("/operations/{id}/undo", c.handleUndoOperation).Methods(http.MethodPost)

	api.HandleFunc("/policies", c.handleListPolicies).Methods(http.MethodGet)
	api.HandleFunc("/policies", c.handleSavePolicy).Methods(http.MethodPost)
	api.HandleFunc("/policies/{id}", c.handleDeletePolicyRule).Methods(http.MethodDelete)
	api.HandleFunc("/grants/{id}", c.handleRevokeGrant).Methods(http.MethodDelete)

	api.HandleFunc("/problems", c.handleListProblems).Methods(http.MethodGet)
	api.HandleFunc("/problems/{id}/resolve", c.handleResolveProblem).Methods(http.MethodPost)

	api.HandleFunc("/events", c.handleEvents).Methods(http.MethodGet)
}

func (c *MCPController) originGuardMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := c.guard.Check(r); err != nil {
			writeAPIError(w, http.StatusForbidden, "cross-site request refused", originguard.Code)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (c *MCPController) authCaller(w http.ResponseWriter, r *http.Request, perms ...permission.Permission) (uuid.UUID, user.User, bool) {
	ctx := r.Context()
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil || tenantID == uuid.Nil {
		writeAPIError(w, http.StatusUnauthorized, "authentication required", "unauthenticated")
		return uuid.Nil, nil, false
	}
	u, err := composables.UseUser(ctx)
	if err != nil || u == nil {
		writeAPIError(w, http.StatusUnauthorized, "authentication required", "unauthenticated")
		return uuid.Nil, nil, false
	}
	if u.TenantID() != uuid.Nil && u.TenantID() != tenantID {
		writeAPIError(w, http.StatusForbidden, "tenant mismatch", "forbidden")
		return uuid.Nil, nil, false
	}
	if !hasAnyPerm(u, perms...) {
		writeAPIError(w, http.StatusForbidden, "insufficient permissions", "forbidden")
		return uuid.Nil, nil, false
	}
	return tenantID, u, true
}

// --- Connections & Tokens ---

func (c *MCPController) handleListConnections(w http.ResponseWriter, r *http.Request) {
	tenantID, u, ok := c.authCaller(w, r, permissions.MCPTokensManage)
	if !ok {
		return
	}
	ctx := r.Context()

	clients := make([]apiOAuthClient, 0)
	if c.cfg.Connections != nil {
		list, err := c.cfg.Connections.ListClients(ctx, tenantID, u.ID())
		if err != nil {
			writeServiceError(w, err)
			return
		}
		for _, item := range list {
			clients = append(clients, toAPIOAuthClient(item))
		}
	}

	tokens := make([]apiTokenRecord, 0)
	if c.cfg.Tokens != nil {
		list, err := c.cfg.Tokens.List(ctx, tenantID, u.ID())
		if err != nil {
			writeServiceError(w, err)
			return
		}
		for _, item := range list {
			tokens = append(tokens, toAPITokenRecord(item))
		}
	}

	scopes := c.cfg.AvailableScopes
	if scopes == nil {
		scopes = []ScopeInfo{}
	}

	writeJSON(w, http.StatusOK, apiConnectionsResponse{
		ResourceURL:     c.resolveResourceURL(r),
		OAuthDCREnabled: c.cfg.OAuthDCREnabled,
		Clients:         clients,
		Tokens:          tokens,
		AvailableScopes: scopes,
	})
}

func (c *MCPController) handleRevokeClient(w http.ResponseWriter, r *http.Request) {
	tenantID, u, ok := c.authCaller(w, r, permissions.MCPTokensManage)
	if !ok {
		return
	}
	if c.cfg.Connections == nil {
		writeAPIError(w, http.StatusServiceUnavailable, "connections service unavailable", "unavailable")
		return
	}
	clientID := mux.Vars(r)["clientId"]
	if err := c.cfg.Connections.RevokeClient(r.Context(), tenantID, u.ID(), clientID); err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

func (c *MCPController) handlePatchClient(w http.ResponseWriter, r *http.Request) {
	tenantID, u, ok := c.authCaller(w, r, permissions.MCPTokensManage)
	if !ok {
		return
	}
	if c.cfg.Connections == nil {
		writeAPIError(w, http.StatusServiceUnavailable, "connections service unavailable", "unavailable")
		return
	}
	var req apiPatchClientRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	clientID := mux.Vars(r)["clientId"]
	mode := changes.ExecutionMode(strings.TrimSpace(req.AutonomyMode))
	if err := c.cfg.Connections.UpdateAutonomyMode(r.Context(), tenantID, u.ID(), clientID, mode); err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"status":        "updated",
		"autonomy_mode": string(mode),
	})
}

func (c *MCPController) handleCreateToken(w http.ResponseWriter, r *http.Request) {
	tenantID, u, ok := c.authCaller(w, r, permissions.MCPTokensManage)
	if !ok {
		return
	}
	if c.cfg.Tokens == nil {
		writeAPIError(w, http.StatusServiceUnavailable, "token service unavailable", "unavailable")
		return
	}
	var req apiCreateTokenRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	created, err := c.cfg.Tokens.Create(r.Context(), tenantID, u.ID(), services.CreateTokenInput{
		Name:          req.Name,
		TokenClass:    req.TokenClass,
		Scopes:        req.Scopes,
		AutonomyMode:  changes.ExecutionMode(strings.TrimSpace(req.AutonomyMode)),
		ExpiresInDays: req.ExpiresInDays,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, apiCreateTokenResponse{
		Token:  created.Token,
		Record: toAPITokenRecord(created.Record),
	})
}

func (c *MCPController) handleRevokeToken(w http.ResponseWriter, r *http.Request) {
	tenantID, u, ok := c.authCaller(w, r, permissions.MCPTokensManage)
	if !ok {
		return
	}
	if c.cfg.Tokens == nil {
		writeAPIError(w, http.StatusServiceUnavailable, "token service unavailable", "unavailable")
		return
	}
	id, err := uuid.Parse(strings.TrimSpace(mux.Vars(r)["id"]))
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid token id", "invalid_input")
		return
	}
	if err := c.cfg.Tokens.Revoke(r.Context(), tenantID, u.ID(), id); err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

// --- Plans & Approvals ---

func (c *MCPController) handleListPlans(w http.ResponseWriter, r *http.Request) {
	tenantID, u, ok := c.authCaller(w, r, permissions.MCPApprovalsRead, permissions.MCPApprovalsDecide)
	if !ok {
		return
	}
	svc, ok := c.changesService()
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"plans": []apiPlan{}})
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	if status == "all" {
		status = ""
	}
	limit := parseIntQuery(r, "limit", 50, 200)
	ctx := mcp.WithPrincipal(r.Context(), principalForUser(tenantID, u))
	plans, err := svc.ListPlans(ctx, tenantID.String(), changes.PlanFilter{
		Status: status,
		Limit:  limit,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	out := make([]apiPlan, 0, len(plans))
	for _, p := range plans {
		out = append(out, c.toAPIPlan(ctx, p, nil))
	}
	writeJSON(w, http.StatusOK, map[string]any{"plans": out})
}

func (c *MCPController) handleGetPlan(w http.ResponseWriter, r *http.Request) {
	tenantID, u, ok := c.authCaller(w, r, permissions.MCPApprovalsRead, permissions.MCPApprovalsDecide)
	if !ok {
		return
	}
	svc, ok := c.changesService()
	if !ok {
		writeAPIError(w, http.StatusServiceUnavailable, "changes service unavailable", "unavailable")
		return
	}
	planID := strings.TrimSpace(mux.Vars(r)["id"])
	ctx := mcp.WithPrincipal(r.Context(), principalForUser(tenantID, u))
	plan, err := svc.ReviewPlan(ctx, planID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	var op *changes.Operation
	if plan.AppliedOperationID != "" {
		if loaded, err := svc.GetOperation(ctx, tenantID.String(), plan.AppliedOperationID); err == nil {
			op = &loaded
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"plan": c.toAPIPlan(ctx, plan, op)})
}

func (c *MCPController) handleApprovePlan(w http.ResponseWriter, r *http.Request) {
	tenantID, u, ok := c.authCaller(w, r, permissions.MCPApprovalsDecide)
	if !ok {
		return
	}
	svc, ok := c.changesService()
	if !ok {
		writeAPIError(w, http.StatusServiceUnavailable, "changes service unavailable", "unavailable")
		return
	}
	var req apiApproveRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	planID := strings.TrimSpace(mux.Vars(r)["id"])
	opts := changes.ApproveOptions{
		ExcludedIndices: req.ExcludedIndices,
	}
	if req.RememberGrant != nil {
		g := &changes.PolicyGrantInput{
			Entity:         req.RememberGrant.Entity,
			Op:             req.RememberGrant.Op,
			ClientID:       req.RememberGrant.ClientID,
			MaxAmountMinor: req.RememberGrant.MaxAmountMinor,
			Currency:       req.RememberGrant.Currency,
			MaxBatch:       req.RememberGrant.MaxBatch,
		}
		if req.RememberGrant.TTLHours > 0 {
			g.TTL = time.Duration(req.RememberGrant.TTLHours) * time.Hour
		}
		opts.RememberGrant = g
	}

	ctx := mcp.WithPrincipal(r.Context(), principalForUser(tenantID, u))
	op, err := svc.ApproveAndApply(ctx, planID, req.PlanHash, opts)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	receipt := toAPIReceipt(op, len(req.ExcludedIndices))
	respStatus := changes.PlanStatusApplied
	var errMsg *string
	if op.Status == changes.OperationFailed {
		respStatus = changes.PlanStatusFailed
		if op.Error != nil && op.Error.Message != "" {
			msg := op.Error.Message
			errMsg = &msg
		}
	}

	var updatedPlan *apiPlan
	if p, perr := svc.ReviewPlan(ctx, planID); perr == nil {
		mapped := c.toAPIPlan(ctx, p, &op)
		updatedPlan = &mapped
	}

	planEventPayload := map[string]any{
		"plan_id": planID,
		"status":  respStatus,
	}
	if updatedPlan != nil {
		planEventPayload["plan"] = updatedPlan
	}
	c.cfg.SSE.Publish(tenantID, services.EventPlanUpdated, planEventPayload)

	apiOp := toAPIOperation(op)
	c.cfg.SSE.Publish(tenantID, services.EventOperationApplied, map[string]any{
		"operation":    apiOp,
		"operation_id": op.ID,
		"plan_id":      planID,
	})

	writeJSON(w, http.StatusOK, apiApproveResponse{
		Status:      respStatus,
		OperationID: op.ID,
		Receipt:     receipt,
		Error:       errMsg,
	})
}

func (c *MCPController) handleRejectPlan(w http.ResponseWriter, r *http.Request) {
	tenantID, u, ok := c.authCaller(w, r, permissions.MCPApprovalsDecide)
	if !ok {
		return
	}
	svc, ok := c.changesService()
	if !ok {
		writeAPIError(w, http.StatusServiceUnavailable, "changes service unavailable", "unavailable")
		return
	}
	var req apiRejectRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	planID := strings.TrimSpace(mux.Vars(r)["id"])
	ctx := mcp.WithPrincipal(r.Context(), principalForUser(tenantID, u))
	plan, err := svc.Reject(ctx, planID, req.Note)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	mapped := c.toAPIPlan(ctx, plan, nil)
	c.cfg.SSE.Publish(tenantID, services.EventPlanUpdated, map[string]any{
		"plan":    mapped,
		"plan_id": plan.ID,
		"status":  plan.Status,
	})
	writeJSON(w, http.StatusOK, map[string]string{"status": plan.Status})
}

// --- Activity & Undo ---

func (c *MCPController) handleListActivity(w http.ResponseWriter, r *http.Request) {
	tenantID, u, ok := c.authCaller(w, r, permissions.MCPActivityRead, permissions.MCPActivityUndo)
	if !ok {
		return
	}
	ctx := mcp.WithPrincipal(r.Context(), principalForUser(tenantID, u))
	limit := parseIntQuery(r, "limit", 50, 200)

	operations := make([]apiOperation, 0)
	if svc, ok := c.changesService(); ok {
		list, err := svc.ListOperations(ctx, tenantID.String(), changes.OperationFilter{Limit: limit})
		if err != nil {
			writeServiceError(w, err)
			return
		}
		for _, op := range list {
			operations = append(operations, toAPIOperation(op))
		}
	}

	sessions := make([]MCPSession, 0)
	if c.cfg.Sessions != nil {
		list, err := c.cfg.Sessions.ListSessions(ctx, tenantID)
		if err == nil && list != nil {
			sessions = list
		}
	}

	writeJSON(w, http.StatusOK, apiActivityResponse{
		Operations: operations,
		Sessions:   sessions,
	})
}

func (c *MCPController) handleUndoOperation(w http.ResponseWriter, r *http.Request) {
	tenantID, u, ok := c.authCaller(w, r, permissions.MCPActivityUndo)
	if !ok {
		return
	}
	svc, ok := c.changesService()
	if !ok {
		writeAPIError(w, http.StatusServiceUnavailable, "changes service unavailable", "unavailable")
		return
	}
	opID := strings.TrimSpace(mux.Vars(r)["id"])
	ctx := mcp.WithPrincipal(r.Context(), principalForUser(tenantID, u))
	receipt, err := svc.Undo(ctx, opID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	c.cfg.SSE.Publish(tenantID, services.EventOperationUndone, map[string]any{
		"operation_id":      opID,
		"undo_operation_id": receipt.UndoOperationID,
	})
	writeJSON(w, http.StatusOK, apiUndoResponse{
		Status:          "undone",
		UndoOperationID: receipt.UndoOperationID,
	})
}

// --- Policies & Standing Grants ---

func (c *MCPController) handleListPolicies(w http.ResponseWriter, r *http.Request) {
	tenantID, u, ok := c.authCaller(w, r, permissions.MCPPoliciesManage)
	if !ok {
		return
	}
	svc, ok := c.changesService()
	if !ok {
		writeJSON(w, http.StatusOK, apiPoliciesResponse{
			Rules:    []apiPolicyRule{},
			Grants:   []apiStandingGrant{},
			Defaults: defaultAPIPolicyDefaults(),
		})
		return
	}
	ctx := mcp.WithPrincipal(r.Context(), principalForUser(tenantID, u))
	storedRules, err := svc.ListPolicyRules(ctx, tenantID.String())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	storedGrants, err := svc.ListPolicyGrants(ctx, tenantID.String(), true)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	defaults := defaultAPIPolicyDefaults()
	rules := make([]apiPolicyRule, 0, len(storedRules))
	for _, r := range storedRules {
		if r.ScopeType == policyDefaultsScopeType {
			var decoded apiPolicyDefaults
			if err := json.Unmarshal([]byte(r.Description), &decoded); err == nil && changes.ExecutionMode(decoded.Mode).Valid() {
				defaults = normalizePolicyDefaults(decoded)
			}
			continue
		}
		if r.ScopeID == policyDefaultModeScopeID {
			continue
		}
		rules = append(rules, toAPIPolicyRule(r))
	}

	grants := make([]apiStandingGrant, 0, len(storedGrants))
	for _, g := range storedGrants {
		grants = append(grants, toAPIStandingGrant(g))
	}

	writeJSON(w, http.StatusOK, apiPoliciesResponse{
		Rules:    rules,
		Grants:   grants,
		Defaults: defaults,
	})
}

func (c *MCPController) handleSavePolicy(w http.ResponseWriter, r *http.Request) {
	tenantID, u, ok := c.authCaller(w, r, permissions.MCPPoliciesManage)
	if !ok {
		return
	}
	svc, ok := c.changesService()
	if !ok {
		writeAPIError(w, http.StatusServiceUnavailable, "changes service unavailable", "unavailable")
		return
	}
	var req apiSavePolicyRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if (req.Rule == nil) == (req.Defaults == nil) {
		writeAPIError(w, http.StatusBadRequest, "provide exactly one of rule or defaults", "invalid_input")
		return
	}
	ctx := mcp.WithPrincipal(r.Context(), principalForUser(tenantID, u))

	if req.Rule != nil {
		priority := req.Rule.Priority
		if priority <= 0 {
			priority = 100
		}
		saved, err := svc.UpsertPolicyRule(ctx, changes.PolicyRule{
			TenantID:    tenantID.String(),
			ScopeType:   "tenant",
			Entity:      strings.TrimSpace(req.Rule.Entity),
			Op:          strings.TrimSpace(req.Rule.Op),
			Mode:        changes.ExecutionMode(strings.TrimSpace(req.Rule.Mode)),
			Expression:  strings.TrimSpace(req.Rule.Expression),
			Priority:    priority,
			Description: strings.TrimSpace(req.Rule.Description),
			Enabled:     true,
		})
		if err != nil {
			writeServiceError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"rule": toAPIPolicyRule(saved)})
		return
	}

	defaults := normalizePolicyDefaults(*req.Defaults)
	if !changes.ExecutionMode(defaults.Mode).Valid() {
		writeAPIError(w, http.StatusBadRequest, "mode must be one of auto, auto_guarded, draft, approve", "invalid_input")
		return
	}
	rawDefaults, err := json.Marshal(defaults)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "failed to encode defaults", "internal")
		return
	}
	defaultsID := uuid.NewSHA1(uuid.NameSpaceOID, []byte("mcp-policy-defaults:"+tenantID.String())).String()
	if _, err := svc.UpsertPolicyRule(ctx, changes.PolicyRule{
		ID:          defaultsID,
		TenantID:    tenantID.String(),
		ScopeType:   policyDefaultsScopeType,
		Entity:      "*",
		Op:          "*",
		Mode:        changes.ExecutionMode(defaults.Mode),
		Priority:    policyDefaultPriority + 1,
		Description: string(rawDefaults),
		Enabled:     false,
	}); err != nil {
		writeServiceError(w, err)
		return
	}

	modeRuleID := uuid.NewSHA1(uuid.NameSpaceOID, []byte("mcp-policy-default-mode:"+tenantID.String())).String()
	if _, err := svc.UpsertPolicyRule(ctx, changes.PolicyRule{
		ID:          modeRuleID,
		TenantID:    tenantID.String(),
		ScopeType:   "tenant",
		ScopeID:     policyDefaultModeScopeID,
		Entity:      "*",
		Op:          "*",
		Mode:        changes.ExecutionMode(defaults.Mode),
		Priority:    policyDefaultPriority,
		Description: "tenant default autonomy policy",
		Enabled:     changes.ExecutionMode(defaults.Mode) != changes.ModeAutoGuarded,
	}); err != nil {
		writeServiceError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"defaults": defaults})
}

func (c *MCPController) handleDeletePolicyRule(w http.ResponseWriter, r *http.Request) {
	tenantID, u, ok := c.authCaller(w, r, permissions.MCPPoliciesManage)
	if !ok {
		return
	}
	svc, ok := c.changesService()
	if !ok {
		writeAPIError(w, http.StatusServiceUnavailable, "changes service unavailable", "unavailable")
		return
	}
	ruleID := strings.TrimSpace(mux.Vars(r)["id"])
	ctx := mcp.WithPrincipal(r.Context(), principalForUser(tenantID, u))
	if err := svc.DeletePolicyRule(ctx, tenantID.String(), ruleID); err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (c *MCPController) handleRevokeGrant(w http.ResponseWriter, r *http.Request) {
	tenantID, u, ok := c.authCaller(w, r, permissions.MCPPoliciesManage)
	if !ok {
		return
	}
	svc, ok := c.changesService()
	if !ok {
		writeAPIError(w, http.StatusServiceUnavailable, "changes service unavailable", "unavailable")
		return
	}
	grantID := strings.TrimSpace(mux.Vars(r)["id"])
	ctx := mcp.WithPrincipal(r.Context(), principalForUser(tenantID, u))
	if err := svc.RevokePolicyGrant(ctx, tenantID.String(), grantID); err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

// --- Problems ---

func (c *MCPController) handleListProblems(w http.ResponseWriter, r *http.Request) {
	tenantID, _, ok := c.authCaller(w, r, permissions.MCPProblemsRead, permissions.MCPProblemsResolve)
	if !ok {
		return
	}
	if c.cfg.Problems == nil {
		writeJSON(w, http.StatusOK, apiProblemsResponse{Problems: []apiProblem{}})
		return
	}
	includeResolved := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("resolved")), "true")
	limit := parseIntQuery(r, "limit", 50, 200)
	list, err := c.cfg.Problems.List(r.Context(), tenantID, problems.ListFilter{
		IncludeResolved: includeResolved,
		Limit:           limit,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	out := make([]apiProblem, 0, len(list))
	for _, item := range list {
		out = append(out, toAPIProblem(item))
	}
	writeJSON(w, http.StatusOK, apiProblemsResponse{Problems: out})
}

func (c *MCPController) handleResolveProblem(w http.ResponseWriter, r *http.Request) {
	tenantID, _, ok := c.authCaller(w, r, permissions.MCPProblemsResolve)
	if !ok {
		return
	}
	if c.cfg.Problems == nil {
		writeAPIError(w, http.StatusServiceUnavailable, "problems journal unavailable", "unavailable")
		return
	}
	id, err := uuid.Parse(strings.TrimSpace(mux.Vars(r)["id"]))
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid problem id", "invalid_input")
		return
	}
	if err := c.cfg.Problems.Resolve(r.Context(), tenantID, id); err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "resolved"})
}

// --- SSE Events ---

func (c *MCPController) handleEvents(w http.ResponseWriter, r *http.Request) {
	tenantID, _, ok := c.authCaller(
		w, r,
		permissions.MCPTokensManage,
		permissions.MCPApprovalsRead,
		permissions.MCPApprovalsDecide,
		permissions.MCPActivityRead,
		permissions.MCPActivityUndo,
		permissions.MCPPoliciesManage,
		permissions.MCPProblemsRead,
		permissions.MCPProblemsResolve,
	)
	if !ok {
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeAPIError(w, http.StatusInternalServerError, "streaming unsupported", "internal")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	ch, unsub := c.cfg.SSE.Subscribe(tenantID)
	defer unsub()

	_, _ = fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()

	ticker := time.NewTicker(c.cfg.SSEHeartbeat)
	defer ticker.Stop()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, open := <-ch:
			if !open {
				return
			}
			_, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, ev.Data)
			if err != nil {
				return
			}
			flusher.Flush()
		case <-ticker.C:
			if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// --- Mapping helpers ---

func (c *MCPController) resolveResourceURL(r *http.Request) string {
	if u := strings.TrimSpace(c.cfg.ResourceURL); u != "" {
		return u
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	host := r.Host
	if host == "" {
		host = "localhost"
	}
	return scheme + "://" + host + "/mcp"
}

func toAPIOAuthClient(in services.ClientConnection) apiOAuthClient {
	scopes := in.Scopes
	if scopes == nil {
		scopes = []string{}
	}
	mode := string(in.AutonomyMode)
	if mode == "" {
		mode = string(changes.ModeAutoGuarded)
	}
	name := in.Name
	if name == "" {
		name = in.ClientID
	}
	return apiOAuthClient{
		ClientID:     in.ClientID,
		Name:         name,
		Scopes:       scopes,
		AutonomyMode: mode,
		Software:     strPtr(in.Software),
		ConnectedAt:  timePtr(in.ConnectedAt),
		ExpiresAt:    timePtr(in.ExpiresAt),
		LastUsedAt:   timePtr(in.LastUsedAt),
		LastIP:       strPtr(in.LastIP),
	}
}

func toAPITokenRecord(in services.TokenRecord) apiTokenRecord {
	scopes := in.Scopes
	if scopes == nil {
		scopes = []string{}
	}
	mode := string(in.AutonomyMode)
	if mode == "" {
		mode = string(changes.ModeAutoGuarded)
	}
	return apiTokenRecord{
		ID:           in.ID.String(),
		Name:         in.Name,
		Prefix:       strPtr(in.Prefix),
		Scopes:       scopes,
		AutonomyMode: mode,
		CreatedAt:    in.CreatedAt.UTC().Format(time.RFC3339),
		ExpiresAt:    timePtr(in.ExpiresAt),
		LastUsedAt:   timePtr(in.LastUsedAt),
		LastIP:       strPtr(in.LastIP),
	}
}

func (c *MCPController) toAPIPlan(ctx context.Context, p changes.Plan, op *changes.Operation) apiPlan {
	var presented *spec.PresentedPlan
	if c.cfg.Presenter != nil && len(p.Items) > 0 {
		specItems := make([]spec.PlanItem, 0, len(p.Items))
		for _, it := range p.Items {
			specItems = append(specItems, spec.PlanItem{
				Index:  it.Index,
				Entity: it.Entity,
				Op:     it.Op,
				ID:     it.ID,
				URL:    it.URL,
				Diff:   it.Diff,
			})
		}
		var warnings []string
		for _, w := range p.Warnings {
			warnings = append(warnings, w.Message)
		}
		pp := c.cfg.Presenter.Present(ctx, specItems, warnings, p.PolicyReasons)
		presented = &pp
	}

	fieldLabels := make(map[int]map[string]string)
	entityLabels := make(map[int]string)
	itemTitles := make(map[int]string)
	if presented != nil {
		for _, g := range presented.Groups {
			for _, row := range g.Rows {
				entityLabels[row.Index] = g.EntityLabel
				if g.Kind == "item" && g.Title != "" {
					itemTitles[row.Index] = g.Title
				}
				if len(row.Fields) > 0 {
					m := make(map[string]string, len(row.Fields))
					for _, f := range row.Fields {
						m[f.Field] = f.Label
					}
					fieldLabels[row.Index] = m
				}
			}
		}
	}

	items := make([]apiPlanChange, 0, len(p.Items))
	for _, it := range p.Items {
		diffs := make([]apiFieldChange, 0, len(it.Diff))
		labels := fieldLabels[it.Index]
		for _, d := range it.Diff {
			diffs = append(diffs, apiFieldChange{
				Field:  d.Field,
				Label:  labels[d.Field],
				Before: d.Before,
				After:  d.After,
			})
		}
		items = append(items, apiPlanChange{
			Index:       it.Index,
			Op:          it.Op,
			Entity:      it.Entity,
			ID:          strPtr(it.ID),
			Ref:         strPtr(it.Ref),
			URL:         strPtr(it.URL),
			Diff:        diffs,
			EntityLabel: entityLabels[it.Index],
			Title:       strPtr(itemTitles[it.Index]),
		})
	}

	title := strings.TrimSpace(p.Reason)
	var summary string
	if presented != nil && presented.Summary != "" {
		summary = presented.Summary
		if title == "" {
			title = presented.Summary
		}
	}

	status := p.Status
	if op != nil && op.UndoneAt != nil {
		status = "undone"
	}
	var receipt *apiReceipt
	var opErr *string
	if op != nil {
		receipt = toAPIReceipt(*op, len(p.ExcludedIndices))
		if op.Error != nil && op.Error.Message != "" {
			msg := op.Error.Message
			opErr = &msg
		}
	}

	exp := p.ExpiresAt.UTC().Format(time.RFC3339)
	out := apiPlan{
		ID:              p.ID,
		Status:          status,
		Title:           strPtr(title),
		Summary:         strPtr(summary),
		ClientID:        strPtr(p.ClientID),
		ClientName:      strPtr(p.ClientID),
		CreatedAt:       p.CreatedAt.UTC().Format(time.RFC3339),
		ExpiresAt:       &exp,
		PlanHash:        p.Hash,
		PolicyReasons:   p.PolicyReasons,
		Items:           items,
		ExecutionMode:   strPtr(string(p.ExecutionMode)),
		ExcludedIndices: p.ExcludedIndices,
		OperationID:     strPtr(p.AppliedOperationID),
		Receipt:         receipt,
		RejectionNote:   strPtr(p.RejectionNote),
		RejectedBy:      strPtr(p.RejectedBy),
		RejectedAt:      timePtr(p.RejectedAt),
		Error:           opErr,
	}
	return out
}

func toAPIReceipt(op changes.Operation, skipped int) *apiReceipt {
	if op.Receipt == nil {
		return nil
	}
	applied := len(op.Receipt.Items)
	links := make([]apiLink, 0)
	for _, it := range op.Receipt.Items {
		if it.URL == "" {
			continue
		}
		label := strings.TrimSpace(it.Entity + " " + it.ID)
		if label == "" {
			label = it.URL
		}
		links = append(links, apiLink{Label: label, Href: it.URL})
	}
	r := &apiReceipt{
		OperationID: op.ID,
		Applied:     &applied,
		Links:       links,
	}
	if skipped > 0 {
		r.Skipped = &skipped
	}
	return r
}

func toAPIOperation(op changes.Operation) apiOperation {
	status := "applied"
	switch {
	case op.UndoneAt != nil:
		status = "undone"
	case op.Status == changes.OperationFailed:
		status = "failed"
	}
	summary := strings.TrimSpace(op.Reason)
	if summary == "" {
		if op.Receipt != nil && len(op.Receipt.Items) > 0 {
			summary = fmt.Sprintf("Applied %d changes", len(op.Receipt.Items))
		} else {
			summary = "Applied changes"
		}
	}
	byAgent := op.ClientID != ""
	undoable := op.Undoable && op.UndoneAt == nil && op.Status == changes.OperationSucceeded

	var links []apiLink
	if op.Receipt != nil {
		for _, it := range op.Receipt.Items {
			if it.URL == "" {
				continue
			}
			label := strings.TrimSpace(it.Entity + " " + it.ID)
			if label == "" {
				label = it.URL
			}
			links = append(links, apiLink{Label: label, Href: it.URL})
		}
	}

	return apiOperation{
		ID:              op.ID,
		PlanID:          strPtr(op.PlanID),
		ClientID:        strPtr(op.ClientID),
		ClientName:      strPtr(op.ClientID),
		ByAgent:         &byAgent,
		Actor:           strPtr(op.Subject),
		Summary:         summary,
		Status:          status,
		CreatedAt:       op.CreatedAt.UTC().Format(time.RFC3339),
		Links:           links,
		Undoable:        &undoable,
		UndoOperationID: strPtr(op.UndoOperationID),
	}
}

func toAPIPolicyRule(r changes.PolicyRule) apiPolicyRule {
	priority := r.Priority
	enabled := r.Enabled
	createdAt := r.CreatedAt.UTC().Format(time.RFC3339)
	return apiPolicyRule{
		ID:          r.ID,
		ScopeType:   strPtr(r.ScopeType),
		ScopeID:     strPtr(r.ScopeID),
		Entity:      strPtr(r.Entity),
		Op:          strPtr(r.Op),
		Mode:        string(r.Mode),
		Expression:  r.Expression,
		Priority:    &priority,
		Description: strPtr(r.Description),
		Enabled:     &enabled,
		CreatedBy:   strPtr(r.CreatedBy),
		CreatedAt:   &createdAt,
	}
}

func toAPIStandingGrant(g changes.PolicyGrant) apiStandingGrant {
	var maxBatch *int
	if g.MaxBatch > 0 {
		v := g.MaxBatch
		maxBatch = &v
	}
	return apiStandingGrant{
		ID:             g.ID,
		Subject:        strPtr(g.Subject),
		ClientID:       strPtr(g.ClientID),
		ClientName:     strPtr(g.ClientID),
		Entity:         strPtr(g.Entity),
		Op:             strPtr(g.Op),
		MaxAmountMinor: g.MaxAmountMinor,
		Currency:       strPtr(g.Currency),
		MaxBatch:       maxBatch,
		ExpiresAt:      timePtr(g.ExpiresAt),
		CreatedBy:      strPtr(g.CreatedBy),
		CreatedAt:      g.CreatedAt.UTC().Format(time.RFC3339),
	}
}

func toAPIProblem(p problems.Problem) apiProblem {
	var details any
	if len(p.Details) > 0 {
		var parsed any
		if err := json.Unmarshal(p.Details, &parsed); err == nil {
			details = parsed
		}
	}
	totalMS := p.TotalMS
	maxMS := p.MaxMS
	firstSeen := p.FirstSeenAt.UTC().Format(time.RFC3339)
	lastSeen := p.LastSeenAt.UTC().Format(time.RFC3339)
	recent := p.RecentCalls
	if recent == nil {
		recent = []problems.RecentCall{}
	}
	return apiProblem{
		ID:          p.ID.String(),
		Origin:      p.Origin,
		Kind:        strPtr(p.Kind),
		Method:      strPtr(p.Method),
		ErrorCode:   strPtr(p.ErrorCode),
		Summary:     p.Summary,
		Details:     details,
		ClientID:    strPtr(p.ClientID),
		ClientName:  strPtr(p.ClientID),
		RecentCalls: recent,
		Occurrences: p.Occurrences,
		TotalMS:     &totalMS,
		MaxMS:       &maxMS,
		FirstSeenAt: &firstSeen,
		LastSeenAt:  &lastSeen,
		ResolvedAt:  timePtr(p.ResolvedAt),
	}
}

func defaultAPIPolicyDefaults() apiPolicyDefaults {
	cfg := changes.DefaultAutoGuardedConfig()
	maxBatch := cfg.MaxBatchSize
	return apiPolicyDefaults{
		Mode:                     string(changes.ModeAutoGuarded),
		MaxBatchSize:             &maxBatch,
		MaxAmountMinorByCurrency: cfg.MaxAmountMinorByCurrency,
		ApprovalOps:              cfg.ApprovalOps,
		ApprovalCategories:       cfg.ApprovalCategories,
	}
}

func normalizePolicyDefaults(in apiPolicyDefaults) apiPolicyDefaults {
	if strings.TrimSpace(in.Mode) == "" {
		in.Mode = string(changes.ModeAutoGuarded)
	}
	if in.MaxAmountMinorByCurrency != nil {
		clean := make(map[string]int64, len(in.MaxAmountMinorByCurrency))
		for k, v := range in.MaxAmountMinorByCurrency {
			if kk := strings.ToUpper(strings.TrimSpace(k)); kk != "" {
				clean[kk] = v
			}
		}
		in.MaxAmountMinorByCurrency = clean
	}
	return in
}

func strPtr(s string) *string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return &s
}

func timePtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.UTC().Format(time.RFC3339)
	return &s
}

func parseIntQuery(r *http.Request, key string, defVal, maxVal int) int {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return defVal
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v <= 0 {
		return defVal
	}
	if v > maxVal {
		return maxVal
	}
	return v
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	if r.Body == nil {
		writeAPIError(w, http.StatusBadRequest, "request body is required", "invalid_input")
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := dec.Decode(dst); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid JSON payload", "invalid_input")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		http.Error(w, `{"error":"internal serialization error","code":"internal"}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func writeAPIError(w http.ResponseWriter, status int, message, code string) {
	payload := map[string]string{"error": message}
	if code != "" {
		payload["code"] = code
	}
	writeJSON(w, status, payload)
}

func writeServiceError(w http.ResponseWriter, err error) {
	var f *mcp.Failure
	if errors.As(err, &f) {
		switch f.Code {
		case mcp.CodeNotFound:
			writeAPIError(w, http.StatusNotFound, f.Message, string(f.Code))
		case mcp.CodeInvalidInput, mcp.CodeLimitExceeded:
			writeAPIError(w, http.StatusBadRequest, f.Message, string(f.Code))
		case mcp.CodeForbidden:
			writeAPIError(w, http.StatusForbidden, f.Message, string(f.Code))
		case mcp.CodeConflict, mcp.CodePlanExpired, mcp.CodePlanRejected, mcp.CodeUndoConflict, mcp.CodeBusy, mcp.CodeApprovalRequired:
			writeAPIError(w, http.StatusConflict, f.Message, string(f.Code))
		case mcp.CodeDependencyUnavailable:
			writeAPIError(w, http.StatusServiceUnavailable, f.Message, string(f.Code))
		default:
			writeAPIError(w, http.StatusInternalServerError, f.Message, string(f.Code))
		}
		return
	}

	switch serrors.CodeOf(err) {
	case serrors.NotFound:
		writeAPIError(w, http.StatusNotFound, err.Error(), "not_found")
	case serrors.Invalid:
		writeAPIError(w, http.StatusBadRequest, err.Error(), "invalid_input")
	case serrors.Unauthenticated:
		writeAPIError(w, http.StatusUnauthorized, err.Error(), "unauthenticated")
	case serrors.PermissionDenied:
		writeAPIError(w, http.StatusForbidden, err.Error(), "forbidden")
	case serrors.AlreadyExists, serrors.Conflict, serrors.FailedPrecondition:
		writeAPIError(w, http.StatusConflict, err.Error(), "conflict")
	case serrors.RateLimited:
		writeAPIError(w, http.StatusTooManyRequests, err.Error(), "rate_limited")
	case serrors.Unavailable, serrors.Timeout, serrors.Canceled:
		writeAPIError(w, http.StatusServiceUnavailable, err.Error(), "unavailable")
	case serrors.Unimplemented:
		writeAPIError(w, http.StatusNotImplemented, err.Error(), "unimplemented")
	case serrors.Internal:
		writeAPIError(w, http.StatusInternalServerError, err.Error(), "internal")
	default:
		writeAPIError(w, http.StatusInternalServerError, err.Error(), "internal")
	}
}
