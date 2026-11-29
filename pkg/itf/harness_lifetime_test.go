package itf

import (
	"bytes"
	"context"
	"reflect"
	"runtime"
	"runtime/pprof"
	"testing"
	"time"
	"weak"

	"github.com/iota-uz/iota-sdk/modules"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/controllers"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOpenHarnessClosesDashboardPool(t *testing.T) {
	healthChecks := func(t require.TestingT) int {
		var stacks bytes.Buffer
		require.NoError(t, pprof.Lookup("goroutine").WriteTo(&stacks, 2))
		return bytes.Count(stacks.Bytes(), []byte("pgxpool.(*Pool).backgroundHealthCheck("))
	}
	before := healthChecks(t)

	h := OpenHarness(t, HarnessConfig{Name: "dashboard_pool_lifetime_test", Components: modules.Components()})
	t.Cleanup(func() { require.NoError(t, h.Close()) })
	t.Run("dashboard installed", func(t *testing.T) {
		s := h.Scope(t)
		for _, controller := range s.App.Controllers() {
			if _, ok := controller.(*controllers.DashboardController); ok {
				return
			}
		}
		t.Fatal("core dashboard controller is missing")
	})
	require.NoError(t, h.Close())
	require.EventuallyWithT(t, func(collect *assert.CollectT) {
		require.LessOrEqual(collect, healthChecks(collect), before, "pgxpool health checks after closing the app")
	}, 3*time.Second, 10*time.Millisecond)
}

// Falsely green if the first scope commits: the second must see the same database without its writes.
func TestOpenHarnessRetainsDatabaseAndRollsBackScopes(t *testing.T) {
	h := OpenHarness(t, HarnessConfig{Name: "explicit_lifetime_test", Components: modules.Components()})
	t.Cleanup(func() { require.NoError(t, h.Close()) })
	var database string
	var poolClosed func() error
	t.Run("first", func(t *testing.T) {
		s := h.Scope(t)
		poolClosed = func() error { return s.Pool.Ping(context.Background()) }
		require.NoError(t, s.Tx.QueryRow(s.Ctx, "SELECT current_database()").Scan(&database))
		_, err := s.Tx.Exec(s.Ctx, "CREATE TABLE lifetime_probe (id integer)")
		require.NoError(t, err)
	})
	t.Run("second", func(t *testing.T) {
		s := h.Scope(t)
		var next string
		require.NoError(t, s.Tx.QueryRow(s.Ctx, "SELECT current_database()").Scan(&next))
		require.Equal(t, database, next)
		var exists bool
		require.NoError(t, s.Pool.QueryRow(context.Background(), "SELECT to_regclass('public.lifetime_probe') IS NOT NULL").Scan(&exists))
		require.False(t, exists)
	})
	require.NoError(t, h.Close())
	require.Error(t, poolClosed())
}

func TestParallelHarnessReleasesApplication(t *testing.T) {
	for _, tc := range []struct {
		name    string
		prepare func(*testing.T, *TestEnvironment)
	}{
		{name: "scope"},
		{name: "replacement", prepare: func(t *testing.T, env *TestEnvironment) {
			t.Helper()
			env.FreshTx(t)
		}},
		{name: "transaction", prepare: func(t *testing.T, env *TestEnvironment) {
			t.Helper()
			Transaction(t, env)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var app weak.Pointer[byte]
			t.Cleanup(func() {
				require.Eventually(t, func() bool {
					runtime.GC()
					return app.Value() == nil
				}, 5*time.Second, 10*time.Millisecond, "finished parallel test retained its application")
			})
			t.Run("parallel", func(t *testing.T) {
				t.Parallel()
				env := Setup(t, WithComponents(modules.Components()...))
				// The application's concrete type is private to package application.
				app = weak.Make((*byte)(reflect.ValueOf(env.App).UnsafePointer()))
				require.NotNil(t, app.Value())
				if tc.prepare != nil {
					tc.prepare(t, env)
				}
			})
		})
	}
}
