// Package session provides typed configuration for session lifetime settings.
// It is a stdconfig package intended to be registered via config.Register[session.Config].
package session

import (
	"errors"
	"fmt"
	"time"
)

// Modes accepted by Config.IPBinding.
const (
	IPBindingDisabled = "disabled"
	IPBindingWarn     = "warn"
	IPBindingStrict   = "strict"
)

// Config holds session-lifetime settings.
//
// Env prefix: "http.session" (e.g. HTTP_SESSION_DURATION → http.session.duration).
type Config struct {
	// Duration is the session lifetime.
	Duration time.Duration `koanf:"duration" default:"720h"`
	// IPBinding compares the client address of each request with the address the
	// session was created from (HTTP_SESSION_IPBINDING). "disabled" does not
	// compare, "warn" logs a difference, "strict" rejects the request. Empty
	// means disabled.
	IPBinding string `koanf:"ipbinding" default:"disabled"`
}

// ConfigPrefix returns the koanf prefix for session ("http.session").
func (Config) ConfigPrefix() string { return "http.session" }

// Validate checks that Duration is positive and IPBinding is a known mode.
func (c *Config) Validate() error {
	if c.Duration <= 0 {
		return errors.New("sessionconfig: duration must be positive")
	}
	switch c.IPBinding {
	case "", IPBindingDisabled, IPBindingWarn, IPBindingStrict:
		return nil
	default:
		return fmt.Errorf("sessionconfig: ipbinding must be %q, %q or %q, got %q",
			IPBindingDisabled, IPBindingWarn, IPBindingStrict, c.IPBinding)
	}
}
