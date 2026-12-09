package composition

import (
	"github.com/iota-uz/iota-sdk/pkg/runtimesettings"
)

// ContributeRuntimeSettings registers runtime setting definitions via a
// container factory. Duplicate keys or invalid definitions fail Engine.Compile
// immediately at boot.
func ContributeRuntimeSettings(builder *Builder, factory func(*Container) ([]runtimesettings.Definition, error)) {
	appendFactory(builder, "runtime-settings", factory, &builder.runtimeSettingsFactories)
}

// AddRuntimeSettings registers static runtime setting definitions without a
// closure, mirroring composition.AddSettings.
func AddRuntimeSettings(builder *Builder, defs ...runtimesettings.Definition) {
	if builder == nil {
		panic("composition: builder is nil")
	}
	if len(defs) == 0 {
		return
	}
	captured := cloneRuntimeSettingDefinitions(defs)
	ContributeRuntimeSettings(builder, func(*Container) ([]runtimesettings.Definition, error) {
		return captured, nil
	})
}

func cloneRuntimeSettingDefinitions(defs []runtimesettings.Definition) []runtimesettings.Definition {
	if defs == nil {
		return nil
	}
	out := make([]runtimesettings.Definition, len(defs))
	for i, def := range defs {
		if def.Options != nil {
			def.Options = append([]runtimesettings.EnumOption(nil), def.Options...)
		}
		out[i] = def
	}
	return out
}
