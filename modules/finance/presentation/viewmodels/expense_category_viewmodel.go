// Package viewmodels provides this package.
package viewmodels

type ExpenseCategory struct {
	ParentID    string
	ParentName  string
	HasChildren bool
	ID          string
	Name        string
	Description string
	IsCOGS      bool
	CreatedAt   string
	UpdatedAt   string
}

func (c *ExpenseCategory) CategoryOption() CategoryOption {
	return CategoryOption{ID: c.ID, Name: c.Name, ParentID: c.ParentID}
}
