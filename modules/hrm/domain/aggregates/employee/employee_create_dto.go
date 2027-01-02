// Package employee provides this package.
package employee

import (
	"context"
	"fmt"
	"maps"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/currency"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/country"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/tax"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/intl"
	"github.com/iota-uz/iota-sdk/pkg/money"
	"github.com/iota-uz/iota-sdk/pkg/serrors/validate"
	"github.com/iota-uz/iota-sdk/pkg/shared"
)

func parseTin(v string) (tax.Tin, error) {
	if v == "" {
		return tax.NilTin, nil
	}
	return tax.NewTin(v, country.Uzbekistan)
}

func parsePin(v string) (tax.Pin, error) {
	if v == "" {
		return tax.NilPin, nil
	}
	return tax.NewPin(v, country.Uzbekistan)
}

type CreateDTO struct {
	FirstName         string `validate:"required"`
	LastName          string `validate:"required"`
	MiddleName        string
	Email             string   `validate:"required,email"`
	Phone             string   `validate:"required"`
	Salary            *float64 `validate:"required,gte=0"`
	Tin               string
	Pin               string
	BirthDate         shared.DateOnly
	HireDate          shared.DateOnly
	ResignationDate   shared.DateOnly
	PrimaryLanguage   string
	SecondaryLanguage string
	AvatarID          uint
	Notes             string
	Level             Level
	EmploymentStatus  EmploymentStatus
	// Positions are position names; EmployeeService finds or creates them.
	Positions []string `form:"Position"`
}

// SalaryAmount returns the submitted salary, or 0 when none was submitted.
// A nil Salary is rejected by Ok; zero itself is a valid salary.
func (d *CreateDTO) SalaryAmount() float64 {
	if d.Salary == nil {
		return 0
	}
	return *d.Salary
}

func (d *CreateDTO) Ok(ctx context.Context) (map[string]string, bool) {
	l, ok := intl.UseLocalizer(ctx)
	if !ok {
		panic(intl.ErrNoLocalizer)
	}

	// Create validation errors collection
	validationErrors := make(map[string]error)

	// Process standard validator errors
	errs := constants.Validate.Struct(d)
	if errs != nil {
		validatorErrs := errs.(validator.ValidationErrors)

		// Field name mapping function
		getFieldLocaleKey := func(field string) string {
			switch field {
			case "FirstName", "LastName", "MiddleName", "Email", "Phone", "BirthDate",
				"HireDate", "ResignationDate", "PrimaryLanguage", "SecondaryLanguage":
				return fmt.Sprintf("Employees.Public.%s.Label", field)
			case "Salary", "Tin", "Pin":
				return fmt.Sprintf("Employees.Private.%s.Label", field)
			default:
				return ""
			}
		}

		// Process validator errors to our custom format
		for field, err := range validate.Fields(validatorErrs, getFieldLocaleKey) {
			validationErrors[field] = err
		}
	}

	// Custom TIN validation
	if d.Tin != "" {
		if _, err := parseTin(d.Tin); err != nil {
			validationErrors["Tin"] = validate.TIN(
				"Tin",
				"Employees.Private.TIN.Label",
				err.Error(),
			)
		}
	}

	// Custom PIN validation
	if d.Pin != "" {
		if _, err := parsePin(d.Pin); err != nil {
			validationErrors["Pin"] = validate.PIN(
				"Pin",
				"Employees.Private.Pin.Label",
				err.Error(),
			)
		}
	}

	maps.Copy(validationErrors, validateJobInfo(d.Level, d.EmploymentStatus, d.Positions))

	// Localize all validation errors
	errorMessages := validate.Map(validationErrors, l)
	return errorMessages, len(errorMessages) == 0
}

func (d *CreateDTO) ToEntity() (Employee, error) {
	mail, err := internet.NewEmail(d.Email)
	if err != nil {
		return nil, err
	}
	tin, err := parseTin(d.Tin)
	if err != nil {
		return nil, err
	}
	pin, err := parsePin(d.Pin)
	if err != nil {
		return nil, err
	}
	if err := jobInfoError(d.Level, d.EmploymentStatus, d.Positions); err != nil {
		return nil, err
	}
	opts := []Option{WithLevel(d.Level), WithEmploymentStatus(d.EmploymentStatus)}
	if d.AvatarID != 0 {
		opts = append(opts, WithAvatarID(d.AvatarID))
	}
	if d.Notes != "" {
		opts = append(opts, WithNotes(d.Notes))
	}
	if !time.Time(d.ResignationDate).IsZero() {
		resignationDate := time.Time(d.ResignationDate)
		opts = append(opts, WithResignationDate(&resignationDate))
	}
	if !time.Time(d.BirthDate).IsZero() {
		opts = append(opts, WithBirthDate(time.Time(d.BirthDate)))
	}

	return New(
		d.FirstName,
		d.LastName,
		d.MiddleName,
		d.Phone,
		mail,
		money.NewFromFloat(d.SalaryAmount(), string(currency.UsdCode)),
		tin,
		pin,
		NewLanguage(d.PrimaryLanguage, d.SecondaryLanguage),
		time.Time(d.HireDate),
		opts...,
	), nil
}
