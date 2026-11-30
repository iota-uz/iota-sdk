package controllers

import (
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/finance/domain/categorytree"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/htmx"
)

func categoryFilterID(r *http.Request) (uuid.UUID, error) {
	value := composables.GetLastQueryParam(r, "CategoryID")
	if value == "" {
		return uuid.Nil, nil
	}
	return uuid.Parse(value)
}

func categoryConflictMessage(r *http.Request, err error) string {
	page := composables.UsePageCtx(r.Context())
	switch {
	case errors.Is(err, categorytree.ErrHasChildren):
		return page.T("CategoryHierarchy.HasSubcategories")
	case errors.Is(err, categorytree.ErrInvalidParent):
		return page.T("CategoryHierarchy.InvalidParent")
	default:
		return ""
	}
}

func writeCategoryConflict(w http.ResponseWriter, r *http.Request, message string) {
	if htmx.IsHxRequest(r) {
		htmx.ToastError(w, message, "")
	}
	http.Error(w, message, http.StatusConflict)
}
