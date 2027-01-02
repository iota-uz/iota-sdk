package application_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/itf"
)

func TestRuntimeSettingsMigrationUpAndDown(t *testing.T) {
	const baselineID = "changes-0001-baseline.sql"
	const runtimeSettingsID = "changes-1796100001-runtime-settings.sql"

	baseline, err := os.ReadFile(filepath.Join(sdkMigrationsDir, baselineID))
	require.NoError(t, err)
	migration, err := os.ReadFile(filepath.Join(sdkMigrationsDir, runtimeSettingsID))
	require.NoError(t, err)

	ctx := context.Background()
	db := newScratchDatabase(t, itf.LoadDBConfigFromEnv(), "runtime_settings_mig")
	dir := writeMigrations(t, map[string]string{
		baselineID:        string(baseline),
		runtimeSettingsID: string(migration),
	})
	manager := newManager(db.pool, dir)

	require.NoError(t, manager.Run(ctx))
	require.True(t, relationExists(t, db.pool, "public.runtime_settings"))
	require.True(t, relationExists(t, db.pool, "public.runtime_settings_history"))

	require.NoError(t, manager.Rollback(ctx, 1))
	require.False(t, relationExists(t, db.pool, "public.runtime_settings"))
	require.False(t, relationExists(t, db.pool, "public.runtime_settings_history"))

	require.NoError(t, manager.Run(ctx))
	require.True(t, relationExists(t, db.pool, "public.runtime_settings"))
	require.True(t, relationExists(t, db.pool, "public.runtime_settings_history"))
	require.Equal(t, []string{baselineID, runtimeSettingsID}, appliedMigrationIDs(t, db.pool))
}
