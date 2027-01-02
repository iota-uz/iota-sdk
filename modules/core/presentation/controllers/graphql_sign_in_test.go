package controllers_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/gorilla/websocket"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/iota-uz/iota-sdk/modules/core"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/core/interfaces/graph"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/controllers"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	coretwofactor "github.com/iota-uz/iota-sdk/modules/core/services/twofactor"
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
	"github.com/iota-uz/iota-sdk/pkg/twofactor"
)

const (
	signInPassword = "fixture-example-password"
	signedInRoute  = "/test/signed-in"
)

type signInApp struct{ application.Application }

func (a signInApp) Controllers() []application.Controller {
	var mounted []application.Controller
	for _, controller := range a.Application.Controllers() {
		switch controller.Descriptor().ID {
		case "core.login", "core.graphql", "core.twofactor_verify", "core.onboarding", "test.signed-in", "test.authorization":
			mounted = append(mounted, controller)
		}
	}
	return mounted
}

type signedInRoutes struct{}

func (signedInRoutes) Descriptor() application.ControllerDescriptor {
	return application.Descriptor("test.signed-in", 0)
}

func (signedInRoutes) Register(router *mux.Router) {
	r := router.PathPrefix(signedInRoute).Subrouter()
	r.Use(middleware.Authorize(), middleware.RequireAuthorization())
	r.HandleFunc("", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
}

type policyFunc func(twofactor.AuthAttempt) bool

func (f policyFunc) Requires(_ context.Context, attempt twofactor.AuthAttempt) (bool, error) {
	return f(attempt), nil
}

type signInEnv struct {
	*itf.TestEnvironment
	handler http.Handler
	// pooled is handler without the transaction of the test, for parallel
	// requests. It sees what CommitTx committed.
	pooled http.Handler
	users  user.Repository
}

// newSignInEnv mounts the GraphQL controller the way an application built on
// the SDK does, without passing it any sign-in rules.
func newSignInEnv(t *testing.T, options *controllers.LoginControllerOptions, graphQLOptions ...controllers.GraphQLControllerOption) *signInEnv {
	t.Helper()
	env := itf.Setup(t, itf.WithComponents(core.NewComponent(&core.ModuleOptions{
		PermissionSchema:       defaults.PermissionSchema(),
		LoginControllerOptions: options,
	})))
	users, err := composition.Resolve[user.Repository](env.Container)
	require.NoError(t, err)
	env.Container.AppendControllers(signedInRoutes{}, authorizationRoutes{}, controllers.NewGraphQLController(
		env.App, itf.GetService[services.UserService](env), itf.GetService[services.UploadService](env),
		itf.GetService[services.AuthService](env), itf.GetService[services.BrowserSessionService](env),
		itf.GetService[httpconfig.Config](env), itf.GetService[cookies.Config](env),
		itf.GetService[appconfig.Config](env), itf.GetService[uploadsconfig.Config](env), graphQLOptions...,
	))
	rt := &bootstrap.Runtime{App: signInApp{env.App}, Pool: env.Pool, Logger: logrus.New()}
	require.NoError(t, rt.SetComposition(nil, env.Container))
	srv, err := server.New(rt)
	require.NoError(t, err)
	handler := srv.Handler()
	return &signInEnv{TestEnvironment: env, users: users, pooled: handler, handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(w, r.WithContext(itf.ScopeTx(r.Context(), env.Tx)))
	})}
}

func (e *signInEnv) newUser(t *testing.T, opts ...user.Option) user.User {
	t.Helper()
	u, err := user.New("Sign", "In", internet.MustParseEmail(uuid.NewString()+"@example.com"), user.UILanguage("en"), opts...).SetPassword(signInPassword)
	require.NoError(t, err)
	return e.create(t, u)
}

func (e *signInEnv) newUserWithTemporaryPassword(t *testing.T) user.User {
	t.Helper()
	u, err := user.New("Sign", "In", internet.MustParseEmail(uuid.NewString()+"@example.com"), user.UILanguage("en")).
		IssueTemporaryPassword(signInPassword, time.Now().Add(time.Hour))
	require.NoError(t, err)
	return e.create(t, u)
}

func (e *signInEnv) newUserWithExhaustedPassword(t *testing.T) user.User {
	t.Helper()
	u := e.newUserWithTemporaryPassword(t)
	for range user.MaxTemporaryPasswordAttempts {
		_, err := itf.GetService[services.AuthService](e.TestEnvironment).VerifyPassword(e.Ctx, u.Email().Value(), "wrong")
		require.ErrorIs(t, err, composables.ErrInvalidPassword)
	}
	return u
}

func (e *signInEnv) create(t *testing.T, u user.User) user.User {
	t.Helper()
	created, err := e.users.Create(e.Ctx, u)
	require.NoError(t, err)
	return created
}

func (e *signInEnv) sessionStatuses(t *testing.T, u user.User) []session.SessionStatus {
	t.Helper()
	sessions, err := itf.GetService[services.SessionService](e.TestEnvironment).GetByUserID(e.Ctx, u.ID())
	require.NoError(t, err)
	statuses := make([]session.SessionStatus, 0, len(sessions))
	for _, sess := range sessions {
		statuses = append(statuses, sess.Status())
	}
	return statuses
}

type signInResponse struct {
	Data map[string]*struct {
		Token string `json:"token"`
	} `json:"data"`
	Errors []struct {
		Message    string         `json:"message"`
		Extensions map[string]any `json:"extensions"`
	} `json:"errors"`
	cookies []*http.Cookie
	raw     string
}

func (r signInResponse) code() any {
	if len(r.Errors) == 0 {
		return nil
	}
	return r.Errors[0].Extensions["code"]
}

func signInMutation(email, password string, aliases ...string) string {
	if len(aliases) == 0 {
		aliases = []string{"authenticate"}
	}
	var fields strings.Builder
	for _, alias := range aliases {
		fmt.Fprintf(&fields, "%s: authenticate(email: %q, password: %q) { token } ", alias, email, password)
	}
	return "mutation { " + fields.String() + "}"
}

func (e *signInEnv) query(t *testing.T, ip, query string) signInResponse {
	t.Helper()
	body, err := json.Marshal(map[string]string{"query": query})
	require.NoError(t, err)
	r := httptest.NewRequest(http.MethodPost, "/query", strings.NewReader(string(body)))
	r.Header.Set("Content-Type", "application/json")
	r.RemoteAddr = net.JoinHostPort(ip, "1234")
	w := httptest.NewRecorder()
	e.handler.ServeHTTP(w, r)
	response := signInResponse{cookies: w.Result().Cookies(), raw: w.Body.String()}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response), response.raw)
	return response
}

func (e *signInEnv) login(email, password, ip string) *httptest.ResponseRecorder {
	form := url.Values{"Email": {email}, "Password": {password}}
	r := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.RemoteAddr = net.JoinHostPort(ip, "1234")
	w := httptest.NewRecorder()
	e.handler.ServeHTTP(w, r)
	return w
}

func (e *signInEnv) open(path string, edit func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	edit(r)
	w := httptest.NewRecorder()
	e.handler.ServeHTTP(w, r)
	return w
}

func withCookies(jar []*http.Cookie) func(*http.Request) {
	return func(r *http.Request) {
		for _, cookie := range jar {
			r.AddCookie(cookie)
		}
	}
}

// Falsely green if the signed-in route refused everyone or the mutation failed
// for every account: the plain user opens the route with the same requests.
func TestGraphQLAuthenticate_AppliesWebLoginRules(t *testing.T) {
	refused := map[string]bool{}
	e := newSignInEnv(t, &controllers.LoginControllerOptions{
		LoginAccessCheck: func(_ context.Context, u user.User) error {
			if refused[u.Email().Value()] {
				return errors.New("This account has no access here.")
			}
			return nil
		},
	})
	plain := e.newUser(t)

	t.Run("a user without a second factor gets a working session", func(t *testing.T) {
		response := e.query(t, "192.0.2.1", signInMutation(plain.Email().Value(), signInPassword))
		require.Empty(t, response.Errors, response.raw)
		require.NotNil(t, response.Data["authenticate"])
		token := response.Data["authenticate"].Token
		require.NotEmpty(t, token)
		require.NotEmpty(t, response.cookies)
		assert.Equal(t, http.StatusNoContent, e.open(signedInRoute, func(r *http.Request) { r.Header.Set("Authorization", token) }).Code)
		assert.Equal(t, http.StatusNoContent, e.open(signedInRoute, withCookies(response.cookies)).Code)
		assert.Equal(t, []session.SessionStatus{session.StatusActive}, e.sessionStatuses(t, plain))
	})

	requirePending := func(t *testing.T, u user.User, response signInResponse, code, redirectPrefix string, status session.SessionStatus) {
		t.Helper()
		require.Equal(t, code, response.code(), response.raw)
		assert.NotEmpty(t, response.Errors[0].Message)
		redirect, _ := response.Errors[0].Extensions["redirectUrl"].(string)
		require.True(t, strings.HasPrefix(redirect, redirectPrefix), redirect)
		assert.NotContains(t, response.raw, `"token"`)
		require.Equal(t, []session.SessionStatus{status}, e.sessionStatuses(t, u))
		require.NotEmpty(t, response.cookies)
		assert.NotEqual(t, http.StatusNoContent, e.open(signedInRoute, withCookies(response.cookies)).Code)
		// The browser continues where the error points to.
		next := e.open(redirect, withCookies(response.cookies))
		assert.NotContains(t, []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound}, next.Code, next.Body.String())
		assert.NotContains(t, next.Header().Get("Location"), "/login?")
	}

	t.Run("a user with a second factor must confirm it", func(t *testing.T) {
		u := e.newUser(t, user.WithTwoFactorMethod(twofactor.MethodTOTP), user.WithTwoFactorEnabledAt(time.Now()))
		response := e.query(t, "192.0.2.2", signInMutation(u.Email().Value(), signInPassword))
		requirePending(t, u, response, graph.SignInCodeTwoFactorRequired, "/login/2fa/verify?", session.StatusPending2FA)
	})

	t.Run("a policy set after composition requires a second factor", func(t *testing.T) {
		flow := itf.GetService[services.AuthFlowService](e.TestEnvironment)
		flow.SetTwoFactorPolicy(policyFunc(func(attempt twofactor.AuthAttempt) bool {
			return attempt.Method == twofactor.AuthMethodPassword
		}))
		defer flow.SetTwoFactorPolicy(nil)
		flow.SetEnrollmentMethods(coretwofactor.EnrollmentMethods{twofactor.MethodTOTP})
		u := e.newUser(t)
		response := e.query(t, "192.0.2.3", signInMutation(u.Email().Value(), signInPassword))
		require.Equal(t, graph.SignInCodeTwoFactorRequired, response.code(), response.raw)
		assert.Contains(t, response.Errors[0].Extensions["redirectUrl"], "/login/2fa/setup?")
		assert.Equal(t, []session.SessionStatus{session.StatusPending2FA}, e.sessionStatuses(t, u))
		assert.NotEqual(t, http.StatusNoContent, e.open(signedInRoute, withCookies(response.cookies)).Code)
	})

	t.Run("a temporary password opens onboarding only", func(t *testing.T) {
		u := e.newUserWithTemporaryPassword(t)
		response := e.query(t, "192.0.2.4", signInMutation(u.Email().Value(), signInPassword))
		requirePending(t, u, response, graph.SignInCodeOnboardingRequired, services.OnboardingPath, session.StatusPendingOnboarding)
	})

	t.Run("the login access check refuses without a session", func(t *testing.T) {
		u := e.newUser(t)
		refused[u.Email().Value()] = true
		response := e.query(t, "192.0.2.5", signInMutation(u.Email().Value(), signInPassword))
		require.Equal(t, graph.SignInCodeRefused, response.code(), response.raw)
		assert.Equal(t, "This account has no access here.", response.Errors[0].Message)
		assert.Empty(t, response.cookies)
		assert.Empty(t, e.sessionStatuses(t, u))
	})

	t.Run("a blocked user gets no session", func(t *testing.T) {
		u := e.newUser(t)
		login := e.login(u.Email().Value(), signInPassword, "192.0.2.6")
		require.Equal(t, "/", login.Header().Get("Location"))
		require.Equal(t, []session.SessionStatus{session.StatusActive}, e.sessionStatuses(t, u))

		u = e.newUser(t)
		require.NoError(t, e.users.Update(e.Ctx, u.Block("test", plain.ID(), plain.TenantID())))
		login = e.login(u.Email().Value(), signInPassword, "192.0.2.6")
		assert.Equal(t, http.StatusFound, login.Code)
		assert.Contains(t, login.Header().Get("Location"), "/login")
		assert.Empty(t, e.sessionStatuses(t, u))

		response := e.query(t, "192.0.2.6", signInMutation(u.Email().Value(), signInPassword))
		require.Equal(t, graph.SignInCodeRefused, response.code(), response.raw)
		assert.Empty(t, e.sessionStatuses(t, u))
	})

	exhausted := e.newUserWithExhaustedPassword(t)
	oldHash, err := bcrypt.GenerateFromPassword([]byte(signInPassword), user.PasswordHashCost-2)
	require.NoError(t, err)
	withHash := func(hash string, opts ...user.Option) string {
		u := user.New("Older", "Hash", internet.MustParseEmail(uuid.NewString()+"@example.com"), user.UILanguage("en"), opts...)
		return e.create(t, u.SetPasswordUnsafe(hash)).Email().Value()
	}
	t.Run("every wrong sign-in takes as long as a wrong password", func(t *testing.T) {
		auth := itf.GetService[services.AuthService](e.TestEnvironment)
		fastest := func(email string) time.Duration {
			best := time.Hour
			for range 3 {
				started := time.Now()
				_, err := auth.VerifyPassword(e.Ctx, email, "wrong")
				require.Error(t, err)
				best = min(best, time.Since(started))
			}
			return best
		}
		wrong := fastest(plain.Email().Value())
		for name, email := range map[string]string{
			"unknown email": uuid.NewString() + "@example.com", "exhausted password": exhausted.Email().Value(),
			"older hash": withHash(string(oldHash)), "not a hash": withHash("!"),
			"temporary password with an older hash": withHash(string(oldHash), user.WithPasswordExpiresAt(time.Now().Add(time.Hour))),
		} {
			assert.Greater(t, fastest(email), wrong/2, name)
		}
	})

	t.Run("an unknown email and a wrong password look the same", func(t *testing.T) {
		unknown := e.query(t, "192.0.2.7", signInMutation(uuid.NewString()+"@example.com", "wrong"))
		require.Equal(t, graph.SignInCodeInvalidCredentials, unknown.code(), unknown.raw)
		for _, email := range []string{plain.Email().Value(), exhausted.Email().Value()} {
			wrong := e.query(t, "192.0.2.7", signInMutation(email, "wrong"))
			assert.Equal(t, unknown.raw, wrong.raw)
			assert.Empty(t, wrong.cookies)
		}
	})
}

// An application may fill in the options it gave the component after the
// container is built, when its check needs a service from it. Falsely green if
// every sign-in failed: the same user signs in before the check is set.
func TestSignIn_AccessCheckSetAfterComposition(t *testing.T) {
	options := &controllers.LoginControllerOptions{}
	e := newSignInEnv(t, options)
	u := e.newUser(t)
	email := u.Email().Value()
	require.Empty(t, e.query(t, "192.0.2.30", signInMutation(email, signInPassword)).Errors)
	require.Equal(t, "/", e.login(email, signInPassword, "192.0.2.30").Header().Get("Location"))
	before := len(e.sessionStatuses(t, u))

	options.LoginAccessCheck = func(context.Context, user.User) error { return errors.New("No access.") }
	assert.Equal(t, graph.SignInCodeRefused, e.query(t, "192.0.2.30", signInMutation(email, signInPassword)).code())
	assert.Contains(t, e.login(email, signInPassword, "192.0.2.30").Header().Get("Location"), "/login")
	assert.Len(t, e.sessionStatuses(t, u), before)
}

// Falsely green if the limit refused every attempt: the tenth one still signs in.
func TestGraphQLAuthenticate_AttemptLimit(t *testing.T) {
	e := newSignInEnv(t, nil)
	u := e.newUser(t)
	email := u.Email().Value()

	t.Run("every attempt of one operation counts", func(t *testing.T) {
		for range 9 {
			response := e.query(t, "192.0.2.10", signInMutation(email, "wrong"))
			require.Equal(t, graph.SignInCodeInvalidCredentials, response.code(), response.raw)
		}
		require.Empty(t, e.query(t, "192.0.2.10", signInMutation(email, signInPassword)).Errors)
		require.Equal(t, graph.SignInCodeRateLimited, e.query(t, "192.0.2.10", signInMutation(email, signInPassword)).code())

		var aliases []string
		for i := range 11 {
			aliases = append(aliases, fmt.Sprintf("a%d", i))
		}
		batch := e.query(t, "192.0.2.11", signInMutation(email, "wrong", aliases...))
		require.Len(t, batch.Errors, 11, batch.raw)
		for _, attempt := range batch.Errors[:10] {
			assert.Equal(t, graph.SignInCodeInvalidCredentials, attempt.Extensions["code"])
		}
		assert.Equal(t, graph.SignInCodeRateLimited, batch.Errors[10].Extensions["code"])
	})

	t.Run("the web login shares the budget", func(t *testing.T) {
		login := func() int { return e.login(email, "wrong", "192.0.2.12").Code }
		for range 10 {
			require.Equal(t, http.StatusFound, login())
		}
		require.Equal(t, http.StatusTooManyRequests, login())
		assert.Equal(t, graph.SignInCodeRateLimited, e.query(t, "192.0.2.12", signInMutation(email, signInPassword)).code())
		assert.Empty(t, e.query(t, "192.0.2.13", signInMutation(email, signInPassword)).Errors)
	})
}

// The limit reads the address from the context, as a middleware of the login
// route can. Falsely green if it let everyone through: the third attempt of
// each client is refused.
func TestGraphQLAuthenticate_AttemptLimitSeesTheOperationContext(t *testing.T) {
	var mu sync.Mutex
	attempts := map[string]int{}
	e := newSignInEnv(t, &controllers.LoginControllerOptions{PasswordAttemptLimit: func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip, _ := composables.UseIP(r.Context())
			mu.Lock()
			attempts[ip]++
			allowed := attempts[ip] <= 2
			mu.Unlock()
			if !allowed {
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			next.ServeHTTP(w, r)
		})
	}})
	email := e.newUser(t).Email().Value()
	for _, ip := range []string{"192.0.2.40", "192.0.2.41", "192.0.2.42"} {
		for range 2 {
			response := e.query(t, ip, signInMutation(email, signInPassword))
			assert.Empty(t, response.Errors, response.raw)
		}
		assert.Equal(t, graph.SignInCodeRateLimited, e.query(t, ip, signInMutation(email, signInPassword)).code())
	}
}

type signInSocket struct{ *websocket.Conn }

func dialSignIn(t *testing.T, handler http.Handler, header http.Header) signInSocket {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	dialer := websocket.Dialer{Subprotocols: []string{"graphql-transport-ws"}, HandshakeTimeout: 5 * time.Second}
	conn, res, err := dialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/query", header)
	require.NoError(t, err)
	t.Cleanup(func() { _ = res.Body.Close(); _ = conn.Close() })
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(20*time.Second)))
	require.NoError(t, conn.WriteJSON(map[string]any{"type": "connection_init"}))
	return signInSocket{conn}
}

// signIn starts every attempt before it reads the first answer and returns the
// answers by id.
func (s signInSocket) signIn(t *testing.T, email string, passwords map[string]string) map[string]string {
	t.Helper()
	for id, password := range passwords {
		require.NoError(t, s.WriteJSON(map[string]any{
			"id": id, "type": "subscribe",
			"payload": map[string]any{"query": signInMutation(email, password)},
		}))
	}
	answers := map[string]string{}
	for open := len(passwords); open > 0; {
		var message struct {
			ID      string
			Type    string
			Payload json.RawMessage
		}
		require.NoError(t, s.ReadJSON(&message))
		if message.ID == "" {
			continue
		}
		answers[message.ID] += string(message.Payload)
		if message.Type == "complete" || message.Type == "error" {
			open--
		}
	}
	return answers
}

// A WebSocket connection is one HTTP request with many operations.
func TestGraphQLAuthenticate_WebSocketFollowsTheSameRules(t *testing.T) {
	e := newSignInEnv(t, nil)
	u := e.newUser(t, user.WithTwoFactorMethod(twofactor.MethodTOTP), user.WithTwoFactorEnabledAt(time.Now()))
	socket := dialSignIn(t, e.handler, http.Header{"X-Real-IP": {"192.0.2.20"}})
	attempt := func(id, password string) string {
		return socket.signIn(t, u.Email().Value(), map[string]string{id: password})[id]
	}
	for i := range 9 {
		require.Contains(t, attempt(fmt.Sprintf("wrong-%d", i), "wrong"), graph.SignInCodeInvalidCredentials)
	}
	pending := attempt("pending", signInPassword)
	require.Contains(t, pending, graph.SignInCodeTwoFactorRequired)
	assert.NotContains(t, pending, `"token"`)
	assert.Equal(t, []session.SessionStatus{session.StatusPending2FA}, e.sessionStatuses(t, u))
	assert.Contains(t, attempt("limited", signInPassword), graph.SignInCodeRateLimited)
}

// Run with -race: the operations of one connection share its HTTP request.
// Falsely green if the handshake did not carry the cookie: over HTTP the same
// cookie gets its session replaced.
func TestGraphQLAuthenticate_WebSocketLeavesTheBrowserSessionAlone(t *testing.T) {
	e := newSignInEnv(t, nil)
	u := e.newUser(t)
	e.CommitTx(t)
	email := u.Email().Value()
	browser := e.login(email, signInPassword, "192.0.2.21").Result().Cookies()
	require.Equal(t, http.StatusNoContent, e.open(signedInRoute, withCookies(browser)).Code)
	e.CommitTx(t)

	handshake := &http.Request{Header: http.Header{"X-Real-Ip": {"192.0.2.22"}}}
	withCookies(browser)(handshake)
	passwords := map[string]string{}
	for i := range 8 {
		passwords[fmt.Sprintf("parallel-%d", i)] = signInPassword
	}
	for id, answer := range dialSignIn(t, e.pooled, handshake.Header).signIn(t, email, passwords) {
		assert.Contains(t, answer, `"token"`, id)
	}
	assert.Len(t, e.sessionStatuses(t, u), 1+len(passwords))
	assert.Equal(t, http.StatusNoContent, e.open(signedInRoute, withCookies(browser)).Code)

	r := httptest.NewRequest(http.MethodPost, "/query", strings.NewReader(fmt.Sprintf(`{"query":%q}`, signInMutation(email, signInPassword))))
	r.Header = handshake.Header.Clone()
	r.Header.Set("Content-Type", "application/json")
	e.handler.ServeHTTP(httptest.NewRecorder(), r)
	assert.NotEqual(t, http.StatusNoContent, e.open(signedInRoute, withCookies(browser)).Code)
}

// The mutation signs in without an audience, whoever asks; a sign-in with an
// audience keeps it through the rules of the flow.
func TestGraphQLAuthenticate_AgreesWithSessionAudiences(t *testing.T) {
	e := newSignInEnv(t, nil)
	auth := itf.GetService[services.AuthService](e.TestEnvironment)
	flow := itf.GetService[services.AuthFlowService](e.TestEnvironment)
	open := func(path, token string) int {
		return e.open(path, func(r *http.Request) { r.Header.Set("Authorization", token) }).Code
	}
	customerSignIn := func(t *testing.T, u user.User) session.Session {
		t.Helper()
		_, sess, err := auth.AuthenticateWithAudience(e.Ctx, u.Email().Value(), signInPassword, customerAudience)
		require.NoError(t, err)
		result, err := flow.FinalizeAuthentication(e.Ctx, &services.AuthenticationResult{
			User: u, Session: sess, Method: twofactor.AuthMethodPassword,
		}, services.FinalizeAuthenticationOptions{WithoutCookie: true})
		require.NoError(t, err)
		assert.Equal(t, customerAudience, result.Session.Audience())
		return result.Session
	}

	t.Run("the mutation with a session of an audience in the header", func(t *testing.T) {
		u := e.newUser(t)
		customer := customerSignIn(t, u).Token()
		r := httptest.NewRequest(http.MethodPost, "/query", strings.NewReader(fmt.Sprintf(`{"query":%q}`, signInMutation(u.Email().Value(), signInPassword))))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", customer)
		w := httptest.NewRecorder()
		e.handler.ServeHTTP(w, r)
		var response signInResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response), w.Body.String())
		require.Empty(t, response.Errors, w.Body.String())
		token := response.Data["authenticate"].Token

		sess, err := auth.Authorize(e.Ctx, token)
		require.NoError(t, err)
		assert.Empty(t, sess.Audience())
		assert.Equal(t, http.StatusNoContent, open("/test/authorize", token))
		_, err = auth.AuthorizeWithAudience(e.Ctx, token, customerAudience)
		require.ErrorIs(t, err, services.ErrAudienceMismatch)

		assert.Equal(t, http.StatusUnauthorized, open("/test/authorize", customer))
		assert.Equal(t, http.StatusNoContent, open("/test/authorize-audience", customer))
	})

	t.Run("a second factor leaves the audience in place", func(t *testing.T) {
		u := e.newUser(t, user.WithTwoFactorMethod(twofactor.MethodTOTP), user.WithTwoFactorEnabledAt(time.Now()))
		sess := customerSignIn(t, u)
		require.True(t, sess.IsPending())
		for path, code := range map[string]int{
			"/test/authorize":            http.StatusUnauthorized,
			"/test/authorize-audience":   http.StatusUnauthorized,
			"/test/any-session":          http.StatusUnauthorized,
			"/login/2fa/verify":          http.StatusUnauthorized,
			"/test/any-session-audience": http.StatusNoContent,
		} {
			assert.Equal(t, code, open(path, sess.Token()), path)
		}
	})

	t.Run("a temporary password opens no session with an audience", func(t *testing.T) {
		u := e.newUserWithTemporaryPassword(t)
		_, _, err := auth.AuthenticateWithAudience(e.Ctx, u.Email().Value(), signInPassword, customerAudience)
		require.ErrorIs(t, err, services.ErrOnboardingRequired)
		assert.Empty(t, e.sessionStatuses(t, u))
	})
}

// Without a cookie to write, a restricted browser session still cannot sign
// another user in.
func TestAuthFlow_WithoutCookieKeepsTheRestrictedSession(t *testing.T) {
	e := newSignInEnv(t, nil)
	flow := itf.GetService[services.AuthFlowService](e.TestEnvironment)
	finalize := func(cookieValue string) (*services.FinalizeAuthenticationResult, error) {
		return flow.FinalizeAuthenticatedUser(e.Ctx, e.newUser(t), twofactor.AuthMethodPassword, services.FinalizeAuthenticationOptions{
			SessionCookieValue: cookieValue, WithoutCookie: true,
		})
	}
	result, err := finalize("")
	require.NoError(t, err)
	assert.Nil(t, result.Cookie)
	assert.True(t, result.Session.IsActive())
	_, err = finalize(session.RestrictedTokenPrefix + "token")
	require.ErrorIs(t, err, session.ErrRestrictedSession)
}

func TestGraphQLAuthenticate_RefusesWithoutSignInRules(t *testing.T) {
	e := newSignInEnv(t, nil, controllers.WithResolverOptions(graph.WithSignIn(graph.SignIn{})))
	u := e.newUser(t)
	response := e.query(t, "192.0.2.30", signInMutation(u.Email().Value(), signInPassword))
	require.Equal(t, graph.SignInCodeUnavailable, response.code(), response.raw)
	assert.Empty(t, e.sessionStatuses(t, u))
}
