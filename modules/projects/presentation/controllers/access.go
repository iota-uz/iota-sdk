package controllers

import (
	"net/http"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/serrors/serrorhttp"
)

// needs refuses the request of a user without perm before the handler reads it.
func needs(perm permission.Permission, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := composables.CanUser(r.Context(), perm); err != nil {
			serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusForbidden, nil)
			return
		}
		next(w, r)
	}
}
