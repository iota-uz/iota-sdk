// Package mcp provides the MCP control-plane module: personal & contractor token management,
// OAuth client connection management and instant revocation, live SSE fan-out, problem triage,
// change-plan approval/undo UI, and RBAC permissions.
package mcp

import (
	"context"
	"embed"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	coreservices "github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/modules/mcp/presentation"
	"github.com/iota-uz/iota-sdk/modules/mcp/presentation/controllers"
	"github.com/iota-uz/iota-sdk/modules/mcp/services"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	pkgmcp "github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/mcp/changes"
	"github.com/iota-uz/iota-sdk/pkg/mcp/mcpwiring"
	"github.com/iota-uz/iota-sdk/pkg/mcp/problems"
	"github.com/iota-uz/iota-sdk/pkg/mcp/rbacauth"
	"github.com/iota-uz/iota-sdk/pkg/mcp/spec"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	"github.com/iota-uz/iota-sdk/pkg/settings"
)

//go:embed presentation/locales/*.json
var localeFiles embed.FS

// Options configures the MCP control-plane composition component.
type Options struct {
	// BasePath is where pages and /api endpoints are mounted (default "/mcp-ui").
	BasePath string
	// RouteBase overrides the route-base attribute passed to <iota-mcp-app> (default BasePath).
	RouteBase string
	// ResourceURL is the canonical MCP endpoint URL shown in ConnectPanel.
	ResourceURL string
	// ServerName is the server name shown in CLI connect commands (default "iota").
	ServerName string
	// OAuthDCREnabled reports whether OAuth 2.1 Dynamic Client Registration is active.
	OAuthDCREnabled bool
	// AvailableScopes overrides the selectable scopes in the Mint Token dialog.
	AvailableScopes []controllers.ScopeInfo
	// TrustedOrigins are extra origins accepted by originguard on mutating API calls.
	TrustedOrigins []string

	// Optional dependency overrides; nil values resolve from the container or use sensible defaults.
	UserLoader      rbacauth.UserLoader
	TokenStore      services.TokenStore
	ConnectionStore services.ConnectionStore
	SSEHub          *services.SSEHub
	Problems        *problems.Journal
	ProblemStore    problems.Store
	PolicyEngine    *changes.PolicyEngine
	Notifier        *changes.PlanNotifier
	ChangesService  *changes.Service
	ChangesStore    changes.Store
	Authorizer      pkgmcp.Authorizer
	ApprovalURL     func(planID string) string
	Presenter       *spec.PlanPresenter
	Sessions        controllers.SessionProvider
	Bundle          *presentation.Bundle
	Logger          *slog.Logger
}

// NewComponent creates the MCP control-plane composition component.
func NewComponent(opts Options) composition.Component {
	return &component{opts: opts}
}

type component struct {
	opts Options
}

func (c *component) Descriptor() composition.Descriptor {
	return composition.Descriptor{Name: "mcp"}
}

func (c *component) LocaleFS() []*embed.FS { return []*embed.FS{&localeFiles} }

func (c *component) Build(b *composition.Builder) error {
	const op serrors.Op = "mcp.Build"
	basePath := normalizeBasePath(c.opts.BasePath)
	log := c.opts.Logger
	if log == nil {
		log = slog.Default()
	}

	composition.ProvideDefault[*services.SSEHub](b, func(*composition.Container) (*services.SSEHub, error) {
		if c.opts.SSEHub != nil {
			return c.opts.SSEHub, nil
		}
		return services.NewSSEHub(), nil
	})

	composition.ProvideDefault[*changes.PolicyEngine](b, func(*composition.Container) (*changes.PolicyEngine, error) {
		if c.opts.PolicyEngine != nil {
			return c.opts.PolicyEngine, nil
		}
		return changes.DefaultAutoGuardedPolicy(), nil
	})

	composition.ProvideDefault[*changes.PlanNotifier](b, func(*composition.Container) (*changes.PlanNotifier, error) {
		if c.opts.Notifier != nil {
			return c.opts.Notifier, nil
		}
		return changes.NewPlanNotifier(), nil
	})

	composition.ProvideDefault[*services.TokenService](b, func(container *composition.Container) (*services.TokenService, error) {
		store := c.opts.TokenStore
		if store == nil {
			if pool, ok := resolvePool(container); ok {
				store = services.NewPostgresTokenStore(pool)
			} else {
				store = services.NewMemoryTokenStore()
			}
		}
		loader := c.opts.UserLoader
		if loader == nil {
			loader = lazyUserLoader(container)
		}
		return services.NewTokenService(store, loader), nil
	})

	composition.ProvideDefault[*services.ConnectionService](b, func(container *composition.Container) (*services.ConnectionService, error) {
		store := c.opts.ConnectionStore
		if store == nil {
			if pool, ok := resolvePool(container); ok {
				store = services.NewPostgresConnectionStore(pool)
			} else {
				store = services.NewMemoryConnectionStore()
			}
		}
		return services.NewConnectionService(store), nil
	})

	composition.ProvideDefault[*problems.Journal](b, func(container *composition.Container) (*problems.Journal, error) {
		if c.opts.Problems != nil {
			return c.opts.Problems, nil
		}
		store := c.opts.ProblemStore
		if store == nil {
			if pool, ok := resolvePool(container); ok {
				store = problems.NewPostgresStore(pool)
			} else {
				store = problems.NewMemoryStore()
			}
		}
		return problems.NewJournal(store), nil
	})

	composition.ProvideDefault[*changes.Service](b, func(container *composition.Container) (*changes.Service, error) {
		if c.opts.ChangesService != nil {
			return c.opts.ChangesService, nil
		}
		if composition.Has[*mcpwiring.Changes](container) {
			holder, err := composition.Resolve[*mcpwiring.Changes](container)
			if err != nil {
				return nil, err
			}
			if svc, ok := holder.Service(); ok {
				return svc, nil
			}
		}
		store := c.opts.ChangesStore
		if store == nil {
			pool, ok := resolvePool(container)
			if !ok {
				return nil, nil //nolint:nilnil // optional when neither mcpwiring nor a DB pool is present
			}
			store = changes.NewPostgresStore(pool)
		}
		authz := c.opts.Authorizer
		if authz == nil {
			loader := c.opts.UserLoader
			if loader == nil {
				loader = lazyUserLoader(container)
			}
			authz = rbacauth.New(loader)
		}
		policyEngine, err := composition.Resolve[*changes.PolicyEngine](container)
		if err != nil {
			return nil, err
		}
		notifier, err := composition.Resolve[*changes.PlanNotifier](container)
		if err != nil {
			return nil, err
		}
		approvalURL := c.opts.ApprovalURL
		if approvalURL == nil {
			approvalURL = func(planID string) string { return basePath + "/plans/" + planID }
		}
		return changes.NewService(changes.Config{
			Store:        store,
			Authorizer:   authz,
			ApprovalURL:  approvalURL,
			PolicyEngine: policyEngine,
			Notifier:     notifier,
		})
	})

	// Ensure the problems journal flushes cleanly on shutdown if we created it.
	if c.opts.Problems == nil {
		composition.ContributeHooks(b, func(container *composition.Container) ([]composition.Hook, error) {
			return []composition.Hook{{
				Name: "mcp.problems",
				Start: func(context.Context) (composition.StopFn, error) {
					journal, err := composition.Resolve[*problems.Journal](container)
					if err != nil {
						return nil, err
					}
					return func(stopCtx context.Context) error {
						closeCtx, cancel := context.WithTimeout(stopCtx, 5*time.Second)
						defer cancel()
						return journal.Close(closeCtx)
					}, nil
				},
			}}, nil
		})
	}

	if !b.Context().HasCapability(composition.CapabilityAPI) {
		return nil
	}

	composition.ContributeControllersFunc(b, func(
		container *composition.Container,
		tokens *services.TokenService,
		conns *services.ConnectionService,
		sse *services.SSEHub,
		journal *problems.Journal,
	) ([]application.Controller, error) {
		presenter := c.opts.Presenter
		if presenter == nil && composition.Has[*spec.Catalog](container) {
			if cat, err := composition.Resolve[*spec.Catalog](container); err == nil && cat != nil {
				presenter = spec.NewPlanPresenter(spec.PresenterConfig{Catalog: cat})
			}
		}

		changesGetter := func() (*changes.Service, bool) {
			if c.opts.ChangesService != nil {
				return c.opts.ChangesService, true
			}
			if composition.Has[*mcpwiring.Changes](container) {
				if holder, err := composition.Resolve[*mcpwiring.Changes](container); err == nil {
					if svc, ok := holder.Service(); ok {
						return svc, true
					}
				}
			}
			if composition.Has[*changes.Service](container) {
				if svc, err := composition.Resolve[*changes.Service](container); err == nil && svc != nil {
					return svc, true
				}
			}
			return nil, false
		}

		ctrl, err := controllers.NewMCPController(controllers.Config{
			BasePath:        basePath,
			RouteBase:       strings.TrimSpace(c.opts.RouteBase),
			ResourceURL:     strings.TrimSpace(c.opts.ResourceURL),
			ServerName:      strings.TrimSpace(c.opts.ServerName),
			OAuthDCREnabled: c.opts.OAuthDCREnabled,
			AvailableScopes: c.opts.AvailableScopes,
			Tokens:          tokens,
			Connections:     conns,
			SSE:             sse,
			Changes:         changesGetter,
			Problems:        journal,
			Presenter:       presenter,
			Sessions:        c.opts.Sessions,
			Bundle:          c.opts.Bundle,
			TrustedOrigins:  c.opts.TrustedOrigins,
			Logger:          log,
		})
		if err != nil {
			return nil, serrors.Wrap(op, err)
		}
		return []application.Controller{ctrl}, nil
	})

	nodes := append([]application.NavNode{MCPNavNode}, NavNodes(basePath)...)
	composition.AddNavNodes(b, nodes...)
	composition.AddSettings(b, settings.OrganizationSection(SettingsPage(basePath)))
	return nil
}

func resolvePool(container *composition.Container) (*pgxpool.Pool, bool) {
	if !composition.Has[*pgxpool.Pool](container) {
		return nil, false
	}
	pool, err := composition.Resolve[*pgxpool.Pool](container)
	return pool, err == nil && pool != nil
}

func lazyUserLoader(container *composition.Container) rbacauth.UserLoader {
	return func(ctx context.Context, tenantID uuid.UUID, userID uint) (user.User, error) {
		if !composition.Has[*coreservices.UserService](container) {
			return nil, serrors.New(serrors.NotFound, "user service unavailable")
		}
		userSvc, err := composition.Resolve[*coreservices.UserService](container)
		if err != nil || userSvc == nil {
			return nil, serrors.New(serrors.NotFound, "user service unavailable")
		}
		return userSvc.GetByID(composables.WithTenantID(ctx, tenantID), userID)
	}
}
