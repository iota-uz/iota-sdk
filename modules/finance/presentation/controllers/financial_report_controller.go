// Package controllers provides this package.
package controllers

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/a-h/templ"
	"github.com/gorilla/mux"
	"github.com/iota-uz/iota-sdk/modules/finance/infrastructure/query"
	"github.com/iota-uz/iota-sdk/modules/finance/presentation/mappers"
	reports "github.com/iota-uz/iota-sdk/modules/finance/presentation/templates/pages/reports"
	"github.com/iota-uz/iota-sdk/modules/finance/services"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/di"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	"github.com/iota-uz/iota-sdk/pkg/serrors/serrorhttp"
)

type FinancialReportController struct {
	financialReportService *services.FinancialReportService
	queryRepo              query.FinancialReportsQueryRepository
	basePath               string
}

// NewFinancialReportController takes the query repository as a constructor
// parameter so the composition container can swap it out — previously this
// code called query.NewPgFinancialReportsQueryRepository() inline, which
// pulled infrastructure into the presentation layer and blocked
// tests/overrides from substituting an alternative implementation.
func NewFinancialReportController(
	financialReportService *services.FinancialReportService,
	queryRepo query.FinancialReportsQueryRepository,
) application.Controller {
	return &FinancialReportController{
		financialReportService: financialReportService,
		queryRepo:              queryRepo,
		basePath:               "/finance/reports",
	}
}

func (c *FinancialReportController) Descriptor() application.ControllerDescriptor {
	return application.Descriptor("finance.financial_report", 0, application.Route("", c.basePath+"/income-statement")).
		WithNav(application.NavNode{
			ID:       "finance.financial_report",
			Parent:   "finance.reports",
			TitleKey: "NavigationLinks.IncomeStatement",
			Path:     c.basePath + "/income-statement",
			Order:    10,
		})
}

func (c *FinancialReportController) Register(r *mux.Router) {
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

	// Income statement routes
	router.HandleFunc("/income-statement", di.H(c.GetIncomeStatementPage)).Methods(http.MethodGet)
	router.HandleFunc("/income-statement/generate", c.GenerateIncomeStatement).Methods(http.MethodPost)
	router.HandleFunc("/income-statement/data", c.GetIncomeStatementData).Methods(http.MethodGet)
}

// GetIncomeStatementPage renders the income statement page
func (c *FinancialReportController) GetIncomeStatementPage(w http.ResponseWriter, r *http.Request, expenseCategories *services.ExpenseCategoryService, paymentCategories *services.PaymentCategoryService) {
	ctx, err := reportCategoryContext(r)
	if err != nil {
		http.Error(w, "Invalid category", http.StatusBadRequest)
		return
	}

	// Set default date range (current fiscal year - Jan 1 to Dec 31)
	now := time.Now()
	startOfYear := time.Date(now.Year(), 1, 1, 0, 0, 0, 0, now.Location())
	endOfYear := time.Date(now.Year(), 12, 31, 23, 59, 59, 0, now.Location())

	// Set default form values
	formData := map[string]interface{}{
		"startDate": startOfYear.Format("2006-01-02"),
		"endDate":   endOfYear.Format("2006-01-02"),
	}
	if err := addReportCategoryOptions(ctx, formData, expenseCategories, paymentCategories); err != nil {
		serrorhttp.WriteTextContext(ctx, w, err, http.StatusInternalServerError, nil)
		return
	}

	// Automatically generate the current fiscal year income statement
	incomeStatement, err := c.financialReportService.GenerateIncomeStatement(
		ctx,
		startOfYear,
		endOfYear,
	)

	var reportComponent templ.Component
	if err != nil {
		// If there's an error, show the form without the report
		reportComponent = reports.IncomeStatementPage(formData)
	} else {
		// Get monthly data for proper breakdown
		monthlyIncomeData, err := c.queryRepo.GetMonthlyIncomeByCategory(ctx, startOfYear, endOfYear)
		if err != nil {
			// If monthly data fails, fall back to basic view
			viewModel := mappers.ToIncomeStatementViewModel(incomeStatement)
			reportComponent = reports.IncomeStatementPageWithReport(formData, viewModel)
		} else {
			monthlyExpenseData, err := c.queryRepo.GetMonthlyExpensesByCategory(ctx, startOfYear, endOfYear)
			if err != nil {
				// If monthly expense data fails, fall back to basic view
				viewModel := mappers.ToIncomeStatementViewModel(incomeStatement)
				reportComponent = reports.IncomeStatementPageWithReport(formData, viewModel)
			} else {
				// Convert to view model with monthly breakdown
				viewModel := mappers.ToIncomeStatementViewModelWithMonthlyData(incomeStatement, monthlyIncomeData, monthlyExpenseData)
				reportComponent = reports.IncomeStatementPageWithReport(formData, viewModel)
			}
		}
	}

	templ.Handler(reportComponent, templ.WithStreaming()).ServeHTTP(w, r)
}

// GenerateIncomeStatement handles form submission for income statement generation
func (c *FinancialReportController) GenerateIncomeStatement(w http.ResponseWriter, r *http.Request) {
	ctx, err := reportCategoryContext(r)
	if err != nil {
		http.Error(w, "Invalid category", http.StatusBadRequest)
		return
	}

	// Parse form data
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form data", http.StatusBadRequest)
		return
	}

	// Parse start date
	startDateStr := r.FormValue("start_date")
	startDate, err := time.Parse("2006-01-02", startDateStr)
	if err != nil {
		http.Error(w, "Invalid start date format", http.StatusBadRequest)
		return
	}

	// Parse end date
	endDateStr := r.FormValue("end_date")
	endDate, err := time.Parse("2006-01-02", endDateStr)
	if err != nil {
		http.Error(w, "Invalid end date format", http.StatusBadRequest)
		return
	}

	// Validate date range
	if startDate.After(endDate) {
		http.Error(w, "Start date must be before end date", http.StatusBadRequest)
		return
	}

	// Generate income statement
	incomeStatement, err := c.financialReportService.GenerateIncomeStatement(
		ctx,
		startDate,
		endDate,
	)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	// Get monthly data for proper breakdown
	monthlyIncomeData, err := c.queryRepo.GetMonthlyIncomeByCategory(ctx, startDate, endDate)
	if err != nil {
		// If monthly data fails, fall back to basic view
		viewModel := mappers.ToIncomeStatementViewModel(incomeStatement)
		component := reports.IncomeStatementReport(viewModel)
		templ.Handler(component, templ.WithStreaming()).ServeHTTP(w, r)
		return
	}

	monthlyExpenseData, err := c.queryRepo.GetMonthlyExpensesByCategory(ctx, startDate, endDate)
	if err != nil {
		// If monthly expense data fails, fall back to basic view
		viewModel := mappers.ToIncomeStatementViewModel(incomeStatement)
		component := reports.IncomeStatementReport(viewModel)
		templ.Handler(component, templ.WithStreaming()).ServeHTTP(w, r)
		return
	}

	// Convert to view model with monthly breakdown
	viewModel := mappers.ToIncomeStatementViewModelWithMonthlyData(incomeStatement, monthlyIncomeData, monthlyExpenseData)
	component := reports.IncomeStatementReport(viewModel)
	templ.Handler(component, templ.WithStreaming()).ServeHTTP(w, r)
}

// GetIncomeStatementData returns income statement data as JSON for AJAX requests
func (c *FinancialReportController) GetIncomeStatementData(w http.ResponseWriter, r *http.Request) {
	ctx, err := reportCategoryContext(r)
	if err != nil {
		http.Error(w, "Invalid category", http.StatusBadRequest)
		return
	}

	// Parse query parameters
	startDateStr := r.URL.Query().Get("start_date")
	endDateStr := r.URL.Query().Get("end_date")

	// Parse dates
	startDate, err := time.Parse("2006-01-02", startDateStr)
	if err != nil {
		http.Error(w, "Invalid start date format", http.StatusBadRequest)
		return
	}

	endDate, err := time.Parse("2006-01-02", endDateStr)
	if err != nil {
		http.Error(w, "Invalid end date format", http.StatusBadRequest)
		return
	}

	// Validate date range
	if startDate.After(endDate) {
		http.Error(w, "Start date must be before end date", http.StatusBadRequest)
		return
	}

	// Generate income statement
	w.Header().Set("Content-Type", "application/json")

	incomeStatement, err := c.financialReportService.GenerateIncomeStatement(
		ctx,
		startDate,
		endDate,
	)
	if err != nil {
		http.Error(w, "Failed to generate income statement", http.StatusInternalServerError)
		return
	}

	// Get monthly data for proper breakdown
	monthlyIncomeData, err := c.queryRepo.GetMonthlyIncomeByCategory(ctx, startDate, endDate)
	if err != nil {
		// If monthly data fails, fall back to basic view
		viewModel := mappers.ToIncomeStatementViewModel(incomeStatement)
		response := mappers.ToIncomeStatementResponseDTO(viewModel)
		if err := json.NewEncoder(w).Encode(response); err != nil {
			http.Error(w, "Failed to encode response", http.StatusInternalServerError)
		}
		return
	}

	monthlyExpenseData, err := c.queryRepo.GetMonthlyExpensesByCategory(ctx, startDate, endDate)
	if err != nil {
		// If monthly expense data fails, fall back to basic view
		viewModel := mappers.ToIncomeStatementViewModel(incomeStatement)
		response := mappers.ToIncomeStatementResponseDTO(viewModel)
		if err := json.NewEncoder(w).Encode(response); err != nil {
			http.Error(w, "Failed to encode response", http.StatusInternalServerError)
		}
		return
	}

	// Convert to view model with monthly breakdown
	viewModel := mappers.ToIncomeStatementViewModelWithMonthlyData(incomeStatement, monthlyIncomeData, monthlyExpenseData)
	response := mappers.ToIncomeStatementResponseDTO(viewModel)
	if err := json.NewEncoder(w).Encode(response); err != nil {
		http.Error(w, "Failed to encode response", http.StatusInternalServerError)
	}
}
