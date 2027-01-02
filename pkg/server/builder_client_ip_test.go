package server_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/iota-uz/go-i18n/v2/i18n"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/language"

	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/iota-uz/iota-sdk/pkg/config"
	"github.com/iota-uz/iota-sdk/pkg/config/providers/static"
	"github.com/iota-uz/iota-sdk/pkg/server"
)

func TestNew_GlobalRateLimitKeysByClientAddress(t *testing.T) {
	const limit = 3
	direct := func(i int) (string, string) {
		return fmt.Sprintf("198.51.100.1:%d", 1000+i), fmt.Sprintf("203.0.113.%d", i)
	}
	proxied := func(peer string) func(int) (string, string) {
		return func(i int) (string, string) {
			return fmt.Sprintf("%s:%d", peer, 1000+i), fmt.Sprintf("203.0.113.%d", i)
		}
	}

	ipv6 := func(network string) func(int) (string, string) {
		return func(i int) (string, string) { return fmt.Sprintf("["+network+"]:1", i+1), "" }
	}

	for _, tc := range []struct {
		name    string
		config  map[string]any
		request func(int) (peer, realIP string)
		limited bool
	}{
		{"public peer rotating port and header", nil, direct, true},
		{"IPv6 peer rotating inside its /64", nil, ipv6("2001:db8:1:2::%x"), true},
		{"IPv6 peers in separate /64 networks", nil, ipv6("2001:db8:1:%x::1"), false},
		{"clients behind a private proxy", nil, proxied("100.64.0.3"), false},
		{"clients behind a listed proxy", map[string]any{"http.trusted.proxies": "198.51.100.7"}, proxied("198.51.100.7"), false},
		{"private peer with none trusted", map[string]any{"http.trusted.proxies": "none"}, proxied("10.0.0.1"), true},
	} {
		for _, guarded := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/restricted sessions %t", tc.name, guarded), func(t *testing.T) {
				opts := []server.Option{server.WithRateLimit(server.RateLimitOptions{Enabled: true, GlobalRPS: limit})}
				if guarded {
					opts = append(opts, server.WithRestrictedBrowserSessions(&testSessionGuard{}))
				}
				srv, err := server.New(newConfiguredTestRuntime(t, tc.config), opts...)
				require.NoError(t, err)
				handler := srv.Handler()

				// The window is one second: three times the limit trips it even
				// when a window boundary falls inside the loop.
				refused := 0
				for i := range 3 * limit {
					peer, realIP := tc.request(i)
					req := httptest.NewRequest(http.MethodGet, "/no-such-page", nil)
					req.RemoteAddr = peer
					req.Header.Set("X-Real-IP", realIP)
					rec := httptest.NewRecorder()
					handler.ServeHTTP(rec, req)
					if rec.Code == http.StatusTooManyRequests {
						refused++
					}
				}
				assert.Equal(t, tc.limited, refused > 0, "%d refused", refused)
			})
		}
	}
}

func TestCompile_RejectsInvalidTrustedProxies(t *testing.T) {
	logger := logrus.New()
	logger.SetOutput(&discard{})
	app, err := application.New(&application.ApplicationOptions{
		Logger: logger, Bundle: i18n.NewBundle(language.English), SupportedLanguages: []string{"en"}, DefaultLanguage: "en",
	})
	require.NoError(t, err)
	src, err := config.Build(static.New(map[string]any{"http.trusted.proxies": "10.0.0.0/8,oops"}))
	require.NoError(t, err)

	_, err = composition.NewEngine().Compile(composition.NewBuildContext(app, src))
	require.ErrorContains(t, err, "http.trusted.proxies")
}
