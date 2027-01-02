package middleware

import (
	"context"
	"embed"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/a-h/templ"
	"github.com/gorilla/mux"
	"github.com/iota-uz/go-i18n/v2/i18n"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/language"

	"github.com/iota-uz/iota-sdk/pkg/accessrequest"
	"github.com/iota-uz/iota-sdk/pkg/accessrequest/accessrequesttest"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/intl"
)

type routeAccessComponent struct{ routes []application.RouteSpec }

func (c routeAccessComponent) Descriptor() composition.Descriptor {
	return composition.Descriptor{Name: "route-access-test"}
}

func (routeAccessComponent) LocaleFS() []*embed.FS { return nil }

func (c routeAccessComponent) Build(builder *composition.Builder) error {
	composition.ContributeControllers(builder, func(*composition.Container) ([]application.Controller, error) {
		return []application.Controller{routeAccessController(c)}, nil
	})
	return nil
}

type routeAccessController struct{ routes []application.RouteSpec }

func (c routeAccessController) Descriptor() application.ControllerDescriptor {
	return application.ControllerDescriptor{ID: "route-access-test", Routes: c.routes}
}

func (routeAccessController) Register(*mux.Router) {}

// routeAccessContext is a signed-in request context for a route that needs
// Role.Read or Group.Read, the same policy as the sidebar test of
// TestWithLockedItemsOffersAnyRequestableAlternative.
func routeAccessContext(t *testing.T, handler accessrequest.Handler) context.Context {
	t.Helper()
	engine := composition.NewEngine()
	require.NoError(t, engine.Register(routeAccessComponent{routes: []application.RouteSpec{
		application.Get("/access", application.RequireAny(rolesRead, groupsRead)),
	}}))
	container, err := engine.Compile(composition.BuildContext{})
	require.NoError(t, err)

	bundle := i18n.NewBundle(language.English)
	_, err = bundle.LoadMessageFile("../../modules/core/presentation/locales/en.json")
	require.NoError(t, err)
	ctx := intl.WithLocale(t.Context(), language.English)
	ctx = intl.WithLocalizer(ctx, i18n.NewLocalizer(bundle, language.English.String()))
	ctx = context.WithValue(ctx, constants.HeadKey, templ.ComponentFunc(func(context.Context, io.Writer) error { return nil }))
	ctx = context.WithValue(ctx, constants.ContainerKey, container)
	ctx = context.WithValue(ctx, constants.UserKey, userWith(usersRead))
	return accessrequest.WithHandler(ctx, handler)
}

// A route that needs any one of several permissions offers on its 403 the
// alternative the host lets the user request, like the sidebar item of the
// same policy, on the page and in the fragment, while requestable and while
// pending.
func TestRouteForbiddenOffersTheRequestableAlternative(t *testing.T) {
	t.Parallel()
	groups := accessrequest.Target{Action: "Group.Read"}
	for _, tc := range []struct {
		name     string
		pending  bool
		fragment bool
		status   string
	}{
		{name: "requestable page", status: "none"},
		{name: "requestable fragment", fragment: true, status: "none"},
		{name: "pending page", pending: true, status: "pending"},
		{name: "pending fragment", pending: true, fragment: true, status: "pending"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			handler := accessrequesttest.New().Allow(groups)
			if tc.pending {
				handler.Decide(groups, accessrequest.StatusPending, "")
			}
			request := httptest.NewRequest(http.MethodGet, "/access", nil)
			if tc.fragment {
				request.Header.Set("Hx-Request", "true")
				request.Header.Set("Hx-Current-Url", "http://example.test/access")
			}
			request = request.WithContext(routeAccessContext(t, handler))
			recorder := httptest.NewRecorder()

			renderRouteForbidden(recorder, request)

			require.Equal(t, http.StatusForbidden, recorder.Code)
			kind := "page"
			if tc.fragment {
				kind = "fragment"
			}
			assert.Equal(t, kind, recorder.Header().Get(accessrequest.DeniedHeader))
			body := recorder.Body.String()
			assert.Contains(t, body, `data-access-request="Group.Read"`, "the 403 offers the alternative the sidebar offers")
			assert.Contains(t, body, `data-access-request-status="`+tc.status+`"`)
			assert.NotContains(t, body, `data-access-request="Role.Read"`)
			if tc.pending {
				assert.NotContains(t, body, `hx-post="/access-requests"`, "no second submission while pending")
			} else {
				assert.Contains(t, body, `name="action" value="Group.Read"`)
			}
		})
	}
}

// Without a requestable alternative the 403 keeps the first permission of
// the policy and offers no request.
func TestRouteForbiddenWithoutRequestableAlternative(t *testing.T) {
	t.Parallel()
	request := httptest.NewRequest(http.MethodGet, "/access", nil)
	request = request.WithContext(routeAccessContext(t, accessrequesttest.New()))
	recorder := httptest.NewRecorder()

	renderRouteForbidden(recorder, request)

	require.Equal(t, http.StatusForbidden, recorder.Code)
	assert.NotContains(t, recorder.Body.String(), "data-access-request=")
	assert.NotContains(t, recorder.Body.String(), `hx-post="/access-requests"`)
}
