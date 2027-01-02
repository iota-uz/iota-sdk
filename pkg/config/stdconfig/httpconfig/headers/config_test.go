package headers_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/iota-uz/iota-sdk/pkg/config"
	"github.com/iota-uz/iota-sdk/pkg/config/providers/env"
	"github.com/iota-uz/iota-sdk/pkg/config/providers/static"
	"github.com/iota-uz/iota-sdk/pkg/config/providers/yamlfile"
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
		"unset":        {nil, nil},
		"env string":   {map[string]any{"http.trusted.proxies": "10.1.0.0/16, 203.0.113.7"}, []string{"10.1.0.0/16, 203.0.113.7"}},
		"list":         {map[string]any{"http.trusted.proxies": []string{"10.1.0.0/16", "::1"}}, []string{"10.1.0.0/16", "::1"}},
		"none":         {map[string]any{"http.trusted.proxies": "none"}, []string{"none"}},
		"blank string": {map[string]any{"http.trusted.proxies": " "}, nil},
		"yaml null":    {map[string]any{"http.trusted.proxies": nil}, nil},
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

func TestTrustedProxies_RejectsEmptyListMappingAndMisspelledKeys(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		key   string
		value any
		want  string
	}{
		{"http.trusted.proxies", []string{}, `use "none"`},
		{"http.trusted.proxies", []any{}, `use "none"`},
		{"http.headers.trustedproxies", "10.1.0.0/16", "HTTP_TRUSTED_PROXIES"},
		{"http.headers.trusted.proxies", "10.1.0.0/16", "HTTP_TRUSTED_PROXIES"},
		{"http.trustedproxies", "10.1.0.0/16", "HTTP_TRUSTED_PROXIES"},
	} {
		_, err := config.Register[headers.Config](config.NewRegistry(buildSource(t, map[string]any{tc.key: tc.value})))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s=%v: got error %v, want one that contains %q", tc.key, tc.value, err, tc.want)
		}
	}
}

func TestTrustedProxies_Providers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	register := func(yaml, variable string) (*headers.Config, error) {
		t.Helper()
		if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		t.Setenv("HTTP_TRUSTED_PROXIES", variable)
		src, err := config.Build(yamlfile.New(path), env.New())
		if err != nil {
			t.Fatalf("Build: %v", err)
		}
		return config.Register[headers.Config](config.NewRegistry(src))
	}

	cfg, err := register("", "")
	if err != nil || cfg.TrustedProxies != nil {
		t.Errorf("empty variable: got %v, %v; want the default", cfg, err)
	}
	cfg, err = register("", "10.1.0.0/16,none-such")
	if err == nil {
		t.Errorf("invalid variable: got %v, want an error", cfg)
	}
	cfg, err = register("http:\n  trusted:\n    proxies: [10.1.0.0/16, '::1']\n", "")
	if err != nil || !slices.Equal(cfg.TrustedProxies, []string{"10.1.0.0/16", "::1"}) {
		t.Errorf("yaml list: got %v, %v", cfg, err)
	}
	for _, value := range []string{"[]", "['']", "[null]", "{}", "{none: true}", "{none: }", "{10.1.0.0/16: true}"} {
		if cfg, err = register("http:\n  trusted:\n    proxies: "+value+"\n", ""); err == nil {
			t.Errorf("yaml proxies: %s: got %q, want an error", value, cfg.TrustedProxies)
		}
	}
	if _, err = register("http:\n  headers:\n    trustedproxies: {none: true}\n", ""); err == nil {
		t.Error("yaml mapping under a misspelled key: expected an error")
	}

	t.Setenv("HTTP_TRUSTED_PROXIES_EXTRA", "10.1.0.0/16")
	if _, err = register("", ""); err == nil || !strings.Contains(err.Error(), "HTTP_TRUSTED_PROXIES_") {
		t.Errorf("variable with a suffix: got error %v, want one that names HTTP_TRUSTED_PROXIES_", err)
	}
}
