package spotlight

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/composables"
)

type permissionCheckingProvider struct{ pipelineTestProvider }

func (p *permissionCheckingProvider) StreamDocuments(ctx context.Context, scope ProviderScope, emit DocumentBatchEmitter) error {
	if err := composables.CanUserAll(ctx); err != nil {
		return nil // providers skip what the caller may not read
	}
	return p.pipelineTestProvider.StreamDocuments(ctx, scope, emit)
}

func TestIndexerPipelineSync_IndexesProvidersThatCheckPermissions(t *testing.T) {
	registry := NewProviderRegistry()
	registry.Register(&permissionCheckingProvider{pipelineTestProvider{id: "provider.checked", docs: []SearchDocument{{ID: "c-1"}}}})
	engine := &pipelineTestEngine{}

	err := NewIndexerPipeline(registry, engine, nil).Sync(context.Background(), uuid.New(), "en", "", 10, ScopeConfig{})
	require.NoError(t, err)
	require.Len(t, engine.batches, 1)
	require.Equal(t, "c-1", engine.batches[0][0].ID)
}
