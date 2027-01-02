package bichat

import (
	"context"
	"testing"

	"github.com/iota-uz/applets"
	"github.com/iota-uz/iota-sdk/pkg/bichat/agents"
	bichatcontext "github.com/iota-uz/iota-sdk/pkg/bichat/context"
	"github.com/iota-uz/iota-sdk/pkg/bichat/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type appletTestModel struct{}

func (m *appletTestModel) Generate(ctx context.Context, req agents.Request, opts ...agents.GenerateOption) (*agents.Response, error) {
	return &agents.Response{Message: types.AssistantMessage("ok")}, nil
}

func (m *appletTestModel) Stream(ctx context.Context, req agents.Request, opts ...agents.GenerateOption) (types.Generator[agents.Chunk], error) {
	return types.NewGenerator(ctx, func(ctx context.Context, yield func(agents.Chunk) bool) error {
		return nil
	}), nil
}

func (m *appletTestModel) Info() agents.ModelInfo {
	return agents.ModelInfo{
		Name:          "gpt-5.2",
		Provider:      "openai",
		ContextWindow: 400000,
	}
}

func (m *appletTestModel) HasCapability(capability agents.Capability) bool {
	return false
}

func (m *appletTestModel) Pricing() agents.ModelPricing {
	return agents.ModelPricing{}
}

func TestBiChatApplet_Config(t *testing.T) {
	t.Parallel()

	bichatApplet := NewBiChatApplet(nil, nil)
	config := bichatApplet.Config()

	t.Run("WindowGlobal", func(t *testing.T) {
		assert.Equal(t, "__APPLET_CONTEXT__", config.WindowGlobal)
	})

	t.Run("Endpoints", func(t *testing.T) {
		assert.Equal(t, "/bi-chat/stream", config.Endpoints.Stream)
	})

	t.Run("Assets", func(t *testing.T) {
		assert.NotNil(t, config.Assets.FS)
		assert.Equal(t, "/assets", config.Assets.BasePath)
		assert.Equal(t, ".vite/manifest.json", config.Assets.ManifestPath)
		assert.Equal(t, "index.html", config.Assets.Entrypoint)

		require.NotNil(t, config.Assets.Dev)
		// Dev mode is opt-in via ModuleConfig.IsDev (formerly inferred from
		// GO_APP_ENV). The applet under test was constructed without IsDev
		// set, so dev assets are disabled here.
		assert.False(t, config.Assets.Dev.Enabled)
		assert.Equal(t, "http://localhost:5173", config.Assets.Dev.TargetURL)
		assert.Equal(t, "/src/main.tsx", config.Assets.Dev.EntryModule)
		assert.Equal(t, "/@vite/client", config.Assets.Dev.ClientModule)
	})

	t.Run("Router", func(t *testing.T) {
		assert.NotNil(t, config.Router)
	})

	t.Run("CustomContext", func(t *testing.T) {
		assert.NotNil(t, config.CustomContext)
	})

	t.Run("Middleware", func(t *testing.T) {
		assert.NotNil(t, config.Middleware)
		assert.NotEmpty(t, config.Middleware)
	})

	t.Run("Shell", func(t *testing.T) {
		assert.Equal(t, applets.ShellModeEmbedded, config.Shell.Mode)
		assert.NotNil(t, config.Shell.Layout)
		assert.Equal(t, "BiChat", config.Shell.Title)
	})

	t.Run("RPC", func(t *testing.T) {
		assert.Nil(t, config.RPC)
	})
}

func TestBiChatApplet_Config_BasePathDerivedValues(t *testing.T) {
	tests := []struct {
		name               string
		moduleConfig       *ModuleConfig
		expectedBasePath   string
		expectedStreamPath string
	}{
		{
			name:               "nil config derives base path correctly",
			moduleConfig:       nil,
			expectedBasePath:   "/bi-chat",
			expectedStreamPath: "/bi-chat/stream",
		},
		{
			name:               "config with features derives base path correctly",
			moduleConfig:       &ModuleConfig{Capabilities: Capabilities{Vision: true}},
			expectedBasePath:   "/bi-chat",
			expectedStreamPath: "/bi-chat/stream",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bichatApplet := NewBiChatApplet(tt.moduleConfig, nil)
			basePath := bichatApplet.BasePath()
			config := bichatApplet.Config()

			require.Equal(t, tt.expectedBasePath, basePath, "BasePath() should return expected value")
			assert.Equal(t, basePath, config.Mount.Attributes["base-path"], "config.Mount.Attributes[base-path] should match BasePath()")
			assert.Equal(t, tt.expectedStreamPath, config.Endpoints.Stream, "config.Endpoints.Stream should be basePath+/stream")
		})
	}
}

func TestBiChatApplet_buildCustomContext_NoConfig(t *testing.T) {
	t.Parallel()

	bichatApplet := NewBiChatApplet(nil, nil)
	ctx := context.Background()

	custom, err := bichatApplet.buildCustomContext(ctx)
	require.NoError(t, err)
	require.NotNil(t, custom)

	// Verify features exist
	features, ok := custom["features"].(map[string]bool)
	require.True(t, ok)

	// Verify all features are disabled by default
	assert.False(t, features["vision"])
	assert.False(t, features["webSearch"])
	assert.False(t, features["codeInterpreter"])
	assert.False(t, features["multiAgent"])

	llm, ok := custom["llm"].(map[string]interface{})
	require.True(t, ok)
	assert.Empty(t, llm["provider"])
	assert.Equal(t, false, llm["apiKeyConfigured"])

	debug, ok := custom["debug"].(map[string]interface{})
	require.True(t, ok)
	limits, ok := debug["limits"].(map[string]int)
	require.True(t, ok)
	assert.Equal(t, 0, limits["policyMaxTokens"])
	assert.Equal(t, 0, limits["modelMaxTokens"])
	assert.Equal(t, 0, limits["effectiveMaxTokens"])
	assert.Equal(t, 0, limits["completionReserveTokens"])
}

func TestBiChatApplet_buildCustomContext_WithConfig(t *testing.T) {
	t.Parallel()

	// Create config with some features enabled
	config := &ModuleConfig{
		Capabilities: Capabilities{
			Vision:          true,
			WebSearch:       false,
			CodeInterpreter: true,
			MultiAgent:      false,
		},
		ContextPolicy: bichatcontext.ContextPolicy{
			ContextWindow:     200000,
			CompletionReserve: 8000,
		},
		// OpenAIAPIKeyConfigured is now an explicit ModuleConfig field
		// populated by component_bootstrap from bichatconfig.OpenAI.IsConfigured().
		// Tests must set it directly.
		OpenAIAPIKeyConfigured: true,
	}

	bichatApplet := NewBiChatApplet(config, nil)
	ctx := context.Background()

	custom, err := bichatApplet.buildCustomContext(ctx)
	require.NoError(t, err)
	require.NotNil(t, custom)

	// Verify features exist
	features, ok := custom["features"].(map[string]bool)
	require.True(t, ok)

	// Verify features match config
	assert.True(t, features["vision"])
	assert.False(t, features["webSearch"])
	assert.True(t, features["codeInterpreter"])
	assert.False(t, features["multiAgent"])

	llm, ok := custom["llm"].(map[string]interface{})
	require.True(t, ok)
	assert.Empty(t, llm["provider"])
	assert.Equal(t, true, llm["apiKeyConfigured"])

	debug, ok := custom["debug"].(map[string]interface{})
	require.True(t, ok)
	limits, ok := debug["limits"].(map[string]int)
	require.True(t, ok)
	assert.Equal(t, 200000, limits["policyMaxTokens"])
	assert.Equal(t, 0, limits["modelMaxTokens"])
	assert.Equal(t, 200000, limits["effectiveMaxTokens"])
	assert.Equal(t, 8000, limits["completionReserveTokens"])
}

func TestBiChatApplet_buildCustomContext_UsesEffectiveContextWindow(t *testing.T) {
	t.Parallel()

	config := &ModuleConfig{
		Model: &appletTestModel{},
		ContextPolicy: bichatcontext.ContextPolicy{
			ContextWindow: 180000,
		},
	}

	bichatApplet := NewBiChatApplet(config, nil)
	custom, err := bichatApplet.buildCustomContext(context.Background())
	require.NoError(t, err)

	debug, ok := custom["debug"].(map[string]interface{})
	require.True(t, ok)
	limits, ok := debug["limits"].(map[string]int)
	require.True(t, ok)
	assert.Equal(t, 180000, limits["effectiveMaxTokens"])
	assert.Equal(t, 180000, limits["policyMaxTokens"])
	assert.Equal(t, 400000, limits["modelMaxTokens"])
}

func TestBiChatApplet_buildCustomContext_DebugFollowsAuthorizer(t *testing.T) {
	t.Parallel()

	// False green: a constant would pass a single case, so both answers of one authorizer are checked.
	type readerKey struct{}
	config := &ModuleConfig{StreamDebugModeAuthorizer: func(ctx context.Context) bool {
		allowed, _ := ctx.Value(readerKey{}).(bool)
		return allowed
	}}
	debugAllowed := func(config *ModuleConfig, ctx context.Context) interface{} {
		custom, err := NewBiChatApplet(config, nil).buildCustomContext(ctx)
		require.NoError(t, err)
		debug, ok := custom["debug"].(map[string]interface{})
		require.True(t, ok)
		return debug["allowed"]
	}

	assert.Equal(t, true, debugAllowed(config, context.WithValue(context.Background(), readerKey{}, true)))
	assert.Equal(t, false, debugAllowed(config, context.Background()))
	assert.Equal(t, false, debugAllowed(&ModuleConfig{}, context.Background()))
	assert.Equal(t, false, debugAllowed(nil, context.Background()))
}

func TestModuleConfig_CapabilityAndModeOptions(t *testing.T) {
	t.Parallel()

	// Create base config (no options would normally be used with NewModuleConfig, but this tests the options)
	config := &ModuleConfig{}

	// Apply capability/mode options
	opts := []ConfigOption{
		WithCapabilities(Capabilities{
			Vision:    true,
			WebSearch: true,
		}),
		WithCodeInterpreterMemoryLimit("16g"),
		WithAttachmentStorageMode(AttachmentStorageModeNoOp),
	}

	for _, opt := range opts {
		opt(config)
	}

	// Verify options are set correctly
	assert.True(t, config.Capabilities.Vision)
	assert.True(t, config.Capabilities.WebSearch)
	assert.False(t, config.Capabilities.CodeInterpreter)
	assert.Equal(t, "16g", config.CodeInterpreterMemoryLimit)
	assert.Equal(t, AttachmentStorageModeNoOp, config.AttachmentStorageMode)
}
