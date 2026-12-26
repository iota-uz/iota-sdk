package bichat

import (
	"encoding/json"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/iota-uz/go-i18n/v2/i18n"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/language"
)

const localeDir = "presentation/locales"

func readLocale(t *testing.T, file string) map[string]string {
	t.Helper()
	raw, err := fs.ReadFile(LocaleFiles, path.Join(localeDir, file))
	require.NoError(t, err)
	var tree map[string]any
	require.NoError(t, json.Unmarshal(raw, &tree))
	texts := map[string]string{}
	var walk func(prefix string, node map[string]any)
	walk = func(prefix string, node map[string]any) {
		for key, value := range node {
			switch value := value.(type) {
			case string:
				texts[prefix+key] = value
			case map[string]any:
				walk(prefix+key+".", value)
			}
		}
	}
	walk("", tree)
	return texts
}

// The application reads the files with go-i18n, which refuses a group that has a
// key such as "Other" or "One" next to ordinary keys, and then does not start.
func TestLocalesLoad(t *testing.T) {
	t.Parallel()

	bundle := i18n.NewBundle(language.English)
	bundle.RegisterUnmarshalFunc("json", json.Unmarshal)
	entries, err := fs.ReadDir(LocaleFiles, localeDir)
	require.NoError(t, err)
	for _, entry := range entries {
		_, err := bundle.LoadMessageFileFS(LocaleFiles, path.Join(localeDir, entry.Name()))
		assert.NoError(t, err, entry.Name())
	}
}

// Every locale must carry every key, with the same placeholders: a missing one
// shows the raw key, a lost placeholder drops the number or the column name.
func TestLocalesHaveTheSameKeysAndPlaceholders(t *testing.T) {
	t.Parallel()

	placeholder := regexp.MustCompile(`\{\{[^}]*\}\}`)
	placeholders := func(text string) []string {
		found := placeholder.FindAllString(text, -1)
		slices.Sort(found)
		return slices.Compact(found)
	}
	english := readLocale(t, "en.json")
	for _, file := range []string{"ru.json", "uz.json", "uz-Cyrl.json", "pt-BR.json", "zh.json"} {
		texts := readLocale(t, file)
		for key, text := range english {
			translated, ok := texts[key]
			if assert.Truef(t, ok, "%s lacks %s", file, key) {
				assert.Equalf(t, placeholders(text), placeholders(translated), "%s: placeholders of %s", file, key)
			}
		}
	}
}

// Falsely green if a Latin word were added to the allowed names below.
func TestCyrillicUzbekIsWrittenInCyrillic(t *testing.T) {
	t.Parallel()

	placeholder := regexp.MustCompile(`\{\{[^}]*\}\}`)
	latinWord := regexp.MustCompile(`[A-Za-z]{2,}`)
	names := strings.Fields("BI BiChat OpenAI API Excel PDF PNG URL IP Enter Escape Esc Shift Ctrl")
	for key, text := range readLocale(t, "uz-Cyrl.json") {
		for _, word := range latinWord.FindAllString(placeholder.ReplaceAllString(text, ""), -1) {
			assert.Containsf(t, names, word, "%s: %q", key, text)
		}
	}
}
