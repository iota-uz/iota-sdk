package middleware

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"

	csrf "filippo.io/csrf/gorilla"
	"github.com/gorilla/mux"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/appconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig"
)

// CSRFOption configures the CSRF middleware.
type CSRFOption func(*csrfConfig)

type csrfConfig struct {
	exemptPrefixes []string
	trustedOrigins []string
	errorHandler   http.Handler
	onlyCookies    bool
}

// CSRFExemptPrefixes sets URL path prefixes that are exempt from CSRF validation.
func CSRFExemptPrefixes(prefixes ...string) CSRFOption {
	return func(c *csrfConfig) {
		c.exemptPrefixes = prefixes
	}
}

// CSRFTrustedOrigins sets origins that are allowed to make cross-origin requests.
// gorilla/csrf checks the Origin header on state-changing requests; without this,
// requests from untrusted origins are rejected.
// Values should be scheme-qualified origins (e.g., "http://localhost:3200", "https://erp.eai.uz").
func CSRFTrustedOrigins(origins ...string) CSRFOption {
	return func(c *csrfConfig) {
		c.trustedOrigins = origins
	}
}

// CSRFErrorHandler sets a custom error handler for CSRF failures.
func CSRFErrorHandler(h http.Handler) CSRFOption {
	return func(c *csrfConfig) {
		c.errorHandler = h
	}
}

// CSRFOnlyWithCookies checks only requests that carry a cookie. A browser adds
// cookies on its own, which is what a forged request relies on; a request
// without them is authenticated by what its sender put into it (a bearer token,
// a signature) or not at all, so webhooks, payment callbacks and API clients
// on other origins need no exemption.
func CSRFOnlyWithCookies() CSRFOption {
	return func(c *csrfConfig) {
		c.onlyCookies = true
	}
}

// CSRFFromConfig creates CSRF middleware pre-configured from httpconfig.Config and appconfig.Config.
// It reads AllowedOrigins and computes Origin from config.
// AllowedOrigins (full URLs) are normalized to scheme-qualified origins for CSRF trust.
// Additional opts (e.g. CSRFExemptPrefixes) are applied on top.
func CSRFFromConfig(cfg *httpconfig.Config, appCfg *appconfig.Config, opts ...CSRFOption) mux.MiddlewareFunc {
	baseOpts := []CSRFOption{}
	if trustedOrigins := ConfiguredOrigins(cfg, appCfg); len(trustedOrigins) > 0 {
		baseOpts = append(baseOpts, CSRFTrustedOrigins(trustedOrigins...))
	}

	baseOpts = append(baseOpts, opts...)
	return CSRF(nil, baseOpts...)
}

// CSRF returns middleware that provides CSRF protection using gorilla/csrf.
// authKey must be a 32-byte key for token generation/validation.
//
// The middleware:
//   - Generates CSRF tokens on safe methods (GET, HEAD, OPTIONS, TRACE)
//   - Validates tokens on state-changing methods (POST, PUT, PATCH, DELETE)
//   - Enforces Fetch Metadata and Origin checks to validate requests.
//   - Supports path-based exemptions for API endpoints using Bearer tokens.
func CSRF(authKey []byte, opts ...CSRFOption) mux.MiddlewareFunc {
	cfg := &csrfConfig{}
	for _, opt := range opts {
		opt(cfg)
	}

	csrfOpts := []csrf.Option{}
	if len(cfg.trustedOrigins) > 0 {
		csrfOpts = append(csrfOpts, csrf.TrustedOrigins(cfg.trustedOrigins))
	}
	if cfg.errorHandler != nil {
		csrfOpts = append(csrfOpts, csrf.ErrorHandler(cfg.errorHandler))
	}

	protect := csrf.Protect(authKey, csrfOpts...)

	return func(next http.Handler) http.Handler {
		protected := protect(next)

		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for _, prefix := range cfg.exemptPrefixes {
				if strings.HasPrefix(r.URL.Path, prefix) {
					next.ServeHTTP(w, r)
					return
				}
			}
			if csrfExempted(r) || (cfg.onlyCookies && r.Header.Get("Cookie") == "") {
				next.ServeHTTP(w, r)
				return
			}
			protected.ServeHTTP(w, r)
		})
	}
}

// exemptRoutes are the routes CSRFExemptRoute marked, by identity: a route belongs to one router, so
// the exemption never reaches a path of another router or application.
var exemptRoutes sync.Map // *mux.Route → struct{}

// CSRFExemptRoute exempts one route from the CSRF middleware of the router it is registered on (a CSRF
// installed with Router.Use sees the matched route). It is for an endpoint that authenticates every
// request itself and never acts on a browser's cookies: a provider's webhook verified by its signature.
// The same path on another router, or a request that matched no route, stays protected.
func CSRFExemptRoute(route *mux.Route) *mux.Route {
	if route != nil {
		exemptRoutes.Store(route, struct{}{})
	}
	return route
}

func csrfExempted(r *http.Request) bool {
	route := mux.CurrentRoute(r)
	if route == nil {
		return false
	}
	_, ok := exemptRoutes.Load(route)
	return ok
}

// ConfiguredOrigins returns the origins the configuration trusts, each as
// scheme://host[:port]: HTTP_ALLOWEDORIGINS and the server's own origin.
func ConfiguredOrigins(cfg *httpconfig.Config, appCfg *appconfig.Config) []string {
	scheme := appCfg.Scheme()
	var origins []string
	for _, origin := range append(append([]string(nil), cfg.AllowedOrigins...), cfg.Origin(appCfg)) {
		if normalized, ok := normalizeTrustedOrigin(strings.TrimSpace(origin), scheme); ok {
			origins = append(origins, normalized)
		}
	}
	return origins
}

// SameOrigin returns a check for WebSocket handshakes, which are GET requests
// and therefore pass the CSRF middleware. It accepts a request made from the
// server's own origin, from one of trusted (scheme://host[:port]), or without
// an Origin header, which every browser sends with a handshake.
func SameOrigin(trusted ...string) func(*http.Request) bool {
	allowed := make(map[string]struct{}, len(trusted))
	for _, origin := range trusted {
		allowed[origin] = struct{}{}
	}
	return func(r *http.Request) bool {
		origin := strings.TrimSpace(r.Header.Get("Origin"))
		if origin == "" || r.Header.Get("Sec-Fetch-Site") == "same-origin" {
			return true
		}
		if _, ok := allowed[origin]; ok {
			return true
		}
		parsed, err := url.Parse(origin)
		return err == nil && parsed.Host != "" && strings.EqualFold(parsed.Host, r.Host)
	}
}

func normalizeTrustedOrigin(origin, defaultScheme string) (string, bool) {
	parsed, err := url.Parse(origin)
	if err != nil {
		return "", false
	}

	if parsed.Host == "" {
		parsed, err = url.Parse(fmt.Sprintf("//%s", origin))
		if err != nil {
			return "", false
		}
		if parsed.Host == "" {
			return "", false
		}
	}

	scheme := parsed.Scheme
	if scheme == "" {
		scheme = defaultScheme
	}

	return fmt.Sprintf("%s://%s", scheme, parsed.Host), true
}
