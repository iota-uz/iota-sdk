package controllers

import (
	"net/http"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/templates/pages/error_pages"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	"github.com/iota-uz/iota-sdk/pkg/serrors/serrorhttp"
)

// respondUserError answers a failed operation guarded by perm: the standard
// 403 screen for a missing permission, 404 for a missing record, and 500 only
// for an error nobody classified.
func respondUserError(w http.ResponseWriter, r *http.Request, err error, perm permission.Permission) {
	switch {
	case respondPrivilegeDenied(w, r, err):
	case serrors.HasCode(err, serrors.PermissionDenied):
		RenderForbiddenFor(w, r, perm)
	case serrors.HasCode(err, serrors.NotFound) && !error_pages.IsFragmentRequest(r):
		handler404(w, r)
	case serrors.HasCode(err, serrors.Internal):
		// serrorhttp logs only the classification, and an unclassified failure
		// has none, so the cause goes to the server log here.
		composables.UseLogger(r.Context()).WithError(err).Error("user operation failed")
		serrorhttp.WriteText(w, err, http.StatusInternalServerError, nil)
	default:
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
	}
}
