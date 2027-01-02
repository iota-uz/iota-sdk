// Package accessrequest renders protected operations the user cannot perform
// and the shared control that asks the host application for access
// (pkg/accessrequest). Locked actions, locked navigation items and the 403
// screen all render Control, so they show the same request state.
package accessrequest

import (
	"context"
	"net/url"
	"strconv"

	"github.com/a-h/templ"
	"github.com/sirupsen/logrus"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	pkgaccess "github.com/iota-uz/iota-sdk/pkg/accessrequest"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/htmx"
)

// Variant selects the layout of a Control.
type Variant string

const (
	// VariantInline fits next to other actions of a toolbar or a footer.
	VariantInline Variant = "inline"
	// VariantPage is the control of the 403 screen. It has no box of its own:
	// its status, button and hint are items of the flex row around it.
	VariantPage Variant = "page"
)

// ParseVariant returns the Variant named v, VariantInline for anything else.
func ParseVariant(v string) Variant {
	if Variant(v) == VariantPage {
		return VariantPage
	}
	return VariantInline
}

// ControlProps describe one request control.
type ControlProps struct {
	Target  pkgaccess.Target
	State   pkgaccess.State
	Variant Variant
	// Failed renders the submission error with a retry button.
	Failed bool
	// Next is the local path the request page returns to once the request
	// is approved; it travels with the form and the state refreshes.
	Next string
	// Reason is the text of a submission that was not accepted, put back into
	// the field of the request page when the host asks for a reason.
	Reason string
	// ReasonMissing marks a submission without a usable reason.
	ReasonMissing bool
}

// ActionProps describe an operation guarded by permissions.
type ActionProps struct {
	// Permissions the operation needs: all of them, or one with Any.
	Permissions []permission.Permission
	Any         bool
	// Target overrides the Target derived from the missing permission.
	Target *pkgaccess.Target
	// Label is the safe name of the operation shown while it is locked. It
	// must not contain record content.
	Label string
	// Icon is shown before Label while locked; nil shows a lock.
	Icon templ.Component
	// Class is added to the locked wrapper.
	Class string
	// Compact renders the locked operation as one button that opens the
	// access request page, for footers and rows with several actions.
	Compact bool
}

// Enabled reports whether the host offers access requests for this request.
// Call sites that used to skip an operation the user lacks can render Action
// when Enabled, and keep their previous markup otherwise.
func Enabled(ctx context.Context) bool {
	return pkgaccess.Enabled(ctx)
}

// Denied returns the Target the user of ctx lacks for props, and false when
// the operation is available. A request without a user is denied. An
// explicit props.Target wins; otherwise, when any one of several permissions
// would do, it is the alternative the host offers to this user
// (pkgaccess.Choose), so the sidebar, the action and the 403 screen of the
// same operation show the same request.
func Denied(ctx context.Context, props ActionProps) (pkgaccess.Target, bool) {
	u, err := composables.UseUser(ctx)
	var permitter pkgaccess.Permitter
	if err == nil && u != nil {
		permitter = u
	}
	candidates := pkgaccess.Candidates(permitter, props.Permissions, props.Any)
	if len(candidates) == 0 {
		return pkgaccess.Target{}, false
	}
	if props.Target != nil {
		return *props.Target, true
	}
	return choose(ctx, candidates), true
}

// choose applies pkgaccess.Choose for the user of ctx. A Handler error is
// logged, every candidate without a cached State is remembered with the zero
// State, and the choice is made again from the States the request now holds,
// so Shown, Action and the 403 rendered later in the request pick the same
// alternative and ask the Handler no second time.
func choose(ctx context.Context, candidates []pkgaccess.Target) pkgaccess.Target {
	if len(candidates) == 1 || Subject(ctx) == "" {
		return candidates[0]
	}
	target, err := pkgaccess.Choose(ctx, candidates)
	if err != nil {
		LogError(ctx, err, target, "access request states lookup failed")
		// Choose again from what the request now holds: a candidate cached
		// as Visible before the failure stays the choice, as it will be for
		// every later Shown, Action or 403 in this request.
		target, _, _ = pkgaccess.FirstVisible(candidates, pkgaccess.RememberFailed(ctx, candidates...))
	}
	return target
}

// Shown reports whether Action(props) renders anything for the user of ctx:
// the operation itself when the user holds it, or its locked form when the
// host offers a request for it. Call sites use it to skip a container that
// would stay empty, or to keep their previous denial text when no request is
// offered. The State it reads is cached for the request, so the Action
// rendered afterwards does not ask the Handler again.
func Shown(ctx context.Context, props ActionProps) bool {
	target, denied := Denied(ctx, props)
	if !denied {
		return true
	}
	return LookupState(ctx, target).Visible()
}

// LookupState returns the user's State for target. The Handler acts for the
// user of the request, so without a resolved user it is never asked. A
// Handler error is logged and reads as the zero State, which shows nothing;
// that answer is kept for the rest of the request, so every control rendered
// for it (Shown, Action, the 403 screen) agrees, and the next request asks
// again.
func LookupState(ctx context.Context, target pkgaccess.Target) pkgaccess.State {
	if Subject(ctx) == "" {
		return pkgaccess.State{}
	}
	state, err := pkgaccess.Lookup(ctx, target)
	if err != nil {
		LogError(ctx, err, target, "access request state lookup failed")
		return pkgaccess.RememberFailed(ctx, target)[0]
	}
	return state
}

// Subject identifies the user of ctx in a request form, so a submission made
// after the browser switched to another account is not sent to the host.
func Subject(ctx context.Context) string {
	u, err := composables.UseUser(ctx)
	if err != nil || u == nil {
		return ""
	}
	return strconv.FormatUint(uint64(u.ID()), 10)
}

// currentPath is the local path of the page the user sees, where a locked
// operation returns once its request is approved. A fragment (a drawer, a
// region) is rendered for the browser's page (HX-Current-URL), not for its
// own endpoint; without that header it has no return path.
func currentPath(ctx context.Context) string {
	if r, ok := composables.UseRequest(ctx); ok && r != nil &&
		htmx.IsHxRequest(r) && !htmx.IsBoosted(r) && !htmx.IsHistoryRestoreRequest(r) {
		page, err := url.Parse(htmx.CurrentURL(r))
		if err != nil {
			return ""
		}
		path, _ := pkgaccess.LocalPath(page.EscapedPath())
		return path
	}
	pageCtx, ok := composables.TryUsePageCtx(ctx)
	if !ok || pageCtx == nil || pageCtx.GetURL() == nil {
		return ""
	}
	path, _ := pkgaccess.LocalPath(pageCtx.GetURL().Path)
	return path
}

func stateURL(target pkgaccess.Target, variant Variant, next string) string {
	values := target.Query()
	values.Set("variant", string(variant))
	if path, ok := pkgaccess.LocalPath(next); ok {
		values.Set(pkgaccess.FieldNext, path)
	}
	return pkgaccess.BasePath + "/state?" + values.Encode()
}

// formID identifies the request form of the 403 screen, so its reason field
// can stand apart from the button.
func formID(target pkgaccess.Target) string {
	return "access-request-" + target.Key()
}

func refreshTrigger(state pkgaccess.State) string {
	trigger := pkgaccess.RefreshEvent
	if state.Status == pkgaccess.StatusPending {
		trigger += ", every 30s"
	}
	return trigger
}

func noteOr(state pkgaccess.State, fallback string) string {
	if state.Note != "" {
		return state.Note
	}
	return fallback
}

func statusName(state pkgaccess.State, failed bool) string {
	switch {
	case failed:
		return "failed"
	case state.Status == pkgaccess.StatusNone:
		return "none"
	default:
		return string(state.Status)
	}
}

func lockedStatusText(ctx context.Context, state pkgaccess.State) string {
	switch state.Status {
	case pkgaccess.StatusPending:
		return Text(ctx, "AccessRequest.PendingTitle")
	case pkgaccess.StatusApproved:
		return Text(ctx, "AccessRequest.Approved")
	case pkgaccess.StatusRejected:
		return Text(ctx, "AccessRequest.Rejected")
	case pkgaccess.StatusNone:
		return Text(ctx, "AccessRequest.Locked")
	default:
		return Text(ctx, "AccessRequest.Locked")
	}
}

// LogError logs a Handler error with the request logger, when there is one.
func LogError(ctx context.Context, err error, target pkgaccess.Target, message string) {
	logger, ok := ctx.Value(constants.LoggerKey).(*logrus.Entry)
	if !ok || logger == nil {
		return
	}
	logger.WithError(err).WithField("access_request_action", target.Action).Warn(message)
}
