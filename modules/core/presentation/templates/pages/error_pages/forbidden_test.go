package error_pages_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/google/uuid"
	"github.com/iota-uz/go-i18n/v2/i18n"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/language"

	"github.com/iota-uz/iota-sdk/components/accessrequest"
	"github.com/iota-uz/iota-sdk/components/sidebar"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/templates/pages/error_pages"
	pkgaccess "github.com/iota-uz/iota-sdk/pkg/accessrequest"
	"github.com/iota-uz/iota-sdk/pkg/accessrequest/accessrequesttest"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/intl"
)

var (
	rolePerm   = permission.MustCreate(uuid.New(), "Role.Update", "role", permission.ActionUpdate, permission.ModifierAll)
	roleTarget = pkgaccess.Target{Action: "Role.Update"}
)

func baseContext(t *testing.T, lang string) context.Context {
	t.Helper()
	bundle := i18n.NewBundle(language.English)
	_, err := bundle.LoadMessageFile("../../../locales/" + lang + ".json")
	require.NoError(t, err)
	ctx := intl.WithLocalizer(context.Background(), i18n.NewLocalizer(bundle, lang))
	u := user.New("Test", "User", internet.MustParseEmail("test@example.com"), user.UILanguageEN)
	return context.WithValue(ctx, constants.UserKey, u)
}

func renderBody(t *testing.T, ctx context.Context, c templ.Component) string {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, c.Render(ctx, &buf))
	return buf.String()
}

func TestForbiddenBodyOffersRequestForDeniedTarget(t *testing.T) {
	t.Parallel()
	ctx := pkgaccess.WithHandler(baseContext(t, "en"), accessrequesttest.New().Allow(roleTarget))
	html := renderBody(t, pkgaccess.WithDenied(ctx, roleTarget), error_pages.ForbiddenBody())
	assert.Contains(t, html, `data-access-denied="page"`)
	assert.Contains(t, html, "You don&#39;t have access to this page")
	assert.Contains(t, html, "Your request goes to the people who can grant this permission.")
	assert.Contains(t, html, `name="action" value="Role.Update"`)
	assert.Contains(t, html, "data-iota-history-back", "a way back")
	assert.NotContains(t, html, "data-access-denied-next-step")
}

func TestForbiddenBodyWithoutIntegrationHasNoCallToAction(t *testing.T) {
	t.Parallel()
	for name, ctx := range map[string]context.Context{
		"no handler":     pkgaccess.WithDenied(baseContext(t, "en"), roleTarget),
		"not grantable":  pkgaccess.WithDenied(pkgaccess.WithHandler(baseContext(t, "en"), accessrequesttest.New()), roleTarget),
		"unknown target": pkgaccess.WithHandler(baseContext(t, "en"), accessrequesttest.New().Allow(roleTarget)),
	} {
		t.Run(name, func(t *testing.T) {
			html := renderBody(t, ctx, error_pages.ForbiddenBody())
			assert.NotContains(t, html, "hx-post")
			assert.NotContains(t, html, "Request access")
			assert.Contains(t, html, "contact your administrator")
		})
	}
}

func TestForbiddenLocalizedRussian(t *testing.T) {
	t.Parallel()
	ctx := pkgaccess.WithHandler(baseContext(t, "ru"), accessrequesttest.New().Allow(roleTarget))
	html := renderBody(t, pkgaccess.WithDenied(ctx, roleTarget), error_pages.ForbiddenBody())
	assert.Contains(t, html, "Нет доступа к этой странице")
	assert.Contains(t, html, "Запросить доступ")
	assert.Contains(t, html, "Назад")
}

// With a sidebar the request button stands beside Go back alone; a page without
// one, and a page with nothing to send, also leads home.
func TestForbiddenBodyLeadsHome(t *testing.T) {
	t.Parallel()
	pending := accessrequesttest.New().Allow(roleTarget)
	_, err := pending.Request(context.Background(), roleTarget)
	require.NoError(t, err)
	inLayout := func(handler pkgaccess.Handler) context.Context {
		ctx := context.WithValue(baseContext(t, "en"), constants.SidebarPropsKey, sidebar.Props{})
		return pkgaccess.WithDenied(pkgaccess.WithHandler(ctx, handler), roleTarget)
	}
	for name, tc := range map[string]struct {
		ctx  context.Context
		home bool
	}{
		"request in the layout":    {inLayout(accessrequesttest.New().Allow(roleTarget)), false},
		"pending in the layout":    {inLayout(pending), true},
		"no request in the layout": {inLayout(accessrequesttest.New()), true},
		"request without a layout": {pkgaccess.WithDenied(pkgaccess.WithHandler(baseContext(t, "en"), accessrequesttest.New().Allow(roleTarget)), roleTarget), true},
	} {
		t.Run(name, func(t *testing.T) {
			html := renderBody(t, tc.ctx, error_pages.ForbiddenBody())
			assert.Contains(t, html, "data-iota-history-back")
			assert.Equal(t, tc.home, strings.Contains(html, `href="/"`))
		})
	}
}

func TestNotFoundBodyExplainsAndLeadsOut(t *testing.T) {
	t.Parallel()
	for _, lang := range []string{"en", "ru", "uz", "uz-Cyrl", "pt-BR", "zh"} {
		html := renderBody(t, baseContext(t, lang), error_pages.NotFoundBody())
		assert.Contains(t, html, "data-iota-history-back", lang)
		assert.Contains(t, html, `href="/"`, lang)
		assert.Contains(t, html, `id="not-found-title"`, lang)
	}
	html := renderBody(t, baseContext(t, "ru"), error_pages.NotFoundBody())
	assert.Contains(t, html, "Страница не найдена")
	assert.Contains(t, html, "Возможно, её удалили или ссылка устарела.")
}

// The locked action and the 403 screen read the same request.
func TestSameRequestStateInActionAndForbidden(t *testing.T) {
	t.Parallel()
	handler := accessrequesttest.New().Allow(roleTarget)
	_, err := handler.Request(context.Background(), roleTarget)
	require.NoError(t, err)

	ctx := pkgaccess.WithHandler(baseContext(t, "en"), handler)
	actionCtx := templ.WithChildren(ctx, templ.Raw("<button>Save role</button>"))
	action := renderBody(t, actionCtx, accessrequest.Action(accessrequest.ActionProps{
		Permissions: []permission.Permission{rolePerm}, Label: "Save",
	}))
	page := renderBody(t, pkgaccess.WithDenied(ctx, roleTarget), error_pages.ForbiddenBody())

	for _, html := range []string{action, page} {
		assert.Contains(t, html, `data-access-request-status="pending"`)
		assert.Contains(t, html, "data-access-request-pending")
		assert.NotContains(t, html, "hx-post", "no second submission while pending")
	}
	assert.NotContains(t, action, "Save role")
}

func TestWriteForbiddenFragmentForHTMX(t *testing.T) {
	t.Parallel()
	ctx := pkgaccess.WithHandler(baseContext(t, "en"), accessrequesttest.New().Allow(roleTarget))
	r := httptest.NewRequest(http.MethodGet, "/roles/7/edit?tab=secret", nil).WithContext(ctx)
	r.Header.Set("Hx-Request", "true")
	w := httptest.NewRecorder()

	require.NoError(t, error_pages.WriteForbidden(w, r, roleTarget))
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Equal(t, "fragment", w.Header().Get(pkgaccess.DeniedHeader))
	body := w.Body.String()
	assert.Contains(t, body, `data-access-denied="fragment"`)
	assert.Contains(t, body, "Request access")
	assert.NotContains(t, body, "<html", "a fragment, not a page")
	assert.NotContains(t, body, "tab=secret", "the denied URL is never rendered")
	assert.NotContains(t, body, "/roles/7")
}

func TestWriteForbiddenWithoutLayoutDoesNotPanic(t *testing.T) {
	t.Parallel()
	// A bare handler: no head in ctx, so the page layout cannot render.
	ctx := pkgaccess.WithHandler(baseContext(t, "en"), accessrequesttest.New().Allow(roleTarget))
	r := httptest.NewRequest(http.MethodGet, "/roles/7/edit?tab=secret", nil).WithContext(ctx)
	w := httptest.NewRecorder()

	require.NotPanics(t, func() {
		require.NoError(t, error_pages.WriteForbidden(w, r, roleTarget))
	})
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Equal(t, "page", w.Header().Get(pkgaccess.DeniedHeader))
	body := w.Body.String()
	assert.Contains(t, body, "Request access")
	assert.NotContains(t, body, "tab=secret")
}

func TestWriteForbiddenWithoutUserDoesNotAskHost(t *testing.T) {
	t.Parallel()
	bundle := i18n.NewBundle(language.English)
	_, err := bundle.LoadMessageFile("../../../locales/en.json")
	require.NoError(t, err)
	handler := accessrequesttest.New().Allow(roleTarget)
	ctx := pkgaccess.WithHandler(intl.WithLocalizer(context.Background(), i18n.NewLocalizer(bundle, "en")), handler)
	r := httptest.NewRequest(http.MethodGet, "/roles/7/edit", nil).WithContext(ctx)
	w := httptest.NewRecorder()

	require.NoError(t, error_pages.WriteForbidden(w, r, roleTarget))
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Zero(t, handler.StateCalls(), "the host acts for a resolved user only")
	assert.NotContains(t, w.Body.String(), "Request access")
}

func TestIsFragmentRequest(t *testing.T) {
	t.Parallel()
	page := httptest.NewRequest(http.MethodGet, "/", nil)
	assert.False(t, error_pages.IsFragmentRequest(page))
	boosted := httptest.NewRequest(http.MethodGet, "/", nil)
	boosted.Header.Set("Hx-Request", "true")
	boosted.Header.Set("Hx-Boosted", "true")
	assert.False(t, error_pages.IsFragmentRequest(boosted))
	region := httptest.NewRequest(http.MethodGet, "/", strings.NewReader(""))
	region.Header.Set("Hx-Request", "true")
	assert.True(t, error_pages.IsFragmentRequest(region))
}
