// Package categorytree defines the hierarchy rules for finance categories.
package categorytree

import (
	"errors"

	"github.com/google/uuid"
)

var (
	ErrInvalidParent = errors.New("parent must be a top-level category of the same tenant")
	ErrHasChildren   = errors.New("category has subcategories")
)

type Category interface {
	ID() uuid.UUID
	TenantID() uuid.UUID
	ParentID() (uuid.UUID, bool)
	HasChildren() bool
}

func ValidateParent(id, tenantID uuid.UUID, hasChildren bool, parent Category) error {
	if parent == nil {
		return nil
	}
	if hasChildren {
		return ErrHasChildren
	}
	if _, nested := parent.ParentID(); nested || parent.ID() == id || parent.TenantID() != tenantID {
		return ErrInvalidParent
	}
	return nil
}

func ValidateDelete(category Category) error {
	if category.HasChildren() {
		return ErrHasChildren
	}
	return nil
}
