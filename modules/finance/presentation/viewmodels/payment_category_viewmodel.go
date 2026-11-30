// Package viewmodels provides this package.
package viewmodels

type PaymentCategory struct {
	ParentID    string
	ParentName  string
	HasChildren bool
	ID          string
	Name        string
	Description string
	CreatedAt   string
	UpdatedAt   string
}

func (c *PaymentCategory) CategoryOption() CategoryOption {
	return CategoryOption{ID: c.ID, Name: c.Name, ParentID: c.ParentID}
}
