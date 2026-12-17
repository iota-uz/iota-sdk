package controllers_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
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

func submitAccessRequest(t *testing.T, ctx context.Context, form url.Values, hx bool) *httptest.ResponseRecorder {
	t.Helper()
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
