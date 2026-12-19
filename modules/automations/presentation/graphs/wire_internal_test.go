package graphs

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The display time zone is part of the screen's props only when the host configures one.
func TestPropsTimeZone(t *testing.T) {
	cfg := Config{TimeZone: "Asia/Tashkent"}
	raw, err := json.Marshal(Props{BasePath: "/automations", View: ViewList, TimeZone: cfg.TimeZone})
	require.NoError(t, err)
	var got map[string]any
	require.NoError(t, json.Unmarshal(raw, &got))
	assert.Equal(t, "Asia/Tashkent", got["timeZone"])

	raw, err = json.Marshal(Props{BasePath: "/automations", View: ViewList})
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "timeZone")
}
