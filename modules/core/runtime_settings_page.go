package core

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/iota-uz/iota-sdk/modules/core/presentation/controllers"
	runtimesettingsui "github.com/iota-uz/iota-sdk/modules/core/presentation/runtimesettings"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

// runtimeSettingsMessagePrefix is the namespace of the runtime settings screen's strings in the core
// locale files.
const runtimeSettingsMessagePrefix = "RuntimeSettings."

// RuntimeSettingsMessageKeys are the locale keys the runtime settings screen (/settings/runtime) reads:
// every key below RuntimeSettings of the English locale file.
func RuntimeSettingsMessageKeys() ([]string, error) {
	const op serrors.Op = "core.RuntimeSettingsMessageKeys"
	raw, err := LocaleFiles.ReadFile("presentation/locales/en.json")
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, serrors.Wrap(op, err)
	}
	var keys []string
	var walk func(prefix string, v any)
	walk = func(prefix string, v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, child := range x {
				p := k
				if prefix != "" {
					p = prefix + "." + k
				}
				walk(p, child)
			}
		case string:
			if strings.HasPrefix(prefix, runtimeSettingsMessagePrefix) {
				keys = append(keys, prefix)
			}
		}
	}
	walk("", doc)
	sort.Strings(keys)
	return keys, nil
}

// runtimeSettingsPage is the /settings/runtime page served from the core module's embedded bundle, over
// the runtime settings HTTP JSON API.
func runtimeSettingsPage(bundle runtimesettingsui.Bundle) (application.Controller, error) {
	const op serrors.Op = "core.runtimeSettingsPage"
	keys, err := RuntimeSettingsMessageKeys()
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	ctrl, err := runtimesettingsui.NewController(runtimesettingsui.Config{
		Host:        bundle.Manifest,
		Assets:      bundle.Handler,
		APIPath:     controllers.DefaultRuntimeSettingsAPIBasePath,
		MessageKeys: keys,
	})
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return ctrl, nil
}
