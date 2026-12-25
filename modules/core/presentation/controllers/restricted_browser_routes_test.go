package controllers_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	corepermissions "github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/controllers"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/agentsession"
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
	"github.com/iota-uz/iota-sdk/pkg/server"
	"github.com/iota-uz/iota-sdk/pkg/twofactor"
	"github.com/sirupsen/logrus"
)

type restrictedRouteApp struct {
	application.Application
}

func (a restrictedRouteApp) Controllers() []application.Controller {
	var mounted []application.Controller
	for _, controller := range a.Application.Controllers() {
		switch controller.Descriptor().ID {
		case "core.user", "core.login", "core.logout", "core.graphql", "core.twofactor_verify", "test.restricted-public":
			mounted = append(mounted, controller)
		}
	}
	return mounted
}

type restrictedPublicRoutes struct {
	calls *int
}

func (p restrictedPublicRoutes) Descriptor() application.ControllerDescriptor {
	return application.Descriptor("test.restricted-public", 0)
}

func (p restrictedPublicRoutes) Register(router *mux.Router) {
	handler := func(w http.ResponseWriter, _ *http.Request) {
		(*p.calls)++
		w.WriteHeader(http.StatusNoContent)
	}
	router.HandleFunc("/verify-safe", handler)
	router.HandleFunc("/verify-unsafe-get", handler).Methods(http.MethodGet)
}

// Falsely green if the router never mounted the handlers, a harness injected an
// admin, or GraphQL was rejected for parsing rather than policy. Exercise these
// same routes with real ordinary cookies and a successful GraphQL mutation.
func TestRestrictedBrowserSessions_MountedRoutes(t *testing.T) {
	env := itf.Setup(t, itf.WithComponents(core.NewComponent(&core.ModuleOptions{
		PermissionSchema: defaults.PermissionSchema(),
	})))
	browser := itf.GetService[services.BrowserSessionService](env)
	auth := itf.GetService[services.AuthService](env)
	store := itf.GetService[services.SessionService](env)
	userRepo, err := composition.Resolve[user.Repository](env.Container)
	require.NoError(t, err)
	appCfg := itf.GetService[appconfig.Config](env)
	appCfg.Environment = "production"

	const password = "fixture-example-password"
	newUser := func(opts ...user.Option) user.User {
		u := user.New("Browser", "Verification", internet.MustParseEmail(uuid.NewString()+"@example.com"), user.UILanguage("en"), opts...)
		u, err := u.SetPassword(password)
		require.NoError(t, err)
		u, err = userRepo.Create(env.Ctx, u)
		require.NoError(t, err)
		return u
	}
	adminPermissions := []permission.Permission{corepermissions.UserRead, corepermissions.UserCreate, corepermissions.UserUpdate, corepermissions.UserDelete}
	permissionRepo := persistence.NewPermissionRepository()
	for _, perm := range adminPermissions {
		require.NoError(t, permissionRepo.Save(env.Ctx, perm))
	}
	admin := newUser(user.WithPermissions(adminPermissions),
		user.WithTwoFactorMethod(twofactor.MethodTOTP), user.WithTwoFactorEnabledAt(time.Now()))
	member := newUser()
	require.True(t, admin.Has2FAEnabled())
	require.True(t, admin.Can(corepermissions.UserRead))
	require.False(t, member.Can(corepermissions.UserRead))

	generation := "policy-1"
	const audience = "verification-readonly"
	policy := services.RestrictedBrowserPolicy{
		Audience: audience,
		Lifetime: 15 * time.Minute,
		Generation: func(_ context.Context, tenant uuid.UUID) string {
			require.Equal(t, env.Tenant.ID, tenant)
			return generation
		},
		AllowRead: func(r *http.Request) bool {
			switch r.URL.Path {
			case "/users", "/verify-safe", "/query", "/oauth/google/callback":
				return true
			default:
				return false
			}
		},
	}
	restricted, err := services.NewRestrictedBrowserSessions(browser, policy)
	require.NoError(t, err)
	invalidPolicy := policy
	invalidPolicy.Audience = agentsession.Audience
	_, err = services.NewRestrictedBrowserSessions(browser, invalidPolicy)
	require.Error(t, err)

	var publicCalls int
	env.Container.AppendControllers(restrictedPublicRoutes{calls: &publicCalls}, controllers.NewGraphQLController(
		env.App, itf.GetService[services.UserService](env), itf.GetService[services.UploadService](env),
		auth, browser, itf.GetService[httpconfig.Config](env), itf.GetService[cookies.Config](env),
		appCfg, itf.GetService[uploadsconfig.Config](env),
	))
	rt := &bootstrap.Runtime{App: restrictedRouteApp{env.App}, Pool: env.Pool, Logger: logrus.New()}
	require.NoError(t, rt.SetComposition(nil, env.Container))
	srv, err := server.New(rt, server.WithRestrictedBrowserSessions(restricted))
	require.NoError(t, err)
	handler := srv.Handler()
	request := func(method, path string, cookie *http.Cookie, body string, headers map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req = req.WithContext(itf.ScopeTx(req.Context(), env.Tx))
		if cookie != nil {
			req.AddCookie(cookie)
		}
		for name, value := range headers {
			req.Header.Set(name, value)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}
	create := func(u user.User) *http.Cookie {
		cookie, err := restricted.Create(env.Ctx, audience, u.ID(), generation)
		require.NoError(t, err)
		return cookie
	}
	ordinary := func(audience session.SessionAudience) *http.Cookie {
		token := uuid.NewString()
		require.NoError(t, store.Create(env.Ctx, &session.CreateDTO{
			Token: token, UserID: admin.ID(), TenantID: env.Tenant.ID,
			IP: "127.0.0.1", UserAgent: "test", Audience: audience, Status: session.StatusActive,
		}))
		return &http.Cookie{Name: itf.GetService[cookies.Config](env).SID, Value: token}
	}

	adminCookie, memberCookie := create(admin), create(member)
	require.True(t, adminCookie.HttpOnly && adminCookie.Secure)
	require.WithinDuration(t, time.Now().Add(policy.Lifetime), adminCookie.Expires, time.Second)
	assert.Equal(t, http.StatusNoContent, request(http.MethodGet, "/verify-safe", adminCookie, "", nil).Code)
	assert.Equal(t, http.StatusNoContent, request(http.MethodHead, "/verify-safe", adminCookie, "", nil).Code)
	read := request(http.MethodGet, "/users", adminCookie, "", nil)
	require.Equal(t, http.StatusOK, read.Code, read.Body.String())
	assert.Empty(t, read.Result().Cookies(), "reads must not refresh the cookie")
	assert.Equal(t, http.StatusForbidden, request(http.MethodGet, "/users", memberCookie, "", nil).Code)
	handler = server.NewHTTPServer(rt.App, http.NotFoundHandler(), http.NotFoundHandler()).Handler()
	assert.Equal(t, http.StatusFound, request(http.MethodGet, "/users", adminCookie, "", nil).Code)
	handler = srv.Handler()
	_, err = auth.Authorize(env.Ctx, adminCookie.Value)
	require.ErrorIs(t, err, services.ErrAudienceMismatch)
	before, err := store.GetByToken(env.Ctx, adminCookie.Value)
	require.NoError(t, err)
	require.ErrorIs(t, store.Update(env.Ctx, session.New(before.Token(), before.UserID(), before.TenantID(), before.IP(), before.UserAgent())), session.ErrRestrictedSession)
	_, err = browser.Add(env.Ctx, "", before)
	require.ErrorIs(t, err, session.ErrRestrictedSession)

	ordinaryCookie := ordinary("")
	assert.Equal(t, http.StatusOK, request(http.MethodGet, "/users", ordinaryCookie, "", nil).Code)
	require.Equal(t, http.StatusNoContent, request(http.MethodGet, "/verify-unsafe-get", ordinaryCookie, "", nil).Code)
	methods := []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, "CUSTOM"}
	for _, method := range methods {
		require.Equal(t, http.StatusNoContent, request(method, "/verify-safe", ordinaryCookie, "", nil).Code)
	}
	calls := publicCalls
	for _, method := range methods {
		assert.Equal(t, http.StatusForbidden, request(method, "/verify-safe", adminCookie, "", nil).Code, method)
	}
	assert.Equal(t, http.StatusForbidden, request(http.MethodGet, "/verify-unsafe-get", adminCookie, "", nil).Code)
	assert.Equal(t, http.StatusForbidden, request(http.MethodPatch, "/users", adminCookie, "", nil).Code)
	assert.Equal(t, http.StatusForbidden, request(http.MethodGet, "/oauth/google/callback", adminCookie, "", nil).Code)
	assert.Equal(t, http.StatusForbidden, request(http.MethodGet, "/verify-safe", adminCookie, "", map[string]string{"Connection": "keep-alive, Upgrade", "Upgrade": "websocket"}).Code)
	assert.Equal(t, http.StatusForbidden, request(http.MethodGet, "/verify-safe", adminCookie, "", map[string]string{"X-HTTP-Method-Override": "DELETE"}).Code)
	assert.Equal(t, http.StatusForbidden, request(http.MethodGet, "/verify-safe?_method=DELETE", adminCookie, "", nil).Code)
	assert.Equal(t, http.StatusForbidden, request(http.MethodGet, "/verify-safe", nil, "", map[string]string{"Authorization": "Bearer " + adminCookie.Value}).Code)
	assert.Equal(t, calls, publicCalls)

	jsonHeaders := map[string]string{"Content-Type": "application/json"}
	const loginMutation = `mutation Write($email: String!, $password: String!) { authenticate(email: $email, password: $password) { userId } }`
	graphRequest := func(query string) string {
		body, err := json.Marshal(map[string]any{
			"query": query, "operationName": "Write",
			"variables": map[string]string{"email": member.Email().Value(), "password": password},
		})
		require.NoError(t, err)
		return string(body)
	}
	mutation := graphRequest(loginMutation)
	gql := request(http.MethodPost, "/query", ordinaryCookie, mutation, jsonHeaders)
	require.JSONEq(t, fmt.Sprintf(`{"data":{"authenticate":{"userId":%d}}}`, member.ID()), gql.Body.String())
	require.NotEmpty(t, gql.Result().Cookies())
	for _, body := range []string{mutation,
		graphRequest(`query Read { __typename } ` + loginMutation),
		`[{"query":"{ __typename }"},` + mutation + `]`,
	} {
		res := request(http.MethodPost, "/query", adminCookie, body, jsonHeaders)
		assert.Equal(t, http.StatusForbidden, res.Code)
		assert.Empty(t, res.Result().Cookies())
	}
	assert.Equal(t, http.StatusForbidden, request(http.MethodGet, "/query?query=%7Bhello%7D", adminCookie, "", nil).Code)

	formHeaders := map[string]string{"Content-Type": "application/x-www-form-urlencoded"}
	selection := url.Values{"SessionReference": {services.BrowserSessionReference(ordinaryCookie.Value)}}.Encode()
	assert.Equal(t, http.StatusForbidden, request(http.MethodPost, "/login/session?next=/users", adminCookie, selection, formHeaders).Code)
	selected := request(http.MethodPost, "/login/session?next=/users", ordinaryCookie, selection, formHeaders)
	require.Equal(t, http.StatusSeeOther, selected.Code)
	require.Equal(t, "/users", selected.Header().Get("Location"))

	entries := []map[string]string{{"token": ordinaryCookie.Value}}
	for i := 1; i < services.MaxBrowserSessions; i++ {
		entries = append(entries, map[string]string{"token": uuid.NewString()})
	}
	entries = append(entries, map[string]string{"token": adminCookie.Value})
	state, err := json.Marshal(map[string]any{
		"version": 1, "active": ordinaryCookie.Value, "entries": entries,
	})
	require.NoError(t, err)
	mixedCookie := &http.Cookie{Name: adminCookie.Name, Value: "v1." + base64.RawURLEncoding.EncodeToString(state)}
	assert.Equal(t, http.StatusForbidden, request(http.MethodGet, "/users", mixedCookie, "", nil).Code)
	assert.Equal(t, http.StatusForbidden, request(http.MethodPost, "/login/session?next=/users", mixedCookie, selection, formHeaders).Code)
	ordinarySession, err := store.GetByToken(env.Ctx, ordinaryCookie.Value)
	require.NoError(t, err)
	_, err = browser.Add(env.Ctx, mixedCookie.Value, ordinarySession)
	require.ErrorIs(t, err, session.ErrRestrictedSession)
	switchReq := httptest.NewRequest(http.MethodPost, "/login/session", nil).WithContext(env.Ctx)
	switchReq.AddCookie(mixedCookie)
	_, err = browser.Resolve(nil, switchReq)
	require.ErrorIs(t, err, session.ErrRestrictedSession)
	_, err = browser.Activate(httptest.NewRecorder(), switchReq, services.BrowserSessionReference(ordinaryCookie.Value))
	require.ErrorIs(t, err, session.ErrRestrictedSession)

	signIn := url.Values{"Email": {admin.Email().Value()}, "Password": {password}}.Encode()
	result := request(http.MethodPost, "/login", nil, signIn, formHeaders)
	require.Contains(t, result.Header().Get("Location"), "/login/2fa/")
	var pendingCookie *http.Cookie
	for _, cookie := range result.Result().Cookies() {
		if cookie.Name == adminCookie.Name {
			pendingCookie = cookie
		}
	}
	require.NotNil(t, pendingCookie)
	assert.Equal(t, http.StatusFound, request(http.MethodGet, "/users", pendingCookie, "", map[string]string{"X-Session-Audience": audience}).Code)
	currentAdmin, err := userRepo.GetByID(env.Ctx, admin.ID())
	require.NoError(t, err)
	require.True(t, currentAdmin.Has2FAEnabled())
	after, err := store.GetByToken(env.Ctx, adminCookie.Value)
	require.NoError(t, err)
	assert.Equal(t, before.ExpiresAt(), after.ExpiresAt())
	assert.Equal(t, http.StatusForbidden, request(http.MethodPost, "/login/2fa/verify", adminCookie, "", nil).Code)
	assert.Equal(t, http.StatusFound, request(http.MethodGet, "/users", ordinary(agentsession.Audience), "", nil).Code)
	assert.Equal(t, http.StatusFound, request(http.MethodGet, "/users", ordinary("unregistered"), "", nil).Code)
	assert.Equal(t, http.StatusFound, request(http.MethodGet, "/users", ordinary(audience), "", nil).Code)

	assertInvalidCookie := func(path string, cookie *http.Cookie) {
		t.Helper()
		res := request(http.MethodGet, path, cookie, "", nil)
		require.Equal(t, http.StatusUnauthorized, res.Code)
		expired := res.Result().Cookies()
		require.Len(t, expired, 1)
		assert.Negative(t, expired[0].MaxAge)
		assert.Equal(t, cookie.Name, expired[0].Name)
		assert.Equal(t, cookie.Path, expired[0].Path)
		assert.Equal(t, cookie.Domain, expired[0].Domain)
		assert.Equal(t, cookie.Secure, expired[0].Secure)
		assert.Equal(t, cookie.SameSite, expired[0].SameSite)
	}

	assert.Equal(t, http.StatusSeeOther, request(http.MethodPost, "/logout", memberCookie, "", nil).Code)
	assertInvalidCookie("/verify-safe", memberCookie)
	revoked := create(member)
	require.NoError(t, store.TerminateSession(env.Ctx, revoked.Value))
	assertInvalidCookie("/verify-safe", revoked)

	expired := create(admin)
	tx, err := composables.UseTx(env.Ctx)
	require.NoError(t, err)
	_, err = tx.Exec(env.Ctx, "UPDATE sessions SET expires_at = now() - interval '1 hour' WHERE token = $1 AND tenant_id = $2", session.HashToken(expired.Value), env.Tenant.ID)
	require.NoError(t, err)
	assertInvalidCookie("/verify-safe", expired)

	generation = ""
	assertInvalidCookie("/users", adminCookie)
	_, err = restricted.Create(env.Ctx, audience, admin.ID(), "policy-1")
	require.ErrorIs(t, err, session.ErrRestrictedSession)
	generation = "policy-2"
	_, err = restricted.Create(env.Ctx, audience, admin.ID(), "policy-1")
	require.ErrorIs(t, err, session.ErrRestrictedSession)
	assertInvalidCookie("/users", adminCookie)
	assert.Equal(t, http.StatusOK, request(http.MethodGet, "/users", create(admin), "", nil).Code)
}
