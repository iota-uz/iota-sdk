// Package controllers provides this package.
package controllers

import (
	"fmt"
	"net/http"
	"time"

	"github.com/a-h/templ"
	"github.com/gorilla/mux"
	"github.com/iota-uz/iota-sdk/components/scaffold/actions"
	"github.com/iota-uz/iota-sdk/components/scaffold/filterbuilder"
	"github.com/iota-uz/iota-sdk/components/scaffold/table"
	"github.com/iota-uz/iota-sdk/modules/finance/presentation/controllers/dtos"
	"github.com/iota-uz/iota-sdk/modules/finance/presentation/mappers"
	financecomponents "github.com/iota-uz/iota-sdk/modules/finance/presentation/templates/components"
	paymentcategories "github.com/iota-uz/iota-sdk/modules/finance/presentation/templates/pages/payment_categories"
	"github.com/iota-uz/iota-sdk/modules/finance/presentation/viewmodels"

	paymentcategory "github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/payment_category"
	"github.com/iota-uz/iota-sdk/modules/finance/services"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/filterq"
	"github.com/iota-uz/iota-sdk/pkg/htmx"
	"github.com/iota-uz/iota-sdk/pkg/mapping"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	"github.com/iota-uz/iota-sdk/pkg/repo"
	"github.com/iota-uz/iota-sdk/pkg/serrors/serrorhttp"
	"github.com/iota-uz/iota-sdk/pkg/shared"
)

type PaymentCategoriesController struct {
	paymentCategoryService *services.PaymentCategoryService
	basePath               string
	tableDefinition        table.TableDefinition
}

func NewPaymentCategoriesController(paymentCategoryService *services.PaymentCategoryService) application.Controller {
	basePath := "/finance/payment-categories"

	// Create table definition with columns for HTMX requests
	tableDefinition := table.NewTableDefinition("", basePath).
		WithColumns(
			table.Column("name", "Name"),
			table.Column("description", "Description"),
			table.Column("created_at", "Created At"),
		).
		WithInfiniteScroll(true).
		Build()

	return &PaymentCategoriesController{
		paymentCategoryService: paymentCategoryService,
		basePath:               basePath,
		tableDefinition:        tableDefinition,
	}
}

func (c *PaymentCategoriesController) Descriptor() application.ControllerDescriptor {
	return application.Descriptor("finance.payment_category", 0, application.Route("", c.basePath)).
		WithNav(application.NavNode{
			ID:       "finance.payment_category",
			Parent:   "finance.enums",
			TitleKey: "NavigationLinks.PaymentCategories",
			Path:     c.basePath,
			Order:    20,
			Actions: []application.NavAction{{
				ID:       "finance.payment_category.new",
				TitleKey: "PaymentCategories.List.New",
				Path:     c.basePath + "/new",
			}},
		})
}

func (c *PaymentCategoriesController) Register(r *mux.Router) {
	commonMiddleware := []mux.MiddlewareFunc{
		middleware.Authorize(),
		middleware.RedirectNotAuthenticated(),
		middleware.ProvideUser(),
		middleware.ProvideDynamicLogo(),
		middleware.NavItems(),
		middleware.WithPageContext(),
	}

	router := r.PathPrefix(c.basePath).Subrouter()
	router.Use(commonMiddleware...)
	router.HandleFunc("", c.List).Methods(http.MethodGet)
	router.HandleFunc("/{id:[0-9a-fA-F-]+}/drawer", c.GetEditDrawer).Methods(http.MethodGet)
	router.HandleFunc("/new/drawer", c.GetNewDrawer).Methods(http.MethodGet)
	router.HandleFunc("", c.Create).Methods(http.MethodPost)
	router.HandleFunc("/{id:[0-9a-fA-F-]+}", c.Update).Methods(http.MethodPost)
	router.HandleFunc("/{id:[0-9a-fA-F-]+}", c.Delete).Methods(http.MethodDelete)
}

func (c *PaymentCategoriesController) List(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pageCtx := composables.UsePageCtx(ctx)

	paginationParams := composables.UsePaginated(r)
	params := &paymentcategory.FindParams{
		GroupByParent: true,
		Limit:         paginationParams.Limit,
		Offset:        paginationParams.Offset,
		SortBy: paymentcategory.SortBy{
			Fields: []repo.SortByField[paymentcategory.Field]{
				{
					Field:     paymentcategory.CreatedAt,
					Ascending: false,
				},
			},
		},
	}

	if search := table.UseSearchQuery(r); search != "" {
		params.Search = search
	}

	// Chips: the created-at date. Links made by the former created-at drawer filter still work.
	registry := filterbuilder.NewRegistry(filterbuilder.FieldDef{
		Key: "created_at", Type: filterq.FieldTypeDate, Label: pageCtx.T("CreatedAt"),
	})
	conditions := registry.Decode(filterq.LegacyDateRange(r.URL.Query(), "CreatedAt.From", "CreatedAt.To", "created_at"))
	now := composables.Now(ctx)
	params.Filters = append(params.Filters, filterq.RepoFilters(conditions, registry.Schema(),
		map[string]filterq.RepoField[paymentcategory.Field]{"created_at": {Column: paymentcategory.CreatedAt, Timestamp: true}}, now)...)
	barProps := filterbuilder.Props{Registry: registry, Filters: conditions, ID: "payment-category-filters", ShowResetAlways: true, Now: now}

	paymentEntities, err := c.paymentCategoryService.GetPaginated(ctx, params)
	if err != nil {
		http.Error(w, "Error retrieving payment categories", http.StatusInternalServerError)
		return
	}

	total, err := c.paymentCategoryService.Count(ctx, params)
	if err != nil {
		http.Error(w, "Error counting payment categories", http.StatusInternalServerError)
		return
	}

	// Create table definition with localized values (only for full page render)
	var definition table.TableDefinition
	if !htmx.IsHxRequest(r) {
		// Create action for drawer
		createAction := actions.CreateAction(
			pageCtx.T("PaymentCategories.List.New"),
			"",
		)
		createAction.Attrs = templ.Attributes{
			"hx-get":    c.basePath + "/new/drawer",
			"hx-target": "#view-drawer",
			"hx-swap":   "innerHTML",
		}

		definition = table.NewTableDefinition(
			pageCtx.T("PaymentCategories.Meta.List.Title"),
			c.basePath,
		).
			WithColumns(
				table.Column("name", pageCtx.T("PaymentCategories.List.Name")),
				table.Column("description", pageCtx.T("PaymentCategories.Single._Description")),
				table.Column("created_at", pageCtx.T("CreatedAt")),
			).
			WithActions(actions.RenderAction(createAction)).
			WithFilterBar(filterbuilder.Builder(barProps), filterbuilder.BuilderOOB(barProps)).
			WithInfiniteScroll(true).
			Build()
	} else {
		// For HTMX requests, use minimal definition plus the chip bar, which
		// re-renders out-of-band with the rows.
		definition = table.NewTableDefinition("", c.basePath).
			WithColumns(c.tableDefinition.Columns()...).
			WithInfiniteScroll(true).
			WithFilterBar(filterbuilder.Builder(barProps), filterbuilder.BuilderOOB(barProps)).
			Build()
	}

	// Build table rows
	viewCategories := mapping.MapViewModels(paymentEntities, mappers.PaymentCategoryToViewModel)
	rows := make([]table.TableRow, 0, len(viewCategories))

	for _, cat := range viewCategories {
		createdAt, err := time.Parse("2006-01-02T15:04:05Z07:00", cat.CreatedAt)
		if err != nil {
			createdAt, err = time.Parse("2006-01-02 15:04:05", cat.CreatedAt)
			if err != nil {
				createdAt = time.Now()
			}
		}

		cells := []table.TableCell{
			table.Cell(financecomponents.CategoryName(cat.Name, cat.ParentName, cat.ParentID != ""), cat.Name),
			table.Cell(templ.Raw(templ.EscapeString(cat.Description)), cat.Description),
			table.Cell(table.DateTime(createdAt), cat.CreatedAt),
		}

		row := table.Row(cells...).ApplyOpts(
			table.WithDrawer(fmt.Sprintf("%s/%s/drawer", c.basePath, cat.ID)),
		)
		rows = append(rows, row)
	}

	// Create table data
	tableData := table.NewTableData().
		WithRows(rows...).
		WithPagination(paginationParams.Page, paginationParams.Limit, int64(total)).
		WithQueryParams(r.URL.Query())

	// Create renderer and render appropriate component
	renderer := table.NewTableRenderer(definition, tableData)

	if htmx.IsHxRequest(r) {
		templ.Handler(renderer.RenderRows(), templ.WithStreaming()).ServeHTTP(w, r)
	} else {
		templ.Handler(renderer.RenderFull(), templ.WithStreaming()).ServeHTTP(w, r)
	}
}

func (c *PaymentCategoriesController) GetEditDrawer(w http.ResponseWriter, r *http.Request) {
	id, err := shared.ParseUUID(r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	entity, err := c.paymentCategoryService.GetByID(r.Context(), id)
	if err != nil {
		http.Error(w, "Error retrieving payment category", http.StatusInternalServerError)
		return
	}
	c.renderEditDrawer(w, r, mappers.PaymentCategoryToViewModel(entity), nil)
}

func (c *PaymentCategoriesController) Delete(w http.ResponseWriter, r *http.Request) {
	id, err := shared.ParseUUID(r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	if _, err := c.paymentCategoryService.Delete(r.Context(), id); err != nil {
		if message := categoryConflictMessage(r, err); message != "" {
			writeCategoryConflict(w, r, message)
			return
		}
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	shared.Redirect(w, r, c.basePath)
}

func (c *PaymentCategoriesController) Update(w http.ResponseWriter, r *http.Request) {
	id, err := shared.ParseUUID(r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}
	dto, err := composables.UseForm(&dtos.PaymentCategoryUpdateDTO{}, r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
		return
	}

	existing, err := c.paymentCategoryService.GetByID(r.Context(), id)
	if err != nil {
		http.Error(w, "Error retrieving payment category", http.StatusInternalServerError)
		return
	}

	errorsMap, valid := dto.Ok(r.Context())
	if valid {
		entity, err := dto.Apply(existing)
		if err != nil {
			serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
			return
		}
		if _, err := c.paymentCategoryService.Update(r.Context(), entity); err == nil {
			shared.Redirect(w, r, c.basePath)
			return
		} else if message := categoryConflictMessage(r, err); message != "" {
			errorsMap["ParentID"] = message
		} else {
			serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
			return
		}
	}

	if htmx.Target(r) == "" || htmx.Target(r) == "edit-content" {
		message := errorsMap["ParentID"]
		if message != "" {
			writeCategoryConflict(w, r, message)
		} else {
			http.Error(w, "Invalid category", http.StatusBadRequest)
		}
		return
	}
	vm := mappers.PaymentCategoryToViewModel(existing)
	vm.Name, vm.Description, vm.ParentID = dto.Name, dto.Description, dto.ParentID

	c.renderEditDrawer(w, r, vm, errorsMap)
}

func (c *PaymentCategoriesController) GetNewDrawer(w http.ResponseWriter, r *http.Request) {
	c.renderCreateDrawer(w, r, dtos.PaymentCategoryCreateDTO{}, nil)
}

func (c *PaymentCategoriesController) Create(w http.ResponseWriter, r *http.Request) {
	dto, err := composables.UseForm(&dtos.PaymentCategoryCreateDTO{}, r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
		return
	}

	errorsMap, valid := dto.Ok(r.Context())
	if valid {
		entity, err := dto.ToEntity()
		if err != nil {
			serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
			return
		}
		if _, err := c.paymentCategoryService.Create(r.Context(), entity); err == nil {
			shared.Redirect(w, r, c.basePath)
			return
		} else if message := categoryConflictMessage(r, err); message != "" {
			errorsMap["ParentID"] = message
		} else {
			serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
			return
		}
	}

	if htmx.Target(r) != "payment-category-create-drawer" {
		message := errorsMap["ParentID"]
		if message != "" {
			writeCategoryConflict(w, r, message)
		} else {
			http.Error(w, "Invalid category", http.StatusBadRequest)
		}
		return
	}
	c.renderCreateDrawer(w, r, *dto, errorsMap)
}

func (c *PaymentCategoriesController) renderCreateDrawer(w http.ResponseWriter, r *http.Request, dto dtos.PaymentCategoryCreateDTO, errorsMap map[string]string) {
	categories, err := c.paymentCategoryService.GetAll(r.Context())
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}
	options := viewmodels.CategoryOptions(mapping.MapViewModels(categories, mappers.PaymentCategoryToViewModel))
	props := &paymentcategories.DrawerCreateProps{Category: dto, Errors: errorsMap, Parents: options}
	templ.Handler(paymentcategories.CreateDrawer(props), templ.WithStreaming()).ServeHTTP(w, r)
}

func (c *PaymentCategoriesController) renderEditDrawer(w http.ResponseWriter, r *http.Request, category *viewmodels.PaymentCategory, errorsMap map[string]string) {
	categories, err := c.paymentCategoryService.GetAll(r.Context())
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}
	options := viewmodels.CategoryOptions(mapping.MapViewModels(categories, mappers.PaymentCategoryToViewModel))
	props := &paymentcategories.DrawerEditProps{Category: category, Errors: errorsMap, Parents: options}
	templ.Handler(paymentcategories.EditDrawer(props), templ.WithStreaming()).ServeHTTP(w, r)
}
