// Package controllers provides this package.
package controllers

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/a-h/templ"
	"github.com/go-faster/errors"
	"github.com/gorilla/mux"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/currency"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/tax"
	"github.com/iota-uz/iota-sdk/modules/hrm/domain/aggregates/employee"
	"github.com/iota-uz/iota-sdk/modules/hrm/presentation/mappers"
	"github.com/iota-uz/iota-sdk/modules/hrm/presentation/templates/pages/employees"
	"github.com/iota-uz/iota-sdk/modules/hrm/presentation/viewmodels"
	"github.com/iota-uz/iota-sdk/modules/hrm/services"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/intl"
	"github.com/iota-uz/iota-sdk/pkg/mapping"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	"github.com/iota-uz/iota-sdk/pkg/money"
	"github.com/iota-uz/iota-sdk/pkg/serrors/serrorhttp"
	"github.com/iota-uz/iota-sdk/pkg/serrors/validate"
	"github.com/iota-uz/iota-sdk/pkg/shared"
)

type EmployeeController struct {
	employeeService *services.EmployeeService
	basePath        string
}

func NewEmployeeController(employeeService *services.EmployeeService) application.Controller {
	return &EmployeeController{
		employeeService: employeeService,
		basePath:        "/hrm/employees",
	}
}

func (c *EmployeeController) Descriptor() application.ControllerDescriptor {
	return application.Descriptor("hrm.employee", 0, application.Route("", c.basePath)).
		WithNav(application.NavNode{
			ID:       "hrm.employee",
			Parent:   "hrm",
			TitleKey: "NavigationLinks.Employees",
			Path:     c.basePath,
		})
}

func (c *EmployeeController) Register(r *mux.Router) {
	commonMiddleware := []mux.MiddlewareFunc{
		middleware.Authorize(),
		middleware.RedirectNotAuthenticated(),
		middleware.ProvideUser(),
		middleware.ProvideDynamicLogo(),
		middleware.NavItems(),
		middleware.WithPageContext(),
	}
	getRouter := r.PathPrefix(c.basePath).Subrouter()
	getRouter.Use(commonMiddleware...)
	getRouter.HandleFunc("", c.List).Methods(http.MethodGet)
	getRouter.HandleFunc("/{id:[0-9]+}", c.GetEdit).Methods(http.MethodGet)
	getRouter.HandleFunc("/new", c.GetNew).Methods(http.MethodGet)

	setRouter := r.PathPrefix(c.basePath).Subrouter()
	setRouter.Use(commonMiddleware...)
	setRouter.HandleFunc("", c.Create).Methods(http.MethodPost)
	setRouter.HandleFunc("/{id:[0-9]+}", c.Update).Methods(http.MethodPost)
	setRouter.HandleFunc("/{id:[0-9]+}", c.Delete).Methods(http.MethodDelete)
}

func (c *EmployeeController) List(w http.ResponseWriter, r *http.Request) {
	params := composables.UsePaginated(r)
	status, _ := employee.ParseStatus(r.URL.Query().Get("status"))
	employeeEntities, err := c.employeeService.GetPaginated(r.Context(), &employee.FindParams{
		Limit:  params.Limit,
		Offset: params.Offset,
		SortBy: []string{"id"},
		Status: status,
	})
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, errors.Wrap(err, "Error retrieving employees"), http.StatusInternalServerError, nil)
		return
	}
	isHxRequest := len(r.Header.Get("Hx-Request")) > 0
	props := &employees.IndexPageProps{
		Employees: mapping.MapViewModels(employeeEntities, mappers.EmployeeToViewModel),
		NewURL:    fmt.Sprintf("%s/new", c.basePath),
		Status:    string(status),
	}
	if isHxRequest {
		templ.Handler(employees.EmployeesTable(props), templ.WithStreaming()).ServeHTTP(w, r)
	} else {
		templ.Handler(employees.Index(props), templ.WithStreaming()).ServeHTTP(w, r)
	}
}

func (c *EmployeeController) GetNew(w http.ResponseWriter, r *http.Request) {
	entity := employee.New(
		"",
		"",
		"",
		"",
		nil,
		money.NewFromFloat(0, string(currency.UsdCode)),
		tax.NilTin,
		tax.NilPin,
		employee.NewLanguage("", ""),
		time.Now(),
	)
	props := &employees.CreatePageProps{
		Errors:   map[string]string{},
		Employee: mappers.EmployeeToViewModel(entity),
		PostPath: c.basePath,

		PositionOptions: c.positionOptions(r.Context()),
	}
	templ.Handler(employees.New(props), templ.WithStreaming()).ServeHTTP(w, r)
}

func (c *EmployeeController) GetEdit(w http.ResponseWriter, r *http.Request) {
	id, err := shared.ParseID(r)
	if err != nil {
		http.Error(w, "Error parsing id", http.StatusInternalServerError)
		return
	}

	entity, err := c.employeeService.GetByID(r.Context(), id)
	if err != nil {
		http.Error(w, "Error retrieving account", http.StatusInternalServerError)
		return
	}
	props := &employees.EditPageProps{
		Employee:  mappers.EmployeeToViewModel(entity),
		Errors:    map[string]string{},
		SaveURL:   fmt.Sprintf("%s/%d", c.basePath, id),
		DeleteURL: fmt.Sprintf("%s/%d", c.basePath, id),

		PositionOptions: c.positionOptions(r.Context()),
	}
	templ.Handler(employees.Edit(props), templ.WithStreaming()).ServeHTTP(w, r)
}

// positionOptions are the suggestions of the position input. The form works
// without them, so a failure is only logged.
func (c *EmployeeController) positionOptions(ctx context.Context) []string {
	names, err := c.employeeService.PositionNames(ctx)
	if err != nil {
		composables.UseLogger(ctx).WithError(err).Error("failed to list position names")
	}
	return names
}

// salaryFieldValue is the salary text for re-rendering the form; an unsubmitted
// salary stays blank so that it cannot turn into a valid 0.00 on resubmission.
func salaryFieldValue(dto *employee.CreateDTO) string {
	if dto.Salary == nil {
		return ""
	}
	return strconv.FormatFloat(*dto.Salary, 'f', 2, 64)
}

func (c *EmployeeController) Create(w http.ResponseWriter, r *http.Request) {
	dto, err := composables.UseForm(&employee.CreateDTO{}, r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	if errorsMap, ok := dto.Ok(r.Context()); !ok {
		props := &employees.CreatePageProps{
			Errors: errorsMap,
			Employee: &viewmodels.Employee{
				FirstName:       dto.FirstName,
				LastName:        dto.LastName,
				Email:           dto.Email,
				Phone:           dto.Phone,
				Salary:          salaryFieldValue(dto),
				BirthDate:       time.Time(dto.BirthDate).Format(time.DateOnly),
				HireDate:        time.Time(dto.HireDate).Format(time.DateOnly),
				ResignationDate: time.Time(dto.ResignationDate).Format(time.DateOnly),
				Tin:             dto.Tin,
				Pin:             dto.Pin,
				Notes:           dto.Notes,

				Positions:        employee.PositionNames(dto.Positions),
				Level:            string(dto.Level),
				EmploymentStatus: string(dto.EmploymentStatus),
			},
			PostPath: c.basePath,

			PositionOptions: c.positionOptions(r.Context()),
		}
		templ.Handler(employees.CreateForm(props), templ.WithStreaming()).ServeHTTP(w, r)
		return
	}

	err = composables.InTx(r.Context(), func(txCtx context.Context) error {
		return c.employeeService.Create(txCtx, dto)
	})
	if err != nil {
		l, ok := intl.UseLocalizer(r.Context())
		if !ok {
			serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
			return
		}

		// Check if it's a domain validation error (TIN/PIN)
		validationErrors := make(map[string]error)
		if errors.Is(err, tax.ErrInvalidTin) {
			validationErrors["Tin"] = validate.TIN(
				"Tin",
				"Employees.Private.TIN.Label",
				err.Error(),
			)
		} else if errors.Is(err, tax.ErrInvalidPin) {
			validationErrors["Pin"] = validate.PIN(
				"Pin",
				"Employees.Private.Pin.Label",
				err.Error(),
			)
		} else {
			serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
			return
		}

		// Localize validation errors
		errorsMap := validate.Map(validationErrors, l)

		// Re-render form with errors
		props := &employees.CreatePageProps{
			Errors: errorsMap,
			Employee: &viewmodels.Employee{
				FirstName:       dto.FirstName,
				LastName:        dto.LastName,
				Email:           dto.Email,
				Phone:           dto.Phone,
				Salary:          salaryFieldValue(dto),
				BirthDate:       time.Time(dto.BirthDate).Format(time.DateOnly),
				HireDate:        time.Time(dto.HireDate).Format(time.DateOnly),
				ResignationDate: time.Time(dto.ResignationDate).Format(time.DateOnly),
				Tin:             dto.Tin,
				Pin:             dto.Pin,
				Notes:           dto.Notes,

				Positions:        employee.PositionNames(dto.Positions),
				Level:            string(dto.Level),
				EmploymentStatus: string(dto.EmploymentStatus),
			},
			PostPath: c.basePath,

			PositionOptions: c.positionOptions(r.Context()),
		}
		templ.Handler(employees.CreateForm(props), templ.WithStreaming()).ServeHTTP(w, r)
		return
	}

	shared.Redirect(w, r, c.basePath)
}

func (c *EmployeeController) Update(w http.ResponseWriter, r *http.Request) {
	id, err := shared.ParseID(r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
		return
	}
	dto, err := composables.UseForm(&employee.UpdateDTO{}, r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
		return
	}
	errorsMap, ok := dto.Ok(r.Context())
	if ok {
		err := composables.InTx(r.Context(), func(txCtx context.Context) error {
			return c.employeeService.Update(txCtx, id, dto)
		})
		if err != nil {
			l, ok := intl.UseLocalizer(r.Context())
			if !ok {
				serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
				return
			}

			// Check if it's a domain validation error (TIN/PIN)
			validationErrors := make(map[string]error)
			if errors.Is(err, tax.ErrInvalidTin) {
				validationErrors["Tin"] = validate.TIN(
					"Tin",
					"Employees.Private.TIN.Label",
					err.Error(),
				)
			} else if errors.Is(err, tax.ErrInvalidPin) {
				validationErrors["Pin"] = validate.PIN(
					"Pin",
					"Employees.Private.Pin.Label",
					err.Error(),
				)
			} else {
				serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
				return
			}

			// Localize validation errors
			errorsMap = validate.Map(validationErrors, l)

			// Re-render form with errors
			entity, err := c.employeeService.GetByID(r.Context(), id)
			if err != nil {
				http.Error(w, "Error retrieving employee", http.StatusInternalServerError)
				return
			}
			props := &employees.EditPageProps{
				Employee:  mappers.EmployeeToViewModel(entity),
				Errors:    errorsMap,
				SaveURL:   fmt.Sprintf("%s/%d", c.basePath, id),
				DeleteURL: fmt.Sprintf("%s/%d", c.basePath, id),

				PositionOptions: c.positionOptions(r.Context()),
			}
			templ.Handler(employees.EditForm(props), templ.WithStreaming()).ServeHTTP(w, r)
			return
		}
	} else {
		entity, err := c.employeeService.GetByID(r.Context(), id)
		if err != nil {
			http.Error(w, "Error retrieving employee", http.StatusInternalServerError)
			return
		}
		props := &employees.EditPageProps{
			Employee:  mappers.EmployeeToViewModel(entity),
			Errors:    errorsMap,
			SaveURL:   fmt.Sprintf("%s/%d", c.basePath, id),
			DeleteURL: fmt.Sprintf("%s/%d", c.basePath, id),

			PositionOptions: c.positionOptions(r.Context()),
		}
		templ.Handler(employees.EditForm(props), templ.WithStreaming()).ServeHTTP(w, r)
		return
	}
	shared.Redirect(w, r, c.basePath)
}

func (c *EmployeeController) Delete(w http.ResponseWriter, r *http.Request) {
	id, err := shared.ParseID(r)
	if err != nil {
		http.Error(w, "Error parsing id", http.StatusInternalServerError)
		return
	}
	err = composables.InTx(r.Context(), func(txCtx context.Context) error {
		_, err := c.employeeService.Delete(txCtx, id)
		return err
	})
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}
	shared.Redirect(w, r, c.basePath)
}
