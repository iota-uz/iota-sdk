package runtimesettings_test

import (
	"context"
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/core"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	coreperms "github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/itf"
	"github.com/iota-uz/iota-sdk/pkg/rbac"
	"github.com/iota-uz/iota-sdk/pkg/runtimesettings"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	if err := os.Chdir("../.."); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

func setupTestRegistry(t *testing.T) *runtimesettings.Registry {
	t.Helper()
	reg := runtimesettings.NewRegistry()
	err := reg.Register(
		runtimesettings.Definition{
			Key:             "osago24.uzum_payouts",
			Group:           runtimesettings.Group{Key: "osago24", LabelKey: "Groups.Osago24", Order: 10},
			LabelKey:        "Osago24.UzumPayouts",
			DescriptionKey:  "Osago24.UzumPayouts.Desc",
			Type:            runtimesettings.TypeBool,
			Default:         false,
			ReadPermission:  coreperms.RuntimeSettingsRead,
			WritePermission: coreperms.RuntimeSettingsUpdate,
			RequireReason:   true,
		},
		runtimesettings.Definition{
			Key:             "insurance.brv",
			Group:           runtimesettings.Group{Key: "insurance", LabelKey: "Groups.Insurance", Order: 20},
			LabelKey:        "Insurance.BRV",
			Unit:            "UZS",
			Type:            runtimesettings.TypeInt64,
			Default:         int64(375000),
			ReadPermission:  coreperms.RuntimeSettingsRead,
			WritePermission: coreperms.RuntimeSettingsUpdate,
			Validate: func(v any) error {
				if v.(int64) <= 0 {
					return errors.New("BRV must be positive")
				}
				return nil
			},
		},
		runtimesettings.Definition{
			Key:             "analytics.threshold",
			Group:           runtimesettings.Group{Key: "analytics", LabelKey: "Groups.Analytics", Order: 30},
			LabelKey:        "Analytics.Threshold",
			Unit:            "%",
			Type:            runtimesettings.TypeFloat64,
			Default:         0.75,
			ReadPermission:  coreperms.RuntimeSettingsRead,
			WritePermission: coreperms.RuntimeSettingsUpdate,
		},
		runtimesettings.Definition{
			Key:             "edo.timeout",
			Group:           runtimesettings.Group{Key: "edo", LabelKey: "Groups.Edo", Order: 40},
			LabelKey:        "Edo.Timeout",
			Type:            runtimesettings.TypeDuration,
			Default:         15 * time.Second,
			ReadPermission:  coreperms.RuntimeSettingsRead,
			WritePermission: coreperms.RuntimeSettingsUpdate,
		},
		runtimesettings.Definition{
			Key:             "edo.banner",
			Group:           runtimesettings.Group{Key: "edo", LabelKey: "Groups.Edo", Order: 40},
			LabelKey:        "Edo.Banner",
			Type:            runtimesettings.TypeString,
			Default:         "default-banner",
			ReadPermission:  coreperms.RuntimeSettingsRead,
			WritePermission: coreperms.RuntimeSettingsUpdate,
		},
		runtimesettings.Definition{
			Key:      "edo.mode",
			Group:    runtimesettings.Group{Key: "edo", LabelKey: "Groups.Edo", Order: 40},
			LabelKey: "Edo.Mode",
			Type:     runtimesettings.TypeEnum,
			Options: []runtimesettings.EnumOption{
				{Value: "strict", LabelKey: "Mode.Strict"},
				{Value: "lenient", LabelKey: "Mode.Lenient"},
			},
			Default:         "strict",
			ReadPermission:  coreperms.RuntimeSettingsRead,
			WritePermission: coreperms.RuntimeSettingsUpdate,
		},
	)
	require.NoError(t, err)
	return reg
}

func setupPostgresEnv(t *testing.T) (*pgxpool.Pool, uuid.UUID) {
	t.Helper()
	env := itf.Setup(t, itf.WithComponents(core.NewComponent(&core.ModuleOptions{
		PermissionSchema: &rbac.PermissionSchema{Sets: []rbac.PermissionSet{}},
	})))
	return env.Pool, env.Tenant.ID
}

func TestPostgresStore_DefaultsOverridesHistoryAndReset(t *testing.T) {
	pool, tenantID := setupPostgresEnv(t)
	reg := setupTestRegistry(t)
	store := runtimesettings.NewStore(reg, pool)

	admin := user.New(
		"Alice", "Admin", nil, user.UILanguageEN,
		user.WithID(42),
		user.WithTenantID(tenantID),
		user.WithPermissions([]permission.Permission{coreperms.RuntimeSettingsRead, coreperms.RuntimeSettingsUpdate}),
	)
	ctx := composables.WithUser(composables.WithTenantID(context.Background(), tenantID), admin)

	// 1. Without any DB rows, typed getters return code defaults.
	b, err := store.GetBool(ctx, "osago24.uzum_payouts")
	require.NoError(t, err)
	assert.False(t, b)

	brv, err := store.GetInt64(ctx, "insurance.brv")
	require.NoError(t, err)
	assert.Equal(t, int64(375000), brv)

	th, err := store.GetFloat64(ctx, "analytics.threshold")
	require.NoError(t, err)
	assert.InDelta(t, 0.75, th, 1e-9)

	dur, err := store.GetDuration(ctx, "edo.timeout")
	require.NoError(t, err)
	assert.Equal(t, 15*time.Second, dur)

	banner, err := store.GetString(ctx, "edo.banner")
	require.NoError(t, err)
	assert.Equal(t, "default-banner", banner)

	mode, err := store.GetString(ctx, "edo.mode")
	require.NoError(t, err)
	assert.Equal(t, "strict", mode)

	// 2. Unregistered keys are rejected on read and write.
	_, err = store.GetBool(ctx, "unknown.key")
	require.ErrorIs(t, err, runtimesettings.ErrKeyNotRegistered)
	assert.Equal(t, serrors.NotFound, serrors.CodeOf(err))

	_, err = store.Set(ctx, "unknown.key", true, "test")
	require.ErrorIs(t, err, runtimesettings.ErrKeyNotRegistered)

	// 3. Wrong getter type is rejected.
	_, err = store.GetBool(ctx, "insurance.brv")
	require.ErrorIs(t, err, runtimesettings.ErrTypeMismatch)

	// 4. RequireReason is enforced on Set and Reset.
	_, err = store.Set(ctx, "osago24.uzum_payouts", true, "   ")
	require.ErrorIs(t, err, runtimesettings.ErrReasonRequired)

	// 5. Custom Validate hook error is preserved.
	_, err = store.Set(ctx, "insurance.brv", int64(-100), "")
	require.ErrorIs(t, err, runtimesettings.ErrValidationFailed)
	assert.Contains(t, err.Error(), "BRV must be positive")

	// 6. Save overrides across types and verify persistence, revisions, and history.
	res1, err := store.Set(ctx, "osago24.uzum_payouts", true, "Enable Uzum payouts", runtimesettings.WithExpectedRevision(0))
	require.NoError(t, err)
	assert.True(t, res1.IsOverridden)
	assert.Equal(t, int64(1), res1.Revision)
	assert.Equal(t, true, res1.Value)
	assert.Equal(t, "Alice Admin", res1.UpdatedByName)
	require.NotNil(t, res1.UpdatedBy)
	assert.Equal(t, int64(42), *res1.UpdatedBy)
	require.NotNil(t, res1.UpdatedAt)

	// Optimistic concurrency conflict with stale revision 0.
	_, err = store.Set(ctx, "osago24.uzum_payouts", false, "stale write", runtimesettings.WithExpectedRevision(0))
	require.ErrorIs(t, err, runtimesettings.ErrRevisionConflict)
	assert.Equal(t, serrors.Conflict, serrors.CodeOf(err))

	// Update with matching revision 1 -> revision 2.
	res2, err := store.Set(ctx, "osago24.uzum_payouts", false, "Pause temporarily", runtimesettings.WithExpectedRevision(1))
	require.NoError(t, err)
	assert.Equal(t, int64(2), res2.Revision)
	assert.Equal(t, false, res2.Value)

	// Set duration and enum overrides.
	_, err = store.Set(ctx, "edo.timeout", 2*time.Minute, "")
	require.NoError(t, err)
	dur, err = store.GetDuration(ctx, "edo.timeout")
	require.NoError(t, err)
	assert.Equal(t, 2*time.Minute, dur)

	_, err = store.Set(ctx, "edo.mode", "lenient", "")
	require.NoError(t, err)
	mode, err = store.GetString(ctx, "edo.mode")
	require.NoError(t, err)
	assert.Equal(t, "lenient", mode)

	// ListOverrides returns only overridden settings.
	overrides, err := store.ListOverrides(ctx)
	require.NoError(t, err)
	require.Len(t, overrides, 3)

	// Reset enforces RequireReason.
	_, err = store.Reset(ctx, "osago24.uzum_payouts", "")
	require.ErrorIs(t, err, runtimesettings.ErrReasonRequired)

	// Reset removes DB override and writes a reset history entry with a monotonic revision.
	resetRes, err := store.Reset(ctx, "osago24.uzum_payouts", "Back to code default", runtimesettings.WithExpectedRevision(2))
	require.NoError(t, err)
	assert.False(t, resetRes.IsOverridden)
	assert.Equal(t, int64(3), resetRes.Revision)
	assert.Equal(t, false, resetRes.Value)

	afterResetGet, err := store.Get(ctx, "osago24.uzum_payouts")
	require.NoError(t, err)
	assert.False(t, afterResetGet.IsOverridden)
	assert.Equal(t, int64(3), afterResetGet.Revision)

	// History is newest first and paginated.
	page1, err := store.History(ctx, "osago24.uzum_payouts", runtimesettings.HistoryOptions{Limit: 2, Offset: 0})
	require.NoError(t, err)
	assert.Equal(t, int64(3), page1.Total)
	assert.True(t, page1.HasMore)
	require.Len(t, page1.Items, 2)
	assert.Equal(t, runtimesettings.ActionReset, page1.Items[0].Action)
	assert.Equal(t, "Back to code default", page1.Items[0].Reason)
	assert.Equal(t, false, page1.Items[0].OldValue)
	assert.Equal(t, false, page1.Items[0].NewValue)
	assert.Equal(t, runtimesettings.ActionSet, page1.Items[1].Action)
	assert.Equal(t, true, page1.Items[1].OldValue)
	assert.Equal(t, false, page1.Items[1].NewValue)

	page2, err := store.History(ctx, "osago24.uzum_payouts", runtimesettings.HistoryOptions{Limit: 2, Offset: 2})
	require.NoError(t, err)
	assert.Equal(t, int64(3), page2.Total)
	assert.False(t, page2.HasMore)
	require.Len(t, page2.Items, 1)
	assert.Equal(t, runtimesettings.ActionSet, page2.Items[0].Action)
	assert.Equal(t, false, page2.Items[0].OldValue)
	assert.Equal(t, true, page2.Items[0].NewValue)
}

func TestPostgresStore_TenantIsolation(t *testing.T) {
	pool, tenantA := setupPostgresEnv(t)
	tenantB := uuid.New()
	_, err := pool.Exec(context.Background(), `INSERT INTO public.tenants (id, name, domain) VALUES ($1, 'Tenant B', 'b.example.com')`, tenantB)
	require.NoError(t, err)

	reg := setupTestRegistry(t)
	store := runtimesettings.NewStore(reg, pool)

	ctxA := composables.WithTenantID(context.Background(), tenantA)
	ctxB := composables.WithTenantID(context.Background(), tenantB)

	_, err = store.Set(ctxA, "insurance.brv", int64(412000), "Tenant A decree")
	require.NoError(t, err)

	valA, err := store.GetInt64(ctxA, "insurance.brv")
	require.NoError(t, err)
	assert.Equal(t, int64(412000), valA)

	valB, err := store.GetInt64(ctxB, "insurance.brv")
	require.NoError(t, err)
	assert.Equal(t, int64(375000), valB, "tenant B must remain at default")
}

func TestPostgresStore_CrossReplicaListenNotifyInvalidation(t *testing.T) {
	pool, tenantID := setupPostgresEnv(t)
	reg := setupTestRegistry(t)

	// Two independent store instances representing two replicas with a long TTL (1 minute)
	// so any fast update on replica2 proves LISTEN/NOTIFY invalidation worked, not TTL expiry.
	replica1 := runtimesettings.NewStore(reg, pool, runtimesettings.WithCacheTTL(time.Minute))
	replica2 := runtimesettings.NewStore(reg, pool, runtimesettings.WithCacheTTL(time.Minute))

	listenCtx, cancel := context.WithCancel(context.Background())
	stop, err := replica2.Start(listenCtx)
	require.NoError(t, err)
	t.Cleanup(func() {
		cancel()
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer stopCancel()
		_ = stop(stopCtx)
	})

	select {
	case <-replica2.ListenReady():
	case <-time.After(5 * time.Second):
		t.Fatal("replica2 LISTEN connection did not become ready")
	}

	ctx := composables.WithTenantID(context.Background(), tenantID)

	// Prime replica2's cache with the default value.
	v, err := replica2.GetInt64(ctx, "insurance.brv")
	require.NoError(t, err)
	assert.Equal(t, int64(375000), v)

	// Replica1 updates the setting.
	_, err = replica1.Set(ctx, "insurance.brv", int64(500000), "cross-replica update")
	require.NoError(t, err)

	// Replica2 must observe 500000 via LISTEN/NOTIFY well before the 1-minute TTL.
	require.Eventually(t, func() bool {
		got, err := replica2.GetInt64(ctx, "insurance.brv")
		return err == nil && got == 500000
	}, 5*time.Second, 20*time.Millisecond, "replica2 cache must invalidate on PostgreSQL NOTIFY")

	// Replica1 resets the setting back to default.
	_, err = replica1.Reset(ctx, "insurance.brv", "revert")
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		got, err := replica2.GetInt64(ctx, "insurance.brv")
		return err == nil && got == 375000
	}, 5*time.Second, 20*time.Millisecond, "replica2 cache must invalidate on reset NOTIFY")
}

func TestPostgresStore_CacheTTLExpiryAndRollbackSafety(t *testing.T) {
	pool, tenantID := setupPostgresEnv(t)
	reg := setupTestRegistry(t)

	var clock atomic.Int64
	base := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	clock.Store(base.UnixNano())

	store := runtimesettings.NewStore(
		reg,
		pool,
		runtimesettings.WithCacheTTL(5*time.Second),
		runtimesettings.WithNow(func() time.Time { return time.Unix(0, clock.Load()) }),
	)
	ctx := composables.WithTenantID(context.Background(), tenantID)

	// Prime cache with default.
	v, err := store.GetInt64(ctx, "insurance.brv")
	require.NoError(t, err)
	assert.Equal(t, int64(375000), v)

	// Mutate DB directly bypassing store (simulates missed NOTIFY).
	_, err = pool.Exec(ctx, `
		INSERT INTO public.runtime_settings (tenant_id, key, value_json, revision, updated_by_name)
		VALUES ($1, 'insurance.brv', '410000'::jsonb, 1, 'direct')
	`, tenantID)
	require.NoError(t, err)

	// Before TTL expires, cached value is still returned.
	v, err = store.GetInt64(ctx, "insurance.brv")
	require.NoError(t, err)
	assert.Equal(t, int64(375000), v)

	// Advance clock past TTL -> fresh DB read returns 410000.
	clock.Store(base.Add(6 * time.Second).UnixNano())
	v, err = store.GetInt64(ctx, "insurance.brv")
	require.NoError(t, err)
	assert.Equal(t, int64(410000), v)

	// Rolled-back transaction must NOT invalidate or leak uncommitted values.
	tx, err := pool.Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	txCtx, _ := composables.OwnTx(ctx, tx)
	_, err = store.Set(txCtx, "insurance.brv", int64(999999), "will rollback")
	require.NoError(t, err)

	// Inside the same tx, read sees uncommitted value.
	inTxVal, err := store.GetInt64(txCtx, "insurance.brv")
	require.NoError(t, err)
	assert.Equal(t, int64(999999), inTxVal)

	// Roll back -> outside tx still sees 410000.
	require.NoError(t, tx.Rollback(ctx))
	afterRollback, err := store.GetInt64(ctx, "insurance.brv")
	require.NoError(t, err)
	assert.Equal(t, int64(410000), afterRollback)
}

func TestPostgresStore_WritePermissionEnforcedWhenUserInContext(t *testing.T) {
	pool, tenantID := setupPostgresEnv(t)
	reg := setupTestRegistry(t)
	store := runtimesettings.NewStore(reg, pool)

	readOnlyUser := user.New(
		"Read", "Only", nil, user.UILanguageEN,
		user.WithID(7),
		user.WithTenantID(tenantID),
		user.WithPermissions([]permission.Permission{coreperms.RuntimeSettingsRead}),
	)
	ctx := composables.WithUser(composables.WithTenantID(context.Background(), tenantID), readOnlyUser)

	// Reads always work for business logic.
	val, err := store.GetInt64(ctx, "insurance.brv")
	require.NoError(t, err)
	assert.Equal(t, int64(375000), val)

	// Writes with a user lacking WritePermission are rejected.
	_, err = store.Set(ctx, "insurance.brv", int64(400000), "unauthorized")
	require.ErrorIs(t, err, runtimesettings.ErrPermissionDenied)
	assert.Equal(t, serrors.PermissionDenied, serrors.CodeOf(err))

	_, err = store.Reset(ctx, "insurance.brv", "unauthorized")
	require.ErrorIs(t, err, runtimesettings.ErrPermissionDenied)
}

func TestPostgresStore_RevisionNotReusedAfterReset(t *testing.T) {
	pool, tenantID := setupPostgresEnv(t)
	reg := setupTestRegistry(t)
	store := runtimesettings.NewStore(reg, pool)
	ctx := composables.WithTenantID(context.Background(), tenantID)

	// Client A sets override -> revision 1.
	resA, err := store.Set(ctx, "insurance.brv", int64(400000), "client A")
	require.NoError(t, err)
	assert.Equal(t, int64(1), resA.Revision)

	// Client B resets override -> revision 2.
	resetB, err := store.Reset(ctx, "insurance.brv", "client B reset", runtimesettings.WithExpectedRevision(1))
	require.NoError(t, err)
	assert.False(t, resetB.IsOverridden)
	assert.Equal(t, int64(2), resetB.Revision)

	// Client A's stale revision 1 (and initial revision 0) must fail against reset state.
	_, err = store.Set(ctx, "insurance.brv", int64(405000), "stale 1", runtimesettings.WithExpectedRevision(1))
	require.ErrorIs(t, err, runtimesettings.ErrRevisionConflict)
	_, err = store.Set(ctx, "insurance.brv", int64(405000), "stale 0", runtimesettings.WithExpectedRevision(0))
	require.ErrorIs(t, err, runtimesettings.ErrRevisionConflict)

	// Client B reads fresh revision (2) and recreates override -> revision 3.
	fresh, err := store.Get(ctx, "insurance.brv")
	require.NoError(t, err)
	assert.Equal(t, int64(2), fresh.Revision)

	recreated, err := store.Set(ctx, "insurance.brv", int64(420000), "client B recreate", runtimesettings.WithExpectedRevision(fresh.Revision))
	require.NoError(t, err)
	assert.Equal(t, int64(3), recreated.Revision)

	// Client A's stale revision 1 must still be rejected after recreation.
	_, err = store.Set(ctx, "insurance.brv", int64(405000), "stale overwrite", runtimesettings.WithExpectedRevision(1))
	require.ErrorIs(t, err, runtimesettings.ErrRevisionConflict)

	// Fresh read still permits update -> revision 4.
	updated, err := store.Set(ctx, "insurance.brv", int64(430000), "fresh update", runtimesettings.WithExpectedRevision(recreated.Revision))
	require.NoError(t, err)
	assert.Equal(t, int64(4), updated.Revision)
}

func TestPostgresStore_ConcurrentFirstWrites(t *testing.T) {
	pool, tenantID := setupPostgresEnv(t)
	reg := setupTestRegistry(t)
	store := runtimesettings.NewStore(reg, pool)
	ctx := composables.WithTenantID(context.Background(), tenantID)

	t.Run("conditional first writes produce one winner and one revision conflict", func(t *testing.T) {
		start := make(chan struct{})
		errs := make([]error, 2)
		revs := make([]int64, 2)

		var wg sync.WaitGroup
		for i := range 2 {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				<-start
				res, err := store.Set(ctx, "insurance.brv", int64(400000+idx*1000), "race", runtimesettings.WithExpectedRevision(0))
				errs[idx] = err
				revs[idx] = res.Revision
			}(i)
		}
		close(start)
		wg.Wait()

		var successes, conflicts int
		for i := range 2 {
			if errs[i] == nil {
				successes++
				assert.Equal(t, int64(1), revs[i])
			} else {
				require.ErrorIs(t, errs[i], runtimesettings.ErrRevisionConflict)
				conflicts++
			}
		}
		assert.Equal(t, 1, successes)
		assert.Equal(t, 1, conflicts)
	})

	t.Run("unconditional first writes both succeed sequentially", func(t *testing.T) {
		start := make(chan struct{})
		errs := make([]error, 2)
		revs := make([]int64, 2)

		var wg sync.WaitGroup
		for i := range 2 {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				<-start
				res, err := store.Set(ctx, "edo.banner", "banner-"+string(rune('A'+idx)), "race")
				errs[idx] = err
				revs[idx] = res.Revision
			}(i)
		}
		close(start)
		wg.Wait()

		require.NoError(t, errs[0])
		require.NoError(t, errs[1])
		assert.ElementsMatch(t, []int64{1, 2}, revs)
	})
}

func TestPostgresStore_HistoryMutationOrderAndOffsetPastEnd(t *testing.T) {
	pool, tenantID := setupPostgresEnv(t)
	reg := setupTestRegistry(t)
	store := runtimesettings.NewStore(reg, pool)
	ctx := composables.WithTenantID(context.Background(), tenantID)

	// Start txA FIRST (earlier transaction start timestamp), but mutate in txB first.
	txA, err := pool.Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = txA.Rollback(context.Background()) })
	txACtx, cbA := composables.OwnTx(ctx, txA)

	// Ensure distinct transaction start times.
	time.Sleep(10 * time.Millisecond)

	_, err = store.Set(ctx, "edo.banner", "first-mutation", "txB")
	require.NoError(t, err)

	_, err = store.Set(txACtx, "edo.banner", "second-mutation", "txA")
	require.NoError(t, err)
	require.NoError(t, txA.Commit(ctx))
	cbA.Run()

	// History must order by mutation order (ID DESC), placing txA's later mutation first.
	page, err := store.History(ctx, "edo.banner", runtimesettings.HistoryOptions{Limit: 10, Offset: 0})
	require.NoError(t, err)
	assert.Equal(t, int64(2), page.Total)
	assert.False(t, page.HasMore)
	require.Len(t, page.Items, 2)
	assert.Equal(t, "second-mutation", page.Items[0].NewValue)
	assert.Equal(t, "first-mutation", page.Items[1].NewValue)
	assert.Greater(t, page.Items[0].ID, page.Items[1].ID)

	// Offset beyond the last row still reports the accurate total.
	pastEnd, err := store.History(ctx, "edo.banner", runtimesettings.HistoryOptions{Limit: 10, Offset: 50})
	require.NoError(t, err)
	assert.Equal(t, int64(2), pastEnd.Total)
	assert.Empty(t, pastEnd.Items)
	assert.False(t, pastEnd.HasMore)
}

func TestPostgresStore_RejectsNULReasonAndUnownedTxAndNilPoolCacheBypass(t *testing.T) {
	pool, tenantID := setupPostgresEnv(t)
	reg := setupTestRegistry(t)
	store := runtimesettings.NewStore(reg, pool)
	ctx := composables.WithTenantID(context.Background(), tenantID)

	// NUL byte in reason is rejected before write on both Set and Reset.
	_, err := store.Set(ctx, "edo.banner", "ok", "bad\x00reason")
	require.ErrorIs(t, err, runtimesettings.ErrValidationFailed)
	assert.Equal(t, serrors.Invalid, serrors.CodeOf(err))

	_, err = store.Reset(ctx, "edo.banner", "bad\x00reason")
	require.ErrorIs(t, err, runtimesettings.ErrValidationFailed)
	assert.Equal(t, serrors.Invalid, serrors.CodeOf(err))

	// Unowned transaction (composables.WithTx without OwnTx/WithAfterCommit) is rejected before write.
	tx, err := pool.Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	unownedCtx := composables.WithTx(ctx, tx)

	_, err = store.Set(unownedCtx, "edo.banner", "unowned", "test")
	require.ErrorIs(t, err, composables.ErrNoCommitOwner)

	_, err = store.Reset(unownedCtx, "edo.banner", "test")
	require.ErrorIs(t, err, composables.ErrNoCommitOwner)
	require.NoError(t, tx.Rollback(ctx))

	// Nil-pool store does not cache across contexts and fails with ErrNoPool when context has no pool.
	nilPoolStore := runtimesettings.NewStore(reg, nil)
	ctxWithPool := composables.WithPool(ctx, pool)
	val, err := nilPoolStore.GetString(ctxWithPool, "edo.banner")
	require.NoError(t, err)
	assert.Equal(t, "default-banner", val)

	_, err = nilPoolStore.GetString(ctx, "edo.banner")
	require.ErrorIs(t, err, composables.ErrNoPool)
}
