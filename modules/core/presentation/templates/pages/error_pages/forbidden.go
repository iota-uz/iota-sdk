package error_pages

import (
	"context"
	"net/http"

	"github.com/a-h/templ"

	"github.com/iota-uz/iota-sdk/components/accessrequest"
	pkgaccess "github.com/iota-uz/iota-sdk/pkg/accessrequest"
	"github.com/iota-uz/iota-sdk/pkg/htmx"
)

type forbiddenModel struct {
	Target    pkgaccess.Target
	HasTarget bool
	State     pkgaccess.State
}

func newForbiddenModel(ctx context.Context) forbiddenModel {
	target, ok := pkgaccess.DeniedFrom(ctx)
	if !ok {
		return forbiddenModel{}
	}
	return forbiddenModel{Target: target, HasTarget: true, State: accessrequest.LookupState(ctx, target)}
}

// Visible reports whether the screen offers the request control.
func (m forbiddenModel) Visible() bool {
	return m.HasTarget && m.State.Visible()
}

// IsFragmentRequest reports whether a 403 for r replaces a region of the page
// (an HTMX request that is neither boosted navigation nor history restore)
// rather than the whole page.
func IsFragmentRequest(r *http.Request) bool {
	return htmx.IsHxRequest(r) && !htmx.IsBoosted(r) && !htmx.IsHistoryRestoreRequest(r)
}

// ForbiddenFor returns the 403 screen that fits r: the region fragment for an
// HTMX request, the page otherwise.
func ForbiddenFor(r *http.Request) templ.Component {
	if IsFragmentRequest(r) {
		return ForbiddenFragment()
	}
	return Forbidden()
}

// WriteForbidden writes a 403 response with the screen that fits r. target,
// when valid, names the denied operation so the screen offers a request for
// it. The X-Iota-Access-Denied header lets the browser swap the screen into
// the page for HTMX requests.
func WriteForbidden(w http.ResponseWriter, r *http.Request, target pkgaccess.Target) error {
	ctx := pkgaccess.WithDenied(r.Context(), target)
	kind := "page"
	if IsFragmentRequest(r) {
		kind = "fragment"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set(pkgaccess.DeniedHeader, kind)
	w.Header().Add("Vary", "HX-Request")
	w.WriteHeader(http.StatusForbidden)
	return ForbiddenFor(r).Render(ctx, w)
}
