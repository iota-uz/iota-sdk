// Package core provides this package.
package core

import (
	"context"
	"embed"
	"errors"
	"os"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/notification"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	twofactorentity "github.com/iota-uz/iota-sdk/modules/core/domain/entities/twofactor"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	"github.com/iota-uz/iota-sdk/modules/core/handlers"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/query"
	"github.com/iota-uz/iota-sdk/modules/core/interfaces/graph"
	"github.com/iota-uz/iota-sdk/modules/core/notifications"
	"github.com/iota-uz/iota-sdk/modules/core/notifications/webpush"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/assets"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/controllers"
	runtimesettingsui "github.com/iota-uz/iota-sdk/modules/core/presentation/runtimesettings"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/viewmodels"
	"github.com/iota-uz/iota-sdk/modules/core/resumableupload"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	coreservices2fa "github.com/iota-uz/iota-sdk/modules/core/services/twofactor"
	"github.com/iota-uz/iota-sdk/modules/core/validators"
	"github.com/iota-uz/iota-sdk/modules/logging/history"
	"github.com/iota-uz/iota-sdk/pkg/accessrequest"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/appconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/googleoauthconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/cookies"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/headers"
	httpsession "github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/session"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/meiliconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/smtpconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/twilioconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/twofactorconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/uploadsconfig"
	"github.com/iota-uz/iota-sdk/pkg/eventbus"
	"github.com/iota-uz/iota-sdk/pkg/health"
	"github.com/iota-uz/iota-sdk/pkg/rbac"
	"github.com/iota-uz/iota-sdk/pkg/runtimesettings"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	"github.com/iota-uz/iota-sdk/pkg/spotlight"
	pkgtwofactor "github.com/iota-uz/iota-sdk/pkg/twofactor"
	"github.com/iota-uz/iota-sdk/pkg/types"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sirupsen/logrus"
)

//go:generate go run github.com/99designs/gqlgen generate

//go:embed presentation/locales/*.json
var LocaleFiles embed.FS

type ModuleOptions struct {
	// ContactEligibility filters contacts in the account profile and two-factor flows.
	ContactEligibility coreservices2fa.ContactEligibility
	// TwoFactorMethods overrides the methods available for new enrollment.
	// Nil uses the configured defaults. An empty slice disables new enrollment.
	TwoFactorMethods coreservices2fa.EnrollmentMethods
	// TwoFactorOTPSender replaces the OTP sender for all enabled OTP channels.
	TwoFactorOTPSender pkgtwofactor.OTPSender

	// DisableNotificationWorker leaves durable jobs for a dedicated worker process.
	// It also keeps core's fallback outbox dispatcher stopped.
	DisableNotificationWorker bool
	// DisableOutboxDispatcher keeps core's fallback outbox dispatcher stopped,
	// for example in a process that leaves event delivery to a dedicated
	// worker. The fallback runs only in a composition where no component
	// serves the outbox (events.DispatcherOwner: pkg/extruntime/wiring or the
	// extension runtime); there this option has no effect.
	DisableOutboxDispatcher bool
	// NotificationChannels installs provider adapters for email, SMS and push.
	// In-app delivery is always available. Without an adapter its channel cannot
	// be selected on a rule.
	NotificationChannels []notifications.ChannelAdapter
	// NotificationWebPush enables browser push: it installs a Web Push (VAPID)
	// adapter on the push channel and the user-facing device registration API
	// under /notifications/push. Nil (the default) leaves both off. Build the
	// options from secrets, for example with webpush.FromEnv(os.LookupEnv).
	NotificationWebPush *webpush.Options
	// NotificationAddressResolver finds a recipient's email, phone or device.
	NotificationAddressResolver notifications.AddressResolver
	// NotificationContactResolvers maps an entity ID to the resolver that turns
	// a record of that entity into channel contacts, so a customer without an
	// ERP account can receive notices. More can be registered at runtime on
	// *notifications.ContactResolvers.
	NotificationContactResolvers map[string]notifications.ContactResolver
	// NotificationSubjectAccess decides whether a user recipient may see the
	// subject of a notice. Nil allows every user.
	NotificationSubjectAccess notifications.SubjectAccess
	// NotificationDeliveryPolicy is the business policy (consent, opt-out)
	// applied to record and address recipients. Nil allows every delivery.
	NotificationDeliveryPolicy notifications.DeliveryPolicy
	// NotificationEvents registers application-owned events in the settings catalog.
	NotificationEvents []notifications.Definition
	// NotificationRecipientGroups limits individually pickable notification
	// recipients to members of these groups. Empty means every active user.
	NotificationRecipientGroups []uuid.UUID
	PermissionSchema            *rbac.PermissionSchema
	UploadsAuthorizer           types.UploadsAuthorizer
	DefaultTenantID             uuid.UUID
	LoginControllerOptions      *controllers.LoginControllerOptions
	DashboardLinkPermissions    []permission.Permission
	SettingsLinkPermissions     []permission.Permission
	UserControllerOptions       []controllers.UserControllerOption
	// AuthServiceOptions are applied after the configured ones, for example
	// services.WithIPBindingMode overrides HTTP_SESSION_IPBINDING.
	AuthServiceOptions []services.AuthServiceOption
	// SkipAdminControllers suppresses registration of the admin-facing
	// controllers (dashboard, users, roles, groups, settings, sessions,
	// spotlight, websocket). Auth controllers (login, logout, two-factor,
	// account) and infrastructure controllers (health, upload) are still
	// registered. Use this for specialized binaries like superadmin that
	// provide their own admin UI.
	SkipAdminControllers bool

	// SkipDashboardController suppresses the finance dashboard controller only,
	// leaving the rest of the admin UI registered. Use it when the consumer
	// serves its own home page and does not build the Lens Solid assets the
	// dashboard renders, which it otherwise has to do just to start the server.
	// It cannot be combined with a component that replaces "core.dashboard"
	// (superadmin does): the replacement would have nothing to replace.
	SkipDashboardController bool

	// SkipAdminNavItems suppresses contribution of the built-in admin
	// navigation without affecting controller or spotlight registration.
	SkipAdminNavItems bool
}

func NewComponent(opts *ModuleOptions) composition.Component {
	if opts == nil {
		opts = &ModuleOptions{}
	}
	return &component{options: opts}
}

type component struct {
	options *ModuleOptions
}

func (c *component) Descriptor() composition.Descriptor {
	return composition.Descriptor{Name: "core"}
}

func (c *component) LocaleFS() []*embed.FS {
	return []*embed.FS{&LocaleFiles}
}

func (c *component) Build(builder *composition.Builder) error {
	const op serrors.Op = "core.component.Build"
	composition.AddHashFS(builder, assets.HashFS)
	contributeSubjectNames(builder)
	channelAdapters := slices.Clone(c.options.NotificationChannels)
	var webPush *webpush.Adapter
	if c.options.NotificationWebPush != nil {
		var err error
		if webPush, err = webpush.New(*c.options.NotificationWebPush); err != nil {
			return serrors.Wrap(op, err)
		}
		channelAdapters = append(channelAdapters, webPush)
	}
	if !c.options.SkipAdminControllers {
		composition.AddNavNodes(builder, AdministrationLink)
		if c.options.SkipAdminNavItems {
			composition.RemoveNavItemsByKey(builder, "core.dashboard", "core.administration")
		}
	}

	composition.ContributeSpotlightProviders(builder, func(container *composition.Container) ([]spotlight.SearchProvider, error) {
		pool, err := composition.Resolve[*pgxpool.Pool](container)
		if err != nil {
			return nil, err
		}
		return []spotlight.SearchProvider{newSpotlightProvider(pool)}, nil
	})

	// ----- Storage -----
	composition.ProvideFuncAs[upload.Storage](builder, persistence.NewUploadStorage)

	// ----- Repositories -----
	composition.ProvideFunc(builder, persistence.NewUploadRepository)
	composition.ProvideFunc(builder, persistence.NewUserRepository)
	composition.ProvideFunc(builder, persistence.NewNotificationRepository)
	composition.ProvideFunc(builder, persistence.NewNotificationRuleRepository)
	composition.ProvideFunc(builder, persistence.NewNotificationAudienceRepository)
	composition.ProvideFunc(builder, func() notifications.RecipientDirectory {
		return persistence.NewNotificationRecipientDirectory(c.options.NotificationRecipientGroups...)
	})
	composition.ProvideFunc(builder, persistence.NewNotificationDispatchRepository)
	composition.ProvideFunc(builder, persistence.NewNotificationCutoverRepository)
	composition.ProvideFunc(builder, persistence.NewRoleRepository)
	composition.ProvideFunc(builder, persistence.NewTenantRepository)
	composition.ProvideFunc(builder, persistence.NewPermissionRepository)
	composition.ProvideFunc(builder, persistence.NewSessionRepository)
	composition.ProvideFunc(builder, persistence.NewOTPRepository)
	composition.ProvideFunc(builder, persistence.NewRecoveryCodeRepository)
	composition.ProvideFunc(builder, persistence.NewGroupRepository)
	composition.ProvideFunc(builder, persistence.NewPrivilegeRepository)
	composition.ProvideFunc(builder, persistence.NewCurrencyRepository)
	composition.ProvideFunc(builder, persistence.NewDepartmentRepository)
	composition.ProvideFunc(builder, persistence.NewUserPositionRepository)
	composition.ProvideFunc(builder, query.NewPgUserQueryRepository)
	composition.ProvideFunc(builder, query.NewPgGroupQueryRepository)
	composition.ProvideFunc(builder, query.NewPgRoleQueryRepository)
	composition.ProvideFunc(builder, query.NewPgOrgQueryRepository)

	// ----- Services -----
	composition.ProvideFunc(builder, func() (*notifications.Catalog, error) {
		return newCoreNotificationCatalog(c.options.NotificationEvents)
	})
	composition.ProvideFunc(builder, services.NewNotificationRealtimeService)
	composition.ProvideFunc(builder, func(repo notification.Repository, realtime *services.NotificationRealtimeService) *services.NotificationService {
		return services.NewNotificationService(repo).WithRealtime(realtime)
	})
	composition.ProvideFunc(builder, func(service *services.NotificationService) services.NotificationDelivery { return service })
	composition.ProvideFunc(builder, persistence.NewNotificationDeliveryRepository)
	// The channel registry: the built-in channels with the configured provider
	// adapters, and the channels other components contribute (telegram).
	composition.Provide[*notifications.Registry](builder, func(container *composition.Container) (*notifications.Registry, error) {
		var external []notifications.ChannelAdapter
		for _, a := range channelAdapters {
			if a != nil && a.Channel().External() {
				external = append(external, a)
			}
		}
		registry, err := notifications.NewChannelRegistry(external...)
		if err != nil {
			return nil, err
		}
		conns, err := composition.Resolve[*services.NotificationChannelConnectionService](container)
		if err != nil {
			return nil, err
		}
		return registry.WithConnections(conns).WithSource(func() ([]notifications.ChannelContribution, error) {
			return composition.Contributions[notifications.ChannelContribution](container)
		}), nil
	})
	composition.ProvideFunc(builder, func(registry *notifications.Registry) notifications.ChannelRegistry { return registry })
	composition.ContributeHooks(builder, func(container *composition.Container) ([]composition.Hook, error) {
		registry, err := composition.Resolve[*notifications.Registry](container)
		if err != nil {
			return nil, err
		}
		// A channel contributed twice fails the start, not the first send.
		return []composition.Hook{{Name: "notification-channels", Start: func(context.Context) (composition.StopFn, error) {
			return nil, registry.Load()
		}}}, nil
	})
	composition.ProvideFunc(builder, func(registry *notifications.Registry) notifications.PreferenceRepository {
		return persistence.NewNotificationPreferenceRepository(persistence.WithOptInChannels(registry.OptInChannels))
	})
	composition.ProvideFunc(builder, persistence.NewNotificationChannelLinkRepository)
	composition.ProvideFunc(builder, persistence.NewNotificationLinkTokenRepository)
	composition.ProvideFunc(builder, persistence.NewNotificationChannelConnectionRepository)
	composition.Provide[*services.NotificationChannelConnectionService](builder, func(container *composition.Container) (*services.NotificationChannelConnectionService, error) {
		repo, err := composition.Resolve[notifications.ChannelConnectionRepository](container)
		if err != nil {
			return nil, err
		}
		links, err := composition.Resolve[notifications.ChannelLinkRepository](container)
		if err != nil {
			return nil, err
		}
		pool, err := composition.Resolve[*pgxpool.Pool](container)
		if err != nil {
			return nil, err
		}
		registry := func() notifications.ChannelRegistry {
			r, err := composition.Resolve[*notifications.Registry](container)
			if err != nil {
				return nil
			}
			return r
		}
		// The connector connections come from the automations module, when it is composed.
		connectors := func() notifications.ConnectorConnections {
			if !composition.Has[notifications.ConnectorConnections](container) {
				return nil
			}
			c, err := composition.Resolve[notifications.ConnectorConnections](container)
			if err != nil {
				return nil
			}
			return c
		}
		return services.NewNotificationChannelConnectionService(repo, links, registry, connectors).WithPool(pool), nil
	})
	composition.ProvideFunc(builder, func(svc *services.NotificationChannelConnectionService) notifications.ChannelConnections { return svc })
	composition.Provide[*services.NotificationChannelLinkService](builder, func(container *composition.Container) (*services.NotificationChannelLinkService, error) {
		conns, err := composition.Resolve[*services.NotificationChannelConnectionService](container)
		if err != nil {
			return nil, err
		}
		links, err := composition.Resolve[notifications.ChannelLinkRepository](container)
		if err != nil {
			return nil, err
		}
		tokens, err := composition.Resolve[notifications.LinkTokenRepository](container)
		if err != nil {
			return nil, err
		}
		pool, err := composition.Resolve[*pgxpool.Pool](container)
		if err != nil {
			return nil, err
		}
		registry := func() notifications.ChannelRegistry {
			r, err := composition.Resolve[*notifications.Registry](container)
			if err != nil {
				return nil
			}
			return r
		}
		return services.NewNotificationChannelLinkService(registry, conns, links, tokens).WithPool(pool), nil
	})
	composition.ProvideFunc(builder, func(svc *services.NotificationChannelLinkService) notifications.ChannelLinkService { return svc })
	composition.ProvideFunc(builder, persistence.NewNotificationNoticeRepository)
	composition.ProvideFunc(builder, persistence.NewNotificationPushDeviceRepository)
	composition.ProvideFunc(builder, notifications.NewContentRenderers)
	composition.ProvideFunc(builder, func() (*notifications.ContactResolvers, error) {
		registry := notifications.NewContactResolvers()
		for entity, resolver := range c.options.NotificationContactResolvers {
			if err := registry.Register(entity, resolver); err != nil {
				return nil, err
			}
		}
		return registry, nil
	})
	// The Go-configured policy is the first member of the composition; runtime
	// sources (extension packages) register more on *notifications.DeliveryPolicies.
	composition.ProvideFunc(builder, func() *notifications.DeliveryPolicies {
		return notifications.NewDeliveryPolicies(c.options.NotificationDeliveryPolicy)
	})
	// Subject access: the rule a module contributed for its entity (notifications.ContributeSubjectAccess),
	// else the application's NotificationSubjectAccess.
	composition.ProvideFunc(builder, func(container *composition.Container, notices notifications.NoticeRepository, renderers *notifications.ContentRenderers, contacts *notifications.ContactResolvers, devices notifications.PushDeviceRepository, policies *notifications.DeliveryPolicies) *services.NotificationPlatform {
		access := notifications.NewEntitySubjectAccess(container, c.options.NotificationSubjectAccess)
		return &services.NotificationPlatform{Notices: notices, Renderers: renderers, Contacts: contacts, Devices: devices, SubjectAccess: access, Policy: policies}
	})
	composition.ProvideFunc(builder, func(repo notifications.DeliveryRepository, prefs notifications.PreferenceRepository, platform *services.NotificationPlatform, logger *logrus.Logger, registry *notifications.Registry, links notifications.ChannelLinkRepository, conns *services.NotificationChannelConnectionService) *services.NotificationChannelService {
		return services.NewNotificationChannelService(repo, prefs, nil, c.options.NotificationAddressResolver, logger).
			WithPlatform(platform).WithRegistry(registry).WithLinks(links).WithConnections(conns)
	})
	composition.ProvideFunc(builder, func(catalog *notifications.Catalog, rules notifications.RuleRepository, users user.Repository, delivery services.NotificationDelivery, audience notifications.AudienceRepository, directory notifications.RecipientDirectory, channels *services.NotificationChannelService, platform *services.NotificationPlatform) *services.NotificationRoutingService {
		return services.NewNotificationRoutingService(catalog, rules, users, delivery, audience, directory).WithChannels(channels).WithPlatform(platform)
	})
	composition.ProvideFunc(builder, services.NewNotificationDispatchService)
	composition.ProvideFunc(builder, func(dispatch *services.NotificationDispatchService) notifications.AudienceSender {
		return dispatch
	})
	composition.ProvideFunc(builder, services.NewNotificationDispatchWorker)
	// Event-backed notification definitions (notifications.FromEvent) are
	// delivered from the outbox, in the transaction of the event's delivery.
	c.buildOutboxDelivery(builder)
	composition.ContributeMiddleware(builder, func(container *composition.Container) ([]mux.MiddlewareFunc, error) {
		service, err := composition.Resolve[*services.NotificationService](container)
		if err != nil {
			return nil, err
		}
		return []mux.MiddlewareFunc{services.WithNotificationSummary(service)}, nil
	})
	// The host enables access requests by providing an accessrequest.Handler.
	composition.ContributeMiddleware(builder, func(container *composition.Container) ([]mux.MiddlewareFunc, error) {
		if !composition.Has[accessrequest.Handler](container) {
			return nil, nil
		}
		handler, err := composition.Resolve[accessrequest.Handler](container)
		if err != nil {
			return nil, err
		}
		return []mux.MiddlewareFunc{accessrequest.Middleware(handler)}, nil
	})
	if !c.options.DisableNotificationWorker && (builder.Context().HasCapability(composition.CapabilityAPI) || builder.Context().HasCapability(composition.CapabilityWorker)) {
		composition.ContributeHooks(builder, func(container *composition.Container) ([]composition.Hook, error) {
			worker, err := composition.Resolve[*services.NotificationDispatchWorker](container)
			if err != nil {
				return nil, err
			}
			return []composition.Hook{{Name: "notification-dispatch", Start: worker.Start}}, nil
		})
	}
	// Business history stays off until the host installs the logging component, which replaces
	// these defaults with the persistent registry and the transactional writer.
	composition.ProvideDefault[*history.Registry](builder, history.NewRegistry())
	composition.ProvideDefault[history.Writer](builder, history.Disabled())
	history.ContributeDefinitions(builder, services.HistoryDefinitions()...)
	composition.ProvideFunc(builder, services.NewPrivilegeGrantPolicy)
	composition.ProvideFunc(builder, services.NewTenantService)
	composition.ProvideFunc(builder, services.NewConfiguredUploadService)
	composition.ProvideFunc(builder, resumableupload.NewRegistry)
	composition.ProvideFunc(builder, func(
		registry *resumableupload.Registry,
		uploadService *services.UploadService,
		uploadsCfg *uploadsconfig.Config,
		app application.Application,
		logger *logrus.Logger,
	) (*resumableupload.Service, error) {
		var pool *pgxpool.Pool
		if app != nil {
			pool = app.DB()
		}
		return resumableupload.NewService(registry, uploadService, uploadsCfg, pool, resumableupload.Options{
			Logger: logger,
		})
	})
	if builder.Context().HasCapability(composition.CapabilityAPI) {
		composition.ContributeHooks(builder, func(container *composition.Container) ([]composition.Hook, error) {
			tusSvc, err := composition.Resolve[*resumableupload.Service](container)
			if err != nil {
				return nil, err
			}
			return []composition.Hook{{
				Name: "resumable-upload-cleaner",
				Start: func(ctx context.Context) (composition.StopFn, error) {
					return tusSvc.StartCleaner(ctx), nil
				},
			}}, nil
		})
	}
	composition.ProvideFunc(builder, services.NewSessionService)
	composition.ProvideFunc(builder, newCoreUserService)
	composition.ProvideFunc(builder, newCoreBrowserSessionService)
	composition.ProvideFunc(builder, services.NewUserQueryService)
	composition.ProvideFunc(builder, services.NewGroupQueryService)
	composition.ProvideFunc(builder, services.NewRoleQueryService)
	composition.ProvideFunc(builder, services.NewExcelExportService)
	composition.ProvideFunc(builder, c.newCoreAuthService)
	composition.ProvideFunc(builder, c.coreEnrollmentMethods)
	composition.ProvideFunc(builder, c.newCoreAuthFlowService)
	composition.ProvideFunc(builder, c.newCoreSignIn)
	composition.ProvideFunc(builder, services.NewCurrencyService)
	composition.ProvideFunc(builder, services.NewRoleService)
	composition.ProvideFunc(builder, services.NewPermissionService)
	composition.ProvideFunc(builder, services.NewGroupService)
	composition.ProvideFunc(builder, services.NewDepartmentService)
	composition.ProvideFunc(builder, services.NewUserPositionService)
	composition.ProvideFunc(builder, services.NewOrgQueryService)
	composition.ProvideFunc(builder, services.NewTwoFactorManagement)
	composition.ProvideFunc(builder, c.newCoreTwoFactorService)

	// ----- Event handlers -----
	// Revoke active sessions whenever a user's password changes so that
	// leaked credentials stop being honoured after a reset.
	composition.ProvideFunc(builder, handlers.NewUserHandler)
	composition.ContributeEventHandlerFunc(builder, func(h *handlers.UserHandler) any {
		return h.OnPasswordUpdated
	})
	// Realtime websocket broadcasts for user CRUD events — one subscription
	// per event kind, torn down cleanly via the hook lifecycle.
	if builder.Context().HasCapability(composition.CapabilityAPI) {
		composition.Provide[*controllers.UserRealtimeUpdates](builder, func(container *composition.Container) (*controllers.UserRealtimeUpdates, error) {
			app, err := composition.Resolve[application.Application](container)
			if err != nil {
				return nil, err
			}
			logger, err := composition.Resolve[*logrus.Logger](container)
			if err != nil {
				return nil, err
			}
			policy, err := composition.Resolve[*services.PrivilegeGrantPolicy](container)
			if err != nil {
				return nil, err
			}
			// Realtime rows offer Edit only where the HTTP list does.
			updates := controllers.NewUserRealtimeUpdates(app, logger).WithManagePolicy(policy)
			// Realtime rows render the locked request controls of the HTTP list.
			if composition.Has[accessrequest.Handler](container) {
				handler, err := composition.Resolve[accessrequest.Handler](container)
				if err != nil {
					return nil, err
				}
				updates.WithAccessRequestHandler(handler)
			}
			return updates, nil
		})
		composition.ContributeEventHandlerFunc(builder, func(ru *controllers.UserRealtimeUpdates) any {
			return ru.OnUserCreated
		})
		composition.ContributeEventHandlerFunc(builder, func(ru *controllers.UserRealtimeUpdates) any {
			return ru.OnUserUpdated
		})
		composition.ContributeEventHandlerFunc(builder, func(ru *controllers.UserRealtimeUpdates) any {
			return ru.OnUserDeleted
		})
		composition.ProvideFunc(builder, controllers.NewGroupRealtimeUpdates)
		composition.ContributeEventHandlerFunc(builder, func(ru *controllers.GroupRealtimeUpdates) any {
			return ru.OnGroupCreated
		})
		composition.ContributeEventHandlerFunc(builder, func(ru *controllers.GroupRealtimeUpdates) any {
			return ru.OnGroupUpdated
		})
		composition.ContributeEventHandlerFunc(builder, func(ru *controllers.GroupRealtimeUpdates) any {
			return ru.OnGroupDeleted
		})
	}

	// ----- GraphQL schema -----
	composition.ContributeSchemas(builder, func(container *composition.Container) ([]application.GraphSchema, error) {
		app, err := composition.Resolve[application.Application](container)
		if err != nil {
			return nil, err
		}
		userSvc, err := composition.Resolve[*services.UserService](container)
		if err != nil {
			return nil, err
		}
		uploadSvc, err := composition.Resolve[*services.UploadService](container)
		if err != nil {
			return nil, err
		}
		authSvc, err := composition.Resolve[*services.AuthService](container)
		if err != nil {
			return nil, err
		}
		browserSessions, err := composition.Resolve[*services.BrowserSessionService](container)
		if err != nil {
			return nil, serrors.Wrap(op, err)
		}
		signIn, err := composition.Resolve[*graph.SignIn](container)
		if err != nil {
			return nil, serrors.Wrap(op, err)
		}
		httpCfg, err := composition.Resolve[*httpconfig.Config](container)
		if err != nil {
			return nil, err
		}
		cookiesCfg, err := composition.Resolve[*cookies.Config](container)
		if err != nil {
			return nil, err
		}
		appCfg, err := composition.Resolve[*appconfig.Config](container)
		if err != nil {
			return nil, err
		}
		return []application.GraphSchema{
			{
				Value: graph.NewExecutableSchema(graph.Config{
					Resolvers: graph.NewResolver(app, userSvc, uploadSvc, authSvc, browserSessions, httpCfg, cookiesCfg, appCfg, graph.WithSignIn(*signIn)),
				}),
				BasePath: "/",
			},
		}, nil
	})

	// ----- Runtime settings LISTEN/NOTIFY invalidation hook -----
	composition.ContributeHooks(builder, func(container *composition.Container) ([]composition.Hook, error) {
		if !composition.Has[*runtimesettings.PostgresStore](container) {
			return nil, nil
		}
		pgStore, err := composition.Resolve[*runtimesettings.PostgresStore](container)
		if err != nil {
			return nil, err
		}
		if pgStore == nil {
			return nil, nil
		}
		return []composition.Hook{{
			Name: "runtime-settings-listener",
			Start: func(ctx context.Context) (composition.StopFn, error) {
				return pgStore.Start(ctx)
			},
		}}, nil
	})

	// ----- Spotlight startup hook -----
	if builder.Context().HasCapability(composition.CapabilityAPI) {
		composition.ContributeHooks(builder, func(container *composition.Container) ([]composition.Hook, error) {
			service, err := composition.Resolve[spotlight.Service](container)
			if err != nil {
				return nil, err
			}
			meiliCfg, err := composition.Resolve[*meiliconfig.Config](container)
			if err != nil {
				return nil, err
			}
			return []composition.Hook{{
				Name: "spotlight",
				Start: func(ctx context.Context) (composition.StopFn, error) {
					if meiliCfg.URL != "" {
						if err := service.Readiness(ctx); err != nil {
							return nil, serrors.WrapContext(op, err, "spotlight preflight check")
						}
					}
					if err := service.Start(ctx); err != nil {
						return nil, serrors.WrapContext(op, err, "start spotlight service")
					}
					return service.Stop, nil
				},
			}}, nil
		})
	}

	// ----- HTTP controllers -----
	if builder.Context().HasCapability(composition.CapabilityAPI) {
		opts := c.options
		// The /settings/runtime page carries its own embedded bundle; without it (a broken build) the
		// API still serves and the hub has no card for a page that does not exist.
		var runtimeSettingsBundle *runtimesettingsui.Bundle
		if !opts.SkipAdminControllers {
			if bundle, err := runtimesettingsui.DefaultBundle(); err == nil {
				runtimeSettingsBundle = &bundle
			} else if logger := builder.Context().Logger(); logger != nil {
				logger.Warnf("core: the runtime settings page is not mounted: %v", err)
			}
		}
		composition.ContributeControllersFunc(builder, func(
			container *composition.Container,
			app application.Application,
			bus eventbus.EventBus,
			uploadService *services.UploadService,
			tusService *resumableupload.Service,
			sessionService *services.SessionService,
			userService *services.UserService,
			authService *services.AuthService,
			authFlowService *services.AuthFlowService,
			signIn *graph.SignIn,
			browserSessions *services.BrowserSessionService,
			tenantService *services.TenantService,
			groupService *services.GroupService,
			roleService *services.RoleService,
			twoFactorService *coreservices2fa.TwoFactorService,
			httpCfg *httpconfig.Config,
			cookiesCfg *cookies.Config,
			headersCfg *headers.Config,
			sessionCfg *httpsession.Config,
			appCfg *appconfig.Config,
			googleCfg *googleoauthconfig.Config,
			uploadsCfg *uploadsconfig.Config,
			logger *logrus.Logger,
		) ([]application.Controller, error) {
			// AI search holder is optional — downstream components (e.g. bichat)
			// register one via composition.ProvideFunc. Resolve it here so the
			// spotlight controller gets the wired service instead of a hard
			// nil. Swallow "not provided" so deployments without bichat keep
			// working; any other error must surface.
			aiHolder, err := composition.Resolve[*spotlight.AISearchServiceHolder](container)
			if err != nil && !composition.IsNotProvided(err) {
				return nil, err
			}
			login := controllers.NewLoginControllerWithBrowserSessions(authService, authFlowService, browserSessions, httpCfg, cookiesCfg, headersCfg, googleCfg, opts.LoginControllerOptions)
			if login, ok := login.(*controllers.LoginController); ok {
				login.SetPasswordAttemptLimit(signIn.AttemptLimit)
			}
			// Auth and infrastructure controllers — always registered.
			ctrls := []application.Controller{
				controllers.NewHealthController(app),
				login,
				controllers.NewTwoFactorSetupController(twoFactorService, sessionService, userService, httpCfg, sessionCfg, browserSessions),
				controllers.NewTwoFactorVerifyController(twoFactorService, sessionService, userService, httpCfg, sessionCfg, browserSessions),
				controllers.NewAccountControllerWithContactEligibility(app, userService, tenantService, uploadService, sessionService, cookiesCfg, opts.ContactEligibility),
				controllers.NewAccountNotificationsControllerWithContactEligibility(opts.ContactEligibility),
				controllers.NewLogoutController(httpCfg, browserSessions),
				controllers.NewOnboardingController(app, userService, uploadService, browserSessions),
				controllers.NewUploadController(uploadService, uploadsCfg, controllers.WithUploadsAuthorizer(opts.UploadsAuthorizer)),
				controllers.NewUploadTusController(tusService),
				controllers.NewAccessRequestController(),
			}
			if webPush != nil {
				ctrls = append(ctrls, controllers.NewNotificationPushController(webPush))
			}
			if opts.UploadsAuthorizer != nil || opts.DefaultTenantID != uuid.Nil {
				ctrls = append(ctrls, controllers.NewUploadAPIController(uploadService, uploadsCfg, uploadAPIControllerOpts(opts)...))
			}
			userControllerOpts := []controllers.UserControllerOption{
				controllers.WithUserControllerBasePath("/users"),
				controllers.WithUserControllerPermissionSchema(c.options.PermissionSchema),
			}
			userControllerOpts = append(userControllerOpts, c.options.UserControllerOptions...)

			// Admin UI controllers — skipped for specialized binaries
			// (e.g. superadmin) that provide their own admin interface.
			if !opts.SkipAdminControllers {
				ctrls = append(ctrls,
					controllers.NewNotificationController(),
					controllers.NewNotificationSettingsController(),
				)
				// The dashboard renders through the Lens Solid bundle, which a
				// consumer that serves its own home page may never build.
				if !opts.SkipDashboardController {
					ctrls = append(ctrls, controllers.NewDashboardControllerFromPool(app.DB(), opts.DashboardLinkPermissions))
				}
				ctrls = append(ctrls,
					// aiHolder may be nil when no downstream component registered
					// an AI search service; the controller is nil-safe and will
					// surface the feature as unavailable in that case.
					controllers.NewSpotlightController(app, aiHolder),
					controllers.NewUsersController(app, userControllerOpts...),
					controllers.NewRolesController(&controllers.RolesControllerOptions{
						BasePath:         "/roles",
						PermissionSchema: opts.PermissionSchema,
					}),
					controllers.NewGroupsController(app),
					controllers.NewDepartmentsController(app),
					controllers.NewPositionsController(app),
					controllers.NewWebSocketController(app),
					controllers.NewSettingsHubController(container),
					controllers.NewSettingsLogoController(tenantService, uploadService, opts.SettingsLinkPermissions),
					controllers.NewSessionController("/settings/sessions", cookiesCfg),
					buildSystemInfoController(container, app.DB(), appCfg),
				)
				if rtStore, err := composition.Resolve[runtimesettings.Store](container); err == nil && rtStore != nil {
					ctrls = append(ctrls, controllers.NewRuntimeSettingsAPIController(rtStore))
					if runtimeSettingsBundle != nil {
						page, err := runtimeSettingsPage(*runtimeSettingsBundle)
						if err != nil {
							return nil, err
						}
						ctrls = append(ctrls, page)
					}
				}
				// NewCrudShowcaseController returns nil in the `!dev` build so
				// we must nil-guard the append rather than splatting it into
				// the literal above.
				if ctrl := controllers.NewCrudShowcaseController(bus); ctrl != nil {
					ctrls = append(ctrls, ctrl)
				}
				if ctrl := controllers.NewShowcaseControllerFromPool(app.DB(), httpCfg, appCfg); ctrl != nil {
					ctrls = append(ctrls, ctrl)
				}
			}

			return ctrls, nil
		})
		if !opts.SkipAdminControllers {
			composition.AddSettings(builder, coreSettingsSections(coreUserBasePath(opts.UserControllerOptions), opts.SettingsLinkPermissions, runtimeSettingsBundle != nil)...)
		}
	}

	return nil
}

// newCoreAuthService adapts services.NewAuthService (which takes a variadic
// options slice) to a non-variadic constructor that the reflection injector
// can call. The injector refuses variadic constructors because silently
// dropping options is a footgun; call NewAuthService explicitly here and
// return the result.
//
// AuthServiceOptions come last so that an explicit option overrides the config.
func (c *component) newCoreAuthService(
	usersService *services.UserService,
	sessionService *services.SessionService,
	googleCfg *googleoauthconfig.Config,
	httpCfg *httpconfig.Config,
	cookiesCfg *cookies.Config,
	sessionCfg *httpsession.Config,
	appCfg *appconfig.Config,
	logger *logrus.Logger,
) *services.AuthService {
	var options []services.AuthServiceOption
	if sessionCfg.IPBinding != "" {
		options = append(options, services.WithIPBindingMode(services.IPBindingMode(sessionCfg.IPBinding)))
	}
	options = append(options, c.options.AuthServiceOptions...)
	return services.NewAuthService(usersService, sessionService, googleCfg, httpCfg, cookiesCfg, appCfg, logger, options...)
}

func newCoreBrowserSessionService(
	sessionService *services.SessionService,
	userRepo user.Repository,
	httpCfg *httpconfig.Config,
	cookiesCfg *cookies.Config,
	appCfg *appconfig.Config,
	authService *services.AuthService,
) *services.BrowserSessionService {
	browser := services.NewBrowserSessionService(sessionService, userRepo, cookiesCfg, appCfg)
	browser.SetSessionAddressValidator(authService)
	browser.SetSecureCookies(httpCfg.SecureCookies(appCfg))
	return browser
}

// newCoreUserService injects the validator constructor inline since the
// validator depends on user.Repository (no eventbus or session etc.).
func newCoreUserService(
	repo user.Repository,
	bus eventbus.EventBus,
	sessionService *services.SessionService,
	policy *services.PrivilegeGrantPolicy,
	historyWriter history.Writer,
) *services.UserService {
	return services.NewUserService(repo, validators.NewUserValidator(repo), bus, sessionService, policy, historyWriter)
}

func (c *component) newCoreAuthFlowService(
	auth *services.AuthService, sessions *services.SessionService,
	httpCfg *httpconfig.Config, cookieCfg *cookies.Config, appCfg *appconfig.Config,
	browser *services.BrowserSessionService, methods coreservices2fa.EnrollmentMethods,
) *services.AuthFlowService {
	flow := services.NewAuthFlowServiceWithBrowserSessions(auth, sessions, httpCfg, cookieCfg, appCfg, browser)
	flow.SetEnrollmentMethods(methods)
	flow.SetEnrollmentContactEligibility(c.options.ContactEligibility)
	return flow
}

// newCoreSignIn gives the GraphQL sign-in the rules of the login controller.
func (c *component) newCoreSignIn(flow *services.AuthFlowService, headersCfg *headers.Config) *graph.SignIn {
	signIn := &graph.SignIn{Flow: flow, AccessCheck: c.loginAccessCheck}
	if options := c.options.LoginControllerOptions; options != nil {
		signIn.AttemptLimit = options.PasswordAttemptLimit
	}
	if signIn.AttemptLimit == nil {
		signIn.AttemptLimit = controllers.DefaultPasswordAttemptLimit(headersCfg)
	}
	return signIn
}

// loginAccessCheck reads the option on every sign-in, as the login controller
// does: an application may set it after the container is built.
func (c *component) loginAccessCheck(ctx context.Context, u user.User) error {
	options := c.options.LoginControllerOptions
	if options == nil || options.LoginAccessCheck == nil {
		return nil
	}
	return options.LoginAccessCheck(ctx, u)
}

func (c *component) coreEnrollmentMethods(
	appCfg *appconfig.Config, cfg *twofactorconfig.Config,
	smtp *smtpconfig.Config, twilio *twilioconfig.Config, writer history.Writer,
) coreservices2fa.EnrollmentMethods {
	if writer == history.Disabled() {
		return coreservices2fa.EnrollmentMethods{}
	}
	if c.options.TwoFactorMethods != nil {
		return slices.Clone(c.options.TwoFactorMethods)
	}
	if appCfg.EnableTestEndpoints {
		return coreservices2fa.EnrollmentMethods{pkgtwofactor.MethodTOTP, pkgtwofactor.MethodSMS, pkgtwofactor.MethodEmail}
	}
	var methods coreservices2fa.EnrollmentMethods
	if !cfg.Enabled {
		return methods
	}
	if !appCfg.Env().IsDeployed() || cfg.EncryptionKey != "" {
		methods = append(methods, pkgtwofactor.MethodTOTP)
	}
	if appCfg.Env().IsDeployed() {
		if cfg.OTP.EnableEmail && smtp.Host != "" {
			methods = append(methods, pkgtwofactor.MethodEmail)
		}
		if cfg.OTP.EnableSMS && twilio.IsConfigured() {
			methods = append(methods, pkgtwofactor.MethodSMS)
		}
	}
	return methods
}

// newCoreTwoFactorService bootstraps the 2FA service from typed configs.
// All values flow through the DI graph; no calls to configuration.Use().
func (c *component) newCoreTwoFactorService(
	management coreservices2fa.Management,
	methods coreservices2fa.EnrollmentMethods,
	otpRepo twofactorentity.OTPRepository,
	recoveryCodeRepo twofactorentity.RecoveryCodeRepository,
	userRepo user.Repository,
	appCfg *appconfig.Config,
	twoFactorCfg *twofactorconfig.Config,
	smtpCfg *smtpconfig.Config,
	twilioCfg *twilioconfig.Config,
) (*coreservices2fa.TwoFactorService, error) {
	const op serrors.Op = "core.newCoreTwoFactorService"

	// os.Getenv for CI detection is explicitly allowed per the migration plan.
	isCI := os.Getenv("CI") == "true" || os.Getenv("GITHUB_ACTIONS") == "true"

	if appCfg.IsProduction() && appCfg.EnableTestEndpoints && !isCI {
		return nil, serrors.New(serrors.Invalid, "").WithOp(op).WithCause(errors.New("test endpoints cannot be enabled in production"))
	}
	if !appCfg.EnableTestEndpoints &&
		appCfg.IsProduction() &&
		(twoFactorCfg.Enabled || slices.Contains(methods, pkgtwofactor.MethodTOTP)) &&
		twoFactorCfg.EncryptionKey == "" {
		return nil, serrors.New(serrors.Invalid, "").WithOp(op).WithCause(errors.New("TOTP encryption key is required in production"))
	}

	var encryptor pkgtwofactor.SecretEncryptor
	switch {
	case appCfg.EnableTestEndpoints:
		encryptor = pkgtwofactor.NewNoopEncryptor()
	case twoFactorCfg.EncryptionKey != "":
		encryptor = pkgtwofactor.NewAESEncryptor(twoFactorCfg.EncryptionKey)
	default:
		encryptor = pkgtwofactor.NewNoopEncryptor()
	}

	var otpSender pkgtwofactor.OTPSender
	switch {
	case c.options.TwoFactorOTPSender != nil:
		otpSender = c.options.TwoFactorOTPSender
	case appCfg.EnableTestEndpoints:
		otpSender = pkgtwofactor.NewNoopSender()
	case appCfg.Env().IsDeployed():
		composite := pkgtwofactor.NewCompositeSender(nil)
		if twoFactorCfg.OTP.EnableEmail && smtpCfg.Host != "" {
			composite.Register(
				pkgtwofactor.ChannelEmail,
				coreservices2fa.NewEmailOTPSender(
					smtpCfg.Host,
					smtpCfg.Port,
					smtpCfg.Username,
					smtpCfg.Password,
					smtpCfg.From,
				),
			)
		}
		if twoFactorCfg.OTP.EnableSMS && twilioCfg.IsConfigured() {
			composite.Register(
				pkgtwofactor.ChannelSMS,
				coreservices2fa.NewSMSOTPSender(
					twilioCfg.AccountSID,
					twilioCfg.AuthToken,
					twilioCfg.PhoneNumber,
				),
			)
		}
		otpSender = composite
	default:
		otpSender = pkgtwofactor.NewNoopSender()
	}

	svc, err := coreservices2fa.NewTwoFactorService(
		otpRepo,
		recoveryCodeRepo,
		userRepo,
		coreservices2fa.WithManagement(management),
		coreservices2fa.WithMethods(methods...),
		coreservices2fa.WithContactEligibility(c.options.ContactEligibility),
		coreservices2fa.WithIssuer(twoFactorCfg.TOTPIssuer),
		coreservices2fa.WithOTPLength(twoFactorCfg.OTP.CodeLength),
		coreservices2fa.WithOTPExpiry(time.Duration(twoFactorCfg.OTP.TTLSeconds)*time.Second),
		coreservices2fa.WithOTPMaxAttempts(twoFactorCfg.OTP.MaxAttempts),
		coreservices2fa.WithSecretEncryptor(encryptor),
		coreservices2fa.WithOTPSender(otpSender),
	)
	if err != nil {
		return nil, serrors.WrapContext(op, err, "failed to create two-factor service")
	}
	return svc, nil
}

func uploadAPIControllerOpts(opts *ModuleOptions) []controllers.UploadAPIControllerOption {
	var result []controllers.UploadAPIControllerOption
	if opts.UploadsAuthorizer != nil {
		result = append(result, controllers.WithAPIUploadsAuthorizer(opts.UploadsAuthorizer))
	}
	if opts.DefaultTenantID != uuid.Nil {
		result = append(result, controllers.WithDefaultTenantID(opts.DefaultTenantID))
	}
	return result
}

// buildSystemInfoController wires the /system/info UI with a DefaultBuildViewModel
// that consumes the shared health.CapabilityRegistry. When the registry isn't
// resolvable (test harnesses building a minimal container) the controller still
// mounts but reports an empty Capabilities slice. CanAccess is left unset so any
// authenticated user can view — downstream binaries that want RBAC clamp-down
// override via a custom HealthUIControllerOptions, either by passing options via
// deps or by swapping in their own BuildViewModel.
func buildSystemInfoController(
	container *composition.Container,
	pool *pgxpool.Pool,
	appCfg *appconfig.Config,
) application.Controller {
	var capSvc health.CapabilityService
	if registry, err := composition.Resolve[health.CapabilityRegistry](container); err == nil && registry != nil {
		capSvc = health.NewCapabilityService(registry)
	}
	var rtStore runtimesettings.Store
	if store, err := composition.Resolve[runtimesettings.Store](container); err == nil && store != nil {
		rtStore = store
	}
	return controllers.NewHealthUIController(map[string]any{
		"options": &controllers.HealthUIControllerOptions{
			BuildViewModel: viewmodels.DefaultBuildViewModel(viewmodels.SystemInfoBuilderOptions{
				Pool:            pool,
				Capabilities:    capSvc,
				RuntimeSettings: rtStore,
				App:             appCfg,
			}),
		},
	})
}
