package server

import (
	"testing"

	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/csp"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/uploadsconfig"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSecurityHeaderDefaults(t *testing.T) {
	t.Parallel()

	opts := securityHeaderDefaults(nil, nil)
	assert.Equal(t, middleware.CSPModeReportOnly, opts.Mode)
	assert.Equal(t, []string{"/static/"}, opts.SkipPrefixes)

	opts = securityHeaderDefaults(&csp.Config{Mode: csp.ModeEnforce}, &uploadsconfig.Config{Path: "data/uploads"})
	assert.Equal(t, middleware.CSPModeEnforce, opts.Mode)
	assert.Equal(t, []string{"/data/uploads/"}, opts.SkipPrefixes)

	opts = securityHeaderDefaults(&csp.Config{Mode: csp.ModeOff}, &uploadsconfig.Config{Path: ""})
	assert.Equal(t, middleware.CSPModeOff, opts.Mode)
	assert.Equal(t, []string{"/static/"}, opts.SkipPrefixes)
}

func TestSecurityHeaderOptions(t *testing.T) {
	t.Parallel()

	var o options
	WithoutSecurityHeaders()(&o)
	assert.True(t, o.securityHeadersOff)
	assert.Nil(t, o.securityHeaders)

	WithSecurityHeaders(middleware.CSPOptions{Mode: middleware.CSPModeEnforce})(&o)
	assert.False(t, o.securityHeadersOff, "the later option wins")
	require.NotNil(t, o.securityHeaders)
	assert.Equal(t, middleware.CSPModeEnforce, o.securityHeaders.Mode)

	WithoutSecurityHeaders()(&o)
	assert.True(t, o.securityHeadersOff)
	assert.Nil(t, o.securityHeaders)
}
