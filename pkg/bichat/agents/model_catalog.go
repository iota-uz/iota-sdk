// Package agents provides this package.
package agents

import (
	"slices"
	"strings"
	"sync"
)

// ModelSpec is the canonical metadata for a model (pricing, context window, capabilities).
// Providers resolve model names to a spec and expose it via Model.Info() and Model.Pricing().
type ModelSpec struct {
	Name                   string
	Provider               string
	ContextWindow          int
	Capabilities           []Capability
	ReasoningEffortOptions []ReasoningEffort
	Pricing                ModelPricing
}

// ToModelInfo returns ModelInfo for this spec, using the given display name.
// Use the requested model name (e.g. "gpt-5.2-2025-12-11") so observability shows the actual model used.
// Capabilities are copied so the returned struct is safe from mutation by callers.
func (s ModelSpec) ToModelInfo(displayName string) ModelInfo {
	name := displayName
	if name == "" {
		name = s.Name
	}
	caps := make([]Capability, len(s.Capabilities))
	copy(caps, s.Capabilities)
	return ModelInfo{
		Name:             name,
		Provider:         s.Provider,
		ContextWindow:    s.ContextWindow,
		Capabilities:     caps,
		ReasoningEfforts: slices.Clone(s.ReasoningEffortOptions),
	}
}

var (
	catalogMu         sync.RWMutex
	modelCatalog      = make(map[string]map[string]ModelSpec) // provider -> name -> spec
	defaultByProvider = make(map[string]string)               // provider -> default model name
)

// RegisterModelSpec registers a model spec under a provider and one or more names.
// The first non-blank name is the canonical name; additional names are aliases (e.g. versioned IDs).
// If defaultForProvider is true, this model becomes the default for the provider (using first non-blank name).
// Empty provider or nil/empty names are ignored.
func RegisterModelSpec(provider string, names []string, spec ModelSpec, defaultForProvider bool) {
	provider = normalizeCatalogKey(provider)
	if provider == "" || len(names) == 0 {
		return
	}
	catalogMu.Lock()
	defer catalogMu.Unlock()
	if modelCatalog[provider] == nil {
		modelCatalog[provider] = make(map[string]ModelSpec)
	}
	var firstKey string
	for _, n := range names {
		key := normalizeCatalogKey(n)
		if key == "" {
			continue
		}
		if firstKey == "" {
			firstKey = key
		}
		modelCatalog[provider][key] = spec
	}
	if defaultForProvider && firstKey != "" {
		defaultByProvider[provider] = firstKey
	}
}

func normalizeCatalogKey(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

// LookupModelSpec returns the ModelSpec for the given provider and model name.
// Provider and name are normalized (lowercase, trimmed), as registration
// normalizes them.
// Returns (spec, true) if found, (ModelSpec{}, false) otherwise.
func LookupModelSpec(provider, modelName string) (ModelSpec, bool) {
	catalogMu.RLock()
	defer catalogMu.RUnlock()
	key := normalizeCatalogKey(modelName)
	byName, ok := modelCatalog[normalizeCatalogKey(provider)]
	if !ok {
		return ModelSpec{}, false
	}
	if spec, ok := byName[key]; ok {
		return spec, true
	}
	return ModelSpec{}, false
}

// DefaultModelForProvider returns the default model name for the provider (e.g. "gpt-5.2" for "openai").
// Returns ("", false) if the provider has no default.
func DefaultModelForProvider(provider string) (string, bool) {
	catalogMu.RLock()
	defer catalogMu.RUnlock()
	name, ok := defaultByProvider[normalizeCatalogKey(provider)]
	return name, ok
}

// DefaultModelSpecForProvider returns the default model spec for the provider.
// Returns (spec, true) if the provider has a default and it is registered; (ModelSpec{}, false) otherwise.
func DefaultModelSpecForProvider(provider string) (ModelSpec, bool) {
	name, ok := DefaultModelForProvider(provider)
	if !ok {
		return ModelSpec{}, false
	}
	return LookupModelSpec(provider, name)
}

// ReasoningEffortOptionsForModel returns the available reasoning effort options for a model.
// Returns nil if the model is not in the catalog or has no reasoning support.
func ReasoningEffortOptionsForModel(provider, modelName string) []ReasoningEffort {
	spec, ok := LookupModelSpec(provider, modelName)
	if !ok {
		return nil
	}
	return spec.ReasoningEffortOptions
}

// ReasoningEffortsForModelInfo returns the reasoning efforts a request may
// select for a model: those the model declares in ModelInfo.ReasoningEfforts,
// else its catalog entry's options. Nil means the model accepts no
// per-request effort.
func ReasoningEffortsForModelInfo(info ModelInfo) []ReasoningEffort {
	if len(info.ReasoningEfforts) > 0 {
		return slices.Clone(info.ReasoningEfforts)
	}
	return slices.Clone(ReasoningEffortOptionsForModel(info.Provider, info.Name))
}

// ReasoningEffortOptionsStrings converts reasoning effort options to plain strings.
func ReasoningEffortOptionsStrings(opts []ReasoningEffort) []string {
	if len(opts) == 0 {
		return nil
	}
	out := make([]string, len(opts))
	for i, o := range opts {
		out[i] = string(o)
	}
	return out
}
