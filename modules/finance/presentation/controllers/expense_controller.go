// Package controllers provides this package.
package controllers

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/a-h/templ"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/iota-uz/iota-sdk/components/base/button"
	"github.com/iota-uz/iota-sdk/components/export"
	"github.com/iota-uz/iota-sdk/components/filters"
	"github.com/iota-uz/iota-sdk/components/scaffold/actions"
	"github.com/iota-uz/iota-sdk/components/scaffold/table"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/exportconfig"
	coreservices "github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/expense"
	"github.com/iota-uz/iota-sdk/modules/finance/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/finance/permissions"
	"github.com/iota-uz/iota-sdk/modules/finance/presentation/controllers/dtos"
	"github.com/iota-uz/iota-sdk/modules/finance/presentation/mappers"
	financecomponents "github.com/iota-uz/iota-sdk/modules/finance/presentation/templates/components"
	expensesui "github.com/iota-uz/iota-sdk/modules/finance/presentation/templates/pages/expenses"
	"github.com/iota-uz/iota-sdk/modules/finance/presentation/viewmodels"
	"github.com/iota-uz/iota-sdk/modules/finance/services"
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

type ExpenseController struct {
	basePath string
}

func NewExpensesController() application.Controller {
	basePath := "/finance/expenses"

	controller := &ExpenseController{
		basePath: basePath,
	}

	return controller
}

func (c *ExpenseController) Descriptor() application.ControllerDescriptor {
	return application.Descriptor("finance.expense", 0, application.Route("", c.basePath))
}

func (c *ExpenseController) Register(r *mux.Router) {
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
	router.HandleFunc("/export", di.H(c.Export)).Methods(http.MethodPost)
	router.HandleFunc("/{id:[0-9a-fA-F-]+}", di.H(c.GetEdit)).Methods(http.MethodGet)
	router.HandleFunc("/new", di.H(c.GetNew)).Methods(http.MethodGet)
	router.HandleFunc("", di.H(c.Create)).Methods(http.MethodPost)
	router.HandleFunc("/{id:[0-9a-fA-F-]+}", di.H(c.Update)).Methods(http.MethodPost)
	router.HandleFunc("/{id:[0-9a-fA-F-]+}", di.H(c.Delete)).Methods(http.MethodDelete)
	router.HandleFunc("/selects/accounts", di.H(c.GetAccountsSelect)).Methods(http.MethodGet)
	router.HandleFunc("/selects/categories", di.H(c.GetCategoriesSelect)).Methods(http.MethodGet)

	// Attachment endpoints
	router.HandleFunc("/{id:[0-9a-fA-F-]+}/attachments", di.H(c.AttachFile)).Methods(http.MethodPost)
	router.HandleFunc("/{id:[0-9a-fA-F-]+}/attachments/{uploadId:[0-9]+}", di.H(c.DetachFile)).Methods(http.MethodDelete)
}

func (c *ExpenseController) List(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
	expenseService *services.ExpenseService,
	categoryService *services.ExpenseCategoryService,
) {
	params := composables.UsePaginated(r)
	categoryID, err := categoryFilterID(r)
	if err != nil {
		http.Error(w, "Invalid category", http.StatusBadRequest)
		return
	}
	findParams := &expense.FindParams{
		CategoryID:         categoryID,
		IncludeDescendants: true,
		Offset:             params.Offset,
		Limit:              params.Limit,
		SortBy: expense.SortBy{
			Fields: []repo.SortByField[expense.Field]{
				{
					Field:     expense.CreatedAt,
					Ascending: false,
				},
			},
		},
		Search: r.URL.Query().Get("Search"),
	}

	if v := r.URL.Query().Get("CreatedAt.To"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			logger.Errorf("Error parsing CreatedAt.To: %v", err)
			http.Error(w, "Invalid date format", http.StatusBadRequest)
			return
		}
		findParams.Filters = append(findParams.Filters, expense.Filter{
			Column: expense.CreatedAt,
			Filter: repo.Lt(t),
		})
	}

	if v := r.URL.Query().Get("CreatedAt.From"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			logger.Errorf("Error parsing CreatedAt.From: %v", err)
			http.Error(w, "Invalid date format", http.StatusBadRequest)
			return
		}
		findParams.Filters = append(findParams.Filters, expense.Filter{
			Column: expense.CreatedAt,
			Filter: repo.Gt(t),
		})
	}

	expenseEntities, err := expenseService.GetPaginated(r.Context(), findParams)
	if err != nil {
		logger.Errorf("Error retrieving expenses: %v", err)
		http.Error(w, "Error retrieving expenses", http.StatusInternalServerError)
		return
	}

	total, err := expenseService.Count(r.Context(), findParams)
	if err != nil {
		logger.Errorf("Error counting expenses: %v", err)
		http.Error(w, "Error counting expenses", http.StatusInternalServerError)
		return
	}

	categories, err := categoryService.GetAll(r.Context())
	if err != nil {
		http.Error(w, "Error retrieving expense categories", http.StatusInternalServerError)
		return
	}
	options := viewmodels.CategoryOptions(mapping.MapViewModels(categories, mappers.ExpenseCategoryToViewModel))
	cfg := c.tableConfig(r, params, int(total), options)
	for _, e := range mapping.MapViewModels(expenseEntities, mappers.ExpenseToViewModel) {
		cfg.AddRows(table.Row(
			table.Cell(templ.Raw(templ.EscapeString(e.Category.Name)), e.Category.Name),
			table.Cell(templ.Raw(e.AmountWithCurrency), e.AmountWithCurrency),
			table.Cell(templ.Raw(e.AccountingPeriod), e.AccountingPeriod),
			table.Cell(templ.Raw(e.Date), e.Date),
			table.Cell(actions.RenderRowActions(actions.EditAction(fmt.Sprintf("%s/%s", c.basePath, e.ID))), nil),
		))
	}

	// The overview tab loads the first chunk embedded; later chunks and
	// searches only need rows.
	if r.URL.Query().Get("embedded") == "true" && params.Page == 1 {
		templ.Handler(table.EmbeddedContent(cfg), templ.WithStreaming()).ServeHTTP(w, r)
		return
	}
	templ.Handler(table.ContentHTMX(cfg), templ.WithStreaming()).ServeHTTP(w, r)
}

func (c *ExpenseController) tableConfig(r *http.Request, params composables.PaginationParams, total int, categories []viewmodels.CategoryOption) *table.TableConfig {
	pageCtx := composables.UsePageCtx(r.Context())
	cfg := table.NewTableConfig(
		pageCtx.T("NavigationLinks.Expenses"),
		c.basePath,
		// The overview shows several tables on one address, so each keeps
		// its column settings under its own key.
		table.WithID("finance-expenses"),
		table.WithSearchValue(table.UseSearchQuery(r)),
		table.WithInfiniteScroll(total > params.Page*params.Limit, params.Page, params.Limit),
	)
	cfg.AddCols(
		table.Column("category", pageCtx.T("Expenses.List.Category")),
		table.Column("amount", pageCtx.T("Expenses.List.Amount")),
		table.Column("accounting_period", pageCtx.T("Expenses.List.AccountingPeriod")),
		table.Column("date", pageCtx.T("Expenses.List.Date")),
		table.Column("actions", pageCtx.T("Actions"), table.WithClass("w-16")),
	)
	cfg.AddFilters(filters.CreatedAt(), financecomponents.CategoryFilter(
		"CategoryID", pageCtx.T("Expenses.Single.CategoryID"), categories, composables.GetLastQueryParam(r, "CategoryID"),
	))
	cfg.AddActions(
		export.ExportDropdown(export.ExportDropdownProps{
			Formats:   []export.ExportFormat{export.ExportFormatExcel, export.ExportFormatCSV, export.ExportFormatJSON},
			ExportURL: c.basePath + "/export",
			Label:     pageCtx.T("Expenses.List.Export"),
			Size:      button.SizeNormal,
			Attrs: templ.Attributes{
				"hx-include": "closest form",
				"hx-target":  "body",
				"hx-swap":    "none",
			},
		}),
		actions.RenderAction(actions.CreateAction(pageCtx.T("Expenses.List.New"), c.basePath+"/new")),
	)
	return cfg
}

func (c *ExpenseController) Export(
	r *http.Request,
	w http.ResponseWriter,
	excelService *coreservices.ExcelExportService,
) {
	if err := composables.CanUser(r.Context(), permissions.ExpenseRead); err != nil {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	format, ok := export.GetExportFormat(r)
	if !ok {
		http.Error(w, "Invalid export format", http.StatusBadRequest)
		return
	}

	ctx := r.Context()

	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		http.Error(w, "Error getting tenant ID", http.StatusInternalServerError)
		return
	}

	// Export all expenses without any filters
	query := `
		SELECT 
			ec.name as category_name,
			tr.amount,
			tr.accounting_period,
			tr.transaction_date as date,
			tr.comment,
			ex.created_at,
			ex.updated_at
		FROM expenses ex 
		LEFT JOIN transactions tr ON tr.id = ex.transaction_id
		LEFT JOIN expense_categories ec ON ec.id = ex.category_id
		WHERE ex.tenant_id = $1
		ORDER BY ex.created_at DESC`

	args := []interface{}{tenantID}

	// For now, only handle Excel export (as per the example)
	// TODO: Extend the exporter service to support other formats
	switch format {
	case export.ExportFormatExcel:
		queryObj := exportconfig.NewQuery(query, args...)
		config := exportconfig.New(exportconfig.WithFilename("expenses_export"))
		upload, err := excelService.ExportFromQuery(
			ctx,
			queryObj,
			config,
		)
		if err != nil {
			serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
			return
		}

		if htmx.IsHxRequest(r) {
			htmx.Redirect(w, upload.URL().String())
		} else {
			http.Redirect(w, r, upload.URL().String(), http.StatusSeeOther)
		}
	case export.ExportFormatCSV:
		http.Error(w, "CSV export not yet implemented", http.StatusNotImplemented)
	case export.ExportFormatJSON:
		http.Error(w, "JSON export not yet implemented", http.StatusNotImplemented)
	case export.ExportFormatTXT:
		http.Error(w, "TXT export not yet implemented", http.StatusNotImplemented)
	default:
		http.Error(w, "Invalid export format", http.StatusBadRequest)
	}
}

func (c *ExpenseController) GetEdit(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
	expenseService *services.ExpenseService,
) {
	id, err := shared.ParseUUID(r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	entity, err := expenseService.GetByID(r.Context(), id)
	if err != nil {
		logger.Errorf("Error retrieving expense: %v", err)
		http.Error(w, "Error retrieving expense", http.StatusInternalServerError)
		return
	}

	props := &expensesui.EditPageProps{
		Expense: mappers.ExpenseToViewModel(entity),
		Errors:  map[string]string{},
	}
	templ.Handler(expensesui.Edit(props), templ.WithStreaming()).ServeHTTP(w, r)
}

func (c *ExpenseController) Delete(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
	expenseService *services.ExpenseService,
) {
	id, err := shared.ParseUUID(r)
	if err != nil {
		logger.Errorf("Error parsing expense ID: %v", err)
		http.Error(w, "Error parsing id", http.StatusInternalServerError)
		return
	}

	if _, err := expenseService.Delete(r.Context(), id); err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}
	shared.Redirect(w, r, c.basePath)
}

func (c *ExpenseController) Update(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
	expenseService *services.ExpenseService,
	moneyAccountService *services.MoneyAccountService,
	expenseCategoryService *services.ExpenseCategoryService,
) {
	id, err := shared.ParseUUID(r)
	if err != nil {
		logger.Errorf("Error parsing expense ID: %v", err)
		http.Error(w, "Error parsing id", http.StatusInternalServerError)
		return
	}

	dto, err := composables.UseForm(&dtos.ExpenseUpdateDTO{}, r)
	if err != nil {
		logger.Errorf("Error parsing form: %v", err)
		http.Error(w, "Error parsing form", http.StatusBadRequest)
		return
	}

	existing, err := expenseService.GetByID(r.Context(), id)
	if errors.Is(err, persistence.ErrExpenseNotFound) {
		logger.Errorf("Expense not found: %v", err)
		http.Error(w, "Expense not found", http.StatusNotFound)
		return
	}
	if err != nil {
		logger.Errorf("Error retrieving expense: %v", err)
		http.Error(w, "Error retrieving expense", http.StatusInternalServerError)
		return
	}

	categoryID, err := uuid.Parse(dto.CategoryID)
	if err != nil {
		logger.Errorf("Invalid category ID: %v", err)
		http.Error(w, "Invalid category ID", http.StatusBadRequest)
		return
	}

	cat, err := expenseCategoryService.GetByID(r.Context(), categoryID)
	if errors.Is(err, persistence.ErrExpenseCategoryNotFound) {
		logger.Errorf("Expense category not found: %v", err)
		http.Error(w, "Expense category not found", http.StatusBadRequest)
		return
	}

	if err != nil {
		logger.Errorf("Error retrieving expense category: %v", err)
		http.Error(w, "Error retrieving expense category", http.StatusInternalServerError)
		return
	}

	if errorsMap, ok := dto.Ok(r.Context()); !ok {
		props := &expensesui.EditPageProps{
			Expense: mappers.ExpenseToViewModel(existing),
			Errors:  errorsMap,
		}
		templ.Handler(expensesui.EditForm(props), templ.WithStreaming()).ServeHTTP(w, r)
		return
	}

	entity, err := dto.Apply(existing, cat)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	if _, err := expenseService.Update(r.Context(), entity); err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	// Handle file attachments
	for _, uploadID := range dto.Attachments {
		if uploadID > 0 {
			if err := expenseService.AttachFileToExpense(r.Context(), id, uploadID); err != nil {
				logger.Errorf("Error attaching file to expense: %v", err)
				// Don't fail the entire operation
			}
		}
	}

	shared.Redirect(w, r, c.basePath)
}

func (c *ExpenseController) GetNew(
	r *http.Request,
	w http.ResponseWriter,
) {
	props := &expensesui.CreatePageProps{
		Errors:  map[string]string{},
		Expense: &viewmodels.Expense{},
	}
	templ.Handler(expensesui.New(props), templ.WithStreaming()).ServeHTTP(w, r)
}

func (c *ExpenseController) Create(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
	expenseService *services.ExpenseService,
	moneyAccountService *services.MoneyAccountService,
	expenseCategoryService *services.ExpenseCategoryService,
) {
	dto, err := composables.UseForm(&dtos.ExpenseCreateDTO{}, r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
		return
	}

	tenantID, err := composables.UseTenantID(r.Context())
	if err != nil {
		logger.Errorf("Error getting tenant ID: %v", err)
		http.Error(w, "Error getting tenant ID", http.StatusInternalServerError)
		return
	}

	categoryID, err := uuid.Parse(dto.CategoryID)
	if err != nil {
		logger.Errorf("Invalid category ID: %v", err)
		http.Error(w, "Invalid category ID", http.StatusBadRequest)
		return
	}

	accountID, err := uuid.Parse(dto.AccountID)
	if err != nil {
		logger.Errorf("Invalid account ID: %v", err)
		http.Error(w, "Invalid account ID", http.StatusBadRequest)
		return
	}

	cat, err := expenseCategoryService.GetByID(r.Context(), categoryID)
	if errors.Is(err, persistence.ErrExpenseCategoryNotFound) {
		logger.Errorf("Expense category not found: %v", err)
		http.Error(w, "Expense category not found", http.StatusBadRequest)
		return
	}
	if err != nil {
		logger.Errorf("Error retrieving expense category: %v", err)
		http.Error(w, "Error retrieving expense category", http.StatusInternalServerError)
		return
	}

	account, err := moneyAccountService.GetByID(r.Context(), accountID)
	if err != nil {
		logger.Errorf("Error retrieving account: %v", err)
		http.Error(w, "Error retrieving account", http.StatusInternalServerError)
		return
	}

	if errorsMap, ok := dto.Ok(r.Context()); !ok {
		entity, err := dto.ToEntityWithReferences(tenantID, account, cat)
		if err != nil {
			serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
			return
		}

		props := &expensesui.CreatePageProps{
			Errors:  errorsMap,
			Expense: mappers.ExpenseToViewModel(entity),
		}
		templ.Handler(expensesui.CreateForm(props), templ.WithStreaming()).ServeHTTP(w, r)
		return
	}

	entity, err := dto.ToEntityWithReferences(tenantID, account, cat)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	createdEntity, err := expenseService.Create(r.Context(), entity)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	// Handle file attachments
	for _, uploadID := range dto.Attachments {
		if uploadID > 0 {
			if err := expenseService.AttachFileToExpense(r.Context(), createdEntity.ID(), uploadID); err != nil {
				logger.Errorf("Error attaching file to expense: %v", err)
				// Don't fail the entire operation
			}
		}
	}

	shared.Redirect(w, r, c.basePath)
}

func (c *ExpenseController) GetAccountsSelect(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
	moneyAccountService *services.MoneyAccountService,
) {
	value := r.URL.Query().Get("value")
	form := r.URL.Query().Get("form")

	accounts, err := moneyAccountService.GetAll(r.Context())
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	attrs := templ.Attributes{"name": "AccountID"}
	if form != "" {
		attrs["form"] = form
	}

	props := &expensesui.AccountSelectProps{
		Value:    value,
		Accounts: mapping.MapViewModels(accounts, mappers.MoneyAccountToViewModel),
		Attrs:    attrs,
	}

	templ.Handler(expensesui.AccountSelect(props), templ.WithStreaming()).ServeHTTP(w, r)
}

func (c *ExpenseController) GetCategoriesSelect(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
	expenseCategoryService *services.ExpenseCategoryService,
) {
	value := r.URL.Query().Get("value")
	form := r.URL.Query().Get("form")

	categories, err := expenseCategoryService.GetAll(r.Context())
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	attrs := templ.Attributes{"name": "CategoryID"}
	if form != "" {
		attrs["form"] = form
	}

	props := &expensesui.CategorySelectProps{
		Value:      value,
		Categories: mapping.MapViewModels(categories, mappers.ExpenseCategoryToViewModel),
		Attrs:      attrs,
	}

	templ.Handler(expensesui.CategorySelect(props), templ.WithStreaming()).ServeHTTP(w, r)
}

// AttachFile attaches a file upload to an expense
func (c *ExpenseController) AttachFile(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
	expenseService *services.ExpenseService,
) {
	id, err := shared.ParseUUID(r)
	if err != nil {
		logger.Errorf("Error parsing expense ID: %v", err)
		http.Error(w, "Error parsing expense ID", http.StatusBadRequest)
		return
	}

	// Parse upload ID from form data
	uploadIDStr := r.FormValue("uploadId")
	if uploadIDStr == "" {
		logger.Error("Upload ID is required")
		http.Error(w, "Upload ID is required", http.StatusBadRequest)
		return
	}

	uploadID, err := strconv.ParseUint(uploadIDStr, 10, 32)
	if err != nil {
		logger.Errorf("Invalid upload ID: %v", err)
		http.Error(w, "Invalid upload ID", http.StatusBadRequest)
		return
	}

	err = expenseService.AttachFileToExpense(r.Context(), id, uint(uploadID))
	if err != nil {
		logger.Errorf("Error attaching file to expense: %v", err)
		http.Error(w, "Error attaching file", http.StatusInternalServerError)
		return
	}

	if htmx.IsHxRequest(r) {
		htmx.Redirect(w, fmt.Sprintf("%s/%s", c.basePath, id.String()))
	} else {
		http.Redirect(w, r, fmt.Sprintf("%s/%s", c.basePath, id.String()), http.StatusSeeOther)
	}
}

// DetachFile detaches a file upload from an expense
func (c *ExpenseController) DetachFile(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
	expenseService *services.ExpenseService,
) {
	id, err := shared.ParseUUID(r)
	if err != nil {
		logger.Errorf("Error parsing expense ID: %v", err)
		http.Error(w, "Error parsing expense ID", http.StatusBadRequest)
		return
	}

	// Parse upload ID from URL path
	uploadIDStr := mux.Vars(r)["uploadId"]
	uploadID, err := strconv.ParseUint(uploadIDStr, 10, 32)
	if err != nil {
		logger.Errorf("Invalid upload ID: %v", err)
		http.Error(w, "Invalid upload ID", http.StatusBadRequest)
		return
	}

	err = expenseService.DetachFileFromExpense(r.Context(), id, uint(uploadID))
	if err != nil {
		logger.Errorf("Error detaching file from expense: %v", err)
		http.Error(w, "Error detaching file", http.StatusInternalServerError)
		return
	}

	if htmx.IsHxRequest(r) {
		w.WriteHeader(http.StatusOK)
	} else {
		http.Redirect(w, r, fmt.Sprintf("%s/%s", c.basePath, id.String()), http.StatusSeeOther)
	}
}
