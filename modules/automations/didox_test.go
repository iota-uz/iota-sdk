package automations

import (
	"context"
	"embed"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/automation/catalog"
	"github.com/iota-uz/iota-sdk/pkg/automation/connectors/didox"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/iota-uz/iota-sdk/pkg/itf"
)

type didoxTestDatabase struct{ pool *pgxpool.Pool }

func (didoxTestDatabase) Descriptor() composition.Descriptor {
	return composition.Descriptor{Name: "didox-test-db"}
}

func (didoxTestDatabase) LocaleFS() []*embed.FS { return nil }

func (d didoxTestDatabase) Build(b *composition.Builder) error {
	composition.Provide[*pgxpool.Pool](b, func() *pgxpool.Pool { return d.pool })
	return nil
}

func TestDidoxDocumentLockLeavesSingleConnectionPoolAvailable(t *testing.T) {
	h := itf.NewHarness(t, itf.HarnessConfig{Name: "didox_document_lock"})
	poolConfig := h.Scope(t).Pool.Config()
	poolConfig.MinConns, poolConfig.MaxConns = 0, 1
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	require.NoError(t, err)
	defer pool.Close()

	engine := composition.NewEngine()
	require.NoError(t, engine.Register(didoxTestDatabase{pool}))
	container, err := engine.Compile(composition.NewBuildContext(nil))
	require.NoError(t, err)
	first := didoxDocumentLock{container: container, slots: make(chan struct{}, 1)}
	second := didoxDocumentLock{container: container, slots: make(chan struct{}, 1)}
	session := didox.Session{TenantID: uuid.New(), ConnectionID: uuid.New()}
	checkPool := func() error { return pool.Ping(ctx) }

	require.NoError(t, first.WithDocumentLock(ctx, session, "doc", func() error {
		require.NoError(t, checkPool())
		err := second.WithDocumentLock(ctx, session, "doc", func() error {
			t.Error("the document lock was acquired twice")
			return nil
		})
		var failure *catalog.CallError
		require.ErrorAs(t, err, &failure)
		assert.Equal(t, catalog.CallOutcomeUnknown, failure.Code)
		return nil
	}))
	require.NoError(t, second.WithDocumentLock(ctx, session, "doc", checkPool))
}
