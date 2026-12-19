// Package session provides typed configuration for session lifetime settings.
// It is a stdconfig package intended to be registered via config.Register[session.Config].
package session

import (
	"errors"
	"time"
)

// Config holds session-lifetime settings.
//
// Env prefix: "http.session" (e.g. HTTP_SESSION_DURATION → http.session.duration).
type Config struct {
	// Duration is the session lifetime.
	Duration time.Duration `koanf:"duration" default:"720h"`

	// LegacyTokens makes the session repository also serve unhashed session rows
	// written by v0.68.1 and earlier (HTTP_SESSION_LEGACYTOKENS). Enable it only
	// while old and new instances share the sessions table during a rolling
	// upgrade; see docs/http-logging-session-security.md.
	LegacyTokens bool `koanf:"legacytokens" default:"false"`
}

// ConfigPrefix returns the koanf prefix for session ("http.session").
func (Config) ConfigPrefix() string { return "http.session" }

// Validate checks that Duration is positive.
func (c *Config) Validate() error {
	if c.Duration <= 0 {
		return errors.New("sessionconfig: duration must be positive")
	}
	return nil
}
