package spotlight

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/pkg/composables"
)

type permissionCheckingProvider struct{ pipelineTestProvider }

func isSystemWork(ctx context.Context) bool {
	_, err := composables.UseUser(ctx)
	return err != nil && composables.CanUserAll(ctx) == nil
}

func (p *permissionCheckingProvider) StreamDocuments(ctx context.Context, scope ProviderScope, emit DocumentBatchEmitter) error {
	if !isSystemWork(ctx) {
		return nil // providers skip what the caller may not read
	}
	return p.pipelineTestProvider.StreamDocuments(ctx, scope, emit)
}

func TestIndexerPipelineSync_IndexesProvidersThatCheckPermissions(t *testing.T) {
	email, err := internet.NewEmail("reader@example.test")
	require.NoError(t, err)
	starter := user.New("Index", "Starter", email, user.UILanguageEN)
	for name, ctx := range map[string]context.Context{
		"background":          context.Background(),
		"started by a person": composables.WithUser(context.Background(), starter),
	} {
		t.Run(name, func(t *testing.T) {
			registry := NewProviderRegistry()
			registry.Register(&permissionCheckingProvider{pipelineTestProvider{id: "provider.checked", docs: []SearchDocument{{ID: "c-1"}}}})
			engine := &pipelineTestEngine{}

			err := NewIndexerPipeline(registry, engine, nil).Sync(ctx, uuid.New(), "en", "", 10, ScopeConfig{})
			require.NoError(t, err)
			require.Len(t, engine.batches, 1)
			require.Equal(t, "c-1", engine.batches[0][0].ID)
		})
	}
}
