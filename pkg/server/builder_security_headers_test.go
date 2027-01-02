package server_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/iota-uz/go-i18n/v2/i18n"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/language"

	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/bootstrap"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/iota-uz/iota-sdk/pkg/config"
	"github.com/iota-uz/iota-sdk/pkg/config/providers/static"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	"github.com/iota-uz/iota-sdk/pkg/server"
)

func newTestRuntime(t *testing.T) *bootstrap.Runtime {
	t.Helper()
	return newConfiguredTestRuntime(t, nil)
}

func newConfiguredTestRuntime(t *testing.T, values map[string]any) *bootstrap.Runtime {
	t.Helper()
	logger := logrus.New()
	logger.SetOutput(&discard{})
	app, err := application.New(&application.ApplicationOptions{
		Logger:             logger,
		Bundle:             i18n.NewBundle(language.English),
		SupportedLanguages: []string{"en"},
		DefaultLanguage:    "en",
	})
	require.NoError(t, err)
	src, err := config.Build(static.New(values))
	require.NoError(t, err)
	engine := composition.NewEngine()
	container, err := engine.Compile(composition.NewBuildContext(app, src))
	require.NoError(t, err)
	rt := &bootstrap.Runtime{App: app, Logger: logger}
	require.NoError(t, rt.SetComposition(engine, container))
	return rt
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }

func TestNew_MountsSecurityHeadersByDefault(t *testing.T) {
	srv, err := server.New(newTestRuntime(t))
	require.NoError(t, err)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/no-such-page", nil))
	assert.Equal(t, "SAMEORIGIN", rec.Header().Get("X-Frame-Options"))
	assert.Equal(t, "nosniff", rec.Header().Get("X-Content-Type-Options"))
	assert.Contains(t, rec.Header().Get("Content-Security-Policy"), "frame-ancestors 'self'")
	assert.NotEmpty(t, rec.Header().Get("Content-Security-Policy-Report-Only"), "report-only is the default mode")
}

func TestNew_WithoutSecurityHeadersRemovesThem(t *testing.T) {
	srv, err := server.New(newTestRuntime(t), server.WithoutSecurityHeaders())
	require.NoError(t, err)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/no-such-page", nil))
	assert.Empty(t, rec.Header().Get("X-Frame-Options"))
	assert.Empty(t, rec.Header().Get("Content-Security-Policy"))
	assert.Empty(t, rec.Header().Get("Content-Security-Policy-Report-Only"))
}

func TestNew_AllowsConfiguredFrameOrigin(t *testing.T) {
	srv, err := server.New(newTestRuntime(t), server.WithSecurityHeaders(middleware.CSPOptions{
		ExtraFrameOrigins: []string{"https://preview.example.test/embed"},
	}))
	require.NoError(t, err)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/no-such-page", nil))
	assert.Contains(t, rec.Header().Get("Content-Security-Policy-Report-Only"),
		"frame-src 'self' https://preview.example.test;")
}

type testSessionGuard struct {
	calls int
}

func (g *testSessionGuard) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.calls++
		if _, err := r.Cookie("sid"); err == nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func TestNew_RateLimitsBeforeRestrictedSessionGuard(t *testing.T) {
	guard := &testSessionGuard{}
	srv, err := server.New(newTestRuntime(t),
		server.WithRestrictedBrowserSessions(guard),
		server.WithRateLimit(server.RateLimitOptions{Enabled: true, GlobalRPS: 2}),
	)
	require.NoError(t, err)
	handler := srv.Handler()

	// The ordinary request reaches the router and uses one allowance.
	// The rejected cookie uses the other before dispatch. Changing source
	// ports must not create a new allowance.
	for i, tc := range []struct {
		addr string
		code int
	}{
		{"192.0.2.1:1001", http.StatusNotFound},
		{"192.0.2.1:1002", http.StatusUnauthorized},
		{"192.0.2.1:1003", http.StatusTooManyRequests},
	} {
		req := httptest.NewRequest(http.MethodGet, "/no-such-page", nil)
		req.RemoteAddr = tc.addr
		req.Header.Set("X-Real-IP", tc.addr)
		if i > 0 {
			req.AddCookie(&http.Cookie{Name: "sid", Value: "restricted.stale"})
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		require.Equal(t, tc.code, rec.Code)
	}
	assert.Equal(t, 2, guard.calls)
}
