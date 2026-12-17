// Package controllers provides this package.
package controllers

import (
	"net/http"
	"time"

	"github.com/a-h/templ"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/iota-uz/iota-sdk/components/scaffold/filterbuilder"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/userposition"
	"github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/controllers/dtos"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/mappers"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/templates/pages/positions"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/viewmodels"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/di"
	"github.com/iota-uz/iota-sdk/pkg/filterq"
	"github.com/iota-uz/iota-sdk/pkg/htmx"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	"github.com/iota-uz/iota-sdk/pkg/repo"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	"github.com/iota-uz/iota-sdk/pkg/serrors/serrorhttp"
	"github.com/iota-uz/iota-sdk/pkg/shared"
	"github.com/sirupsen/logrus"
)

const (
	opPositionsList   serrors.Op = "core.controllers.PositionsController.List"
	opPositionsNew    serrors.Op = "core.controllers.PositionsController.GetNew"
	opPositionsEdit   serrors.Op = "core.controllers.PositionsController.GetEdit"
	opPositionsCreate serrors.Op = "core.controllers.PositionsController.Create"
	opPositionsUpdate serrors.Op = "core.controllers.PositionsController.Update"
	opPositionsDelete serrors.Op = "core.controllers.PositionsController.Delete"
)

type PositionsController struct {
	app      application.Application
	basePath string
}

func NewPositionsController(app application.Application) application.Controller {
	return &PositionsController{
		app:      app,
		basePath: "/positions",
	}
}

func (c *PositionsController) Descriptor() application.ControllerDescriptor {
	return application.Descriptor("core.user_position", 0, application.Route("", c.basePath, application.RequireAll(permissions.PositionRead))).
		WithNav(application.NavNode{
			ID:       "core.positions",
			Parent:   "core.administration",
			TitleKey: "NavigationLinks.Positions",
			Path:     c.basePath,
			Order:    50,
		})
}

func (c *PositionsController) Register(r *mux.Router) {
	router := r.PathPrefix(c.basePath).Subrouter()
	router.Use(
		middleware.Authorize(),
		middleware.RedirectNotAuthenticated(),
		middleware.ProvideUser(),
		middleware.ProvideDynamicLogo(),
		middleware.NavItems(),
		middleware.WithPageContext(),
	)
	router.HandleFunc("", di.H(c.List)).Methods(http.MethodGet)
	router.HandleFunc("/new", di.H(c.GetNew)).Methods(http.MethodGet)
	router.HandleFunc("/{id:[a-f0-9-]+}", di.H(c.GetEdit)).Methods(http.MethodGet)

	router.HandleFunc("", di.H(c.Create)).Methods(http.MethodPost)
	router.HandleFunc("/{id:[a-f0-9-]+}", di.H(c.Update)).Methods(http.MethodPost)
	router.HandleFunc("/{id:[a-f0-9-]+}", di.H(c.Delete)).Methods(http.MethodDelete)
}

// userPickerData returns the user-select options plus a userID -> display-name
// lookup for the list view.
func (c *PositionsController) userPickerData(
	r *http.Request,
	userService *services.UserService,
) ([]*positions.UserOption, map[string]string, error) {
	users, err := userService.GetAll(r.Context())
	if err != nil {
		return nil, nil, err
	}
	opts := make([]*positions.UserOption, 0, len(users))
	names := make(map[string]string, len(users))
	for _, u := range users {
		vm := mappers.UserToViewModel(u)
		opts = append(opts, &positions.UserOption{ID: vm.ID, Name: vm.Title()})
		names[vm.ID] = vm.Title()
	}
	return opts, names, nil
}

// departmentPickerData returns the department-select options plus a
// departmentID -> localized-name lookup for the list view.
func (c *PositionsController) departmentPickerData(
	r *http.Request,
	departmentService *services.DepartmentService,
) ([]*positions.DepartmentOption, map[string]string, error) {
	locale := localeOf(r)
	depts, err := departmentService.GetAll(r.Context())
	if err != nil {
		return nil, nil, err
	}
	opts := make([]*positions.DepartmentOption, 0, len(depts))
	names := make(map[string]string, len(depts))
	for _, d := range depts {
		vm := mappers.DepartmentToViewModel(d, locale, nil)
		opts = append(opts, &positions.DepartmentOption{ID: vm.ID, Name: vm.Name})
		names[vm.ID] = vm.Name
	}
	return opts, names, nil
}

// userNamesForPage resolves the userID -> display-name lookup for just the
// rows on the current page, fetching only the referenced users via GetByIDs
// instead of loading every tenant user.
func (c *PositionsController) userNamesForPage(
	r *http.Request,
	userService *services.UserService,
	entities []userposition.UserPosition,
) (map[string]string, error) {
	seen := make(map[uint]struct{}, len(entities))
	ids := make([]uint, 0, len(entities))
	for _, p := range entities {
		uid := p.UserID()
		if _, ok := seen[uid]; ok {
			continue
		}
		seen[uid] = struct{}{}
		ids = append(ids, uid)
	}
	if len(ids) == 0 {
		return map[string]string{}, nil
	}

	users, err := userService.GetByIDs(r.Context(), ids)
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(users))
	for _, u := range users {
		vm := mappers.UserToViewModel(u)
		names[vm.ID] = vm.Title()
	}
	return names, nil
}

// deptNamesForPage resolves the departmentID -> localized-name lookup for just
// the rows on the current page, fetching only the referenced departments via
// GetByIDs instead of loading every tenant department.
func (c *PositionsController) deptNamesForPage(
	r *http.Request,
	departmentService *services.DepartmentService,
	entities []userposition.UserPosition,
	locale string,
) (map[string]string, error) {
	seen := make(map[uuid.UUID]struct{}, len(entities))
	ids := make([]uuid.UUID, 0, len(entities))
	for _, p := range entities {
		did := p.DepartmentID()
		if _, ok := seen[did]; ok {
			continue
		}
		seen[did] = struct{}{}
		ids = append(ids, did)
	}
	if len(ids) == 0 {
		return map[string]string{}, nil
	}

	depts, err := departmentService.GetByIDs(r.Context(), ids)
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(depts))
	for _, d := range depts {
		vm := mappers.DepartmentToViewModel(d, locale, nil)
		names[vm.ID] = vm.Name
	}
	return names, nil
}

// Filter chip field keys of the positions list.
const (
	positionFilterDepartment = "department"
	positionFilterStatus     = "status"
)

// filterRegistry describes the chips of the positions list: the department a
// position belongs to and whether it is active.
func (c *PositionsController) filterRegistry(r *http.Request, departmentService *services.DepartmentService) *filterbuilder.Registry {
	pageCtx := composables.UsePageCtx(r.Context())
	var departments []filterbuilder.Option
	if opts, _, err := c.departmentPickerData(r, departmentService); err == nil {
		for _, d := range opts {
			departments = append(departments, filterbuilder.Opt(d.ID, d.Name))
		}
	}
	return filterbuilder.NewRegistry(
		filterbuilder.FieldDef{
			Key: positionFilterDepartment, Type: filterq.FieldTypeReference,
			Label: pageCtx.T("Positions.List.Department"), Options: departments,
		},
		filterbuilder.FieldDef{
			Key: positionFilterStatus, Type: filterq.FieldTypeReference,
			Label: pageCtx.T("Positions.List.Status"), Operators: []filterq.Operator{filterq.OpIs},
			Options: []filterbuilder.Option{
				filterbuilder.Opt(string(userposition.StatusActive), pageCtx.T("Positions.Status.Active")),
				filterbuilder.Opt(string(userposition.StatusInactive), pageCtx.T("Positions.Status.Inactive")),
			},
		},
	)
}

func (c *PositionsController) List(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
	service *services.UserPositionService,
	userService *services.UserService,
	departmentService *services.DepartmentService,
) {
	if err := composables.CanUser(r.Context(), permissions.PositionRead); err != nil {
		RenderForbiddenFor(w, r, permissions.PositionRead)
		return
	}
	params := composables.UsePaginated(r)
	search := r.URL.Query().Get("name")

	findParams := &userposition.FindParams{
		Limit:  params.Limit,
		Offset: params.Offset,
		Search: search,
		SortBy: userposition.SortBy{
			Fields: []repo.SortByField[userposition.Field]{
				{Field: userposition.CreatedAtField, Ascending: false},
			},
		},
	}
	registry := c.filterRegistry(r, departmentService)
	conditions := registry.Decode(r.URL.Query())
	findParams.Filters = filterq.RepoFilters(conditions, registry.Schema(), map[string]filterq.RepoField[userposition.Field]{
		positionFilterDepartment: {Column: userposition.DepartmentIDField, Type: "uuid"},
		positionFilterStatus:     {Column: userposition.StatusField},
	}, time.Now())

	total, err := service.Count(r.Context(), findParams)
	if err != nil {
		logger.Error(serrors.Wrap(opPositionsList, err))
		http.Error(w, "Error retrieving positions", http.StatusInternalServerError)
		return
	}

	entities, err := service.GetPaginated(r.Context(), findParams)
	if err != nil {
		logger.Error(serrors.Wrap(opPositionsList, err))
		http.Error(w, "Error retrieving positions", http.StatusInternalServerError)
		return
	}

	locale := localeOf(r)

	// Resolve only the user/department names referenced by the current page's
	// rows (label lookup), instead of loading every tenant user and department.
	userNames, err := c.userNamesForPage(r, userService, entities)
	if err != nil {
		logger.Error(serrors.Wrap(opPositionsList, err))
		http.Error(w, "Error retrieving positions", http.StatusInternalServerError)
		return
	}
	deptNames, err := c.deptNamesForPage(r, departmentService, entities, locale)
	if err != nil {
		logger.Error(serrors.Wrap(opPositionsList, err))
		http.Error(w, "Error retrieving positions", http.StatusInternalServerError)
		return
	}

	viewModels := make([]*viewmodels.UserPosition, 0, len(entities))
	for _, p := range entities {
		viewModels = append(viewModels, mappers.UserPositionToViewModel(p, locale, userNames, deptNames))
	}

	pageProps := &positions.IndexPageProps{
		Positions: viewModels,
		Page:      params.Page,
		PerPage:   params.Limit,
		Search:    search,
		HasMore:   total > int64(params.Page*params.Limit),
		Filters: filterbuilder.Props{
			Registry: registry, Filters: conditions, ID: "position-filters", ShowResetAlways: true,
		},
	}

	if htmx.IsHxRequest(r) {
		if params.Page > 1 {
			templ.Handler(positions.PositionRows(pageProps), templ.WithStreaming()).ServeHTTP(w, r)
		} else {
			templ.Handler(positions.PositionsTableWithChips(pageProps), templ.WithStreaming()).ServeHTTP(w, r)
		}
	} else {
		templ.Handler(positions.Index(pageProps), templ.WithStreaming()).ServeHTTP(w, r)
	}
}

func (c *PositionsController) GetNew(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
	userService *services.UserService,
	departmentService *services.DepartmentService,
) {
	if err := composables.CanUser(r.Context(), permissions.PositionCreate); err != nil {
		RenderForbiddenFor(w, r, permissions.PositionCreate)
		return
	}
	userOpts, _, err := c.userPickerData(r, userService)
	if err != nil {
		logger.Error(serrors.Wrap(opPositionsNew, err))
		http.Error(w, "Error retrieving users", http.StatusInternalServerError)
		return
	}
	deptOpts, _, err := c.departmentPickerData(r, departmentService)
	if err != nil {
		logger.Error(serrors.Wrap(opPositionsNew, err))
		http.Error(w, "Error retrieving departments", http.StatusInternalServerError)
		return
	}

	props := &positions.CreateFormProps{
		Position: &positions.PositionFormData{Status: string(userposition.StatusActive)},
		UserOpts: userOpts,
		DeptOpts: deptOpts,
		Errors:   map[string]string{},
	}
	templ.Handler(positions.CreateForm(props), templ.WithStreaming()).ServeHTTP(w, r)
}

func (c *PositionsController) GetEdit(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
	service *services.UserPositionService,
	userService *services.UserService,
	departmentService *services.DepartmentService,
) {
	if err := composables.CanUser(r.Context(), permissions.PositionRead); err != nil {
		RenderForbiddenFor(w, r, permissions.PositionRead)
		return
	}
	id, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
		return
	}

	entity, err := service.GetByID(r.Context(), id)
	if err != nil {
		logger.Error(serrors.Wrap(opPositionsEdit, err))
		http.Error(w, "Position not found", http.StatusNotFound)
		return
	}

	userOpts, userNames, err := c.userPickerData(r, userService)
	if err != nil {
		logger.Error(serrors.Wrap(opPositionsEdit, err))
		http.Error(w, "Error retrieving users", http.StatusInternalServerError)
		return
	}
	deptOpts, deptNames, err := c.departmentPickerData(r, departmentService)
	if err != nil {
		logger.Error(serrors.Wrap(opPositionsEdit, err))
		http.Error(w, "Error retrieving departments", http.StatusInternalServerError)
		return
	}

	props := &positions.EditFormProps{
		Position: mappers.UserPositionToViewModel(entity, localeOf(r), userNames, deptNames),
		UserOpts: userOpts,
		DeptOpts: deptOpts,
		Errors:   map[string]string{},
	}
	templ.Handler(positions.EditPositionDrawer(props), templ.WithStreaming()).ServeHTTP(w, r)
}

func (c *PositionsController) Create(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
	service *services.UserPositionService,
	userService *services.UserService,
	departmentService *services.DepartmentService,
) {
	if err := composables.CanUser(r.Context(), permissions.PositionCreate); err != nil {
		RenderForbiddenFor(w, r, permissions.PositionCreate)
		return
	}
	dto, err := composables.UseForm(&dtos.CreateUserPositionDTO{}, r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
		return
	}

	if errors, ok := dto.Ok(r.Context()); !ok {
		userOpts, _, err := c.userPickerData(r, userService)
		if err != nil {
			logger.Error(serrors.Wrap(opPositionsCreate, err))
			http.Error(w, "Error retrieving users", http.StatusInternalServerError)
			return
		}
		deptOpts, _, err := c.departmentPickerData(r, departmentService)
		if err != nil {
			logger.Error(serrors.Wrap(opPositionsCreate, err))
			http.Error(w, "Error retrieving departments", http.StatusInternalServerError)
			return
		}
		props := &positions.CreateFormProps{
			Position: &positions.PositionFormData{
				Title:        dto.Title,
				UserID:       formUserID(r),
				DepartmentID: dto.DepartmentID,
				IsManager:    dto.IsManager,
				IsPrimary:    dto.IsPrimary,
				Status:       dto.Status,
			},
			UserOpts: userOpts,
			DeptOpts: deptOpts,
			Errors:   errors,
		}
		templ.Handler(positions.CreateForm(props), templ.WithStreaming()).ServeHTTP(w, r)
		return
	}

	entity, err := dto.ToEntity()
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
		return
	}

	// The aggregate is created with a nil tenant; the service validates the
	// entity tenant against the caller before saving, so set it from context
	// first (mirrors GroupsController.Create).
	tenantID, err := composables.UseTenantID(r.Context())
	if err != nil {
		logger.Error(serrors.Wrap(opPositionsCreate, err))
		http.Error(w, "Error getting tenant", http.StatusInternalServerError)
		return
	}
	entity = entity.SetTenantID(tenantID)

	if _, err := service.Create(r.Context(), entity); err != nil {
		logger.Error(serrors.Wrap(opPositionsCreate, err))
		http.Error(w, "Error creating position", http.StatusInternalServerError)
		return
	}

	if htmx.IsHxRequest(r) {
		if r.FormValue("form") == "drawer-form" {
			htmx.SetTrigger(w, "closeDrawer", `{"id": "new-position-drawer"}`)
		}
	}
	shared.Redirect(w, r, c.basePath)
}

func (c *PositionsController) Update(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
	service *services.UserPositionService,
	userService *services.UserService,
	departmentService *services.DepartmentService,
) {
	if err := composables.CanUser(r.Context(), permissions.PositionUpdate); err != nil {
		RenderForbiddenFor(w, r, permissions.PositionUpdate)
		return
	}
	id, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
		return
	}

	dto, err := composables.UseForm(&dtos.UpdateUserPositionDTO{}, r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
		return
	}

	if errors, ok := dto.Ok(r.Context()); !ok {
		userOpts, userNames, err := c.userPickerData(r, userService)
		if err != nil {
			logger.Error(serrors.Wrap(opPositionsUpdate, err))
			http.Error(w, "Error retrieving users", http.StatusInternalServerError)
			return
		}
		deptOpts, _, err := c.departmentPickerData(r, departmentService)
		if err != nil {
			logger.Error(serrors.Wrap(opPositionsUpdate, err))
			http.Error(w, "Error retrieving departments", http.StatusInternalServerError)
			return
		}
		userID := formUserID(r)
		props := &positions.EditFormProps{
			Position: &viewmodels.UserPosition{
				ID:           id.String(),
				UserID:       userID,
				UserName:     userNames[userID],
				DepartmentID: dto.DepartmentID,
				TitleI18n:    dto.Title,
				IsManager:    dto.IsManager,
				IsPrimary:    dto.IsPrimary,
				Status:       dto.Status,
				CanUpdate:    true,
				CanDelete:    true,
			},
			UserOpts: userOpts,
			DeptOpts: deptOpts,
			Errors:   errors,
		}
		templ.Handler(positions.EditForm(props), templ.WithStreaming()).ServeHTTP(w, r)
		return
	}

	existing, err := service.GetByID(r.Context(), id)
	if err != nil {
		logger.Error(serrors.Wrap(opPositionsUpdate, err))
		http.Error(w, "Error retrieving position", http.StatusInternalServerError)
		return
	}

	entity, err := dto.Apply(existing)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
		return
	}

	if _, err := service.Update(r.Context(), entity); err != nil {
		logger.Error(serrors.Wrap(opPositionsUpdate, err))
		http.Error(w, "Error updating position", http.StatusInternalServerError)
		return
	}

	if htmx.IsHxRequest(r) {
		htmx.SetTrigger(w, "closeDrawer", `{"id": "edit-position-drawer"}`)
	}
	shared.Redirect(w, r, c.basePath)
}

func (c *PositionsController) Delete(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
	service *services.UserPositionService,
) {
	if err := composables.CanUser(r.Context(), permissions.PositionDelete); err != nil {
		RenderForbiddenFor(w, r, permissions.PositionDelete)
		return
	}
	id, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
		return
	}

	if err := service.Delete(r.Context(), id); err != nil {
		logger.Error(serrors.Wrap(opPositionsDelete, err))
		http.Error(w, "Error deleting position", http.StatusInternalServerError)
		return
	}
	shared.Redirect(w, r, c.basePath)
}

// formUserID returns the submitted user id as a string for re-rendering the
// form's picker after a validation failure.
func formUserID(r *http.Request) string {
	return r.FormValue("UserID")
}
