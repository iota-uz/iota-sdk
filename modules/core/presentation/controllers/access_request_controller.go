package controllers

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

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
// access the Target names; once the request is approved it redirects to the
// local path of the next field, when there is one.
func (c *AccessRequestController) Page(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	target, ok := c.target(w, r, query)
	if !ok {
		return
	}
	ctx := pkgaccess.WithNext(r.Context(), query.Get(pkgaccess.FieldNext))
	if next := pkgaccess.NextFrom(ctx); next != "" &&
		accessrequest.LookupState(ctx, target).Status == pkgaccess.StatusApproved {
		http.Redirect(w, r, next, http.StatusSeeOther)
		return
	}
	if err := error_pages.WriteForbidden(w, r.WithContext(ctx), target); err != nil {
		accessrequest.LogError(r.Context(), err, target, "failed to render access request page")
	}
}

// State renders the current control of a Target. When the host cannot
// answer it responds 204, so the control on the page and its polling stay.
func (c *AccessRequestController) State(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	target, ok := c.target(w, r, query)
	if !ok {
		return
	}
	ctx := pkgaccess.WithNext(r.Context(), query.Get(pkgaccess.FieldNext))
	state, err := pkgaccess.Lookup(ctx, target)
	if err != nil {
		accessrequest.LogError(ctx, err, target, "access request state lookup failed")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	c.render(w, r.WithContext(ctx), accessrequest.ControlProps{
		Target:  target,
		State:   state,
		Variant: accessrequest.ParseVariant(query.Get("variant")),
		Next:    pkgaccess.NextFrom(ctx),
	})
}

// Submit asks the host for access to the Target of the form. It calls the
// Handler only when the form was rendered for the current user and for the
// current state (State.Seen), and that state allows a submission, so a
// repeated, stale or cross-account submission, or one made before a decision
// the user has not seen, returns the current state instead of a new request.
// A Handler that implements SeenRequester repeats the Seen check atomically
// with creating the request.
func (c *AccessRequestController) Submit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
		return
	}
	target, ok := c.target(w, r, r.PostForm)
	if !ok {
		return
	}
	ctx := pkgaccess.WithNext(r.Context(), r.PostForm.Get(pkgaccess.FieldNext))
	r = r.WithContext(ctx)
	handler, _ := pkgaccess.HandlerFrom(ctx)
	props := accessrequest.ControlProps{
		Target:  target,
		Variant: accessrequest.ParseVariant(r.PostForm.Get("variant")),
		Next:    pkgaccess.NextFrom(ctx),
	}
	current, err := pkgaccess.Lookup(ctx, target)
	if err != nil {
		c.failed(w, r, props, err)
		return
	}
	props.State = current
	subject := r.PostForm.Get(pkgaccess.FieldSubject)
	if subject == "" || subject != accessrequest.Subject(ctx) ||
		r.PostForm.Get(pkgaccess.FieldSeen) != current.Seen() || !current.CanSubmit() {
		c.respond(w, r, props)
		return
	}
	var state pkgaccess.State
	if requester, ok := handler.(pkgaccess.ReasonRequester); ok {
		props.Reason = strings.TrimSpace(r.PostForm.Get(pkgaccess.FieldReason))
		if props.Reason == "" || utf8.RuneCountInString(props.Reason) > pkgaccess.MaxReasonLength {
			// The browser refuses an empty field itself, so this form was sent
			// past it; without JavaScript the request page opens again.
			props.ReasonMissing = true
			c.respond(w, r, props)
			return
		}
		state, err = requester.RequestWithReason(ctx, target, current.Seen(), props.Reason)
	} else if requester, ok := handler.(pkgaccess.SeenRequester); ok {
		// The host checks the Seen of the form atomically with creating the
		// request, so a decision made since the check above is never passed.
		state, err = requester.RequestSeen(ctx, target, current.Seen())
	} else {
		state, err = handler.Request(ctx, target)
	}
	if err != nil {
		c.failed(w, r, props, err)
		return
	}
	pkgaccess.Remember(ctx, target, state)
	if !htmx.IsHxRequest(r) {
		http.Redirect(w, r, target.PageURLReturning(props.Next), http.StatusSeeOther)
		return
	}
	if detail, err := json.Marshal(map[string]string{"key": target.Key()}); err == nil {
		htmx.TriggerAfterSettle(w, pkgaccess.ChangedEvent, string(detail))
	}
	props.State = state
	c.render(w, r, props)
}

// failed answers a submission the Handler could not take. The control keeps
// the last known state (props.State), so it offers a retry only when that
// state allows a submission.
func (c *AccessRequestController) failed(w http.ResponseWriter, r *http.Request, props accessrequest.ControlProps, err error) {
	ctx := r.Context()
	accessrequest.LogError(ctx, err, props.Target, "access request submission failed")
	if !htmx.IsHxRequest(r) {
		pkgaccess.Remember(ctx, props.Target, props.State)
		if err := error_pages.WriteRequestFailed(w, r, props.Target); err != nil {
			accessrequest.LogError(ctx, err, props.Target, "failed to render access request page")
		}
		return
	}
	props.Failed = true
	c.render(w, r, props)
}

func (c *AccessRequestController) respond(w http.ResponseWriter, r *http.Request, props accessrequest.ControlProps) {
	if !htmx.IsHxRequest(r) {
		http.Redirect(w, r, props.Target.PageURLReturning(props.Next), http.StatusSeeOther)
		return
	}
	c.render(w, r, props)
}

func (c *AccessRequestController) target(w http.ResponseWriter, r *http.Request, values url.Values) (pkgaccess.Target, bool) {
	if !pkgaccess.Enabled(r.Context()) {
		http.NotFound(w, r)
		return pkgaccess.Target{}, false
	}
	// The Handler acts for the user of the request: without a resolved user
	// the host is never asked.
	if u, err := composables.UseUser(r.Context()); err != nil || u == nil {
		http.Error(w, http.StatusText(http.StatusUnauthorized), http.StatusUnauthorized)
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
