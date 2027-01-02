package spotlight

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

type registryOrderTestProvider struct {
	StaticProvider
}

func (p registryOrderTestProvider) StreamDocuments(context.Context, ProviderScope, DocumentBatchEmitter) error {
	return nil
}

func TestProviderRegistryAllOrdersByPriorityThenID(t *testing.T) {
	registry := NewProviderRegistry()
	registry.Register(registryOrderTestProvider{StaticProvider{ID: "gamma", IndexPriority: 100, EntityType: "gamma"}})
	registry.Register(registryOrderTestProvider{StaticProvider{ID: "alpha", IndexPriority: 300, EntityType: "alpha"}})
	registry.Register(registryOrderTestProvider{StaticProvider{ID: "beta", IndexPriority: 300, EntityType: "beta"}})
	registry.Register(registryOrderTestProvider{StaticProvider{ID: "delta", IndexPriority: 50, EntityType: "delta"}})

	providers := registry.All()
	ids := make([]string, 0, len(providers))
	for _, provider := range providers {
		ids = append(ids, provider.ProviderID())
	}

	require.Equal(t, []string{"alpha", "beta", "gamma", "delta"}, ids)
	require.Equal(t, ProviderCapabilities{EntityTypes: []string{"alpha"}, IndexPriority: 300}, providers[0].Capabilities())
}
