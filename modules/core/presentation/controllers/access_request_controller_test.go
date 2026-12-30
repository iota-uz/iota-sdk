package controllers_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/iota-uz/go-i18n/v2/i18n"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/language"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/controllers"
	pkgaccess "github.com/iota-uz/iota-sdk/pkg/accessrequest"
	"github.com/iota-uz/iota-sdk/pkg/accessrequest/accessrequesttest"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/intl"
)

var accessTarget = pkgaccess.Target{Action: "User.Create"}

func accessRequestContext(t *testing.T, handler pkgaccess.Handler) context.Context {
	t.Helper()
	bundle := i18n.NewBundle(language.English)
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	_, err := bundle.LoadMessageFile(filepath.Join(filepath.Dir(file), "..", "locales", "en.json"))
	require.NoError(t, err)
	ctx := intl.WithLocalizer(context.Background(), i18n.NewLocalizer(bundle, "en"))
	ctx = context.WithValue(ctx, constants.HeadKey, templ.ComponentFunc(func(context.Context, io.Writer) error { return nil }))
	ctx = context.WithValue(ctx, constants.UserKey, user.New("Test", "User", internet.MustParseEmail("test@example.com"), user.UILanguageEN))
	if handler != nil {
		ctx = pkgaccess.WithHandler(ctx, handler)
	}
	return ctx
}

// submitAccessRequest posts form as the test user (whose ID is 0) unless form
// names another subject, rendered for no request yet unless form names the
// state it saw.
func submitAccessRequest(t *testing.T, ctx context.Context, form url.Values, hx bool) *httptest.ResponseRecorder {
	t.Helper()
	if _, ok := form[pkgaccess.FieldSubject]; !ok {
		form = cloneValues(form)
		form.Set(pkgaccess.FieldSubject, "0")
	}
	if _, ok := form[pkgaccess.FieldSeen]; !ok {
		form = cloneValues(form)
		form.Set(pkgaccess.FieldSeen, pkgaccess.State{}.Seen())
	}
	r := httptest.NewRequest(http.MethodPost, pkgaccess.BasePath, strings.NewReader(form.Encode())).WithContext(ctx)
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if hx {
		r.Header.Set("Hx-Request", "true")
	}
	w := httptest.NewRecorder()
	controller, ok := controllers.NewAccessRequestController().(*controllers.AccessRequestController)
	require.True(t, ok)
	controller.Submit(w, r)
	return w
}

func cloneValues(values url.Values) url.Values {
	out := url.Values{}
	for k, v := range values {
		out[k] = append([]string(nil), v...)
	}
	return out
}

func TestAccessRequestSubmitForAnotherAccountCreatesNothing(t *testing.T) {
	t.Parallel()
	handler := accessrequesttest.New().Allow(accessTarget)
	for _, subject := range []string{"42", ""} {
		form := url.Values{"action": {"User.Create"}, pkgaccess.FieldSubject: {subject}}
		w := submitAccessRequest(t, accessRequestContext(t, handler), form, true)
		require.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), "hx-post", "the current account sees its own request form")
	}
	assert.Zero(t, handler.RequestCalls(), "a form rendered for another account never reaches the host")
}

func TestAccessRequestSubmitWithoutJavaScriptKeepsNext(t *testing.T) {
	t.Parallel()
	handler := accessrequesttest.New().Allow(accessTarget)
	form := url.Values{"action": {"User.Create"}, pkgaccess.FieldNext: {"/users"}}
	w := submitAccessRequest(t, accessRequestContext(t, handler), form, false)
	assert.Equal(t, http.StatusSeeOther, w.Code)
	assert.Equal(t, "/access-requests?action=User.Create&next=%2Fusers", w.Header().Get("Location"))

	failing := accessrequesttest.New().Allow(accessTarget)
	failing.SetFailRequests(true)
	failed := submitAccessRequest(t, accessRequestContext(t, failing), form, false)
	assert.Equal(t, http.StatusForbidden, failed.Code)
	assert.Contains(t, failed.Body.String(), `name="next" value="/users"`, "the retry form keeps the return path")
}

func TestAccessRequestStateLookupFailureKeepsControl(t *testing.T) {
	t.Parallel()
	handler := accessrequesttest.New().Allow(accessTarget)
	handler.SetFail(true)
	r := httptest.NewRequest(http.MethodGet, "/access-requests/state?action=User.Create&variant=inline", nil).
		WithContext(accessRequestContext(t, handler))
	w := httptest.NewRecorder()
	controller, ok := controllers.NewAccessRequestController().(*controllers.AccessRequestController)
	require.True(t, ok)
	controller.State(w, r)
	assert.Equal(t, http.StatusNoContent, w.Code, "htmx keeps the current control and its polling")
	assert.Empty(t, w.Body.String())
}

func TestAccessRequestSubmitCreatesOneRequest(t *testing.T) {
	t.Parallel()
	handler := accessrequesttest.New().Allow(accessTarget)
	ctx := accessRequestContext(t, handler)
	form := url.Values{"action": {"User.Create"}, "variant": {"page"}}

	first := submitAccessRequest(t, ctx, form, true)
	require.Equal(t, http.StatusOK, first.Code)
	assert.Contains(t, first.Body.String(), `data-access-request-status="pending"`)
	assert.NotContains(t, first.Body.String(), "hx-post", "the pending control cannot be submitted again")
	assert.Contains(t, first.Header().Get("Hx-Trigger-After-Settle"), pkgaccess.ChangedEvent)

	second := submitAccessRequest(t, accessRequestContext(t, handler), form, true)
	require.Equal(t, http.StatusOK, second.Code)
	assert.Contains(t, second.Body.String(), `data-access-request-status="pending"`)
	assert.Equal(t, 1, handler.Submissions(accessTarget), "a repeated submission keeps the pending request")
	assert.Equal(t, 1, handler.RequestCalls(), "a submission while pending does not reach the host")

	plain := submitAccessRequest(t, accessRequestContext(t, handler), form, false)
	assert.Equal(t, http.StatusSeeOther, plain.Code)
	assert.Equal(t, 1, handler.RequestCalls())
}

func TestAccessRequestOldFormAfterDecisionCreatesNothing(t *testing.T) {
	t.Parallel()
	handler := accessrequesttest.New().Allow(accessTarget)
	first := submitAccessRequest(t, accessRequestContext(t, handler), url.Values{"action": {"User.Create"}}, true)
	require.Contains(t, first.Body.String(), `data-access-request-status="pending"`)
	handler.Decide(accessTarget, pkgaccess.StatusRejected, "Not this quarter")

	// A delayed or replayed copy of the first form (rendered before any
	// request) arrives after the rejection: the user sees the decision and
	// «Request again» instead of a new pending request.
	stale := submitAccessRequest(t, accessRequestContext(t, handler), url.Values{"action": {"User.Create"}}, true)
	require.Equal(t, http.StatusOK, stale.Code)
	body := stale.Body.String()
	assert.Contains(t, body, `data-access-request-status="rejected"`)
	assert.Contains(t, body, "Not this quarter")
	assert.Contains(t, body, "Request again")
	assert.Equal(t, 1, handler.RequestCalls(), "the stale form never reaches the host")
	assert.Equal(t, 1, handler.Submissions(accessTarget))

	seen := regexp.MustCompile(`&#34;seen&#34;:&#34;(.+?)&#34;`).FindStringSubmatch(body)
	require.Len(t, seen, 2, "the rejected control binds its request to the decision")
	require.Equal(t, "rejected:2", seen[1])

	again := submitAccessRequest(t, accessRequestContext(t, handler), url.Values{"action": {"User.Create"}, pkgaccess.FieldSeen: {seen[1]}}, true)
	assert.Contains(t, again.Body.String(), `data-access-request-status="pending"`)
	assert.Equal(t, 2, handler.Submissions(accessTarget), "«Request again» on the decision the user saw creates the request")
}

func TestAccessRequestSubmitWithoutJavaScriptRedirects(t *testing.T) {
	t.Parallel()
	handler := accessrequesttest.New().Allow(accessTarget)
	w := submitAccessRequest(t, accessRequestContext(t, handler), url.Values{"action": {"User.Create"}}, false)
	assert.Equal(t, http.StatusSeeOther, w.Code)
	assert.Equal(t, "/access-requests?action=User.Create", w.Header().Get("Location"))
	assert.Equal(t, 1, handler.Submissions(accessTarget))
}

func TestAccessRequestSubmitFailureOffersRetry(t *testing.T) {
	t.Parallel()
	handler := accessrequesttest.New().Allow(accessTarget)
	handler.SetFailRequests(true)
	w := submitAccessRequest(t, accessRequestContext(t, handler), url.Values{"action": {"User.Create"}}, true)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `data-access-request-status="failed"`)
	assert.Contains(t, w.Body.String(), "Try again")
	assert.Empty(t, w.Header().Get("Hx-Trigger-After-Settle"))

	plain := submitAccessRequest(t, accessRequestContext(t, handler), url.Values{"action": {"User.Create"}}, false)
	assert.Equal(t, http.StatusForbidden, plain.Code, "without JavaScript the request page shows the failure")
	assert.Contains(t, plain.Body.String(), "Could not send the request")
	assert.Contains(t, plain.Body.String(), "Try again")
}

func TestAccessRequestSubmitStateFailureOffersNoRetry(t *testing.T) {
	t.Parallel()
	handler := accessrequesttest.New().Allow(accessTarget)
	handler.SetFail(true)
	w := submitAccessRequest(t, accessRequestContext(t, handler), url.Values{"action": {"User.Create"}}, true)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `data-access-request-status="failed"`)
	assert.NotContains(t, w.Body.String(), "hx-post")
	assert.Zero(t, handler.RequestCalls())
}

func TestAccessRequestPageReturnsOnceApproved(t *testing.T) {
	t.Parallel()
	handler := accessrequesttest.New().Allow(pkgaccess.Target{Action: "Role.Read"})
	page := func(rawQuery string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, pkgaccess.BasePath+"?"+rawQuery, nil).
			WithContext(accessRequestContext(t, handler))
		w := httptest.NewRecorder()
		controller, ok := controllers.NewAccessRequestController().(*controllers.AccessRequestController)
		require.True(t, ok)
		controller.Page(w, r)
		return w
	}

	assert.Equal(t, http.StatusForbidden, page("action=Role.Read&next=%2Froles").Code)

	handler.Decide(pkgaccess.Target{Action: "Role.Read"}, pkgaccess.StatusApproved, "")
	approved := page("action=Role.Read&next=%2Froles")
	assert.Equal(t, http.StatusSeeOther, approved.Code)
	assert.Equal(t, "/roles", approved.Header().Get("Location"))

	assert.Equal(t, http.StatusForbidden, page("action=Role.Read&next=https%3A%2F%2Fevil.example").Code)
	assert.Equal(t, http.StatusForbidden, page("action=Role.Read").Code)
}

func TestAccessRequestSubmitNotGrantableCreatesNothing(t *testing.T) {
	t.Parallel()
	handler := accessrequesttest.New()
	w := submitAccessRequest(t, accessRequestContext(t, handler), url.Values{"action": {"Role.Delete"}}, true)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Zero(t, handler.Submissions(pkgaccess.Target{Action: "Role.Delete"}))
	assert.Zero(t, handler.RequestCalls(), "a Target the host does not offer never reaches Request")
	assert.NotContains(t, w.Body.String(), "hx-post")
}

func TestAccessRequestWithoutUserNeverAsksHost(t *testing.T) {
	t.Parallel()
	handler := accessrequesttest.New().Allow(accessTarget)
	ctx := pkgaccess.WithHandler(context.WithValue(accessRequestContext(t, nil), constants.UserKey, nil), handler)
	w := submitAccessRequest(t, ctx, url.Values{"action": {"User.Create"}}, true)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Zero(t, handler.StateCalls())
	assert.Zero(t, handler.RequestCalls())
}

func TestAccessRequestWithoutHandlerIsNotFound(t *testing.T) {
	t.Parallel()
	w := submitAccessRequest(t, accessRequestContext(t, nil), url.Values{"action": {"User.Create"}}, true)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestAccessRequestRejectsUnsafeTarget(t *testing.T) {
	t.Parallel()
	handler := accessrequesttest.New()
	w := submitAccessRequest(t, accessRequestContext(t, handler), url.Values{"action": {"/users/1?token=x"}}, true)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestAccessRequestStateMatchesHandler(t *testing.T) {
	t.Parallel()
	handler := accessrequesttest.New().Allow(accessTarget)
	handler.Decide(accessTarget, pkgaccess.StatusApproved, "")
	r := httptest.NewRequest(http.MethodGet, "/access-requests/state?action=User.Create&variant=inline", nil).
		WithContext(accessRequestContext(t, handler))
	w := httptest.NewRecorder()
	controller, ok := controllers.NewAccessRequestController().(*controllers.AccessRequestController)
	require.True(t, ok)
	controller.State(w, r)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `data-access-request-status="approved"`)
	assert.Contains(t, w.Body.String(), "data-iota-reload")
}

func TestRenderForbiddenForNamesPermission(t *testing.T) {
	t.Parallel()
	handler := accessrequesttest.New().Allow(pkgaccess.Target{Action: "Role.Read"})
	r := httptest.NewRequest(http.MethodGet, "/roles", nil).WithContext(accessRequestContext(t, handler))
	r.Header.Set("Hx-Request", "true")
	w := httptest.NewRecorder()
	controllers.RenderForbiddenFor(w, r, rolePermForTest())
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Contains(t, w.Body.String(), `name="action" value="Role.Read"`)
}

func rolePermForTest() permission.Permission { return permissions.RoleRead }

// staleStateHandler answers State with a snapshot taken before a later
// decision, as when the decision lands between the SDK's check and the
// submission.
type staleStateHandler struct {
	*accessrequesttest.Handler
	snapshot pkgaccess.State
}

func (h staleStateHandler) State(context.Context, pkgaccess.Target) (pkgaccess.State, error) {
	return h.snapshot, nil
}

// A decision made after the SDK compared the form with the current State
// does not let the form create a request: a SeenRequester host repeats the
// check with the request and answers the newer decision.
func TestAccessRequestSubmitAfterConcurrentDecisionCreatesNothing(t *testing.T) {
	t.Parallel()
	inner := accessRequestRejectedTwice(t)
	snapshot := inner.snapshot
	handler := staleStateHandler{Handler: inner.Handler, snapshot: snapshot}

	form := url.Values{"action": {"User.Create"}, pkgaccess.FieldSeen: {snapshot.Seen()}}
	w := submitAccessRequest(t, accessRequestContext(t, handler), form, true)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Zero(t, inner.Submissions(accessTarget), "the form saw the first decision, not the second")
	current, err := inner.State(context.Background(), accessTarget)
	require.NoError(t, err)
	assert.Contains(t, w.Body.String(), `&#34;seen&#34;:&#34;`+current.Seen()+`&#34;`, "the control shows the newer decision")
}

type rejectedTwice struct {
	*accessrequesttest.Handler
	snapshot pkgaccess.State
}

// accessRequestRejectedTwice returns a host whose request for accessTarget was
// rejected twice, and the State after the first rejection.
func accessRequestRejectedTwice(t *testing.T) rejectedTwice {
	t.Helper()
	handler := accessrequesttest.New().Allow(accessTarget)
	handler.Decide(accessTarget, pkgaccess.StatusRejected, "")
	first, err := handler.State(context.Background(), accessTarget)
	require.NoError(t, err)
	handler.Decide(accessTarget, pkgaccess.StatusRejected, "")
	return rejectedTwice{Handler: handler, snapshot: first}
}

// Falsely green if the host were asked before the reason is checked: the
// refused submissions count no request, and the accepted one passes the text on.
func TestAccessRequestSubmitNeedsAReasonWhenTheHostAsks(t *testing.T) {
	t.Parallel()
	handler := accessrequesttest.NewWithReason()
	handler.Allow(accessTarget)
	long := strings.Repeat("я", pkgaccess.MaxReasonLength+1)
	for _, reason := range []string{"", "  \n ", long} {
		form := url.Values{"action": {"User.Create"}, "variant": {"page"}, pkgaccess.FieldReason: {reason}}
		w := submitAccessRequest(t, accessRequestContext(t, handler), form, true)
		require.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), `aria-invalid="true"`)
		assert.Contains(t, w.Body.String(), "Say why you need this access.")
	}
	assert.Zero(t, handler.RequestCalls())

	form := url.Values{"action": {"User.Create"}, "variant": {"page"}, pkgaccess.FieldReason: {" I hire people "}}
	w := submitAccessRequest(t, accessRequestContext(t, handler), form, true)
	assert.Contains(t, w.Body.String(), `data-access-request-status="pending"`)
	assert.Equal(t, []string{"I hire people"}, handler.Reasons())

	failing := accessrequesttest.NewWithReason()
	failing.Allow(accessTarget)
	failing.SetFailRequests(true)
	w = submitAccessRequest(t, accessRequestContext(t, failing), form, true)
	assert.Contains(t, w.Body.String(), ">I hire people</textarea>", "a failure keeps what the user wrote")
}

func TestAccessRequestPageNamesThePermission(t *testing.T) {
	t.Parallel()
	r := httptest.NewRequest(http.MethodGet, "/access-requests?action=User.Create", nil).
		WithContext(accessRequestContext(t, accessrequesttest.New().Allow(accessTarget)))
	w := httptest.NewRecorder()
	controller, ok := controllers.NewAccessRequestController().(*controllers.AccessRequestController)
	require.True(t, ok)
	controller.Page(w, r)
	assert.Contains(t, w.Body.String(), "data-access-denied-permission")
	assert.Contains(t, w.Body.String(), "Create user")
}
