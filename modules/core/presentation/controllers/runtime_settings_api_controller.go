package controllers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/iota-uz/go-i18n/v2/i18n"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/originguard"
	"github.com/iota-uz/iota-sdk/pkg/intl"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	"github.com/iota-uz/iota-sdk/pkg/runtimesettings"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	"github.com/iota-uz/iota-sdk/pkg/serrors/serrorhttp"
)

const (
	// DefaultRuntimeSettingsAPIBasePath is the canonical HTTP JSON API base path
	// consumed by the runtime settings Solid UI (#1555).
	DefaultRuntimeSettingsAPIBasePath = "/api/settings/runtime"

	maxRuntimeSettingBodyBytes = 64 << 10
)

// RuntimeSettingsAPIControllerOption configures RuntimeSettingsAPIController.
type RuntimeSettingsAPIControllerOption func(*RuntimeSettingsAPIController)

// WithRuntimeSettingsAPIBasePath overrides the default /api/settings/runtime base path.
func WithRuntimeSettingsAPIBasePath(basePath string) RuntimeSettingsAPIControllerOption {
	return func(c *RuntimeSettingsAPIController) {
		if trimmed := strings.TrimRight(strings.TrimSpace(basePath), "/"); trimmed != "" {
			c.basePath = trimmed
		}
	}
}

// WithRuntimeSettingsAPIOriginGuard sets a custom origin guard for unsafe
// HTTP methods. When omitted, only same-origin requests are accepted.
func WithRuntimeSettingsAPIOriginGuard(guard *originguard.Guard) RuntimeSettingsAPIControllerOption {
	return func(c *RuntimeSettingsAPIController) {
		c.originGuard = guard
	}
}

// RuntimeSettingsAPIController exposes the authenticated, tenant-scoped HTTP
// JSON API for listing, updating, resetting, and inspecting revision history
// of code-registered runtime settings.
type RuntimeSettingsAPIController struct {
	basePath    string
	store       runtimesettings.Store
	originGuard *originguard.Guard
}

// NewRuntimeSettingsAPIController creates the runtime settings JSON API controller.
func NewRuntimeSettingsAPIController(store runtimesettings.Store, opts ...RuntimeSettingsAPIControllerOption) application.Controller {
	c := &RuntimeSettingsAPIController{
		basePath: DefaultRuntimeSettingsAPIBasePath,
		store:    store,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	return c
}

func (c *RuntimeSettingsAPIController) Descriptor() application.ControllerDescriptor {
	return application.Descriptor(
		"core.runtime_settings.api",
		0,
		application.Route("", c.basePath, application.Authenticated()),
	)
}

func (c *RuntimeSettingsAPIController) Register(r *mux.Router) {
	router := r.PathPrefix(c.basePath).Subrouter()
	router.Use(
		c.originGuardMiddleware,
		middleware.Authorize(),
		middleware.RequireAuthorization(),
		middleware.ProvideUser(),
	)

	router.HandleFunc("", c.List).Methods(http.MethodGet)
	router.HandleFunc("/", c.List).Methods(http.MethodGet)
	router.HandleFunc("/{key}/history", c.History).Methods(http.MethodGet)
	router.HandleFunc("/{key}/reset", c.Reset).Methods(http.MethodPost)
	router.HandleFunc("/{key}", c.Get).Methods(http.MethodGet)
	router.HandleFunc("/{key}", c.Update).Methods(http.MethodPut, http.MethodPatch)
	router.HandleFunc("/{key}", c.Reset).Methods(http.MethodDelete)
}

func (c *RuntimeSettingsAPIController) originGuardMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := c.originGuard.Check(r); err != nil {
			c.writeError(r.Context(), w, serrors.New(serrors.PermissionDenied, "cross-site request refused").
				WithOp("controllers.RuntimeSettingsAPIController.OriginGuard").
				WithCause(err).
				WithReason(originguard.Code).
				WithPublic(serrors.Message{Text: "cross-site request refused"}))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RuntimeSettingOptionResponse represents one translated option for an enum setting.
type RuntimeSettingOptionResponse struct {
	Value    string `json:"value"`
	LabelKey string `json:"label_key,omitempty"`
	Label    string `json:"label"`
}

// RuntimeSettingGroupResponse summarizes a visible setting group.
type RuntimeSettingGroupResponse struct {
	Key             string `json:"key"`
	LabelKey        string `json:"label_key,omitempty"`
	Label           string `json:"label"`
	Order           int    `json:"order"`
	Count           int    `json:"count"`
	OverriddenCount int    `json:"overridden_count"`
}

// RuntimeSettingResponse is the wire representation of one runtime setting.
type RuntimeSettingResponse struct {
	Key            string                         `json:"key"`
	Group          string                         `json:"group"`
	GroupLabelKey  string                         `json:"group_label_key,omitempty"`
	GroupLabel     string                         `json:"group_label"`
	LabelKey       string                         `json:"label_key"`
	Label          string                         `json:"label"`
	DescriptionKey string                         `json:"description_key,omitempty"`
	Description    string                         `json:"description"`
	Unit           string                         `json:"unit,omitempty"`
	Type           runtimesettings.ValueType      `json:"type"`
	Options        []RuntimeSettingOptionResponse `json:"options,omitempty"`
	Value          any                            `json:"value"`
	DefaultValue   any                            `json:"default_value"`
	IsOverridden   bool                           `json:"is_overridden"`
	CanWrite       bool                           `json:"can_write"`
	RequireReason  bool                           `json:"require_reason"`
	Revision       int64                          `json:"revision"`
	UpdatedBy      *int64                         `json:"updated_by,omitempty"`
	UpdatedByName  string                         `json:"updated_by_name,omitempty"`
	UpdatedAt      *time.Time                     `json:"updated_at,omitempty"`
}

// RuntimeSettingsListResponse is the response envelope for GET /api/settings/runtime.
type RuntimeSettingsListResponse struct {
	Groups []RuntimeSettingGroupResponse `json:"groups"`
	Items  []RuntimeSettingResponse      `json:"items"`
}

// RuntimeSettingHistoryItemResponse is one audit entry in history responses.
type RuntimeSettingHistoryItemResponse struct {
	ID            int64                  `json:"id"`
	Key           string                 `json:"key"`
	Action        runtimesettings.Action `json:"action"`
	OldValue      any                    `json:"old_value"`
	NewValue      any                    `json:"new_value"`
	Reason        string                 `json:"reason"`
	ChangedBy     *int64                 `json:"changed_by,omitempty"`
	ChangedByName string                 `json:"changed_by_name"`
	ChangedAt     time.Time              `json:"changed_at"`
}

// RuntimeSettingHistoryResponse is the paginated response for GET /api/settings/runtime/{key}/history.
type RuntimeSettingHistoryResponse struct {
	Key     string                              `json:"key"`
	Items   []RuntimeSettingHistoryItemResponse `json:"items"`
	Total   int64                               `json:"total"`
	Limit   int                                 `json:"limit"`
	Offset  int                                 `json:"offset"`
	HasMore bool                                `json:"has_more"`
}

type updateRuntimeSettingRequest struct {
	Value    json.RawMessage `json:"value"`
	Reason   string          `json:"reason"`
	Revision *int64          `json:"revision"`
}

type resetRuntimeSettingRequest struct {
	Reason   string `json:"reason"`
	Revision *int64 `json:"revision"`
}

// List returns all registered settings visible to the caller, with optional
// group, overridden_only, and search (q) filters.
func (c *RuntimeSettingsAPIController) List(w http.ResponseWriter, r *http.Request) {
	const op serrors.Op = "controllers.RuntimeSettingsAPIController.List"
	ctx, u, ok := c.authenticatedContext(w, r, op)
	if !ok {
		return
	}

	resolved, err := c.store.List(ctx, runtimesettings.ListOptions{})
	if err != nil {
		c.writeError(ctx, w, err)
		return
	}

	groupFilter := strings.TrimSpace(r.URL.Query().Get("group"))
	searchQuery := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	overriddenOnly := parseBoolParam(r.URL.Query().Get("overridden_only"))

	groupMap := make(map[string]*RuntimeSettingGroupResponse)
	items := make([]RuntimeSettingResponse, 0)

	for _, entry := range resolved {
		if !entry.Definition.CanRead(u) {
			continue
		}
		dto := toRuntimeSettingResponse(ctx, entry, u)

		grp, exists := groupMap[dto.Group]
		if !exists {
			grp = &RuntimeSettingGroupResponse{
				Key:      dto.Group,
				LabelKey: dto.GroupLabelKey,
				Label:    dto.GroupLabel,
				Order:    entry.Definition.Group.Order,
			}
			groupMap[dto.Group] = grp
		}
		grp.Count++
		if dto.IsOverridden {
			grp.OverriddenCount++
		}

		if groupFilter != "" && dto.Group != groupFilter {
			continue
		}
		if overriddenOnly && !dto.IsOverridden {
			continue
		}
		if searchQuery != "" && !matchesSearch(dto, searchQuery) {
			continue
		}
		items = append(items, dto)
	}

	groups := make([]RuntimeSettingGroupResponse, 0, len(groupMap))
	for _, g := range groupMap {
		groups = append(groups, *g)
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].Order != groups[j].Order {
			return groups[i].Order < groups[j].Order
		}
		return groups[i].Key < groups[j].Key
	})

	writeRuntimeSettingsJSON(w, http.StatusOK, RuntimeSettingsListResponse{
		Groups: groups,
		Items:  items,
	})
}

// Get returns a single registered setting visible to the caller.
func (c *RuntimeSettingsAPIController) Get(w http.ResponseWriter, r *http.Request) {
	const op serrors.Op = "controllers.RuntimeSettingsAPIController.Get"
	ctx, u, ok := c.authenticatedContext(w, r, op)
	if !ok {
		return
	}
	key := mux.Vars(r)["key"]
	def, ok := c.lookupReadable(ctx, w, op, key, u)
	if !ok {
		return
	}

	resolved, err := c.store.Get(ctx, def.Key)
	if err != nil {
		c.writeError(ctx, w, err)
		return
	}
	writeRuntimeSettingsJSON(w, http.StatusOK, toRuntimeSettingResponse(ctx, resolved, u))
}

// Update saves a typed override for a registered setting.
func (c *RuntimeSettingsAPIController) Update(w http.ResponseWriter, r *http.Request) {
	const op serrors.Op = "controllers.RuntimeSettingsAPIController.Update"
	ctx, u, ok := c.authenticatedContext(w, r, op)
	if !ok {
		return
	}
	key := mux.Vars(r)["key"]
	def, ok := c.lookupWritable(ctx, w, op, key, u)
	if !ok {
		return
	}

	var req updateRuntimeSettingRequest
	if err := decodeStrictJSON(w, r.Body, &req, false); err != nil {
		c.writeError(ctx, w, serrors.New(serrors.Invalid, err.Error()).
			WithOp(op).
			WithReason("invalid_body").
			WithPublic(serrors.Message{Text: err.Error()}))
		return
	}

	if len(strings.TrimSpace(string(req.Value))) == 0 {
		msg := "value is required"
		c.writeError(ctx, w, serrors.New(serrors.Invalid, msg).
			WithOp(op).
			WithReason("invalid_value").
			WithPublic(serrors.Message{Text: msg}).
			WithFields(serrors.FieldViolation{
				Field:   "value",
				Reason:  "required",
				Message: serrors.Message{Text: msg},
			}))
		return
	}

	parsedValue, err := runtimesettings.ParseJSONValue(def, req.Value)
	if err != nil {
		c.writeError(ctx, w, serrors.New(serrors.Invalid, err.Error()).
			WithOp(op).
			WithCause(err).
			WithReason("invalid_value").
			WithPublic(serrors.Message{Text: err.Error()}).
			WithFields(serrors.FieldViolation{
				Field:   "value",
				Reason:  "invalid",
				Message: serrors.Message{Text: err.Error()},
			}))
		return
	}

	var writeOpts []runtimesettings.WriteOption
	if req.Revision != nil {
		writeOpts = append(writeOpts, runtimesettings.WithExpectedRevision(*req.Revision))
	}

	updated, err := c.store.Set(ctx, def.Key, parsedValue, req.Reason, writeOpts...)
	if err != nil {
		c.writeError(ctx, w, err)
		return
	}
	writeRuntimeSettingsJSON(w, http.StatusOK, toRuntimeSettingResponse(ctx, updated, u))
}

// Reset removes a setting override and reverts it to its code-defined default.
func (c *RuntimeSettingsAPIController) Reset(w http.ResponseWriter, r *http.Request) {
	const op serrors.Op = "controllers.RuntimeSettingsAPIController.Reset"
	ctx, u, ok := c.authenticatedContext(w, r, op)
	if !ok {
		return
	}
	key := mux.Vars(r)["key"]
	def, ok := c.lookupWritable(ctx, w, op, key, u)
	if !ok {
		return
	}

	var req resetRuntimeSettingRequest
	if err := decodeStrictJSON(w, r.Body, &req, true); err != nil {
		c.writeError(ctx, w, serrors.New(serrors.Invalid, err.Error()).
			WithOp(op).
			WithReason("invalid_body").
			WithPublic(serrors.Message{Text: err.Error()}))
		return
	}

	if strings.TrimSpace(req.Reason) == "" {
		req.Reason = r.URL.Query().Get("reason")
	}
	if req.Revision == nil {
		if revStr := strings.TrimSpace(r.URL.Query().Get("revision")); revStr != "" {
			rev, err := strconv.ParseInt(revStr, 10, 64)
			if err != nil || rev < 0 {
				msg := "revision must be a non-negative integer"
				c.writeError(ctx, w, serrors.New(serrors.Invalid, msg).
					WithOp(op).
					WithReason("invalid_revision").
					WithPublic(serrors.Message{Text: msg}))
				return
			}
			req.Revision = &rev
		}
	}

	var writeOpts []runtimesettings.WriteOption
	if req.Revision != nil {
		writeOpts = append(writeOpts, runtimesettings.WithExpectedRevision(*req.Revision))
	}

	reset, err := c.store.Reset(ctx, def.Key, req.Reason, writeOpts...)
	if err != nil {
		c.writeError(ctx, w, err)
		return
	}
	writeRuntimeSettingsJSON(w, http.StatusOK, toRuntimeSettingResponse(ctx, reset, u))
}

// History returns paginated audit history for a setting (newest first).
func (c *RuntimeSettingsAPIController) History(w http.ResponseWriter, r *http.Request) {
	const op serrors.Op = "controllers.RuntimeSettingsAPIController.History"
	ctx, u, ok := c.authenticatedContext(w, r, op)
	if !ok {
		return
	}
	key := mux.Vars(r)["key"]
	def, ok := c.lookupReadable(ctx, w, op, key, u)
	if !ok {
		return
	}

	limit, err := parseOptionalNonNegInt(r.URL.Query().Get("limit"))
	if err != nil {
		msg := "limit must be a non-negative integer"
		c.writeError(ctx, w, serrors.New(serrors.Invalid, msg).
			WithOp(op).
			WithPublic(serrors.Message{Text: msg}))
		return
	}
	offset, err := parseOptionalNonNegInt(r.URL.Query().Get("offset"))
	if err != nil {
		msg := "offset must be a non-negative integer"
		c.writeError(ctx, w, serrors.New(serrors.Invalid, msg).
			WithOp(op).
			WithPublic(serrors.Message{Text: msg}))
		return
	}

	page, err := c.store.History(ctx, def.Key, runtimesettings.HistoryOptions{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		c.writeError(ctx, w, err)
		return
	}

	items := make([]RuntimeSettingHistoryItemResponse, 0, len(page.Items))
	for _, entry := range page.Items {
		items = append(items, RuntimeSettingHistoryItemResponse{
			ID:            entry.ID,
			Key:           entry.Key,
			Action:        entry.Action,
			OldValue:      runtimesettings.JSONValue(def, entry.OldValue),
			NewValue:      runtimesettings.JSONValue(def, entry.NewValue),
			Reason:        entry.Reason,
			ChangedBy:     entry.ChangedBy,
			ChangedByName: entry.ChangedByName,
			ChangedAt:     entry.ChangedAt,
		})
	}

	writeRuntimeSettingsJSON(w, http.StatusOK, RuntimeSettingHistoryResponse{
		Key:     def.Key,
		Items:   items,
		Total:   page.Total,
		Limit:   page.Limit,
		Offset:  page.Offset,
		HasMore: page.HasMore,
	})
}

func (c *RuntimeSettingsAPIController) authenticatedContext(w http.ResponseWriter, r *http.Request, op serrors.Op) (context.Context, user.User, bool) {
	ctx := r.Context()
	if c.store == nil {
		c.writeError(ctx, w, serrors.New(serrors.Unavailable, "runtime settings store is not configured").WithOp(op))
		return nil, nil, false
	}
	u, err := composables.UseUser(ctx)
	if err != nil || u == nil {
		c.writeError(ctx, w, serrors.New(serrors.Unauthenticated, "authentication required").WithOp(op))
		return nil, nil, false
	}
	if _, err := composables.UseTenantID(ctx); err != nil {
		if u.TenantID() != uuid.Nil {
			ctx = composables.WithTenantID(ctx, u.TenantID())
		}
	}
	return ctx, u, true
}

func (c *RuntimeSettingsAPIController) lookupReadable(ctx context.Context, w http.ResponseWriter, op serrors.Op, key string, u user.User) (runtimesettings.Definition, bool) {
	def, ok := c.store.Registry().Get(key)
	if !ok {
		msg := fmt.Sprintf("runtime setting %q is not registered", key)
		c.writeError(ctx, w, serrors.New(serrors.NotFound, msg).
			WithOp(op).
			WithCause(runtimesettings.ErrKeyNotRegistered).
			WithPublic(serrors.Message{Text: msg}))
		return runtimesettings.Definition{}, false
	}
	if !def.CanRead(u) {
		msg := fmt.Sprintf("permission denied to view setting %q", def.Key)
		c.writeError(ctx, w, serrors.New(serrors.PermissionDenied, msg).
			WithOp(op).
			WithCause(runtimesettings.ErrPermissionDenied).
			WithPublic(serrors.Message{Text: msg}))
		return runtimesettings.Definition{}, false
	}
	return def, true
}

func (c *RuntimeSettingsAPIController) lookupWritable(ctx context.Context, w http.ResponseWriter, op serrors.Op, key string, u user.User) (runtimesettings.Definition, bool) {
	def, ok := c.lookupReadable(ctx, w, op, key, u)
	if !ok {
		return runtimesettings.Definition{}, false
	}
	if !def.CanWrite(u) {
		msg := fmt.Sprintf("permission denied to modify setting %q", def.Key)
		c.writeError(ctx, w, serrors.New(serrors.PermissionDenied, msg).
			WithOp(op).
			WithCause(runtimesettings.ErrPermissionDenied).
			WithPublic(serrors.Message{Text: msg}))
		return runtimesettings.Definition{}, false
	}
	return def, true
}

func (c *RuntimeSettingsAPIController) writeError(ctx context.Context, w http.ResponseWriter, err error) {
	var localizer *i18n.Localizer
	if l, ok := intl.UseLocalizer(ctx); ok {
		localizer = l
	}
	_ = serrorhttp.Write(w, err, localizer, serrorhttp.Profile{
		ContentType: "application/json",
		Headers:     http.Header{"Cache-Control": []string{"no-store"}},
	})
}

func toRuntimeSettingResponse(ctx context.Context, entry runtimesettings.ResolvedSetting, u user.User) RuntimeSettingResponse {
	def := entry.Definition
	groupLabelKey := def.Group.LabelKey
	groupLabel := def.Group.Key
	if groupLabelKey != "" {
		groupLabel = translateKey(ctx, groupLabelKey, def.Group.Key)
	}

	var options []RuntimeSettingOptionResponse
	if len(def.Options) > 0 {
		options = make([]RuntimeSettingOptionResponse, len(def.Options))
		for i, opt := range def.Options {
			label := opt.Value
			if opt.LabelKey != "" {
				label = translateKey(ctx, opt.LabelKey, opt.Value)
			}
			options[i] = RuntimeSettingOptionResponse{
				Value:    opt.Value,
				LabelKey: opt.LabelKey,
				Label:    label,
			}
		}
	}

	description := ""
	if def.DescriptionKey != "" {
		description = translateKey(ctx, def.DescriptionKey, def.DescriptionKey)
	}

	return RuntimeSettingResponse{
		Key:            def.Key,
		Group:          def.Group.Key,
		GroupLabelKey:  groupLabelKey,
		GroupLabel:     groupLabel,
		LabelKey:       def.LabelKey,
		Label:          translateKey(ctx, def.LabelKey, def.LabelKey),
		DescriptionKey: def.DescriptionKey,
		Description:    description,
		Unit:           def.Unit,
		Type:           def.Type,
		Options:        options,
		Value:          runtimesettings.JSONValue(def, entry.Value),
		DefaultValue:   runtimesettings.JSONValue(def, entry.DefaultValue),
		IsOverridden:   entry.IsOverridden,
		CanWrite:       def.CanWrite(u),
		RequireReason:  def.RequireReason,
		Revision:       entry.Revision,
		UpdatedBy:      entry.UpdatedBy,
		UpdatedByName:  entry.UpdatedByName,
		UpdatedAt:      entry.UpdatedAt,
	}
}

func translateKey(ctx context.Context, key, fallback string) string {
	if key == "" {
		return fallback
	}
	return intl.TWithDefault(ctx, key, fallback)
}

func matchesSearch(item RuntimeSettingResponse, query string) bool {
	return strings.Contains(strings.ToLower(item.Key), query) ||
		strings.Contains(strings.ToLower(item.Label), query) ||
		strings.Contains(strings.ToLower(item.Description), query) ||
		strings.Contains(strings.ToLower(item.Group), query) ||
		strings.Contains(strings.ToLower(item.GroupLabel), query)
}

func decodeStrictJSON(w http.ResponseWriter, body io.ReadCloser, dst any, allowEmpty bool) error {
	if body == nil {
		if allowEmpty {
			return nil
		}
		return errors.New("request body is required")
	}
	limited := http.MaxBytesReader(w, body, maxRuntimeSettingBodyBytes)
	dec := json.NewDecoder(limited)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) && allowEmpty {
			return nil
		}
		return fmt.Errorf("invalid JSON request body: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("unexpected trailing data in JSON request body")
	}
	return nil
}

func parseBoolParam(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes":
		return true
	default:
		return false
	}
}

func parseOptionalNonNegInt(raw string) (int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, nil
	}
	val, err := strconv.Atoi(trimmed)
	if err != nil || val < 0 {
		return 0, errors.New("invalid integer")
	}
	return val, nil
}

func writeRuntimeSettingsJSON(w http.ResponseWriter, status int, payload any) {
	body, err := json.Marshal(payload)
	if err != nil {
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
