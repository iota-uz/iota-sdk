// Package controllers serves the MCP control-plane HTML shell, embedded Solid bundle assets,
// and authenticated tenant-scoped JSON/SSE API.
package controllers

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	accesscomponents "github.com/iota-uz/iota-sdk/components/accessrequest"
	"github.com/iota-uz/iota-sdk/pkg/accessrequest"

	"github.com/a-h/templ"
	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/templates/layouts"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/templates/pages/error_pages"
	"github.com/iota-uz/iota-sdk/modules/mcp/permissions"
	"github.com/iota-uz/iota-sdk/modules/mcp/presentation"
	"github.com/iota-uz/iota-sdk/modules/mcp/presentation/templates"
	"github.com/iota-uz/iota-sdk/modules/mcp/services"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/originguard"
	"github.com/iota-uz/iota-sdk/pkg/intl"
	"github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/mcp/changes"
	"github.com/iota-uz/iota-sdk/pkg/mcp/problems"
	"github.com/iota-uz/iota-sdk/pkg/mcp/spec"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

const (
	// ControllerID uniquely identifies the MCP control-plane controller.
	ControllerID = "mcp.control_plane"
	// DefaultBasePath is the default URL prefix for MCP UI pages and /api endpoints.
	DefaultBasePath = "/mcp-ui"

	defaultSSEHeartbeat = 25 * time.Second
)

// ScopeInfo describes one selectable OAuth / token scope returned by GET /api/connections.
type ScopeInfo struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// MCPSession describes one active MCP session shown on the Activity screen.
type MCPSession struct {
	ID           string  `json:"id"`
	ClientName   *string `json:"client_name,omitempty"`
	TokenName    *string `json:"token_name,omitempty"`
	User         *string `json:"user,omitempty"`
	AutonomyMode *string `json:"autonomy_mode,omitempty"`
	LiveCalls    *int    `json:"live_calls,omitempty"`
	Calls        *int    `json:"calls,omitempty"`
	CreatedAt    string  `json:"created_at"`
	LastActiveAt *string `json:"last_active_at,omitempty"`
	ExpiresAt    *string `json:"expires_at,omitempty"`
}

// SessionProvider optionally supplies active MCP sessions for GET /api/activity.
type SessionProvider interface {
	ListSessions(ctx context.Context, tenantID uuid.UUID) ([]MCPSession, error)
}

// SessionProviderFunc adapts a function to SessionProvider.
type SessionProviderFunc func(ctx context.Context, tenantID uuid.UUID) ([]MCPSession, error)

func (f SessionProviderFunc) ListSessions(ctx context.Context, tenantID uuid.UUID) ([]MCPSession, error) {
	return f(ctx, tenantID)
}

// Config configures MCPController.
type Config struct {
	// BasePath is where pages and /api endpoints are mounted (default "/mcp-ui").
	BasePath string
	// RouteBase is passed to <iota-mcp-app route-base="..."> (default same as BasePath).
	RouteBase string
	// ResourceURL is the canonical MCP endpoint URL shown in ConnectPanel; when empty,
	// inferred from the request origin + "/mcp".
	ResourceURL string
	// ServerName is passed to <iota-mcp-app server-name="..."> (default "iota").
	ServerName string
	// OAuthDCREnabled reports whether OAuth 2.1 Dynamic Client Registration is active.
	OAuthDCREnabled bool
	// AvailableScopes are offered when minting personal/contractor tokens.
	AvailableScopes []ScopeInfo

	Tokens         *services.TokenService
	Connections    *services.ConnectionService
	SSE            *services.SSEHub
	ChangesService *changes.Service
	// Changes resolves *changes.Service lazily (e.g. from mcpwiring.Changes) when ChangesService is nil.
	Changes   func() (*changes.Service, bool)
	Problems  *problems.Journal
	Presenter *spec.PlanPresenter
	Sessions  SessionProvider

	// Bundle overrides the embedded Solid bundle (default presentation.DefaultBundle()).
	Bundle         *presentation.Bundle
	TrustedOrigins []string
	SSEHeartbeat   time.Duration
	Logger         *slog.Logger
	// SkipAuthMiddleware disables session cookie middleware so unit tests can inject
	// tenant and user directly into request contexts.
	SkipAuthMiddleware bool
}

// MCPController serves the MCP control-plane pages, embedded Solid assets, and JSON/SSE API.
type MCPController struct {
	cfg    Config
	bundle *presentation.Bundle
	guard  *originguard.Guard
	log    *slog.Logger
}

var _ application.Controller = (*MCPController)(nil)

// NewMCPController constructs the MCP control-plane controller.
func NewMCPController(cfg Config) (*MCPController, error) {
	const op serrors.Op = "mcp.controllers.NewMCPController"
	cfg.BasePath = normalizePath(cfg.BasePath, DefaultBasePath)
	if strings.TrimSpace(cfg.RouteBase) == "" {
		cfg.RouteBase = cfg.BasePath
	} else {
		cfg.RouteBase = normalizePath(cfg.RouteBase, cfg.BasePath)
	}
	if strings.TrimSpace(cfg.ServerName) == "" {
		cfg.ServerName = "iota"
	}
	if cfg.SSE == nil {
		cfg.SSE = services.NewSSEHub()
	}
	if cfg.SSEHeartbeat <= 0 {
		cfg.SSEHeartbeat = defaultSSEHeartbeat
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if len(cfg.AvailableScopes) == 0 {
		cfg.AvailableScopes = defaultAvailableScopes()
	}

	guard, err := originguard.New(cfg.TrustedOrigins...)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}

	bundle := cfg.Bundle
	if bundle == nil {
		if b, err := presentation.DefaultBundle(); err == nil {
			bundle = &b
		} else {
			cfg.Logger.Warn("mcp: embedded control-plane bundle unavailable", "error", err)
		}
	}

	return &MCPController{
		cfg:    cfg,
		bundle: bundle,
		guard:  guard,
		log:    cfg.Logger,
	}, nil
}

func defaultAvailableScopes() []ScopeInfo {
	return []ScopeInfo{
		{Name: "mcp:read", Description: "Read ERP records, schemas, and built-in reports"},
		{Name: "mcp:write", Description: "Prepare, apply, and undo guarded changes"},
		{Name: "mcp:admin", Description: "Manage MCP policies, approvals, and diagnostics"},
	}
}

func normalizePath(p, fallback string) string {
	p = strings.TrimRight(strings.TrimSpace(p), "/")
	if p == "" {
		return fallback
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return p
}

// Descriptor implements application.Controller.
func (c *MCPController) Descriptor() application.ControllerDescriptor {
	base := c.cfg.BasePath
	routes := []application.RouteSpec{
		application.Get(base, application.RequireAny(permissions.MCPManage, permissions.MCPTokensManage)),
		application.Get(base+"/connections", application.RequireAny(permissions.MCPManage, permissions.MCPTokensManage)),
		application.Get(base+"/approvals", application.RequireAny(permissions.MCPManage, permissions.MCPApprovalsRead, permissions.MCPApprovalsDecide)),
		application.Get(base+"/plans/{id}", application.RequireAny(permissions.MCPManage, permissions.MCPApprovalsRead, permissions.MCPApprovalsDecide)),
		application.Get(base+"/activity", application.RequireAny(permissions.MCPManage, permissions.MCPActivityRead, permissions.MCPActivityUndo)),
		application.Get(base+"/policies", application.RequireAny(permissions.MCPManage, permissions.MCPPoliciesManage)),
		application.Get(base+"/problems", application.RequireAny(permissions.MCPManage, permissions.MCPProblemsRead, permissions.MCPProblemsResolve)),
		application.Prefix(base+"/api", application.Authenticated()),
	}
	if c.bundle != nil && c.bundle.Handler != nil {
		routes = append(routes, application.Prefix(presentation.AssetsPath, application.Public()))
	}
	return application.Descriptor(ControllerID, 0, routes...)
}

// Register implements application.Controller.
func (c *MCPController) Register(r *mux.Router) {
	if c.bundle != nil && c.bundle.Handler != nil {
		r.PathPrefix(presentation.AssetsPath+"/").Methods(http.MethodGet, http.MethodHead).Handler(c.bundle.Handler)
	}

	page := r.NewRoute().Subrouter()
	if !c.cfg.SkipAuthMiddleware {
		page.Use(
			middleware.Authorize(),
			middleware.RedirectNotAuthenticated(),
			middleware.ProvideUser(),
			middleware.ProvideDynamicLogo(),
			middleware.WithPageContext(),
			middleware.NavItems(),
		)
	}

	base := c.cfg.BasePath
	page.Handle(base, c.requirePagePerm(c.pageHandler("connections"), permissions.MCPTokensManage)).Methods(http.MethodGet)
	page.Handle(base+"/", c.requirePagePerm(c.pageHandler("connections"), permissions.MCPTokensManage)).Methods(http.MethodGet)
	page.Handle(base+"/connections", c.requirePagePerm(c.pageHandler("connections"), permissions.MCPTokensManage)).Methods(http.MethodGet)
	page.Handle(base+"/approvals", c.requirePagePerm(c.pageHandler("approvals"), permissions.MCPApprovalsRead, permissions.MCPApprovalsDecide)).Methods(http.MethodGet)
	page.Handle(base+"/plans/{id}", c.requirePagePerm(c.planPageHandler(), permissions.MCPApprovalsRead, permissions.MCPApprovalsDecide)).Methods(http.MethodGet)
	page.Handle(base+"/activity", c.requirePagePerm(c.pageHandler("activity"), permissions.MCPActivityRead, permissions.MCPActivityUndo)).Methods(http.MethodGet)
	page.Handle(base+"/policies", c.requirePagePerm(c.pageHandler("policies"), permissions.MCPPoliciesManage)).Methods(http.MethodGet)
	page.Handle(base+"/problems", c.requirePagePerm(c.pageHandler("problems"), permissions.MCPProblemsRead, permissions.MCPProblemsResolve)).Methods(http.MethodGet)

	c.registerAPI(r)
}

func (c *MCPController) pageHandler(view string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c.renderPage(w, r, view, "")
	}
}

func (c *MCPController) planPageHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c.renderPage(w, r, "plan", mux.Vars(r)["id"])
	}
}

func (c *MCPController) renderPage(w http.ResponseWriter, r *http.Request, view, planID string) {
	ctx := r.Context()
	if c.bundle != nil {
		ctx = withBundleHead(ctx, *c.bundle)
	}
	title := pageTitle(ctx, view)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := templates.Page(templates.PageProps{
		Title:      title,
		View:       view,
		PlanID:     planID,
		BasePath:   c.cfg.BasePath,
		RouteBase:  c.cfg.RouteBase,
		ServerName: c.cfg.ServerName,
	}).Render(ctx, w); err != nil {
		c.log.ErrorContext(ctx, "mcp: render page failed", "view", view, "error", err)
		http.Error(w, "failed to render MCP page", http.StatusInternalServerError)
	}
}

func pageTitle(ctx context.Context, view string) string {
	switch view {
	case "connections":
		return intl.TWithDefault(ctx, "MCP.Meta.ConnectionsTitle", "AI & MCP Connections")
	case "approvals":
		return intl.TWithDefault(ctx, "MCP.Meta.ApprovalsTitle", "MCP Approvals")
	case "plan":
		return intl.TWithDefault(ctx, "MCP.Meta.PlanTitle", "Review Change Plan")
	case "activity":
		return intl.TWithDefault(ctx, "MCP.Meta.ActivityTitle", "MCP Activity")
	case "policies":
		return intl.TWithDefault(ctx, "MCP.Meta.PoliciesTitle", "MCP Policies")
	case "problems":
		return intl.TWithDefault(ctx, "MCP.Meta.ProblemsTitle", "MCP Problems")
	default:
		return intl.TWithDefault(ctx, "MCP.Meta.Title", "AI & MCP")
	}
}

func withBundleHead(ctx context.Context, bundle presentation.Bundle) context.Context {
	existing, _ := layouts.UseHead(ctx)
	if existing == nil {
		existing = templ.NopComponent
	}
	headTags := string(bundle.HeadTags())
	head := templ.ComponentFunc(func(c context.Context, w io.Writer) error {
		if err := existing.Render(c, w); err != nil {
			return err
		}
		_, err := io.WriteString(w, headTags)
		return err
	})
	return context.WithValue(ctx, constants.HeadKey, head)
}

func (c *MCPController) requirePagePerm(next http.Handler, perms ...permission.Permission) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		tenantID, terr := composables.UseTenantID(ctx)
		u, uerr := composables.UseUser(ctx)
		if terr != nil || tenantID == uuid.Nil || uerr != nil || u == nil {
			http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
			return
		}
		if u.TenantID() != uuid.Nil && u.TenantID() != tenantID {
			renderForbiddenPage(w, r)
			return
		}
		if !hasAnyPerm(u, perms...) {
			// The same alternative the sidebar and the route 403 offer.
			target, _ := accesscomponents.Denied(ctx, accesscomponents.ActionProps{Permissions: perms, Any: true})
			renderForbiddenPageFor(w, r, target)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func renderForbiddenPage(w http.ResponseWriter, r *http.Request) {
	renderForbiddenPageFor(w, r, accessrequest.Target{})
}

func renderForbiddenPageFor(w http.ResponseWriter, r *http.Request, target accessrequest.Target) {
	if err := error_pages.WriteForbidden(w, r, target); err != nil {
		_, _ = w.Write([]byte("<h1>403 Forbidden</h1>"))
	}
}

func hasAnyPerm(u user.User, perms ...permission.Permission) bool {
	if u == nil {
		return false
	}
	if u.Can(permissions.MCPManage) {
		return true
	}
	for _, p := range perms {
		if u.Can(p) {
			return true
		}
	}
	return false
}

func (c *MCPController) changesService() (*changes.Service, bool) {
	if c.cfg.ChangesService != nil {
		return c.cfg.ChangesService, true
	}
	if c.cfg.Changes != nil {
		return c.cfg.Changes()
	}
	return nil, false
}

func principalForUser(tenantID uuid.UUID, u user.User) mcp.Principal {
	return mcp.Principal{
		TenantID: tenantID,
		UserID:   u.ID(),
		Scopes:   mcp.AllScopes(),
		Locale:   string(u.UILanguage()),
		Channel:  "web",
	}
}
