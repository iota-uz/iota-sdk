package composition

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/runtimesettings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRuntimeSettings_AddAndContributeAcrossComponents(t *testing.T) {
	t.Parallel()

	engine := NewEngine()
	var injectedStore runtimesettings.Store
	var injectedReader runtimesettings.Reader

	require.NoError(t, engine.Register(
		testComponent{
			descriptor: Descriptor{Name: "alpha"},
			build: func(b *Builder) error {
				AddRuntimeSettings(b, runtimesettings.Definition{
					Key:      "alpha.enabled",
					Group:    runtimesettings.Group{Key: "alpha", LabelKey: "Groups.Alpha", Order: 10},
					LabelKey: "Alpha.Enabled",
					Type:     runtimesettings.TypeBool,
					Default:  true,
				})
				ProvideFunc(b, func(store runtimesettings.Store, reader runtimesettings.Reader) string {
					injectedStore = store
					injectedReader = reader
					return "wired"
				})
				return nil
			},
		},
		testComponent{
			descriptor: Descriptor{Name: "beta"},
			build: func(b *Builder) error {
				ContributeRuntimeSettings(b, func(c *Container) ([]runtimesettings.Definition, error) {
					return []runtimesettings.Definition{
						{
							Key:      "beta.limit",
							Group:    runtimesettings.Group{Key: "beta", LabelKey: "Groups.Beta", Order: 20},
							LabelKey: "Beta.Limit",
							Type:     runtimesettings.TypeInt64,
							Default:  int64(100),
						},
					}, nil
				})
				return nil
			},
		},
	))

	container, err := engine.Compile(BuildContext{})
	require.NoError(t, err)

	require.NotNil(t, injectedStore)
	require.NotNil(t, injectedReader)
	assert.Same(t, container.RuntimeSettingsRegistry(), injectedStore.Registry())

	defs := container.RuntimeSettingsDefinitions()
	require.Len(t, defs, 2)
	assert.Equal(t, "alpha.enabled", defs[0].Key)
	assert.Equal(t, "beta.limit", defs[1].Key)
}

func TestRuntimeSettings_DuplicateKeyFailsBootFast(t *testing.T) {
	t.Parallel()

	engine := NewEngine()
	dupDef := runtimesettings.Definition{
		Key:      "shared.flag",
		Group:    runtimesettings.Group{Key: "shared", LabelKey: "Groups.Shared"},
		LabelKey: "Shared.Flag",
		Type:     runtimesettings.TypeBool,
		Default:  false,
	}

	require.NoError(t, engine.Register(
		testComponent{
			descriptor: Descriptor{Name: "first"},
			build: func(b *Builder) error {
				AddRuntimeSettings(b, dupDef)
				return nil
			},
		},
		testComponent{
			descriptor: Descriptor{Name: "second"},
			build: func(b *Builder) error {
				AddRuntimeSettings(b, dupDef)
				return nil
			},
		},
	))

	_, err := engine.Compile(BuildContext{})
	require.Error(t, err)
	require.ErrorIs(t, err, runtimesettings.ErrDuplicateKey)
}

func TestRuntimeSettings_InvalidDefinitionFailsBootFast(t *testing.T) {
	t.Parallel()

	engine := NewEngine()
	require.NoError(t, engine.Register(
		testComponent{
			descriptor: Descriptor{Name: "broken"},
			build: func(b *Builder) error {
				AddRuntimeSettings(b, runtimesettings.Definition{
					Key:      "broken.count",
					Group:    runtimesettings.Group{Key: "broken"},
					LabelKey: "Broken.Count",
					Type:     runtimesettings.TypeInt64,
					Default:  "not-an-int",
				})
				return nil
			},
		},
	))

	_, err := engine.Compile(BuildContext{})
	require.Error(t, err)
	require.ErrorIs(t, err, runtimesettings.ErrInvalidDefinition)
}

func TestRuntimeSettings_InactiveComponentIsExcluded(t *testing.T) {
	t.Parallel()

	engine := NewEngine()
	require.NoError(t, engine.Register(
		testComponent{
			descriptor: Descriptor{Name: "worker-only", Capabilities: []Capability{CapabilityWorker}},
			build: func(b *Builder) error {
				AddRuntimeSettings(b, runtimesettings.Definition{
					Key:      "worker.batch_size",
					Group:    runtimesettings.Group{Key: "worker"},
					LabelKey: "Worker.BatchSize",
					Type:     runtimesettings.TypeInt64,
					Default:  int64(50),
				})
				return nil
			},
		},
	))

	container, err := engine.Compile(BuildContext{}, CapabilityAPI)
	require.NoError(t, err)
	assert.Empty(t, container.RuntimeSettingsDefinitions())
}

func TestRuntimeSettings_RegisteredBeforeProviderInstantiation(t *testing.T) {
	t.Parallel()

	type dynamicConfig struct {
		DefaultLimit int64
	}

	engine := NewEngine()
	var (
		staticFoundDuringProvide  bool
		dynamicFoundDuringProvide bool
		readerErrDuringProvide    error
	)

	require.NoError(t, engine.Register(
		testComponent{
			descriptor: Descriptor{Name: "alpha"},
			build: func(b *Builder) error {
				AddRuntimeSettings(b, runtimesettings.Definition{
					Key:      "alpha.enabled",
					Group:    runtimesettings.Group{Key: "alpha", LabelKey: "Groups.Alpha"},
					LabelKey: "Alpha.Enabled",
					Type:     runtimesettings.TypeBool,
					Default:  true,
				})
				ProvideFunc(b, func() dynamicConfig {
					return dynamicConfig{DefaultLimit: 42}
				})
				ContributeRuntimeSettings(b, func(c *Container) ([]runtimesettings.Definition, error) {
					cfg, err := Resolve[dynamicConfig](c)
					if err != nil {
						return nil, err
					}
					return []runtimesettings.Definition{
						{
							Key:      "alpha.dynamic_limit",
							Group:    runtimesettings.Group{Key: "alpha"},
							LabelKey: "Alpha.DynamicLimit",
							Type:     runtimesettings.TypeInt64,
							Default:  cfg.DefaultLimit,
						},
					}, nil
				})
				return nil
			},
		},
		testComponent{
			descriptor: Descriptor{Name: "consumer"},
			build: func(b *Builder) error {
				ProvideFunc(b, func(store runtimesettings.Store, reader runtimesettings.Reader) string {
					_, staticFoundDuringProvide = store.Registry().Get("alpha.enabled")
					_, dynamicFoundDuringProvide = store.Registry().Get("alpha.dynamic_limit")
					// Reader lookup must resolve the registered key (failing only on missing DB pool,
					// never with ErrKeyNotRegistered).
					ctx := composables.WithTenantID(context.Background(), uuid.New())
					_, readerErrDuringProvide = reader.GetBool(ctx, "alpha.enabled")
					return "consumer-ready"
				})
				return nil
			},
		},
	))

	_, err := engine.Compile(BuildContext{})
	require.NoError(t, err)
	assert.True(t, staticFoundDuringProvide, "static runtime setting must be registered before eager provider construction")
	assert.True(t, dynamicFoundDuringProvide, "dynamic runtime setting must be registered before eager provider construction")
	require.ErrorIs(t, readerErrDuringProvide, composables.ErrNoPool)
	assert.NotErrorIs(t, readerErrDuringProvide, runtimesettings.ErrKeyNotRegistered)
}
