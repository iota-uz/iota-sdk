// Package accessrequest is the contract between SDK screens that show a
// protected operation the user cannot perform and the host application that
// lets the user ask for the missing access.
//
// The SDK owns the presentation: locked actions, locked navigation items and
// the 403 page render the same request control. The host owns everything
// else: who may ask for what, where requests are stored, who decides them and
// how access is granted. Without a Handler the SDK renders no request control
// and protected content stays hidden exactly as before.
//
// A Target names an operation with safe, stable identifiers only. It never
// carries record content, record identifiers, URLs or query parameters, and
// the SDK never renders protected children for a denied Target.
package accessrequest

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
)

const (
	// BasePath is the route of the SDK request endpoints and the request page.
	BasePath = "/access-requests"
	// FieldAction and FieldScope are the form and query fields carrying a Target.
	FieldAction = "action"
	FieldScope  = "scope"
	// FieldNext is the query and form field naming the local path the request
	// page returns to once the request is approved.
	FieldNext = "next"
	// FieldSubject is the form field naming the user a request form was
	// rendered for; a submission by another user is not sent to the host.
	FieldSubject = "subject"
	// FieldSeen is the form field carrying State.Seen of the state a request
	// form was rendered for; a submission made against another state (an old
	// form after a decision) is not sent to the host.
	FieldSeen = "seen"
	// FieldReason is the form field carrying why the user needs the access; it
	// is asked for only when the host implements ReasonRequester.
	FieldReason = "reason"
	// MaxReasonLength bounds the reason in characters.
	MaxReasonLength = 1000
	// ChangedEvent is the HX-Trigger event a request control emits after a
	// submission; its detail carries the Key of the Target.
	ChangedEvent = "iota:access-request-changed"
	// RefreshEvent is the event the browser sends, after ChangedEvent, to the
	// other controls of the same Target so they refresh their state.
	RefreshEvent = "iota:access-request-refresh"
	// DeniedHeader marks a 403 response that renders the SDK denial screen;
	// its value is "page" or "fragment".
	DeniedHeader = "X-Iota-Access-Denied"
)

var identifierPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)

// ErrInvalidTarget reports a Target whose identifiers are empty or not safe.
var ErrInvalidTarget = errors.New("accessrequest: invalid target")

// Target identifies a protected operation. Action is required: a stable
// identifier such as the name of the permission the operation needs
// ("User.Create"). Scope optionally narrows it with a stable identifier of an
// area ("edo", "core.users"); it must not identify a specific record.
// Both use letters, digits and ". _ : -", up to 128 characters.
type Target struct {
	Action string
	Scope  string
}

// Validate reports ErrInvalidTarget unless both identifiers are safe.
func (t Target) Validate() error {
	if !identifierPattern.MatchString(t.Action) {
		return ErrInvalidTarget
	}
	if t.Scope != "" && !identifierPattern.MatchString(t.Scope) {
		return ErrInvalidTarget
	}
	return nil
}

// Key is a stable string form of the Target, unique per Action and Scope.
func (t Target) Key() string {
	if t.Scope == "" {
		return t.Action
	}
	return t.Action + "@" + t.Scope
}

// Query encodes the Target as URL query values.
func (t Target) Query() url.Values {
	values := url.Values{FieldAction: {t.Action}}
	if t.Scope != "" {
		values.Set(FieldScope, t.Scope)
	}
	return values
}

// PageURL is the SDK page where the user can ask for access to the Target.
func (t Target) PageURL() string {
	return BasePath + "?" + t.Query().Encode()
}

// PageURLReturning is PageURL with the local path the page returns to once
// the request is approved. A path LocalPath refuses is left out.
func (t Target) PageURLReturning(next string) string {
	values := t.Query()
	if path, ok := LocalPath(next); ok {
		values.Set(FieldNext, path)
	}
	return BasePath + "?" + values.Encode()
}

// LocalPath returns the path of raw, without query and fragment, when raw is
// a same-origin absolute path other than the request page, so the request
// page may redirect to it.
func LocalPath(raw string) (string, bool) {
	if len(raw) > 512 || !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") || strings.HasPrefix(raw, "/\\") {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Opaque != "" {
		return "", false
	}
	path := u.EscapedPath()
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.Contains(path, "\\") ||
		path == BasePath || strings.HasPrefix(path, BasePath+"/") {
		return "", false
	}
	return path, true
}

// TargetFromValues reads a Target from form or query values and validates it.
func TargetFromValues(values url.Values) (Target, error) {
	target := Target{
		Action: strings.TrimSpace(values.Get(FieldAction)),
		Scope:  strings.TrimSpace(values.Get(FieldScope)),
	}
	if err := target.Validate(); err != nil {
		return Target{}, err
	}
	return target, nil
}

// Status is the state of the user's latest request for a Target.
type Status string

const (
	// StatusNone means there is no request the user should see.
	StatusNone Status = ""
	// StatusPending means a request waits for a decision. The SDK offers no
	// second submission while a request is pending.
	StatusPending Status = "pending"
	// StatusApproved means the latest request was approved.
	StatusApproved Status = "approved"
	// StatusRejected means the latest request was rejected.
	StatusRejected Status = "rejected"
)

// State is what the host tells the SDK about the current user and a Target.
type State struct {
	// Requestable reports that the user may submit a request now. The SDK
	// shows the request button only when it is true and Status is neither
	// pending nor approved, so a denial that no request can lift shows no
	// button.
	Requestable bool
	// Status is the state of the user's latest request.
	Status Status
	// Note is optional localized text safe to show to the user: the reason of
	// a decision or the next step when no request is possible.
	Note string
	// Revision is an optional opaque token of the user's latest request and
	// its decision (for example the request ID and its decision time). It
	// must change whenever a request is created or decided, so a form the
	// user saw before a decision no longer matches. It is rendered into the
	// request form; it must not contain anything the user may not see.
	Revision string
}

// Seen identifies the state a request form was rendered for (FieldSeen). The
// SDK submits a form only while the current State has the same Seen, so a
// delayed or replayed form never creates a request the user did not confirm
// against the latest decision. Without a Revision it is the Status alone.
func (s State) Seen() string {
	status := string(s.Status)
	if status == "" {
		status = "none"
	}
	if s.Revision == "" {
		return status
	}
	return status + ":" + s.Revision
}

// Visible reports whether the SDK shows a locked operation for this State:
// the user can request it or has a request to follow.
func (s State) Visible() bool {
	return s.Requestable || s.Status == StatusPending || s.Status == StatusApproved || s.Status == StatusRejected
}

// CanSubmit reports whether the SDK offers the request button: the user may
// request and has no pending or approved request.
func (s State) CanSubmit() bool {
	return s.Requestable && s.Status != StatusPending && s.Status != StatusApproved
}

// Handler is implemented by the host application. Both methods act for the
// user of ctx (composables.UseUser) and must check on the server that the
// Target is something this user may ask for; the SDK passes Targets that come
// from the browser and only validates their syntax.
type Handler interface {
	// State returns the user's request state for target. It is called while
	// pages render, so it must be fast; the SDK memoizes it per request.
	State(ctx context.Context, target Target) (State, error)
	// Request submits a request for target and returns the resulting State.
	// It must be idempotent: while a request is pending it returns that
	// request's state instead of creating another one.
	Request(ctx context.Context, target Target) (State, error)
}

// BatchHandler is an optional Handler extension the SDK prefers when it needs
// the state of many Targets at once (the sidebar). States returns one State
// per Target, in order.
type BatchHandler interface {
	Handler
	States(ctx context.Context, targets []Target) ([]State, error)
}

// SeenRequester is an optional Handler extension the SDK prefers for
// submissions. RequestSeen submits a request for target only while the
// user's current State has the given Seen (the State the form was rendered
// for), checked atomically with creating the request; otherwise it creates
// nothing and returns the current State. Like Request it is idempotent while
// a request is pending. A host without it gets Request after the SDK's own
// Seen check, which a concurrent decision between that check and Request
// can still pass.
type SeenRequester interface {
	RequestSeen(ctx context.Context, target Target, seen string) (State, error)
}

// ReasonRequester is an optional Handler extension for a host that wants to
// know why the user needs the access. With it the SDK asks for a reason: the
// request page shows a required field, every other locked control leads to that
// page instead of sending a request at once, and a submission without a reason
// never reaches the host. RequestWithReason replaces RequestSeen and Request;
// it checks seen the way RequestSeen does. reason is trimmed, not empty and at
// most MaxReasonLength characters.
type ReasonRequester interface {
	RequestWithReason(ctx context.Context, target Target, seen, reason string) (State, error)
}

// AsksReason reports whether the host of ctx wants a reason with a request.
func AsksReason(ctx context.Context) bool {
	handler, ok := HandlerFrom(ctx)
	if !ok {
		return false
	}
	_, ok = handler.(ReasonRequester)
	return ok
}

var errBatchLength = errors.New("accessrequest: BatchHandler returned a different number of states")
