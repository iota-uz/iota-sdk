// Package viewmodels provides this package.
package viewmodels

type Employee struct {
	ID              string
	FirstName       string
	LastName        string
	MiddleName      string
	Email           string
	Phone           string
	Salary          string
	BirthDate       string
	Tin             string
	Pin             string
	HireDate        string
	ResignationDate string
	Status          string
	Notes           string
	CreatedAt       string
	UpdatedAt       string

	Positions        []string
	Level            string
	EmploymentStatus string
}
