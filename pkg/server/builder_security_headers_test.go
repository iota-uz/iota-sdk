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
	"github.com/iota-uz/iota-sdk/pkg/server"
)

func newTestRuntime(t *testing.T) *bootstrap.Runtime {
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
	src, err := config.Build(static.New(map[string]any{}))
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
