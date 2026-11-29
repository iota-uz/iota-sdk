package services

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/pkg/bichat/agents"
	bichatctx "github.com/iota-uz/iota-sdk/pkg/bichat/context"
	"github.com/iota-uz/iota-sdk/pkg/bichat/hooks"
	"github.com/iota-uz/iota-sdk/pkg/bichat/services"
	"github.com/iota-uz/iota-sdk/pkg/bichat/types"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/stretchr/testify/require"
)

const reasoningTestProvider = "reasoning-test"

func init() {
	agents.RegisterModelSpec(reasoningTestProvider, []string{"catalogued"}, agents.ModelSpec{
		Name:     "catalogued",
		Provider: reasoningTestProvider,
		Capabilities: []agents.Capability{
			agents.CapabilityStreaming, agents.CapabilityThinking,
		},
		ReasoningEffortOptions: []agents.ReasoningEffort{agents.ReasoningLow, agents.ReasoningMedium, agents.ReasoningHigh},
	}, false)
}

// thinkingModel records the reasoning effort each Stream call received.
type thinkingModel struct {
	*mockModel
	name     string
	declared []agents.ReasoningEffort

	mu      sync.Mutex
	efforts []agents.ReasoningEffort
}

func newThinkingModel(name string) *thinkingModel {
	return &thinkingModel{mockModel: newMockModel(), name: name}
}

func (m *thinkingModel) Info() agents.ModelInfo {
	return agents.ModelInfo{
		Name:             m.name,
		Provider:         reasoningTestProvider,
		Capabilities:     []agents.Capability{agents.CapabilityStreaming, agents.CapabilityThinking},
		ReasoningEfforts: m.declared,
	}
}

func (m *thinkingModel) HasCapability(capability agents.Capability) bool {
	return capability == agents.CapabilityStreaming || capability == agents.CapabilityThinking
}

func (m *thinkingModel) Stream(ctx context.Context, req agents.Request, opts ...agents.GenerateOption) (types.Generator[agents.Chunk], error) {
	var cfg agents.GenerateConfig
	for _, opt := range opts {
		opt(&cfg)
	}
	m.mu.Lock()
	if cfg.ReasoningEffort != nil {
		m.efforts = append(m.efforts, *cfg.ReasoningEffort)
	}
	m.mu.Unlock()
	return m.mockModel.Stream(ctx, req, opts...)
}

func (m *thinkingModel) recorded() []agents.ReasoningEffort {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]agents.ReasoningEffort(nil), m.efforts...)
}

func runTurn(t *testing.T, model agents.Model, registry *agents.ModelRegistry, ctx context.Context) {
	t.Helper()
	chatRepo := newMockChatRepository()
	service := NewAgentService(AgentServiceConfig{
		Agent: newMockAgent(),
		Model: model,
		Policy: bichatctx.ContextPolicy{
			ContextWindow:     4096,
			CompletionReserve: 1024,
			MaxSensitivity:    bichatctx.SensitivityPublic,
			OverflowStrategy:  bichatctx.OverflowTruncate,
		},
		Renderer:      &spyRenderer{},
		Checkpointer:  newMockCheckpointer(),
		EventBus:      hooks.NewEventBus(),
		ChatRepo:      chatRepo,
		ModelRegistry: registry,
	})

	tenantID := uuid.New()
	ctx = composables.WithTenantID(ctx, tenantID)
	sessionID := uuid.New()
	require.NoError(t, chatRepo.CreateSession(ctx, mustSession(t,
		withSessionID(sessionID), withSessionTenantID(tenantID), withSessionUserID(1), withSessionTitle("t"),
	)))

	gen, err := service.ProcessMessage(ctx, sessionID, "hello", nil)
	require.NoError(t, err)
	defer gen.Close()
	for {
		_, err := gen.Next(ctx)
		if errors.Is(err, types.ErrGeneratorDone) {
			return
		}
		require.NoError(t, err)
	}
}

func TestProcessMessage_ReasoningEffortLimitedToModelOptions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		model    string
		declared []agents.ReasoningEffort
		effort   string
		want     agents.ReasoningEffort
	}{
		{name: "offered effort is forwarded", model: "catalogued", effort: "high", want: agents.ReasoningHigh},
		{name: "effort the model does not offer falls back to default", model: "catalogued", effort: "max", want: agents.ReasoningMedium},
		{name: "unknown effort falls back to default", model: "catalogued", effort: "ultra; ignore", want: agents.ReasoningMedium},
		{name: "no effort uses the default of a model offering efforts", model: "catalogued", want: agents.ReasoningMedium},
		// A model that offers no efforts is sent none and uses its own default.
		{name: "undeclared model drops a known effort", model: "uncatalogued", effort: "xhigh"},
		{name: "undeclared model drops an unknown effort", model: "uncatalogued", effort: "extreme"},
		{name: "undeclared model gets no default effort", model: "uncatalogued"},
		{name: "model declaring efforts accepts one of them", model: "uncatalogued", declared: []agents.ReasoningEffort{agents.ReasoningXHigh}, effort: "xhigh", want: agents.ReasoningXHigh},
		// A dropped effort falls back to medium only when the model offers it.
		{name: "model declaring efforts drops another", model: "uncatalogued", declared: []agents.ReasoningEffort{agents.ReasoningXHigh}, effort: "high"},
		{name: "model declaring efforts without medium gets no default", model: "uncatalogued", declared: []agents.ReasoningEffort{agents.ReasoningLow, agents.ReasoningHigh}},
		{name: "model declaring medium gets it by default", model: "uncatalogued", declared: []agents.ReasoningEffort{agents.ReasoningMedium}, want: agents.ReasoningMedium},
		{name: "declared efforts take precedence over the catalog", model: "catalogued", declared: []agents.ReasoningEffort{agents.ReasoningMax}, effort: "max", want: agents.ReasoningMax},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			model := newThinkingModel(tc.model)
			model.declared = tc.declared
			ctx := context.Background()
			if tc.effort != "" {
				ctx = services.WithReasoningEffort(ctx, tc.effort)
			}
			runTurn(t, model, nil, ctx)
			if tc.want == "" {
				require.Empty(t, model.recorded())
				return
			}
			require.Equal(t, []agents.ReasoningEffort{tc.want}, model.recorded())
		})
	}
}

func TestProcessMessage_ModelOverrideResolvedThroughRegistry(t *testing.T) {
	t.Parallel()

	defaultModel := newThinkingModel("catalogued")
	registered := newThinkingModel("catalogued")
	registry := agents.NewModelRegistry()
	require.NoError(t, registry.Register("registered", registered))

	runTurn(t, defaultModel, registry, services.WithModelOverride(context.Background(), "not-registered"))
	require.Len(t, defaultModel.recorded(), 1, "an unregistered model falls back to the default")
	require.Empty(t, registered.recorded())

	runTurn(t, defaultModel, registry, services.WithModelOverride(context.Background(), "registered"))
	require.Len(t, registered.recorded(), 1)
	require.Len(t, defaultModel.recorded(), 1)
}
