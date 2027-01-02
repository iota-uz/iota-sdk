package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/appconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig"
)

func TestSameOrigin(t *testing.T) {
	t.Parallel()
	trusted := ConfiguredOrigins(
		&httpconfig.Config{Domain: "erp.test", AllowedOrigins: []string{"https://ui.test/", " http://dev.test:3000"}},
		&appconfig.Config{Environment: "production"})
	assert.Equal(t, []string{"https://ui.test", "http://dev.test:3000", "https://erp.test"}, trusted)
	allowed := SameOrigin(trusted...)

	for name, tc := range map[string]struct {
		host, origin, site string
		want               bool
	}{
		"no browser":                {"erp.test", "", "", true},
		"own origin":                {"erp.test", "https://erp.test", "same-origin", true},
		"own origin, old browser":   {"10.0.0.5:3200", "http://10.0.0.5:3200", "", true},
		"host rewritten by a proxy": {"backend:3200", "https://erp.test", "", true},
		"fetch metadata says so":    {"backend:3200", "https://second-name.test", "same-origin", true},
		"trusted origin":            {"erp.test", "https://ui.test", "cross-site", true},
		"another site":              {"erp.test", "https://other.test", "cross-site", false},
		"another site, old browser": {"erp.test", "https://other.test", "", false},
		"sibling subdomain":         {"erp.test", "https://sub.erp.test", "same-site", false},
		"opaque origin":             {"erp.test", "null", "cross-site", false},
		"another port":              {"erp.test", "https://erp.test:8443", "same-site", false},
	} {
		r := httptest.NewRequest(http.MethodGet, "/ws", nil)
		r.Host = tc.host
		if tc.origin != "" {
			r.Header.Set("Origin", tc.origin)
		}
		if tc.site != "" {
			r.Header.Set("Sec-Fetch-Site", tc.site)
		}
		assert.Equal(t, tc.want, allowed(r), name)
	}
}
