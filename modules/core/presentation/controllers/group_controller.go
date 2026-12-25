// Package controllers provides this package.
package controllers

import (
	"bytes"
	"context"
	"net/http"
	"strconv"

	"github.com/a-h/templ"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/iota-uz/iota-sdk/components/base"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/group"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/role"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/query"
	"github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/controllers/dtos"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/mappers"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/templates/pages/groups"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/viewmodels"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/di"
	"github.com/iota-uz/iota-sdk/pkg/htmx"
	"github.com/iota-uz/iota-sdk/pkg/mapping"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	"github.com/iota-uz/iota-sdk/pkg/repo"
	"github.com/iota-uz/iota-sdk/pkg/serrors/serrorhttp"
	"github.com/iota-uz/iota-sdk/pkg/shared"
	"github.com/sirupsen/logrus"
)

type GroupRealtimeUpdates struct {
	app    application.Application
	logger *logrus.Logger
}

func NewGroupRealtimeUpdates(app application.Application, logger *logrus.Logger) *GroupRealtimeUpdates {
	return &GroupRealtimeUpdates{
		app:    app,
		logger: logger,
	}
}

func (ru *GroupRealtimeUpdates) OnGroupCreated(event *group.CreatedEvent) {
	updatedGroup := event.Group
	component := groups.GroupCreatedEvent(mappers.GroupToViewModel(updatedGroup), &base.TableRowProps{
		Attrs: templ.Attributes{},
	})

	if err := ru.app.Websocket().ForEach(application.ChannelAuthenticated, func(connCtx context.Context, conn application.Connection) error {
		if !application.CanReceiveTenantUpdates(conn.User(), event.Group.TenantID(), permissions.GroupRead) {
			return nil
		}
		var buf bytes.Buffer
		if err := component.Render(connCtx, &buf); err != nil {
			ru.logger.WithError(err).Error("failed to render group created event for websocket")
			return nil // Continue processing other connections
		}
		if err := conn.SendMessage(buf.Bytes()); err != nil {
			ru.logger.WithError(err).Error("failed to send group created event to websocket connection")
			return nil // Continue processing other connections
		}
		return nil
	}); err != nil {
		ru.logger.WithError(err).Error("failed to broadcast group created event to websocket")
		return
	}
}

func (ru *GroupRealtimeUpdates) OnGroupDeleted(event *group.DeletedEvent) {
	component := groups.GroupRow(mappers.GroupToViewModel(event.Group), &base.TableRowProps{
		Attrs: templ.Attributes{
			"hx-swap-oob": "delete",
		},
	})

	if err := ru.app.Websocket().ForEach(application.ChannelAuthenticated, func(connCtx context.Context, conn application.Connection) error {
		if !application.CanReceiveTenantUpdates(conn.User(), event.Group.TenantID(), permissions.GroupRead) {
			return nil
		}
		var buf bytes.Buffer
		if err := component.Render(connCtx, &buf); err != nil {
			ru.logger.WithError(err).Error("failed to render group deleted event for websocket")
			return nil // Continue processing other connections
		}
		if err := conn.SendMessage(buf.Bytes()); err != nil {
			ru.logger.WithError(err).Error("failed to send group deleted event to websocket connection")
			return nil // Continue processing other connections
		}
		return nil
	}); err != nil {
		ru.logger.WithError(err).Error("failed to broadcast group deleted event to websocket")
		return
	}
}

func (ru *GroupRealtimeUpdates) OnGroupUpdated(event *group.UpdatedEvent) {
	component := groups.GroupRow(mappers.GroupToViewModel(event.Group), &base.TableRowProps{
		Attrs: templ.Attributes{},
	})

	if err := ru.app.Websocket().ForEach(application.ChannelAuthenticated, func(connCtx context.Context, conn application.Connection) error {
		if !application.CanReceiveTenantUpdates(conn.User(), event.Group.TenantID(), permissions.GroupRead) {
			return nil
		}
		var buf bytes.Buffer
		if err := component.Render(connCtx, &buf); err != nil {
			ru.logger.WithError(err).Error("failed to render group updated event for websocket")
			return nil // Continue processing other connections
		}
		if err := conn.SendMessage(buf.Bytes()); err != nil {
			ru.logger.WithError(err).Error("failed to send group updated event to websocket connection")
			return nil // Continue processing other connections
		}
		return nil
	}); err != nil {
		ru.logger.WithError(err).Error("failed to broadcast group updated event to websocket")
		return
	}
}

type GroupsController struct {
	app      application.Application
	basePath string
}

func NewGroupsController(app application.Application) application.Controller {
	basePath := "/groups"

	controller := &GroupsController{
		app:      app,
		basePath: basePath,
	}

	return controller
}

func (c *GroupsController) Descriptor() application.ControllerDescriptor {
	return application.Descriptor("core.group", 0, application.Route("", c.basePath, application.RequireAll(permissions.GroupRead))).
		WithNav(application.NavNode{
			ID:       "core.groups",
			Parent:   "core.administration",
			TitleKey: "NavigationLinks.Groups",
			Path:     c.basePath,
			Order:    30,
		})
}

func (c *GroupsController) Register(r *mux.Router) {
	router := r.PathPrefix(c.basePath).Subrouter()
	router.Use(
		middleware.Authorize(),
		middleware.RedirectNotAuthenticated(),
		middleware.ProvideUser(),
		middleware.ProvideDynamicLogo(),
		middleware.NavItems(),
		middleware.WithPageContext(),
	)
	router.HandleFunc("", di.H(c.Groups)).Methods(http.MethodGet)
	router.HandleFunc("/new", di.H(c.GetNew)).Methods(http.MethodGet)
	router.HandleFunc("/{id:[a-f0-9-]+}", di.H(c.GetEdit)).Methods(http.MethodGet)

	router.HandleFunc("", di.H(c.Create)).Methods(http.MethodPost)
	router.HandleFunc("/{id:[a-f0-9-]+}", di.H(c.Update)).Methods(http.MethodPost)
	router.HandleFunc("/{id:[a-f0-9-]+}", di.H(c.Delete)).Methods(http.MethodDelete)
}

func (c *GroupsController) Groups(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
	groupQueryService *services.GroupQueryService,
	policy *services.PrivilegeGrantPolicy,
) {
	if err := composables.CanUser(r.Context(), permissions.GroupRead); err != nil {
		RenderForbiddenFor(w, r, permissions.GroupRead)
		return
	}
	params := composables.UsePaginated(r)
	search := r.URL.Query().Get("name")

	// Build query parameters
	findParams := &query.GroupFindParams{
		Limit:  params.Limit,
		Offset: params.Offset,
		Search: search,
		SortBy: query.SortBy{
			Fields: []repo.SortByField[query.Field]{
				{Field: query.GroupFieldCreatedAt, Ascending: false},
			},
		},
		Filters: []query.GroupFilter{},
	}

	if v := r.URL.Query().Get("CreatedAt.To"); v != "" {
		findParams.Filters = append(findParams.Filters, query.GroupFilter{
			Column: query.GroupFieldCreatedAt,
			Filter: repo.Lt(v),
		})
	}

	if v := r.URL.Query().Get("CreatedAt.From"); v != "" {
		findParams.Filters = append(findParams.Filters, query.GroupFilter{
			Column: query.GroupFieldCreatedAt,
			Filter: repo.Gt(v),
		})
	}

	// Use the appropriate method based on whether we're searching
	var groupViewModels []*viewmodels.Group
	var total int
	var err error

	if search != "" {
		groupViewModels, total, err = groupQueryService.SearchGroups(r.Context(), findParams)
	} else {
		groupViewModels, total, err = groupQueryService.FindGroups(r.Context(), findParams)
	}

	if err != nil {
		logger.Errorf("Error retrieving groups: %v", err)
		http.Error(w, "Error retrieving groups", http.StatusInternalServerError)
		return
	}

	actor, err := composables.UseUser(r.Context())
	if err != nil {
		logger.WithError(err).Error("Error retrieving current user")
		http.Error(w, "Error retrieving current user", http.StatusInternalServerError)
		return
	}
	tenantID, err := composables.UseTenantID(r.Context())
	if err != nil {
		logger.WithError(err).Error("Error retrieving tenant")
		http.Error(w, "Error retrieving tenant", http.StatusInternalServerError)
		return
	}
	groupIDs := make([]uuid.UUID, 0, len(groupViewModels))
	for _, groupViewModel := range groupViewModels {
		if groupID, parseErr := uuid.Parse(groupViewModel.ID); parseErr == nil {
			groupIDs = append(groupIDs, groupID)
		}
	}
	groupPermissions, permissionsErr := groupQueryService.FindGroupPermissionsByIDs(r.Context(), groupIDs)
	if permissionsErr != nil {
		logger.WithError(permissionsErr).Warn("failed to evaluate group management actions")
	}
	for _, groupViewModel := range groupViewModels {
		groupID, parseErr := uuid.Parse(groupViewModel.ID)
		if parseErr != nil || permissionsErr != nil {
			groupViewModel.CanUpdate = false
			groupViewModel.CanDelete = false
			continue
		}
		canManage := policy.CanManageGroupProjection(actor, tenantID, group.Type(groupViewModel.Type), groupPermissions[groupID])
		groupViewModel.CanUpdate = groupViewModel.CanUpdate && canManage
		groupViewModel.CanDelete = groupViewModel.CanDelete && canManage
	}

	isHxRequest := htmx.IsHxRequest(r)

	pageProps := &groups.IndexPageProps{
		Groups:  groupViewModels, // Already viewmodels from query service
		Page:    params.Page,
		PerPage: params.Limit,
		Search:  search,
		HasMore: total > params.Page*params.Limit,
	}

	if isHxRequest {
		if params.Page > 1 {
			templ.Handler(groups.GroupRows(pageProps), templ.WithStreaming()).ServeHTTP(w, r)
		} else {
			templ.Handler(groups.GroupsTable(pageProps), templ.WithStreaming()).ServeHTTP(w, r)
		}
	} else {
		templ.Handler(groups.Index(pageProps), templ.WithStreaming()).ServeHTTP(w, r)
	}
}

func (c *GroupsController) GetEdit(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
	groupQueryService *services.GroupQueryService,
	roleService *services.RoleService,
	groupService *services.GroupService,
	policy *services.PrivilegeGrantPolicy,
) {
	if err := composables.CanUser(r.Context(), permissions.GroupRead); err != nil {
		RenderForbiddenFor(w, r, permissions.GroupRead)
		return
	}
	idStr := mux.Vars(r)["id"]

	roles, err := roleService.GetAll(r.Context())
	if err != nil {
		logger.Errorf("Error retrieving roles: %v", err)
		http.Error(w, "Error retrieving roles", http.StatusInternalServerError)
		return
	}

	// For security, we should filter by tenant even in FindGroupByID
	// We can use FindGroups with an ID filter instead
	findParams := &query.GroupFindParams{
		Limit:  1,
		Offset: 0,
		Filters: []query.GroupFilter{
			{
				Column: query.GroupFieldID,
				Filter: repo.Eq(idStr),
			},
		},
	}

	foundGroups, _, err := groupQueryService.FindGroups(r.Context(), findParams)
	if err != nil {
		logger.Errorf("Error retrieving group: %v", err)
		http.Error(w, "Error retrieving group", http.StatusInternalServerError)
		return
	}

	if len(foundGroups) == 0 {
		logger.Errorf("Group not found or access denied: %s", idStr)
		http.Error(w, "Group not found", http.StatusNotFound)
		return
	}

	groupViewModel := foundGroups[0]
	groupID, err := uuid.Parse(idStr)
	if err != nil {
		http.Error(w, "Invalid group ID", http.StatusBadRequest)
		return
	}
	groupEntity, err := groupService.GetByID(r.Context(), groupID)
	if err != nil {
		logger.WithError(err).Error("Error retrieving group authorization state")
		http.Error(w, "Error retrieving group", http.StatusInternalServerError)
		return
	}
	actor, err := composables.UseUser(r.Context())
	if err != nil {
		logger.WithError(err).Error("Error retrieving current user")
		http.Error(w, "Error retrieving current user", http.StatusInternalServerError)
		return
	}
	canManage := policy.CanManageGroup(actor, groupEntity)
	groupViewModel.CanUpdate = groupViewModel.CanUpdate && canManage
	groupViewModel.CanDelete = groupViewModel.CanDelete && canManage

	props := &groups.EditFormProps{
		Group:  groupViewModel,
		Roles:  mapping.MapViewModels(grantableRoles(r.Context(), roles), mappers.RoleToViewModel),
		Errors: map[string]string{},
	}

	templ.Handler(groups.EditGroupDrawer(props), templ.WithStreaming()).ServeHTTP(w, r)
}

func (c *GroupsController) GetNew(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
	roleService *services.RoleService,
) {
	if err := composables.CanUser(r.Context(), permissions.GroupCreate); err != nil {
		RenderForbiddenFor(w, r, permissions.GroupCreate)
		return
	}
	roles, err := roleService.GetAll(r.Context())
	if err != nil {
		logger.Errorf("Error retrieving roles: %v", err)
		http.Error(w, "Error retrieving roles", http.StatusInternalServerError)
		return
	}

	props := &groups.CreateFormProps{
		Group:  &groups.GroupFormData{},
		Roles:  mapping.MapViewModels(grantableRoles(r.Context(), roles), mappers.RoleToViewModel),
		Errors: map[string]string{},
	}
	templ.Handler(groups.CreateForm(props), templ.WithStreaming()).ServeHTTP(w, r)
}

func (c *GroupsController) Create(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
	groupService *services.GroupService,
	roleService *services.RoleService,
) {
	if err := composables.CanUser(r.Context(), permissions.GroupCreate); err != nil {
		RenderForbiddenFor(w, r, permissions.GroupCreate)
		return
	}
	dto, err := composables.UseForm(&dtos.CreateGroupDTO{}, r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
		return
	}

	if errors, ok := dto.Ok(r.Context()); !ok {
		roles, err := roleService.GetAll(r.Context())
		if err != nil {
			logger.Errorf("Error retrieving roles: %v", err)
			http.Error(w, "Error retrieving roles", http.StatusInternalServerError)
			return
		}

		props := &groups.CreateFormProps{
			Group: &groups.GroupFormData{
				Name:        dto.Name,
				Description: dto.Description,
				RoleIDs:     dto.RoleIDs,
			},
			Roles:  mapping.MapViewModels(grantableRoles(r.Context(), roles), mappers.RoleToViewModel),
			Errors: errors,
		}
		templ.Handler(
			groups.CreateForm(props), templ.WithStreaming(),
		).ServeHTTP(w, r)
		return
	}

	groupEntity, err := dto.ToEntity()
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	// Get tenant from context and set it on the group
	tenantID, err := composables.UseTenantID(r.Context())
	if err != nil {
		logger.Errorf("Error getting tenant: %v", err)
		http.Error(w, "Error getting tenant", http.StatusInternalServerError)
		return
	}
	groupEntity = groupEntity.SetTenantID(tenantID)

	// Preserve every submitted ID so the service policy can reject an invalid
	// selection atomically instead of silently accepting a partial request.
	for _, roleIDStr := range dto.RoleIDs {
		roleID, err := strconv.ParseUint(roleIDStr, 10, 64)
		if err != nil {
			serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
			return
		}
		groupEntity = groupEntity.AssignRole(role.New("", role.WithID(uint(roleID))))
	}

	if _, err := groupService.Create(r.Context(), groupEntity); err != nil {
		if respondPrivilegeDenied(w, r, err) {
			return
		}
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	if htmx.IsHxRequest(r) {
		form := r.FormValue("form")
		if form == "drawer-form" {
			htmx.SetTrigger(w, "closeDrawer", `{"id": "new-group-drawer"}`)
		}
	}
	shared.Redirect(w, r, c.basePath)
}

func (c *GroupsController) Update(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
	groupService *services.GroupService,
	roleService *services.RoleService,
) {
	if err := composables.CanUser(r.Context(), permissions.GroupUpdate); err != nil {
		RenderForbiddenFor(w, r, permissions.GroupUpdate)
		return
	}
	idStr := mux.Vars(r)["id"]
	id, err := uuid.Parse(idStr)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	if err := r.ParseForm(); err != nil {
		http.Error(w, "Error parsing form", http.StatusBadRequest)
		return
	}

	dto, err := composables.UseForm(&dtos.UpdateGroupDTO{}, r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
		return
	}

	if errors, ok := dto.Ok(r.Context()); !ok {
		roles, err := roleService.GetAll(r.Context())
		if err != nil {
			http.Error(w, "Error retrieving roles", http.StatusInternalServerError)
			return
		}

		props := &groups.EditFormProps{
			Group: &viewmodels.Group{
				ID:          id.String(),
				Name:        dto.Name,
				Description: dto.Description,
			},
			Roles:  mapping.MapViewModels(grantableRoles(r.Context(), roles), mappers.RoleToViewModel),
			Errors: errors,
		}

		templ.Handler(groups.EditForm(props), templ.WithStreaming()).ServeHTTP(w, r)
		return
	}

	existingGroup, err := groupService.GetByID(r.Context(), id)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	roles := make([]role.Role, 0, len(dto.RoleIDs))

	for _, rID := range dto.RoleIDs {
		rUintID, err := strconv.ParseUint(rID, 10, 64)
		if err != nil {
			serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
			return
		}
		roles = append(roles, role.New("", role.WithID(uint(rUintID))))
	}

	groupEntity, err := dto.Apply(existingGroup, roles)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	if _, err := groupService.Update(r.Context(), groupEntity); err != nil {
		if respondPrivilegeDenied(w, r, err) {
			return
		}
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	if htmx.IsHxRequest(r) {
		htmx.SetTrigger(w, "closeDrawer", `{"id": "edit-group-drawer"}`)
	}
	shared.Redirect(w, r, c.basePath)
}

func (c *GroupsController) Delete(
	r *http.Request,
	w http.ResponseWriter,
	groupService *services.GroupService,
) {
	if err := composables.CanUser(r.Context(), permissions.GroupDelete); err != nil {
		RenderForbiddenFor(w, r, permissions.GroupDelete)
		return
	}
	idStr := mux.Vars(r)["id"]
	id, err := uuid.Parse(idStr)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	if err := groupService.Delete(r.Context(), id); err != nil {
		if respondPrivilegeDenied(w, r, err) {
			return
		}
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}
	shared.Redirect(w, r, c.basePath)
}
