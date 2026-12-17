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
	"github.com/iota-uz/iota-sdk/pkg/composables"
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
// access the Target names.
func (c *AccessRequestController) Page(w http.ResponseWriter, r *http.Request) {
	target, ok := c.target(w, r, r.URL.Query())
	if !ok {
		return
	}
	if err := error_pages.WriteForbidden(w, r, target); err != nil {
		composables.UseLogger(r.Context()).WithError(err).Error("failed to render access request page")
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

// Submit asks the host for access to the Target of the form.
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
	state, err := handler.Request(ctx, target)
	if err != nil {
		composables.UseLogger(ctx).WithError(err).WithField("access_request_action", target.Action).
			Warn("access request submission failed")
		if !htmx.IsHxRequest(r) {
			http.Redirect(w, r, target.PageURL(), http.StatusSeeOther)
			return
		}
		c.render(w, r, accessrequest.ControlProps{
			Target:  target,
			State:   accessrequest.LookupState(ctx, target),
			Variant: variant,
			Failed:  true,
		})
		return
	}
	pkgaccess.Remember(ctx, target, state)
	if !htmx.IsHxRequest(r) {
		http.Redirect(w, r, target.PageURL(), http.StatusSeeOther)
		return
	}
	detail, _ := json.Marshal(map[string]string{"key": target.Key()})
	htmx.SetTrigger(w, pkgaccess.ChangedEvent, string(detail))
	c.render(w, r, accessrequest.ControlProps{Target: target, State: state, Variant: variant})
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
