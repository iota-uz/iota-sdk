// Package headers provides typed configuration for HTTP header name settings.
// It is a stdconfig package intended to be registered via config.Register[headers.Config].
package headers

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/iota-uz/iota-sdk/pkg/clientip"
	"github.com/iota-uz/iota-sdk/pkg/config"
)

// Config holds HTTP header name settings.
//
// Env prefix: "http.headers" (e.g. HTTP_HEADERS_REQUESTID → http.headers.requestid).
type Config struct {
	// RequestID is the header name SDK looks for to propagate request IDs.
	RequestID string `koanf:"requestid" default:"X-Request-ID"`
	// RealIP is the header name SDK uses to extract the real client IP. It is
	// believed only from TrustedProxies.
	RealIP string `koanf:"realip" default:"X-Real-IP"`
	// TrustedProxies lists the peers (CIDRs or addresses) whose RealIP header is
	// believed. Env: HTTP_TRUSTED_PROXIES → http.trusted.proxies,
	// comma-separated. Empty trusts loopback, private, link-local and
	// 100.64.0.0/10 peers; clientip.TrustNone trusts nobody. An application that
	// builds this config itself sets the list here.
	TrustedProxies []string `koanf:"-"`
}

// ConfigPrefix returns the koanf prefix for headers ("http.headers").
func (Config) ConfigPrefix() string { return "http.headers" }

const trustedProxiesKey = "http.trusted.proxies"

// misspelledKeys are near misses of trustedProxiesKey, which would otherwise
// leave the default in place unnoticed.
var misspelledKeys = []string{"http.headers.trustedproxies", "http.headers.trusted.proxies", "http.trustedproxies"}

// LoadSource reads TrustedProxies, whose key lies outside ConfigPrefix. A blank
// string means not set, because deployments pass unset variables through as
// empty ones. An empty list and a mapping are errors: they read like a
// restriction, but would leave the default in place.
func (c *Config) LoadSource(src config.Source) error {
	for _, key := range misspelledKeys {
		if _, ok := src.Get(key); ok || src.HasPrefix(key) {
			return fmt.Errorf("headersconfig: %s is not a setting; use %s (HTTP_TRUSTED_PROXIES)", key, trustedProxiesKey)
		}
	}
	value, ok := src.Get(trustedProxiesKey)
	// A mapping is flattened into its own keys; only an empty one keeps this key.
	if src.HasPrefix(trustedProxiesKey) || reflect.ValueOf(value).Kind() == reflect.Map {
		return fmt.Errorf("headersconfig: %s is a mapping, or a variable starts with HTTP_TRUSTED_PROXIES_; use one list of addresses or CIDRs, or %q to trust no proxy", trustedProxiesKey, clientip.TrustNone)
	}
	if !ok || value == nil {
		return nil
	}
	if text, ok := value.(string); ok && strings.TrimSpace(text) == "" {
		return nil
	}
	if list := reflect.ValueOf(value); list.Kind() == reflect.Slice && list.Len() == 0 {
		return fmt.Errorf("headersconfig: %s is an empty list; use %q to trust no proxy, or remove the key for the default", trustedProxiesKey, clientip.TrustNone)
	}
	var trusted struct {
		Proxies []string `koanf:"proxies"`
	}
	if err := src.Unmarshal("http.trusted", &trusted); err != nil {
		return err
	}
	c.TrustedProxies = trusted.Proxies
	return nil
}

// Validate rejects a trusted-proxy list that cannot be parsed.
func (c *Config) Validate() error {
	if _, err := c.ClientIPResolver(); err != nil {
		return fmt.Errorf("headersconfig: %s: %w", trustedProxiesKey, err)
	}
	return nil
}

// ClientIPResolver returns the resolver this configuration describes.
func (c *Config) ClientIPResolver() (*clientip.Resolver, error) {
	return clientip.New(c.RealIP, c.TrustedProxies)
}
