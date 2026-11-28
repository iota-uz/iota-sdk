package csp_test

import (
	"testing"

	"github.com/iota-uz/iota-sdk/pkg/config"
	"github.com/iota-uz/iota-sdk/pkg/config/providers/static"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/csp"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func register(t *testing.T, values map[string]any) (*csp.Config, error) {
	t.Helper()
	src, err := config.Build(static.New(values))
	require.NoError(t, err)
	return config.Register[csp.Config](config.NewRegistry(src))
}

func TestDefaults_CSP(t *testing.T) {
	t.Parallel()

	cfg, err := register(t, nil)
	require.NoError(t, err)
	assert.Equal(t, "report-only", cfg.Mode)
}

func TestRoundTrip_CSP(t *testing.T) {
	t.Parallel()

	for _, mode := range []string{"enforce", "off", "Report-Only", ""} {
		cfg, err := register(t, map[string]any{"http.csp.mode": mode})
		require.NoError(t, err, mode)
		assert.Equal(t, mode, cfg.Mode)
	}
}

func TestValidate_CSPRejectsUnknownMode(t *testing.T) {
	t.Parallel()

	_, err := register(t, map[string]any{"http.csp.mode": "enforced"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "enforced")
}

func TestModesMatchMiddleware(t *testing.T) {
	t.Parallel()

	assert.Equal(t, middleware.CSPModeReportOnly, csp.ModeReportOnly)
	assert.Equal(t, middleware.CSPModeEnforce, csp.ModeEnforce)
	assert.Equal(t, middleware.CSPModeOff, csp.ModeOff)
}
