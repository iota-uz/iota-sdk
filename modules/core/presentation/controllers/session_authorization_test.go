package controllers_test

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/controllers"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/bootstrap"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/appconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/cookies"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/uploadsconfig"
	"github.com/iota-uz/iota-sdk/pkg/defaults"
	"github.com/iota-uz/iota-sdk/pkg/itf"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	"github.com/iota-uz/iota-sdk/pkg/server"
)

const customerAudience session.SessionAudience = "customer-site"

// authorizationApp serves the real WebSocket, GraphQL, second-factor and
// onboarding controllers; the hub only reports whether the upgrade request
// reached it signed in.
type authorizationApp struct{ application.Application }

type signedInHub struct{ application.Huber }

func (signedInHub) ServeHTTP(w http.ResponseWriter, r *http.Request) { reportSignedIn(w, r) }

func (authorizationApp) Websocket() application.Huber { return signedInHub{} }

func (a authorizationApp) Controllers() []application.Controller {
	mounted := []application.Controller{controllers.NewWebSocketController(a)}
	for _, controller := range a.Application.Controllers() {
		switch controller.Descriptor().ID {
		case "core.graphql", "core.twofactor_verify", "core.twofactor_setup", "core.onboarding", "test.authorization":
			mounted = append(mounted, controller)
		}
	}
	return mounted
}

func reportSignedIn(w http.ResponseWriter, r *http.Request) {
	if _, err := composables.UseSession(r.Context()); err != nil {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type authorizationRoutes struct{}

func (authorizationRoutes) Descriptor() application.ControllerDescriptor {
	return application.Descriptor("test.authorization", 0)
}

func (authorizationRoutes) Register(r *mux.Router) {
	for path, authorize := range map[string]mux.MiddlewareFunc{
		"/test/authorize":                middleware.Authorize(),
		"/test/any-session":              middleware.AuthorizeAnySession(),
		"/test/authorize-audience":       middleware.AuthorizeAudiences(customerAudience),
		"/test/any-session-audience":     middleware.AuthorizeAnySessionAudiences(customerAudience),
		"/test/authorize-other-audience": middleware.AuthorizeAudiences("another-site"),
	} {
		route := r.PathPrefix(path).Subrouter()
		route.Use(authorize)
		route.HandleFunc("", reportSignedIn)
	}
	sdkRoute := r.PathPrefix("/test/outer-audience").Subrouter()
	sdkRoute.Use(middleware.AuthorizeAudiences(customerAudience), middleware.Authorize())
	sdkRoute.HandleFunc("", reportSignedIn)
}

type authorizationEnv struct {
	*itf.TestEnvironment
	handler http.Handler
	user    user.User
	sid     string
}

func newAuthorizationEnv(t *testing.T) *authorizationEnv {
	t.Helper()
	env := itf.Setup(t, itf.WithComponents(core.NewComponent(&core.ModuleOptions{PermissionSchema: defaults.PermissionSchema()})))
	users, err := composition.Resolve[user.Repository](env.Container)
	require.NoError(t, err)
	u, err := users.Create(env.Ctx, user.New("Session", "Owner", internet.MustParseEmail(uuid.NewString()+"@example.com"), user.UILanguage("en")))
	require.NoError(t, err)
	env.Container.AppendControllers(authorizationRoutes{}, controllers.NewGraphQLController(
		env.App, itf.GetService[services.UserService](env), itf.GetService[services.UploadService](env),
		itf.GetService[services.AuthService](env), itf.GetService[services.BrowserSessionService](env),
		itf.GetService[httpconfig.Config](env), itf.GetService[cookies.Config](env),
		itf.GetService[appconfig.Config](env), itf.GetService[uploadsconfig.Config](env),
	))
	rt := &bootstrap.Runtime{App: authorizationApp{env.App}, Pool: env.Pool, Logger: logrus.New()}
	require.NoError(t, rt.SetComposition(nil, env.Container))
	srv, err := server.New(rt)
	require.NoError(t, err)
	handler := srv.Handler()
	return &authorizationEnv{
		TestEnvironment: env, user: u, sid: itf.GetService[cookies.Config](env).SID,
		handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			handler.ServeHTTP(w, r.WithContext(itf.ScopeTx(r.Context(), env.Tx)))
		}),
	}
}

func (e *authorizationEnv) newSession(t *testing.T, audience session.SessionAudience, status session.SessionStatus, lifetime time.Duration) string {
	t.Helper()
	token := uuid.NewString()
	require.NoError(t, itf.GetService[services.SessionService](e.TestEnvironment).Create(e.Ctx, &session.CreateDTO{
		Token: token, UserID: e.user.ID(), TenantID: e.Tenant.ID, IP: "127.0.0.1", UserAgent: "test",
		Audience: audience, Status: status, ExpiresAt: time.Now().Add(lifetime),
	}))
	return token
}

type credential func(r *http.Request, sid, token string)

func headerCredential(r *http.Request, _, token string) { r.Header.Set("Authorization", token) }

func cookieCredential(r *http.Request, sid, token string) {
	r.AddCookie(&http.Cookie{Name: sid, Value: token})
}

func browserCookieCredential(r *http.Request, sid, token string) {
	state := fmt.Sprintf(`{"version":1,"active":%q,"entries":[{"token":%q,"last_active":%d}]}`, token, token, time.Now().UnixNano())
	r.AddCookie(&http.Cookie{Name: sid, Value: "v1." + base64.RawURLEncoding.EncodeToString([]byte(state))})
}

// signedIn reports whether the path treats the credential as a signed-in caller.
func (e *authorizationEnv) signedIn(t *testing.T, path, token string, attach credential) bool {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, path, nil)
	if path == "/query" {
		r = httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"query":"mutation { deleteSession(token: \"x\") }"}`))
		r.Header.Set("Content-Type", "application/json")
	}
	attach(r, e.sid, token)
	w := httptest.NewRecorder()
	e.handler.ServeHTTP(w, r)
	if path == "/query" {
		require.Contains(t, w.Body.String(), `"errors"`)
		return !strings.Contains(w.Body.String(), `"UNAUTHORIZED"`)
	}
	require.Contains(t, []int{http.StatusNoContent, http.StatusUnauthorized}, w.Code, w.Body.String())
	return w.Code == http.StatusNoContent
}

// Falsely green if a path refused every session or was not mounted: a session
// without an audience passes the same requests.
func TestSessionAuthorization_AudienceIsRefusedByDefault(t *testing.T) {
	e := newAuthorizationEnv(t)
	staff := e.newSession(t, "", session.StatusActive, time.Hour)
	customer := e.newSession(t, customerAudience, session.StatusActive, time.Hour)

	for _, path := range []string{"/test/authorize", "/test/any-session", "/test/authorize-other-audience", "/ws", "/query"} {
		for name, attach := range map[string]credential{"header": headerCredential, "cookie": cookieCredential, "browser cookie": browserCookieCredential} {
			t.Run(path+" "+name, func(t *testing.T) {
				assert.True(t, e.signedIn(t, path, staff, attach))
				assert.False(t, e.signedIn(t, path, customer, attach))
			})
		}
	}
	for _, path := range []string{"/test/authorize-audience", "/test/any-session-audience", "/test/outer-audience"} {
		t.Run(path+" accepts the named audience", func(t *testing.T) {
			assert.True(t, e.signedIn(t, path, staff, headerCredential))
			assert.True(t, e.signedIn(t, path, customer, headerCredential))
			assert.False(t, e.signedIn(t, path, customer, cookieCredential))
			assert.False(t, e.signedIn(t, path, e.newSession(t, "another-site", session.StatusActive, time.Hour), headerCredential))
		})
	}
	t.Run("a pending session of another audience", func(t *testing.T) {
		assert.True(t, e.signedIn(t, "/test/any-session", e.newSession(t, "", session.StatusPending2FA, time.Hour), headerCredential))
		assert.False(t, e.signedIn(t, "/test/any-session", e.newSession(t, customerAudience, session.StatusPending2FA, time.Hour), headerCredential))
		for _, path := range []string{"/test/authorize-audience", "/test/outer-audience"} {
			assert.False(t, e.signedIn(t, path, e.newSession(t, customerAudience, session.StatusPending2FA, time.Hour), headerCredential), path)
		}
	})
}

// The sessions without an audience show that each page is mounted and lets a
// caller it knows further.
func TestSessionAuthorization_SignInStepsRefuseAnotherAudience(t *testing.T) {
	e := newAuthorizationEnv(t)
	get := func(path, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Header.Set("Authorization", token)
		w := httptest.NewRecorder()
		e.handler.ServeHTTP(w, r)
		return w
	}
	for _, path := range []string{"/login/2fa/verify", "/login/2fa/setup"} {
		t.Run(path, func(t *testing.T) {
			assert.NotEqual(t, http.StatusUnauthorized, get(path, e.newSession(t, "", session.StatusPending2FA, time.Hour)).Code)
			assert.Equal(t, http.StatusUnauthorized, get(path, e.newSession(t, customerAudience, session.StatusPending2FA, time.Hour)).Code)
		})
	}
	t.Run(services.OnboardingPath, func(t *testing.T) {
		assert.Equal(t, "/", get(services.OnboardingPath, e.newSession(t, "", session.StatusActive, time.Hour)).Header().Get("Location"))
		refused := get(services.OnboardingPath, e.newSession(t, customerAudience, session.StatusActive, time.Hour))
		assert.Equal(t, http.StatusFound, refused.Code)
		assert.Equal(t, "/login", refused.Header().Get("Location"))
	})
}

// Every request gets its own session: refusing an expired one deletes its row.
// Falsely green if the paths refused live sessions too; each one is opened first.
func TestSessionAuthorization_ExpiredSessionIsRefusedEverywhere(t *testing.T) {
	e := newAuthorizationEnv(t)
	statuses := map[string][]session.SessionStatus{
		"/test/authorize":   {session.StatusActive},
		"/test/any-session": {session.StatusActive, session.StatusPending2FA},
		"/ws":               {session.StatusActive},
		"/query":            {session.StatusActive},
	}
	for path, allowed := range statuses {
		for _, status := range allowed {
			for name, attach := range map[string]credential{"header": headerCredential, "cookie": cookieCredential, "browser cookie": browserCookieCredential} {
				t.Run(path+" "+string(status)+" "+name, func(t *testing.T) {
					assert.True(t, e.signedIn(t, path, e.newSession(t, "", status, time.Minute), attach))
					assert.False(t, e.signedIn(t, path, e.newSession(t, "", status, -time.Minute), attach))
				})
			}
		}
	}
	t.Run("a named audience", func(t *testing.T) {
		assert.False(t, e.signedIn(t, "/test/authorize-audience", e.newSession(t, customerAudience, session.StatusActive, -time.Minute), headerCredential))
		auth := itf.GetService[services.AuthService](e.TestEnvironment)
		_, err := auth.AuthorizeWithAudience(e.Ctx, e.newSession(t, customerAudience, session.StatusActive, time.Minute), customerAudience)
		require.NoError(t, err)
		_, err = auth.AuthorizeWithAudience(e.Ctx, e.newSession(t, customerAudience, session.StatusActive, -time.Minute), customerAudience)
		require.ErrorIs(t, err, services.ErrSessionExpired)
	})
	t.Run("the browser session", func(t *testing.T) {
		browser := itf.GetService[services.BrowserSessionService](e.TestEnvironment)
		active := func(token string) error {
			r := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(e.Ctx)
			cookieCredential(r, e.sid, token)
			_, err := browser.Active(httptest.NewRecorder(), r)
			return err
		}
		require.NoError(t, active(e.newSession(t, "", session.StatusActive, time.Minute)))
		require.ErrorIs(t, active(e.newSession(t, "", session.StatusActive, -time.Minute)), persistence.ErrSessionNotFound)
	})
}

// A refused session of another audience stays usable where it belongs.
func TestAuthService_AuthorizeLeavesAnotherAudienceAlone(t *testing.T) {
	e := newAuthorizationEnv(t)
	auth := itf.GetService[services.AuthService](e.TestEnvironment)
	token := e.newSession(t, customerAudience, session.StatusActive, time.Hour)
	authorize := func(ctx context.Context) error { _, err := auth.Authorize(ctx, token); return err }
	require.ErrorIs(t, authorize(e.Ctx), services.ErrAudienceMismatch)
	_, err := auth.AuthorizeWithAudience(e.Ctx, token, customerAudience)
	require.NoError(t, err)
}
