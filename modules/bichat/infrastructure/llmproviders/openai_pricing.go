// Package llmproviders provides this package.
package llmproviders

import (
	"slices"

	"github.com/iota-uz/iota-sdk/pkg/bichat/agents"
)

// openAISpec returns the ModelSpec for this OpenAI model and true when it is
// the model's catalog entry, or the provider default's and false when the name
// is not in the catalog.
func (m *OpenAIModel) openAISpec() (agents.ModelSpec, bool) {
	if spec, ok := agents.LookupModelSpec(agents.ProviderOpenAI, m.modelName); ok {
		return spec, true
	}
	if spec, ok := agents.DefaultModelSpecForProvider(agents.ProviderOpenAI); ok {
		return spec, false
	}
	return agents.SpecGPT55, false
}

// Info returns model metadata including capabilities from the shared catalog.
// A model whose name is not in the catalog borrows the provider default's
// context window, capabilities and pricing, but not its reasoning efforts: it
// offers those declared with WithReasoningEfforts, or none.
func (m *OpenAIModel) Info() agents.ModelInfo {
	spec, catalogued := m.openAISpec()
	info := spec.ToModelInfo(m.modelName)
	m.mu.RLock()
	declared := slices.Clone(m.reasoningEfforts)
	m.mu.RUnlock()
	switch {
	case len(declared) > 0:
		info.ReasoningEfforts = declared
	case !catalogued:
		info.ReasoningEfforts = nil
	}
	return info
}

// HasCapability checks if this model supports a specific capability.
func (m *OpenAIModel) HasCapability(capability agents.Capability) bool {
	return m.Info().HasCapability(capability)
}

// ModelParameters returns the model-level parameters sent to the API.
// Implements agents.ModelParameterReporter for observability.
func (m *OpenAIModel) ModelParameters() map[string]interface{} {
	return map[string]interface{}{
		"store": true,
	}
}

// Pricing returns pricing information for this OpenAI model from the shared catalog.
func (m *OpenAIModel) Pricing() agents.ModelPricing {
	spec, _ := m.openAISpec()
	return spec.Pricing
}
