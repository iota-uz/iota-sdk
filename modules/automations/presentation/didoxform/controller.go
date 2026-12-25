package didoxform

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"github.com/iota-uz/iota-sdk/modules/automations/permissions"
	"github.com/iota-uz/iota-sdk/modules/automations/presentation/graphs"
	"github.com/iota-uz/iota-sdk/modules/automations/services"
	"github.com/iota-uz/iota-sdk/modules/automations/tasks"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/templates/layouts"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/automation/catalog"
	"github.com/iota-uz/iota-sdk/pkg/automation/connectors/didox"
	"github.com/iota-uz/iota-sdk/pkg/automation/engine"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/originguard"
	"github.com/iota-uz/iota-sdk/pkg/listext"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
)

//go:embed eimzo.js
var browserScript []byte

type Controller struct {
	Form               *Form
	Inbox              tasks.TaskInbox
	Integrations       *services.IntegrationsService
	IntegrationsPath   string
	IntegrationsOrigin string
}

func (*Controller) Descriptor() application.ControllerDescriptor {
	return application.Descriptor("automations.didox", 0)
}

func (c *Controller) Register(r *mux.Router) {
	s := r.PathPrefix(c.Form.Path).Subrouter()
	s.Use(middleware.Authorize(), middleware.RedirectNotAuthenticated(), middleware.ProvideUser())
	s.HandleFunc("/eimzo.js", c.script).Methods(http.MethodGet)
	page := s.Methods(http.MethodGet).Subrouter()
	page.Use(middleware.ProvideDynamicLogo(), middleware.WithPageContext(), middleware.NavItems())
	page.HandleFunc("/authorize", c.authorizePage)
	s.HandleFunc("/authorize", c.authorize).Methods(http.MethodPost)
	if c.Inbox != nil {
		s.HandleFunc("/tasks/{id}", c.document).Methods(http.MethodGet)
		s.HandleFunc("/tasks/{id}/print/{format:html|pdf}", c.print).Methods(http.MethodGet)
		s.HandleFunc("/tasks/{id}/prepare", c.prepare).Methods(http.MethodPost)
		s.HandleFunc("/tasks/{id}/decide", c.decide).Methods(http.MethodPost)
	}
}

func noStore(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

func (c *Controller) script(w http.ResponseWriter, r *http.Request) {
	if !c.signingHost(r) {
		http.NotFound(w, r)
		return
	}
	noStore(w)
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	_, _ = w.Write(browserScript)
}

func (c *Controller) signingHost(r *http.Request) bool {
	settings := c.Form.Connector.BrowserSettings()
	return settings.Configured() && strings.EqualFold(settings.Host, r.Host) && graphs.SessionOrigin(r) == engine.OriginHuman
}

func (c *Controller) postAllowed(w http.ResponseWriter, r *http.Request) bool {
	var guard *originguard.Guard
	if !c.Form.canSign(r) || guard.Check(r) != nil {
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		return false
	}
	return true
}

type taskDocumentContext struct {
	task       tasks.TaskView
	session    didox.Session
	documentID string
	actor      uint
}

func (c *Controller) taskFor(w http.ResponseWriter, r *http.Request, canDecide bool) (taskDocumentContext, bool) {
	if !c.signingHost(r) {
		http.NotFound(w, r)
		return taskDocumentContext{}, false
	}
	actor, err := composables.UseUser(r.Context())
	if err != nil {
		http.NotFound(w, r)
		return taskDocumentContext{}, false
	}
	task, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		http.NotFound(w, r)
		return taskDocumentContext{}, false
	}
	view, err := c.Inbox.Get(r.Context(), task)
	if err != nil || canDecide && !view.CanDecide {
		http.NotFound(w, r)
		return taskDocumentContext{}, false
	}
	session, id, ok := taskDocument(view, actor.TenantID())
	if !ok {
		http.NotFound(w, r)
		return taskDocumentContext{}, false
	}
	return taskDocumentContext{view, session, id, actor.ID()}, true
}

func writeJSON(w http.ResponseWriter, status int, result any) {
	noStore(w)
	data, err := json.Marshal(result)
	if err != nil {
		http.Error(w, "Could not encode the Didox response", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

func writeFailure(w http.ResponseWriter, r *http.Request, err error) {
	status := http.StatusUnprocessableEntity
	switch {
	case errors.Is(err, tasks.ErrTaskNotFound):
		status = http.StatusNotFound
	case errors.Is(err, tasks.ErrTaskClosed), errors.Is(err, tasks.ErrAlreadyDecided):
		status = http.StatusConflict
	}
	var failure *catalog.CallError
	retryable := errors.As(err, &failure) && (failure.Code == catalog.CallOutcomeUnknown ||
		failure.Code == catalog.CallUnavailable || failure.Code == catalog.CallRateLimited)
	writeJSON(w, status, struct {
		Message   string `json:"message"`
		Retryable bool   `json:"retryable"`
	}{displayError(r.Context(), err), retryable})
}

func (c *Controller) document(w http.ResponseWriter, r *http.Request) {
	t, ok := c.taskFor(w, r, true)
	if !ok {
		return
	}
	doc, err := c.Form.Connector.GetDocument(r.Context(), t.session, t.documentID)
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	tin, err := c.Form.Connector.CompanyTIN(r.Context(), t.session, false)
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	actions := []string{}
	reconcile := ""
	for _, action := range []string{"send", "accept", "reject"} {
		if !allowed(t.task, action) {
			continue
		}
		if didox.ActionAvailable(action, doc.Ref) {
			actions = append(actions, action)
		}
		if didox.ActionCompleted(action, doc.Ref) {
			reconcile = action
		}
	}
	writeJSON(w, http.StatusOK, struct {
		Document  didox.DocumentRef `json:"document"`
		Amount    string            `json:"amount"`
		TIN       string            `json:"tin"`
		Actions   []string          `json:"actions"`
		Revision  string            `json:"revision"`
		Reconcile string            `json:"reconcile,omitempty"`
	}{doc.Ref, doc.Amount, tin, actions, doc.Revision(), reconcile})
}

func (c *Controller) print(w http.ResponseWriter, r *http.Request) {
	t, ok := c.taskFor(w, r, false)
	if !ok {
		return
	}
	doc, err := c.Form.Connector.GetDocument(r.Context(), t.session, t.documentID)
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	reviewedRevision := r.URL.Query().Get("revision")
	if reviewedRevision == "" || doc.Revision() != reviewedRevision {
		http.Error(w, tr(r.Context(), "ReviewAgain", "Обновите данные документа перед просмотром."), http.StatusConflict)
		return
	}
	format := mux.Vars(r)["format"]
	b, err := c.Form.Connector.Print(r.Context(), t.session, t.documentID, doc.Locale, format)
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	latest, err := c.Form.Connector.GetDocument(r.Context(), t.session, t.documentID)
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	if latest.Revision() != reviewedRevision {
		http.Error(w, tr(r.Context(), "ReviewAgain", "Обновите данные документа перед просмотром."), http.StatusConflict)
		return
	}
	noStore(w)
	if format == "pdf" {
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": t.documentID + ".pdf"}))
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	} else {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'; img-src data:; form-action 'none'; base-uri 'none'; frame-ancestors 'self'")
	}
	_, _ = w.Write(b)
}

func readSubmission(w http.ResponseWriter, r *http.Request) (json.RawMessage, error) {
	if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct != "application/json" {
		return nil, tasks.ErrInvalidDecision
	}
	return io.ReadAll(http.MaxBytesReader(w, r.Body, maxSubmissionBytes))
}

func (c *Controller) prepare(w http.ResponseWriter, r *http.Request) {
	if !c.postAllowed(w, r) {
		return
	}
	t, ok := c.taskFor(w, r, true)
	if !ok {
		return
	}
	raw, err := readSubmission(w, r)
	if err != nil {
		writeFailure(w, r, tasks.ErrInvalidDecision)
		return
	}
	in, err := decodeSubmit(raw)
	if err != nil || in.PKCS7 != "" || in.Proof != "" || !allowed(t.task, in.Action) {
		writeFailure(w, r, tasks.ErrInvalidDecision)
		return
	}
	data, err := c.Form.Connector.SigningData(r.Context(), t.session, t.documentID, in.Action, in.Comment, in.Revision, in.Reconcile)
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	contextProof := proof{Task: t.task.ID, Actor: t.actor, Session: t.session, Document: t.documentID, Action: in.Action, CommentDigest: sha256.Sum256([]byte(in.Comment)), Reconcile: in.Reconcile,
		Digest: data.Digest, Revision: data.Revision, Expires: time.Now().Add(10 * time.Minute)}
	b, err := json.Marshal(contextProof)
	if err != nil || c.Form.Sealer == nil {
		writeFailure(w, r, tasks.ErrFormUnavailable)
		return
	}
	encoded, err := c.Form.Sealer.Seal(proofPurpose, b)
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		didox.SigningData
		Proof string `json:"proof"`
	}{data, encoded})
}

func (c *Controller) decide(w http.ResponseWriter, r *http.Request) {
	if !c.postAllowed(w, r) {
		return
	}
	t, ok := c.taskFor(w, r, false)
	if !ok {
		return
	}
	raw, err := readSubmission(w, r)
	if err != nil {
		writeFailure(w, r, tasks.ErrInvalidDecision)
		return
	}
	in, err := decodeSubmit(raw)
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	ctx := tasks.WithOrigin(r.Context(), engine.OriginHuman)
	comment := ""
	for _, option := range t.task.Outcomes {
		if option.Value == didox.Outcome(in.Action) && option.CommentRequired {
			comment = tr(ctx, "ProviderDecision", "Причина проверяется в Didox.")
			break
		}
	}
	if err := c.Inbox.Decide(ctx, t.task.ID, tasks.DecideInput{Outcome: didox.Outcome(in.Action), Comment: comment, Form: raw}); err != nil {
		writeFailure(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (c *Controller) manager(w http.ResponseWriter, r *http.Request) (services.Actor, bool) {
	sub, err := listext.SubjectFromContext(r.Context())
	if err != nil || !sub.Has(permissions.ConnectionsManage.Name()) || graphs.SessionOrigin(r) != engine.OriginHuman {
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		return services.Actor{}, false
	}
	return services.Actor{TenantID: sub.TenantID, UserID: sub.UserID}, true
}

func (c *Controller) authorizePage(w http.ResponseWriter, r *http.Request) {
	actor, ok := c.manager(w, r)
	if !ok {
		return
	}
	noStore(w)
	state := r.URL.Query().Get("state")
	props := widgetProps{Auth: true, State: state, DecideURL: c.Form.Path + "/authorize", BackURL: c.IntegrationsPath}
	settings := c.Form.Connector.BrowserSettings()
	if settings.Configured() && strings.EqualFold(r.Host, settings.Host) {
		tin, err := c.Form.Connector.AuthorizationTIN(r.Context(), actor.TenantID, state)
		if err != nil {
			http.Error(w, tr(r.Context(), "RestartLogin", "Начните вход заново в разделе «Интеграции»."), http.StatusBadRequest)
			return
		}
		props.TIN, props.Content = tin, base64.StdEncoding.EncodeToString([]byte(tin))
	}
	page := layouts.Authenticated(layouts.AuthenticatedProps{BaseProps: layouts.BaseProps{Title: tr(r.Context(), "Connect", "Вход в Didox")}})
	_ = page.Render(templ.WithChildren(r.Context(), authContent(c.Form.renderFor(r, props))), w)
}

func (c *Controller) authorize(w http.ResponseWriter, r *http.Request) {
	if !c.postAllowed(w, r) {
		return
	}
	actor, ok := c.manager(w, r)
	if !ok || c.Integrations == nil {
		return
	}
	raw, err := readSubmission(w, r)
	var in struct {
		State string `json:"state"`
		PKCS7 string `json:"pkcs7"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err != nil || dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || len(in.PKCS7) > didox.MaxSignedForm {
		writeFailure(w, r, tasks.ErrInvalidDecision)
		return
	}
	if _, err := c.Form.Connector.AuthorizationTIN(r.Context(), actor.TenantID, in.State); err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"message": tr(r.Context(), "RestartLogin", "Начните вход заново в разделе «Интеграции».")})
		return
	}
	conn, _, err := c.Integrations.OAuthComplete(r.Context(), actor, in.State, in.PKCS7)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"message": tr(r.Context(), "RestartLogin", "Начните вход заново в разделе «Интеграции».")})
		return
	}
	params := url.Values{"connected": {conn.ID.String()}, "kind": {string(conn.Kind)}, "edit": {conn.ID.String()}}
	target := url.URL{Path: c.IntegrationsPath, RawQuery: params.Encode(), Fragment: "oauth-receipt=" + hex.EncodeToString(services.StateHash(in.State))}
	writeJSON(w, http.StatusOK, map[string]string{"next": strings.TrimRight(c.IntegrationsOrigin, "/") + target.String()})
}

var _ application.Controller = (*Controller)(nil)
