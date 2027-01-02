// Package controllers provides this package.
package controllers

import (
	"context"
	"errors"
	"net/http"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/role"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/controllers/dtos"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/mappers"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/templates/pages/roles"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/viewmodels"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/di"
	"github.com/iota-uz/iota-sdk/pkg/htmx"
	"github.com/iota-uz/iota-sdk/pkg/mapping"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	"github.com/iota-uz/iota-sdk/pkg/rbac"
	"github.com/iota-uz/iota-sdk/pkg/repo"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	"github.com/iota-uz/iota-sdk/pkg/shared"
	"github.com/sirupsen/logrus"

	"github.com/a-h/templ"
	"github.com/gorilla/mux"
	"github.com/iota-uz/iota-sdk/pkg/serrors/serrorhttp"
)

const opRolesList serrors.Op = "core.controllers.RolesController.List"

type RolesController struct {
	basePath         string
	permissionSchema *rbac.PermissionSchema
}

type RolesControllerOptions struct {
	BasePath         string
	PermissionSchema *rbac.PermissionSchema
}

func NewRolesController(opts *RolesControllerOptions) application.Controller {
	if opts == nil || opts.PermissionSchema == nil {
		panic("RolesController requires PermissionSchema in options")
	}
	if opts.BasePath == "" {
		panic("RolesController requires explicit BasePath in options")
	}
	return &RolesController{
		basePath:         opts.BasePath,
		permissionSchema: opts.PermissionSchema,
	}
}

func (c *RolesController) Descriptor() application.ControllerDescriptor {
	return application.Descriptor("core.roles", 0, application.Route("", c.basePath, application.RequireAll(permissions.RoleRead))).
		WithNav(application.NavNode{
			ID:       "core.roles",
			Parent:   "core.administration",
			TitleKey: "NavigationLinks.Roles",
			Path:     c.basePath,
			Order:    20,
		})
}

func (c *RolesController) Register(r *mux.Router) {
	router := r.PathPrefix(c.basePath).Subrouter()
	router.Use(
		middleware.Authorize(),
		middleware.RedirectNotAuthenticated(),
		middleware.RequireAuthorization(),
		middleware.ProvideUser(),
		middleware.ProvideDynamicLogo(),
		middleware.NavItems(),
		middleware.WithPageContext(),
	)
	router.HandleFunc("", di.H(c.List)).Methods(http.MethodGet)
	router.HandleFunc("/new", di.H(c.GetNew)).Methods(http.MethodGet)
	router.HandleFunc("/{id:[0-9]+}", di.H(c.GetEdit)).Methods(http.MethodGet)

	router.HandleFunc("", di.H(c.Create)).Methods(http.MethodPost)
	router.HandleFunc("/{id:[0-9]+}", di.H(c.Update)).Methods(http.MethodPost)
	router.HandleFunc("/{id:[0-9]+}", di.H(c.Delete)).Methods(http.MethodDelete)
}

func (c *RolesController) modulePermissionGroups(
	ctx context.Context,
	selected ...permission.Permission,
) []*viewmodels.ModulePermissionGroup {
	actor, err := composables.UseUser(ctx)
	if err != nil {
		return nil
	}
	held := user.EffectivePermissions(actor)
	return buildModulePermissionGroups(c.permissionSchema, func(candidate permission.Permission) bool {
		return services.Dominates(held, []permission.Permission{candidate})
	}, selected...)
}

func (c *RolesController) List(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
	roleService *services.RoleService,
	policy *services.PrivilegeGrantPolicy,
) {
	if err := composables.CanUser(r.Context(), permissions.RoleRead); err != nil {
		RenderForbiddenFor(w, r, permissions.RoleRead)
		return
	}

	params := composables.UsePaginated(r)
	search := r.URL.Query().Get("name")

	tenantID, err := composables.UseTenantID(r.Context())
	if err != nil {
		logger.Errorf("Error retrieving tenant from request context: %v", err)
		http.Error(w, "Error retrieving tenant", http.StatusBadRequest)
		return
	}

	// Create find params with search
	findParams := &role.FindParams{
		Limit:  params.Limit,
		Offset: params.Offset,
		Filters: []role.Filter{
			{
				Column: role.TenantIDField,
				Filter: repo.Eq(tenantID.String()),
			},
		},
	}

	// Apply search filter if provided
	if search != "" {
		findParams.Search = search
	}

	roleEntities, err := roleService.GetPaginated(r.Context(), findParams)
	if err != nil {
		logger.Errorf("Error retrieving roles: %v", err)
		http.Error(w, "Error retrieving roles", http.StatusInternalServerError)
		return
	}

	total, err := roleService.Count(r.Context(), findParams)
	if err != nil {
		logger.Error(serrors.Wrap(opRolesList, err))
		http.Error(w, "Error counting roles", http.StatusInternalServerError)
		return
	}

	roleViewModels := mapping.MapViewModels(roleEntities, mappers.RoleToViewModel)
	actor, err := composables.UseUser(r.Context())
	if err != nil {
		logger.WithError(err).Error("Error retrieving current user")
		http.Error(w, "Error retrieving current user", http.StatusInternalServerError)
		return
	}
	for i, roleEntity := range roleEntities {
		canManage := policy.CanManageRole(actor, roleEntity)
		roleViewModels[i].CanUpdate = roleViewModels[i].CanUpdate && canManage
		roleViewModels[i].CanDelete = roleViewModels[i].CanDelete && canManage
	}

	props := &roles.IndexPageProps{
		Roles:   roleViewModels,
		Page:    params.Page,
		PerPage: params.Limit,
		HasMore: total > int64(params.Page*params.Limit),
		Search:  search,
	}

	if htmx.IsHxRequest(r) {
		templ.Handler(roles.RoleRows(props), templ.WithStreaming()).ServeHTTP(w, r)
	} else {
		templ.Handler(roles.Index(props), templ.WithStreaming()).ServeHTTP(w, r)
	}
}

func (c *RolesController) GetEdit(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
	roleService *services.RoleService,
	policy *services.PrivilegeGrantPolicy,
) {
	if err := composables.CanUser(r.Context(), permissions.RoleRead); err != nil {
		RenderForbiddenFor(w, r, permissions.RoleRead)
		return
	}

	id, err := shared.ParseID(r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	roleEntity, err := roleService.GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, persistence.ErrRoleNotFound) {
			http.Error(w, "Role not found", http.StatusNotFound)
			return
		}
		logger.Errorf("Error retrieving role: %v", err)
		http.Error(w, "Error retrieving role", http.StatusInternalServerError)
		return
	}
	roleViewModel := mappers.RoleToViewModel(roleEntity)
	actor, err := composables.UseUser(r.Context())
	if err != nil {
		logger.WithError(err).Error("Error retrieving current user")
		http.Error(w, "Error retrieving current user", http.StatusInternalServerError)
		return
	}
	canManage := policy.CanManageRole(actor, roleEntity)
	roleViewModel.CanUpdate = roleViewModel.CanUpdate && canManage
	roleViewModel.CanDelete = roleViewModel.CanDelete && canManage
	groups := c.modulePermissionGroups(r.Context(), roleEntity.Permissions()...)
	props := &roles.EditFormProps{
		Role:                   roleViewModel,
		ModulePermissionGroups: groups,
		Errors:                 map[string]string{},
	}
	if roleViewModel.CanUpdate {
		props.KeptPermissions = permissionNames(permissionsNotShown(groups, roleEntity.Permissions()))
	}
	templ.Handler(roles.Edit(props), templ.WithStreaming()).ServeHTTP(w, r)
}

func (c *RolesController) Delete(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
	roleService *services.RoleService,
) {
	id, err := shared.ParseID(r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	if err := composables.CanUser(r.Context(), permissions.RoleDelete); err != nil {
		RenderForbiddenFor(w, r, permissions.RoleDelete)
		return
	}

	if err := roleService.Delete(r.Context(), id); err != nil {
		if errors.Is(err, persistence.ErrRoleNotFound) {
			http.Error(w, "Role not found", http.StatusNotFound)
			return
		}
		if respondPrivilegeDenied(w, r, err) {
			return
		}

		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}
	shared.Redirect(w, r, c.basePath)
}

func (c *RolesController) Update(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
	roleService *services.RoleService,
) {
	id, err := shared.ParseID(r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	if err := composables.CanUser(r.Context(), permissions.RoleUpdate); err != nil {
		RenderForbiddenFor(w, r, permissions.RoleUpdate)
		return
	}

	dto, err := composables.UseForm(&dtos.UpdateRoleDTO{}, r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
		return
	}

	roleEntity, err := roleService.GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, persistence.ErrRoleNotFound) {
			http.Error(w, "Role not found", http.StatusNotFound)
			return
		}
		logger.Errorf("Error retrieving role: %v", err)
		http.Error(w, "Error retrieving role", http.StatusInternalServerError)
		return
	}

	groups := c.modulePermissionGroups(r.Context(), roleEntity.Permissions()...)
	kept := permissionsNotShown(groups, roleEntity.Permissions())

	if validationErrors, ok := dto.Ok(r.Context()); !ok {
		props := &roles.EditFormProps{
			Role:                   mappers.RoleToViewModel(roleEntity),
			ModulePermissionGroups: groups,
			KeptPermissions:        permissionNames(kept),
			Errors:                 validationErrors,
		}
		templ.Handler(roles.EditForm(props), templ.WithStreaming()).ServeHTTP(w, r)
		return
	}

	updatedEntity, err := dto.Apply(roleEntity, c.permissionSchema)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	updatedEntity = updatedEntity.SetPermissions(mergePermissions(updatedEntity.Permissions(), kept))

	if err := roleService.Update(r.Context(), updatedEntity); err != nil {
		if errors.Is(err, persistence.ErrRoleNotFound) {
			http.Error(w, "Role not found", http.StatusNotFound)
			return
		}
		if respondPrivilegeDenied(w, r, err) {
			return
		}

		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	shared.Redirect(w, r, c.basePath)
}

func (c *RolesController) GetNew(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
) {
	if err := composables.CanUser(r.Context(), permissions.RoleCreate); err != nil {
		RenderForbiddenFor(w, r, permissions.RoleCreate)
		return
	}
	props := &roles.CreateFormProps{
		Role:                   &viewmodels.Role{},
		ModulePermissionGroups: c.modulePermissionGroups(r.Context()),
		Errors:                 map[string]string{},
	}
	templ.Handler(roles.New(props), templ.WithStreaming()).ServeHTTP(w, r)
}

func (c *RolesController) Create(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
	roleService *services.RoleService,
) {
	if err := composables.CanUser(r.Context(), permissions.RoleCreate); err != nil {
		RenderForbiddenFor(w, r, permissions.RoleCreate)
		return
	}
	dto, err := composables.UseForm(&dtos.CreateRoleDTO{}, r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
		return
	}

	if validationErrors, ok := dto.Ok(r.Context()); !ok {
		roleEntity, err := dto.ToEntity(c.permissionSchema)
		if err != nil {
			serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
			return
		}
		props := &roles.CreateFormProps{
			Role:                   mappers.RoleToViewModel(roleEntity),
			ModulePermissionGroups: c.modulePermissionGroups(r.Context()),
			Errors:                 validationErrors,
		}
		templ.Handler(roles.CreateForm(props), templ.WithStreaming()).ServeHTTP(w, r)
		return
	}

	roleEntity, err := dto.ToEntity(c.permissionSchema)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	if _, err := roleService.Create(r.Context(), roleEntity); err != nil {
		if respondPrivilegeDenied(w, r, err) {
			return
		}

		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	shared.Redirect(w, r, c.basePath)
}
