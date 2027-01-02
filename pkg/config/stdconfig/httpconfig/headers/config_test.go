package headers_test

import (
	"slices"
	"testing"

	"github.com/iota-uz/iota-sdk/pkg/config"
	"github.com/iota-uz/iota-sdk/pkg/config/providers/static"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/headers"
)

func buildSource(t *testing.T, values map[string]any) config.Source {
	t.Helper()
	src, err := config.Build(static.New(values))
	if err != nil {
		t.Fatalf("config.Build: %v", err)
	}
	return src
}

func TestDefaults_Headers(t *testing.T) {
	t.Parallel()

	r := config.NewRegistry(buildSource(t, nil))
	cfg, err := config.Register[headers.Config](r)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}

	if cfg.RequestID != "X-Request-ID" {
		t.Errorf("RequestID default: got %q, want \"X-Request-ID\"", cfg.RequestID)
	}
	if cfg.RealIP != "X-Real-IP" {
		t.Errorf("RealIP default: got %q, want \"X-Real-IP\"", cfg.RealIP)
	}
}

func TestRoundTrip_Headers(t *testing.T) {
	t.Parallel()

	r := config.NewRegistry(buildSource(t, map[string]any{
		"http.headers.requestid": "X-Custom-Request-ID",
		"http.headers.realip":    "X-Forwarded-For",
	}))
	cfg, err := config.Register[headers.Config](r)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}

	if cfg.RequestID != "X-Custom-Request-ID" {
		t.Errorf("RequestID: got %q", cfg.RequestID)
	}
	if cfg.RealIP != "X-Forwarded-For" {
		t.Errorf("RealIP: got %q", cfg.RealIP)
	}
}

func TestTrustedProxies(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		values map[string]any
		want   []string
	}{
		"unset":      {nil, nil},
		"env string": {map[string]any{"http.trusted.proxies": "10.1.0.0/16, 203.0.113.7"}, []string{"10.1.0.0/16, 203.0.113.7"}},
		"list":       {map[string]any{"http.trusted.proxies": []string{"10.1.0.0/16", "::1"}}, []string{"10.1.0.0/16", "::1"}},
		"none":       {map[string]any{"http.trusted.proxies": "none"}, []string{"none"}},
		"no alias":   {map[string]any{"http.headers.trustedproxies": "10.1.0.0/16"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cfg, err := config.Register[headers.Config](config.NewRegistry(buildSource(t, tc.values)))
			if err != nil {
				t.Fatalf("Register: %v", err)
			}
			if !slices.Equal(cfg.TrustedProxies, tc.want) {
				t.Errorf("TrustedProxies: got %q, want %q", cfg.TrustedProxies, tc.want)
			}
		})
	}

	for _, value := range []string{"10.1.0.0/99", "proxy.internal", "10.1.0.0/16,oops", "none,10.1.0.0/16", ","} {
		if _, err := config.Register[headers.Config](config.NewRegistry(buildSource(t, map[string]any{"http.trusted.proxies": value}))); err == nil {
			t.Errorf("http.trusted.proxies=%q: expected a registration error", value)
		}
	}
}
