package controllers

import (
	"encoding/json"
	"net/http"
	"net/url"

	"github.com/a-h/templ"
	"github.com/gorilla/mux"

	"github.com/iota-uz/iota-sdk/components/accessrequest"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/templates/pages/error_pages"
	pkgaccess "github.com/iota-uz/iota-sdk/pkg/accessrequest"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/htmx"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
)

// AccessRequestController serves the shared access request control: the
// request page linked from locked navigation, the state of a control and
// the submission. Every route answers 404 unless the host installed an
// accessrequest.Handler, so products without the integration expose nothing.
type AccessRequestController struct{}

// NewAccessRequestController returns the access request controller.
func NewAccessRequestController() application.Controller {
	return &AccessRequestController{}
}

// Descriptor identifies this controller for registration and lookups.
func (c *AccessRequestController) Descriptor() application.ControllerDescriptor {
	return application.Descriptor("core.access_requests", 0, application.Route("", pkgaccess.BasePath))
}

// Register wires the access request routes.
func (c *AccessRequestController) Register(r *mux.Router) {
	fragments := r.PathPrefix(pkgaccess.BasePath).Subrouter()
	fragments.Use(
		middleware.Authorize(),
		middleware.RedirectNotAuthenticated(),
		middleware.ProvideUser(),
		middleware.WithPageContext(),
	)
	fragments.HandleFunc("", c.Submit).Methods(http.MethodPost)
	fragments.HandleFunc("/state", c.State).Methods(http.MethodGet)

	page := r.Path(pkgaccess.BasePath).Methods(http.MethodGet).Subrouter()
	page.Use(
		middleware.Authorize(),
		middleware.RedirectNotAuthenticated(),
		middleware.ProvideUser(),
		middleware.ProvideDynamicLogo(),
		middleware.NavItems(),
		middleware.WithPageContext(),
	)
	page.HandleFunc("", c.Page)
}

// Page renders the 403 screen for the Target of the query: the destination
// of a locked navigation item. It answers 403 because the user lacks the
// access the Target names; once the request is approved it redirects to the
// local path of the next field, when there is one.
func (c *AccessRequestController) Page(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	target, ok := c.target(w, r, query)
	if !ok {
		return
	}
	if next, ok := pkgaccess.LocalPath(query.Get(pkgaccess.FieldNext)); ok &&
		accessrequest.LookupState(r.Context(), target).Status == pkgaccess.StatusApproved {
		http.Redirect(w, r, next, http.StatusSeeOther)
		return
	}
	if err := error_pages.WriteForbidden(w, r, target); err != nil {
		accessrequest.LogError(r.Context(), err, target, "failed to render access request page")
	}
}

// State renders the current control of a Target.
func (c *AccessRequestController) State(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	target, ok := c.target(w, r, query)
	if !ok {
		return
	}
	state := accessrequest.LookupState(r.Context(), target)
	c.render(w, r, accessrequest.ControlProps{
		Target:  target,
		State:   state,
		Variant: accessrequest.ParseVariant(query.Get("variant")),
	})
}

// Submit asks the host for access to the Target of the form. It calls the
// Handler only when the current state allows a submission, so a repeated or
// stale submission returns the current state instead of a new request.
func (c *AccessRequestController) Submit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
		return
	}
	target, ok := c.target(w, r, r.PostForm)
	if !ok {
		return
	}
	ctx := r.Context()
	handler, _ := pkgaccess.HandlerFrom(ctx)
	variant := accessrequest.ParseVariant(r.PostForm.Get("variant"))
	current, err := pkgaccess.Lookup(ctx, target)
	if err != nil {
		c.failed(w, r, target, pkgaccess.State{}, variant, err)
		return
	}
	if !current.CanSubmit() {
		c.respond(w, r, accessrequest.ControlProps{Target: target, State: current, Variant: variant})
		return
	}
	state, err := handler.Request(ctx, target)
	if err != nil {
		c.failed(w, r, target, current, variant, err)
		return
	}
	pkgaccess.Remember(ctx, target, state)
	if !htmx.IsHxRequest(r) {
		http.Redirect(w, r, target.PageURL(), http.StatusSeeOther)
		return
	}
	if detail, err := json.Marshal(map[string]string{"key": target.Key()}); err == nil {
		htmx.TriggerAfterSettle(w, pkgaccess.ChangedEvent, string(detail))
	}
	c.render(w, r, accessrequest.ControlProps{Target: target, State: state, Variant: variant})
}

// failed answers a submission the Handler could not take. The control keeps
// the last known state, so it offers a retry only when that state allows a
// submission.
func (c *AccessRequestController) failed(w http.ResponseWriter, r *http.Request, target pkgaccess.Target, state pkgaccess.State, variant accessrequest.Variant, err error) {
	ctx := r.Context()
	accessrequest.LogError(ctx, err, target, "access request submission failed")
	if !htmx.IsHxRequest(r) {
		pkgaccess.Remember(ctx, target, state)
		if err := error_pages.WriteRequestFailed(w, r, target); err != nil {
			accessrequest.LogError(ctx, err, target, "failed to render access request page")
		}
		return
	}
	c.render(w, r, accessrequest.ControlProps{Target: target, State: state, Variant: variant, Failed: true})
}

func (c *AccessRequestController) respond(w http.ResponseWriter, r *http.Request, props accessrequest.ControlProps) {
	if !htmx.IsHxRequest(r) {
		http.Redirect(w, r, props.Target.PageURL(), http.StatusSeeOther)
		return
	}
	c.render(w, r, props)
}

func (c *AccessRequestController) target(w http.ResponseWriter, r *http.Request, values url.Values) (pkgaccess.Target, bool) {
	if !pkgaccess.Enabled(r.Context()) {
		http.NotFound(w, r)
		return pkgaccess.Target{}, false
	}
	target, err := pkgaccess.TargetFromValues(values)
	if err != nil {
		http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
		return pkgaccess.Target{}, false
	}
	return target, true
}

func (c *AccessRequestController) render(w http.ResponseWriter, r *http.Request, props accessrequest.ControlProps) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	templ.Handler(accessrequest.Control(props)).ServeHTTP(w, r)
}
