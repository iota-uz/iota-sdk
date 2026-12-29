//nolint:staticcheck // ST1003 package name follows directory naming
package error_pages

import (
	"context"
	"net/http"

	"github.com/a-h/templ"

	"github.com/iota-uz/iota-sdk/components/accessrequest"
	pkgaccess "github.com/iota-uz/iota-sdk/pkg/accessrequest"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/htmx"
)

type forbiddenModel struct {
	Target    pkgaccess.Target
	HasTarget bool
	State     pkgaccess.State
	Failed    bool
	Next      string
}

type requestFailedKey struct{}

func newForbiddenModel(ctx context.Context) forbiddenModel {
	target, ok := pkgaccess.DeniedFrom(ctx)
	if !ok {
		return forbiddenModel{}
	}
	failed, _ := ctx.Value(requestFailedKey{}).(bool)
	return forbiddenModel{
		Target:    target,
		HasTarget: true,
		State:     accessrequest.LookupState(ctx, target),
		Failed:    failed,
		Next:      pkgaccess.NextFrom(ctx),
	}
}

// Visible reports whether the screen offers the request control.
func (m forbiddenModel) Visible() bool {
	return m.HasTarget && (m.Failed || m.State.Visible())
}

// HasMainAction reports whether the request control carries the main button of
// the screen: send the request, or reload once it is approved.
func (m forbiddenModel) HasMainAction() bool {
	return m.Visible() && (m.State.CanSubmit() || m.State.Status == pkgaccess.StatusApproved)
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
	return writeForbidden(w, r.WithContext(pkgaccess.WithDenied(r.Context(), target)))
}

// WriteRequestFailed writes the 403 screen for target with its request
// control in the failed state: the answer to a submission without JavaScript
// that the host could not take.
func WriteRequestFailed(w http.ResponseWriter, r *http.Request, target pkgaccess.Target) error {
	ctx := context.WithValue(pkgaccess.WithDenied(r.Context(), target), requestFailedKey{}, true)
	return writeForbidden(w, r.WithContext(ctx))
}

func writeForbidden(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	kind := "page"
	if IsFragmentRequest(r) {
		kind = "fragment"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set(pkgaccess.DeniedHeader, kind)
	w.Header().Add("Vary", "HX-Request")
	w.WriteHeader(http.StatusForbidden)
	// A request that has no layout head (a bare handler without the SDK
	// middleware, as in a unit test) gets the screen without the layout
	// instead of a panic in layouts.Base.
	if _, err := composables.UseHead(ctx); err != nil {
		return ForbiddenFragment().Render(ctx, w)
	}
	return ForbiddenFor(r).Render(ctx, w)
}
