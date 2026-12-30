// Package controllers provides this package.
package controllers

import (
	"bytes"
	"context"
	"net/http"

	"github.com/a-h/templ"
	"github.com/gorilla/mux"
	"github.com/sirupsen/logrus"

	"github.com/iota-uz/iota-sdk/components/base"
	"github.com/iota-uz/iota-sdk/components/base/slot"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	corepermissions "github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/mappers"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/templates/pages/users"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/viewmodels"
	pkgaccess "github.com/iota-uz/iota-sdk/pkg/accessrequest"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/di"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	"github.com/iota-uz/iota-sdk/pkg/rbac"
)

// UserRealtimeUpdates broadcasts user CRUD events to authenticated websocket
// connections so that open user listings receive live row updates. It is
// wired via composition.ContributeEventHandlerFunc — one subscription per
// event kind — so teardown and tenant isolation stay consistent with the
// rest of the core event-handler stack. The per-controller Register/Subscribe
// dance that leaked subscribers on every router rebuild has been removed.
type UserRealtimeUpdates struct {
	app    application.Application
	logger *logrus.Logger
	access pkgaccess.Handler
	manage UserManagePolicy
}

// UserManagePolicy decides whether actor may manage target: the rule the
// HTTP users list applies to each row (services.PrivilegeGrantPolicy).
type UserManagePolicy interface {
	CanManageUser(actor user.User, target user.User) bool
}

// WithManagePolicy lets realtime rows apply, for each recipient, the rule
// the HTTP list applies before it offers Edit or Delete: a row of the
// recipient's own record, or of a user the recipient may not manage, offers
// neither the operation nor a request for it. Without a policy realtime rows
// offer neither for any user.
func (ru *UserRealtimeUpdates) WithManagePolicy(p UserManagePolicy) *UserRealtimeUpdates {
	ru.manage = p
	return ru
}

// rowFor is the view model of target as recipient may act on it, built per
// recipient so one recipient's answer never reaches another's row.
func (ru *UserRealtimeUpdates) rowFor(recipient user.User, target user.User) *viewmodels.User {
	row := mappers.UserToViewModel(target)
	canManage := ru.manage != nil && recipient != nil && ru.manage.CanManageUser(recipient, target)
	row.CanUpdate = row.CanUpdate && canManage
	row.CanDelete = row.CanDelete && canManage
	if explainer, ok := ru.manage.(UserDenialExplainer); ok && !canManage {
		row.EditDenial = userEditDenial(explainer.ExplainUserDenial(recipient, target))
	}
	return row
}

// WithAccessRequestHandler lets realtime rows render the same locked request
// controls as the HTTP list: each recipient's render gets h with its own
// per-recipient state cache. A nil h renders rows without them.
func (ru *UserRealtimeUpdates) WithAccessRequestHandler(h pkgaccess.Handler) *UserRealtimeUpdates {
	ru.access = h
	return ru
}

// recipientContext is connCtx (one recipient's context) with the host's
// access request Handler and a state cache of its own.
func (ru *UserRealtimeUpdates) recipientContext(connCtx context.Context) context.Context {
	return pkgaccess.WithHandler(connCtx, ru.access)
}

// NewUserRealtimeUpdates is the reflection-injector-friendly constructor.
func NewUserRealtimeUpdates(app application.Application, logger *logrus.Logger) *UserRealtimeUpdates {
	return &UserRealtimeUpdates{
		app:    app,
		logger: logger,
	}
}

// OnUserCreated renders the newly-created user as a table row and broadcasts
// it to every authenticated websocket client.
func (ru *UserRealtimeUpdates) OnUserCreated(event *user.CreatedEvent) {
	if err := ru.app.Websocket().ForEach(application.ChannelAuthenticated, func(connCtx context.Context, conn application.Connection) error {
		if !application.CanReceiveTenantUpdates(conn.User(), event.Result.TenantID(), corepermissions.UserRead) {
			return nil
		}
		component := users.UserCreatedEvent(ru.rowFor(conn.User(), event.Result), &base.TableRowProps{
			Attrs: templ.Attributes{},
		})
		var buf bytes.Buffer
		if err := component.Render(ru.recipientContext(connCtx), &buf); err != nil {
			ru.logger.WithError(err).Error("failed to render user created event for websocket")
			return nil // Continue processing other connections
		}
		if err := conn.SendMessage(buf.Bytes()); err != nil {
			ru.logger.WithError(err).Error("failed to send user created event to websocket connection")
			return nil // Continue processing other connections
		}
		return nil
	}); err != nil {
		ru.logger.WithError(err).Error("failed to broadcast user created event to websocket")
		return
	}
}

// OnUserDeleted broadcasts a row-deletion to every authenticated websocket
// client so that open user listings remove the row.
func (ru *UserRealtimeUpdates) OnUserDeleted(event *user.DeletedEvent) {
	component := users.UserRow(mappers.UserToViewModel(event.Result), &base.TableRowProps{
		Attrs: templ.Attributes{
			"hx-swap-oob": "delete",
		},
	})

	err := ru.app.Websocket().ForEach(application.ChannelAuthenticated, func(connCtx context.Context, conn application.Connection) error {
		if !application.CanReceiveTenantUpdates(conn.User(), event.Result.TenantID(), corepermissions.UserRead) {
			return nil
		}
		var buf bytes.Buffer
		if err := component.Render(connCtx, &buf); err != nil {
			ru.logger.WithError(err).Error("failed to render user deleted event for websocket")
			return nil // Continue processing other connections
		}
		if err := conn.SendMessage(buf.Bytes()); err != nil {
			ru.logger.WithError(err).Error("failed to send user deleted event to websocket connection")
			return nil // Continue processing other connections
		}
		return nil
	})
	if err != nil {
		ru.logger.WithError(err).Error("failed to broadcast user deleted event to websocket")
		return
	}
}

// OnUserUpdated broadcasts the updated user row to every authenticated
// websocket client so that open user listings reflect the change.
func (ru *UserRealtimeUpdates) OnUserUpdated(event *user.UpdatedEvent) {
	if err := ru.app.Websocket().ForEach(application.ChannelAuthenticated, func(connCtx context.Context, conn application.Connection) error {
		if !application.CanReceiveTenantUpdates(conn.User(), event.Result.TenantID(), corepermissions.UserRead) {
			return nil
		}
		component := users.UserRow(ru.rowFor(conn.User(), event.Result), &base.TableRowProps{
			Attrs: templ.Attributes{},
		})
		var buf bytes.Buffer
		if err := component.Render(ru.recipientContext(connCtx), &buf); err != nil {
			ru.logger.WithError(err).Error("failed to render user updated event for websocket")
			return nil // Continue processing other connections
		}
		if err := conn.SendMessage(buf.Bytes()); err != nil {
			ru.logger.WithError(err).Error("failed to send user updated event to websocket connection")
			return nil // Continue processing other connections
		}
		return nil
	}); err != nil {
		ru.logger.WithError(err).Error("failed to broadcast user updated event to websocket")
		return
	}
}

type SingleSlotFunc func(ctx context.Context, user user.User, slots slot.Manager)

type UsersController struct {
	basePath             string
	permissionSchema     *rbac.PermissionSchema
	configureSingleSlots SingleSlotFunc
}

type userControllerOptions struct {
	basePath             string
	permissionSchema     *rbac.PermissionSchema
	configureSingleSlots SingleSlotFunc
}

type UserControllerOption func(*userControllerOptions)

func WithUserControllerBasePath(basePath string) UserControllerOption {
	return func(uco *userControllerOptions) {
		uco.basePath = basePath
	}
}

func WithUserControllerPermissionSchema(schema *rbac.PermissionSchema) UserControllerOption {
	return func(uco *userControllerOptions) {
		uco.permissionSchema = schema
	}
}

func WithUserControllerConfigureSingleSlots(slotFunc SingleSlotFunc) UserControllerOption {
	return func(uco *userControllerOptions) {
		uco.configureSingleSlots = slotFunc
	}
}

// UserControllerBasePath returns the base path the options mount the users
// controller at.
func UserControllerBasePath(opts ...UserControllerOption) string {
	o := &userControllerOptions{}
	for _, opt := range opts {
		opt(o)
	}
	return o.basePath
}

func NewUsersController(
	_ application.Application,
	opts ...UserControllerOption,
) application.Controller {
	o := &userControllerOptions{}
	for _, opt := range opts {
		opt(o)
	}
	if o.permissionSchema == nil {
		panic("UsersController requires PermissionSchema in options")
	}
	if o.basePath == "" {
		panic("UsersController requires explicit BasePath in options")
	}

	return &UsersController{
		basePath:             o.basePath,
		permissionSchema:     o.permissionSchema,
		configureSingleSlots: o.configureSingleSlots,
	}
}

func (c *UsersController) Descriptor() application.ControllerDescriptor {
	return application.Descriptor("core.user", 0, application.Route("", c.basePath, application.RequireAll(corepermissions.UserRead))).
		WithNav(application.NavNode{
			ID:       "core.users",
			Parent:   "core.administration",
			TitleKey: "NavigationLinks.Users",
			Path:     c.basePath,
			Order:    10,
			Actions: []application.NavAction{{
				ID:       "core.users.new",
				TitleKey: "Users.List.New",
				Path:     c.basePath + "/new",
			}},
		})
}

func (c *UsersController) Register(r *mux.Router) {
	router := r.PathPrefix(c.basePath).Subrouter()
	router.Use(
		middleware.Authorize(),
		middleware.RedirectNotAuthenticated(),
		middleware.ProvideUser(),
		middleware.ProvideDynamicLogo(),
		middleware.NavItems(),
		middleware.WithPageContext(),
	)
	router.HandleFunc("", di.H(c.Users)).Methods(http.MethodGet)
	router.HandleFunc("/new", di.H(c.GetNew)).Methods(http.MethodGet)
	router.HandleFunc("/{id:[0-9]+}", di.H(c.GetSingle)).Methods(http.MethodGet)
	router.HandleFunc("/{id:[0-9]+}/edit", di.H(c.GetEdit)).Methods(http.MethodGet)

	router.HandleFunc("", di.H(c.Create)).Methods(http.MethodPost)
	router.HandleFunc("/{id:[0-9]+}", di.H(c.Update)).Methods(http.MethodPost)
	router.HandleFunc("/{id:[0-9]+}", di.H(c.Delete)).Methods(http.MethodDelete)
	router.HandleFunc("/{id:[0-9]+}/block/drawer", di.H(c.GetBlockDrawer)).Methods(http.MethodGet)
	router.HandleFunc("/{id:[0-9]+}/block", di.H(c.BlockUser)).Methods(http.MethodPost)
	router.HandleFunc("/{id:[0-9]+}/unblock", di.H(c.UnblockUser)).Methods(http.MethodPost)
	router.HandleFunc("/{id:[0-9]+}/temporary-password", di.H(c.IssueTemporaryPassword)).Methods(http.MethodPost)
	router.HandleFunc("/{id:[0-9]+}/sessions", di.H(c.GetUserSessions)).Methods(http.MethodGet)
	router.HandleFunc("/{id:[0-9]+}/sessions/{token}", di.H(c.RevokeUserSession)).Methods(http.MethodDelete)
}

func (c *UsersController) resourcePermissionGroups(
	selected ...permission.Permission,
) []*viewmodels.ResourcePermissionGroup {
	return BuildResourcePermissionGroups(c.permissionSchema, selected...)
}

func (c *UsersController) grantableResourcePermissionGroups(
	ctx context.Context,
	selected ...permission.Permission,
) []*viewmodels.ResourcePermissionGroup {
	return BuildResourcePermissionGroups(grantablePermissionSchema(ctx, c.permissionSchema), selected...)
}
