package core_test

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core"
)

// Every key the runtime settings screen reads is in the core locale (the host passes
// RuntimeSettingsMessageKeys to it); a missing key would show its last segment instead of a sentence.
func TestRuntimeSettingsScreenKeysAreInTheLocale(t *testing.T) {
	t.Parallel()
	keys, err := core.RuntimeSettingsMessageKeys()
	require.NoError(t, err)
	have := map[string]bool{}
	for _, k := range keys {
		have[k] = true
	}
	web := filepath.Join("presentation", "runtimesettings", "web")
	var src []byte
	for _, name := range []string{"RuntimeSettings.tsx", "SettingRow.tsx", "ChangeDialog.tsx", "HistoryDrawer.tsx", "model.ts"} {
		b, err := os.ReadFile(filepath.Join(web, name))
		require.NoError(t, err)
		src = append(src, b...)
	}
	found := 0
	// t('Key') in the components, and the message keys model.ts returns for a validation failure.
	for _, re := range []*regexp.Regexp{regexp.MustCompile(`\bt\('([A-Za-z_.]+)'`), regexp.MustCompile(`'(Screen\.Validation\.[A-Za-z]+)'`)} {
		for _, m := range re.FindAllSubmatch(src, -1) {
			found++
			assert.True(t, have["RuntimeSettings."+string(m[1])], "missing locale key RuntimeSettings.%s", m[1])
		}
	}
	assert.Greater(t, found, 60)
}
