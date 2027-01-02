package accessrequest_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/a-h/templ"
	"github.com/google/uuid"
	"github.com/iota-uz/go-i18n/v2/i18n"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/language"

	"github.com/iota-uz/iota-sdk/components/accessrequest"
	"github.com/iota-uz/iota-sdk/components/auth"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	pkgaccess "github.com/iota-uz/iota-sdk/pkg/accessrequest"
	"github.com/iota-uz/iota-sdk/pkg/accessrequest/accessrequesttest"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/intl"
	"github.com/iota-uz/iota-sdk/pkg/rbac"
)

var (
	createPerm   = permission.MustCreate(uuid.New(), "Doc.Create", "doc", permission.ActionCreate, permission.ModifierAll)
	readPerm     = permission.MustCreate(uuid.New(), "Doc.Read", "doc", permission.ActionRead, permission.ModifierAll)
	createTarget = pkgaccess.Target{Action: "Doc.Create"}
)

// protected is what only a permitted user may see: a record's content and a
// URL with private parameters inside an active form.
var protected = templ.Raw(`<form action="/docs/42/sign?token=s3cret" method="post"><input name="amount" value="Secret record 42"><button>Create document</button></form>`)

func testContext(t *testing.T, lang string, perms ...permission.Permission) context.Context {
	t.Helper()
	bundle := i18n.NewBundle(language.English)
	_, err := bundle.LoadMessageFile("../../modules/core/presentation/locales/" + lang + ".json")
	require.NoError(t, err)
	ctx := intl.WithLocalizer(context.Background(), i18n.NewLocalizer(bundle, lang))
	u := user.New("Test", "User", internet.MustParseEmail("test@example.com"), user.UILanguageEN, user.WithPermissions(perms))
	return context.WithValue(ctx, constants.UserKey, u)
}

func render(t *testing.T, ctx context.Context, c templ.Component, children templ.Component) string {
	t.Helper()
	var buf bytes.Buffer
	if children != nil {
		ctx = templ.WithChildren(ctx, children)
	}
	require.NoError(t, c.Render(ctx, &buf))
	return buf.String()
}

func action(compact bool) templ.Component {
	return accessrequest.Action(accessrequest.ActionProps{
		Permissions: []permission.Permission{createPerm},
		Label:       "Create document",
		Compact:     compact,
	})
}

func assertNoLeak(t *testing.T, html string) {
	t.Helper()
	for _, secret := range []string{"Secret record 42", "token=s3cret", "/docs/42", "<input name=\"amount\""} {
		assert.NotContains(t, html, secret)
	}
}

func TestActionAvailableRendersChildren(t *testing.T) {
	t.Parallel()
	handler := accessrequesttest.New().Allow(createTarget)
	ctx := pkgaccess.WithHandler(testContext(t, "en", createPerm), handler)
	html := render(t, ctx, action(false), protected)
	assert.Contains(t, html, "Secret record 42", "an available operation works as before")
	assert.NotContains(t, html, "data-access-locked")
	assert.Zero(t, handler.StateCalls(), "available operations do not ask the host")
}

func TestActionLockedShowsRequestWithoutProtectedContent(t *testing.T) {
	t.Parallel()
	handler := accessrequesttest.New().Allow(createTarget)
	ctx := pkgaccess.WithHandler(testContext(t, "en", readPerm), handler)
	html := render(t, ctx, action(false), protected)
	assertNoLeak(t, html)
	assert.Contains(t, html, `data-access-locked="Doc.Create"`)
	assert.Contains(t, html, "Create document")
	assert.Contains(t, html, "Request access")
	assert.Contains(t, html, `hx-post="/access-requests"`)
	assert.Contains(t, html, `&#34;action&#34;:&#34;Doc.Create&#34;`)
	assert.Contains(t, html, `hx-sync="this:drop"`)
	assert.Contains(t, html, `&#34;subject&#34;:&#34;0&#34;`, "the request names the user it was rendered for")
	assert.NotContains(t, html, "<form", "a locked action may stand inside a form")
}

func TestActionLockedLocalized(t *testing.T) {
	t.Parallel()
	ctx := pkgaccess.WithHandler(testContext(t, "ru"), accessrequesttest.New().Allow(createTarget))
	html := render(t, ctx, action(false), protected)
	assert.Contains(t, html, "Запросить доступ")
	assertNoLeak(t, html)
}

func TestActionCompactLinksToRequestPage(t *testing.T) {
	t.Parallel()
	ctx := pkgaccess.WithHandler(testContext(t, "en"), accessrequesttest.New().Allow(createTarget))
	html := render(t, ctx, action(true), protected)
	assertNoLeak(t, html)
	assert.Contains(t, html, `href="/access-requests?action=Doc.Create"`)
	assert.NotContains(t, html, "hx-post")
}

func TestActionCompactInFragmentReturnsToBrowserPage(t *testing.T) {
	t.Parallel()
	ctx := pkgaccess.WithHandler(testContext(t, "en"), accessrequesttest.New().Allow(createTarget))
	drawer := httptest.NewRequest(http.MethodGet, "/docs/42", nil)
	drawer.Header.Set("Hx-Request", "true")
	drawer.Header.Set("Hx-Current-Url", "https://erp.example/docs?page=2")
	html := render(t, composables.WithParams(ctx, &composables.Params{Request: drawer}), action(true), protected)
	assert.Contains(t, html, `href="/access-requests?action=Doc.Create&amp;next=%2Fdocs"`,
		"a drawer returns to the page it was opened on, not to its own endpoint")
	assert.Contains(t, html, `hx-history="false"`, "personal request state stays out of the HTMX history cache")
	assertNoLeak(t, html)
}

func TestActionWithoutIntegrationMatchesGuard(t *testing.T) {
	t.Parallel()
	ctx := testContext(t, "en", readPerm)
	html := render(t, ctx, action(false), protected)
	assert.Empty(t, html, "without a handler the operation stays hidden")

	guard := render(t, ctx, auth.Guard(rbac.Perm(createPerm)), protected)
	assert.Empty(t, guard, "auth.Guard keeps hiding protected children")
	guard = render(t, testContext(t, "en", createPerm), auth.Guard(rbac.Perm(createPerm)), protected)
	assert.Contains(t, guard, "Secret record 42")
}

func TestActionNotRequestableShowsNothing(t *testing.T) {
	t.Parallel()
	ctx := pkgaccess.WithHandler(testContext(t, "en"), accessrequesttest.New())
	assert.Empty(t, render(t, ctx, action(false), protected), "no false call to action")
}

func TestActionHandlerErrorShowsNothing(t *testing.T) {
	t.Parallel()
	handler := accessrequesttest.New().Allow(createTarget)
	handler.SetFail(true)
	ctx := pkgaccess.WithHandler(testContext(t, "en"), handler)
	assert.Empty(t, render(t, ctx, action(false), protected))
}

func TestShownMatchesAction(t *testing.T) {
	t.Parallel()
	props := accessrequest.ActionProps{Permissions: []permission.Permission{createPerm}, Label: "Create document"}
	requestable := accessrequesttest.New().Allow(createTarget)
	cases := []struct {
		name string
		ctx  context.Context
		want bool
	}{
		{"available", pkgaccess.WithHandler(testContext(t, "en", createPerm), requestable), true},
		{"locked and requestable", pkgaccess.WithHandler(testContext(t, "en", readPerm), requestable), true},
		{"locked, not requestable", pkgaccess.WithHandler(testContext(t, "en", readPerm), accessrequesttest.New()), false},
		{"locked without integration", testContext(t, "en", readPerm), false},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, accessrequest.Shown(tc.ctx, props), tc.name)
		html := render(t, tc.ctx, accessrequest.Action(props), protected)
		assert.Equal(t, tc.want, html != "", "%s: Shown agrees with what Action renders", tc.name)
	}
}

func TestShownAsksHostOncePerRequest(t *testing.T) {
	t.Parallel()
	handler := accessrequesttest.New().Allow(createTarget)
	ctx := pkgaccess.WithHandler(testContext(t, "en", readPerm), handler)
	require.True(t, accessrequest.Shown(ctx, accessrequest.ActionProps{Permissions: []permission.Permission{createPerm}}))
	render(t, ctx, action(false), protected)
	assert.Equal(t, 1, handler.StateCalls(), "Action reuses the state Shown read")
}

func TestShownAndActionAgreeAfterLookupError(t *testing.T) {
	t.Parallel()
	handler := accessrequesttest.New().Allow(createTarget)
	handler.SetFail(true)
	ctx := pkgaccess.WithHandler(testContext(t, "en", readPerm), handler)
	props := accessrequest.ActionProps{Permissions: []permission.Permission{createPerm}, Label: "Create document"}
	assert.False(t, accessrequest.Shown(ctx, props))

	handler.SetFail(false)
	assert.Empty(t, render(t, ctx, accessrequest.Action(props), protected), "the failed answer holds for the rest of the request")
	assert.Zero(t, handler.StateCalls(), "Action did not ask the host again in the same request")

	next := pkgaccess.WithHandler(testContext(t, "en", readPerm), handler)
	assert.True(t, accessrequest.Shown(next, props), "the next request asks the host again")
}

func TestActionWithoutUserIsDenied(t *testing.T) {
	t.Parallel()
	bundle := i18n.NewBundle(language.English)
	ctx := intl.WithLocalizer(context.Background(), i18n.NewLocalizer(bundle, "en"))
	assert.Empty(t, render(t, ctx, action(false), protected))
}

func TestControlStates(t *testing.T) {
	t.Parallel()
	ctx := testContext(t, "en")
	control := func(state pkgaccess.State, failed bool) string {
		return render(t, ctx, accessrequest.Control(accessrequest.ControlProps{
			Target: createTarget, State: state, Variant: accessrequest.VariantPage, Failed: failed,
		}), nil)
	}

	pending := control(pkgaccess.State{Requestable: true, Status: pkgaccess.StatusPending}, false)
	assert.Contains(t, pending, `data-access-request-status="pending"`)
	assert.Contains(t, pending, "Request pending")
	assert.Contains(t, pending, "data-access-request-pending")
	assert.NotContains(t, pending, "<button", "the 403 screen says the request is pending and offers nothing to press")
	inlinePending := render(t, ctx, accessrequest.Control(accessrequest.ControlProps{
		Target: createTarget, State: pkgaccess.State{Status: pkgaccess.StatusPending}, Variant: accessrequest.VariantInline,
	}), nil)
	assert.Regexp(t, `<button[^>]*\sdisabled[\s>][^>]*data-access-request-pending`, inlinePending, "the pending button is natively disabled")
	assert.NotContains(t, pending, "<form", "pending offers no second submission")
	assert.Contains(t, pending, "every 30s")

	approved := control(pkgaccess.State{Status: pkgaccess.StatusApproved}, false)
	assert.Contains(t, approved, "Access granted")
	assert.Contains(t, approved, "data-iota-reload")
	assert.NotContains(t, approved, "<form")

	approvedRequestable := control(pkgaccess.State{Requestable: true, Status: pkgaccess.StatusApproved}, false)
	assert.Contains(t, approvedRequestable, "data-iota-reload", "approved keeps Reload when the host still reports Requestable")
	assert.NotContains(t, approvedRequestable, "<form")
	assert.Contains(t, approvedRequestable, `hx-push-url="false"`, "state polling never changes the page URL")
	assert.Contains(t, approvedRequestable, `hx-history="false"`, "personal request state stays out of the HTMX history cache")

	rejected := control(pkgaccess.State{Requestable: true, Status: pkgaccess.StatusRejected, Note: "Ask your team lead"}, false)
	assert.Contains(t, rejected, "Request declined")
	assert.Contains(t, rejected, "Ask your team lead")
	assert.Contains(t, rejected, "Request again")

	failed := control(pkgaccess.State{Requestable: true}, true)
	assert.Contains(t, failed, "Could not send the request")
	assert.Contains(t, failed, "Try again")
	assert.Contains(t, failed, "<form")

	failedUnknown := control(pkgaccess.State{}, true)
	assert.Contains(t, failedUnknown, "Could not send the request")
	assert.NotContains(t, failedUnknown, "<form", "no retry when the state never allowed a submission")

	assert.Empty(t, control(pkgaccess.State{}, false))
}

func TestNavBadge(t *testing.T) {
	t.Parallel()
	ctx := testContext(t, "en")
	var buf bytes.Buffer
	require.NoError(t, accessrequest.NavBadge(pkgaccess.State{Status: pkgaccess.StatusPending}).Render(ctx, io.Writer(&buf)))
	assert.Contains(t, buf.String(), "Request pending")
}

// An action any one of several permissions opens offers the alternative the
// host lets the user request, the same one the sidebar and the 403 offer, and
// stays hidden when the host offers none of them.
func TestActionAnyOffersTheRequestableAlternative(t *testing.T) {
	t.Parallel()
	signPerm := permission.MustCreate(uuid.New(), "Doc.Sign", "doc", permission.ActionUpdate, permission.ModifierAll)
	props := accessrequest.ActionProps{
		Permissions: []permission.Permission{createPerm, signPerm},
		Any:         true,
		Label:       "Create document",
	}
	signTarget := pkgaccess.Target{Action: "Doc.Sign"}

	handler := accessrequesttest.New().Allow(signTarget)
	ctx := pkgaccess.WithHandler(testContext(t, "en"), handler)
	html := render(t, ctx, accessrequest.Action(props), protected)
	assertNoLeak(t, html)
	assert.Contains(t, html, `data-access-locked="Doc.Sign"`)
	assert.Contains(t, html, `&#34;action&#34;:&#34;Doc.Sign&#34;`)
	assert.True(t, accessrequest.Shown(ctx, props))
	assert.Equal(t, 1, handler.StateCalls(), "one batch for both alternatives, reused by the control")

	pending := accessrequesttest.New().Allow(signTarget)
	pending.Decide(signTarget, pkgaccess.StatusPending, "")
	html = render(t, pkgaccess.WithHandler(testContext(t, "en"), pending), accessrequest.Action(props), protected)
	assert.Contains(t, html, `data-access-locked="Doc.Sign"`)
	assert.Contains(t, html, `data-access-request-status="pending"`)
	assert.NotContains(t, html, `hx-post="/access-requests"`)

	none := pkgaccess.WithHandler(testContext(t, "en"), accessRequestNone())
	assert.Empty(t, render(t, none, accessrequest.Action(props), protected))
	assert.False(t, accessrequest.Shown(none, props))

	explicit := props
	explicit.Target = &createTarget
	html = render(t, ctx, accessrequest.Action(explicit), protected)
	assert.NotContains(t, html, "Doc.Sign", "an explicit Target wins")
}

func accessRequestNone() pkgaccess.Handler { return accessrequesttest.New() }

// A failed lookup of the alternatives is kept for the whole request: when the
// host recovers before the Action renders, the Action still agrees with Shown
// and the host is not asked again; the next request asks again.
func TestActionAnyKeepsAFailedLookupForTheRequest(t *testing.T) {
	t.Parallel()
	signPerm := permission.MustCreate(uuid.New(), "Doc.Sign", "doc", permission.ActionUpdate, permission.ModifierAll)
	props := accessrequest.ActionProps{
		Permissions: []permission.Permission{createPerm, signPerm},
		Any:         true,
		Label:       "Create document",
	}
	handler := accessrequesttest.New().Allow(pkgaccess.Target{Action: "Doc.Sign"})
	handler.SetFail(true)
	ctx := pkgaccess.WithHandler(testContext(t, "en"), handler)
	assert.False(t, accessrequest.Shown(ctx, props))
	calls := handler.StateCalls()

	handler.SetFail(false)
	assert.Empty(t, render(t, ctx, accessrequest.Action(props), protected), "the Action agrees with Shown")
	assert.Equal(t, calls, handler.StateCalls(), "the host is not asked again in the same request")

	next := pkgaccess.WithHandler(testContext(t, "en"), handler)
	assert.Contains(t, render(t, next, accessrequest.Action(props), protected), `data-access-locked="Doc.Sign"`)
}

// A failed lookup for one alternative keeps the request's choice on another
// alternative it already holds as Visible: Shown, Action and the 403 target
// agree on it.
func TestActionAnyChoiceAfterAFailureMatchesLaterChoices(t *testing.T) {
	t.Parallel()
	signPerm := permission.MustCreate(uuid.New(), "Doc.Sign", "doc", permission.ActionUpdate, permission.ModifierAll)
	props := accessrequest.ActionProps{
		Permissions: []permission.Permission{createPerm, signPerm},
		Any:         true,
		Label:       "Create document",
	}
	sign := pkgaccess.Target{Action: "Doc.Sign"}
	handler := accessrequesttest.New().Allow(sign)
	ctx := pkgaccess.WithHandler(testContext(t, "en"), handler)
	pkgaccess.Remember(ctx, sign, pkgaccess.State{Requestable: true})

	handler.SetFail(true)
	target, denied := accessrequest.Denied(ctx, props)
	require.True(t, denied)
	assert.Equal(t, sign, target, "the cached Visible alternative stays the choice after the failure")
	calls := handler.StateCalls()
	handler.SetFail(false)

	assert.True(t, accessrequest.Shown(ctx, props), "Shown agrees with the choice")
	assert.Contains(t, render(t, ctx, accessrequest.Action(props), protected), `data-access-locked="Doc.Sign"`,
		"the Action renders the alternative Shown counted")
	again, _ := accessrequest.Denied(ctx, props)
	assert.Equal(t, sign, again)
	assert.Equal(t, calls, handler.StateCalls(), "the host is not asked again in the same request")
}

// A host that asks for a reason gets it on the request page only: the control
// of a locked action leads there instead of sending a request at once.
func TestActionLeadsToTheRequestPageWhenTheHostAsksForAReason(t *testing.T) {
	t.Parallel()
	handler := accessrequesttest.NewWithReason()
	handler.Allow(createTarget)
	ctx := pkgaccess.WithHandler(testContext(t, "en"), handler)
	html := render(t, ctx, action(false), protected)
	assertNoLeak(t, html)
	assert.Contains(t, html, `href="/access-requests?action=Doc.Create"`)
	assert.NotContains(t, html, "hx-post")

	page := render(t, ctx, accessrequest.Control(accessrequest.ControlProps{
		Target: createTarget, State: pkgaccess.State{Requestable: true}, Variant: accessrequest.VariantPage,
	}), nil)
	assert.Contains(t, page, `name="reason" form="access-request-Doc.Create"`)
	assert.Contains(t, page, `<form id="access-request-Doc.Create"`)
	assert.Contains(t, page, "required")
}
