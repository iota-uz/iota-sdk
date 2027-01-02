// Package headers provides typed configuration for HTTP header name settings.
// It is a stdconfig package intended to be registered via config.Register[headers.Config].
package headers

import (
	"fmt"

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
	// 100.64.0.0/10 peers; clientip.TrustNone trusts nobody.
	TrustedProxies []string `koanf:"-"`
}

// ConfigPrefix returns the koanf prefix for headers ("http.headers").
func (Config) ConfigPrefix() string { return "http.headers" }

// LoadSource reads TrustedProxies, whose key lies outside ConfigPrefix.
func (c *Config) LoadSource(src config.Source) error {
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
		return fmt.Errorf("headersconfig: http.trusted.proxies: %w", err)
	}
	return nil
}

// ClientIPResolver returns the resolver this configuration describes.
func (c *Config) ClientIPResolver() (*clientip.Resolver, error) {
	return clientip.New(c.RealIP, c.TrustedProxies)
}
