// Package csp provides typed configuration for the Content-Security-Policy
// middleware (middleware.CSP).
// It is a stdconfig package intended to be registered via config.Register[csp.Config].
package csp

import (
	"fmt"
	"strings"
)

// Modes accepted by Config.Mode. They match the middleware.CSPMode* constants.
const (
	ModeReportOnly = "report-only"
	ModeEnforce    = "enforce"
	ModeOff        = "off"
)

// Config selects how the page Content-Security-Policy reaches browsers.
//
// Env prefix: "http.csp" (e.g. HTTP_CSP_MODE → http.csp.mode).
//
// Mode is one of:
//   - "report-only" (default): Content-Security-Policy-Report-Only; violations
//     are reported to middleware.CSPReportPath and nothing is blocked;
//   - "enforce": Content-Security-Policy; violations are blocked and reported;
//   - "off": no script policy is sent.
//
// In every mode pages also carry X-Frame-Options: SAMEORIGIN and an enforcing
// frame-ancestors 'self'.
type Config struct {
	Mode string `koanf:"mode" default:"report-only"`
}

// ConfigPrefix returns the koanf prefix for csp ("http.csp").
func (Config) ConfigPrefix() string { return "http.csp" }

// Validate rejects unknown modes, so a typo fails at startup instead of
// silently falling back to report-only. An empty mode means report-only.
func (c *Config) Validate() error {
	switch strings.ToLower(strings.TrimSpace(c.Mode)) {
	case "", ModeReportOnly, ModeEnforce, ModeOff:
		return nil
	default:
		return fmt.Errorf("cspconfig: mode must be %q, %q or %q, got %q", ModeReportOnly, ModeEnforce, ModeOff, c.Mode)
	}
}
