package application_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/itf"
)

func TestOIDCClientLifetimeMigration(t *testing.T) {
	const baselineID = "changes-0001-baseline.sql"
	const lifetimeID = "changes-1796000001.sql"
	baseline, err := os.ReadFile(filepath.Join(sdkMigrationsDir, baselineID))
	require.NoError(t, err)
	migration, err := os.ReadFile(filepath.Join(sdkMigrationsDir, lifetimeID))
	require.NoError(t, err)

	ctx := context.Background()
	db := newScratchDatabase(t, itf.LoadDBConfigFromEnv(), "oidc_lifetimes")
	dir := writeMigrations(t, map[string]string{baselineID: string(baseline)})
	manager := newManager(db.pool, dir)
	require.NoError(t, manager.Run(ctx))

	_, err = db.pool.Exec(ctx, `
		INSERT INTO oidc.clients (client_id, name, application_type, redirect_uris, access_token_lifetime, refresh_token_lifetime)
		VALUES ('explicit', 'Explicit defaults', 'web', '{}', INTERVAL '1 hour', INTERVAL '720 hours'),
		       ('custom', 'Custom values', 'web', '{}', INTERVAL '42 minutes', INTERVAL '36 hours'),
		       ('inherit', 'Inherited values', 'web', '{}', NULL, NULL),
		       ('mixed', 'Mixed values', 'web', '{}', NULL, INTERVAL '720 hours')
	`)
	require.NoError(t, err)

	assertLifetimes := func(clientID string, accessMinutes, refreshMinutes int) {
		t.Helper()
		var access, refresh int
		err := db.pool.QueryRow(ctx, `
			SELECT COALESCE(EXTRACT(EPOCH FROM access_token_lifetime) / 60, -1)::int,
			       COALESCE(EXTRACT(EPOCH FROM refresh_token_lifetime) / 60, -1)::int
			FROM oidc.clients WHERE client_id = $1
		`, clientID).Scan(&access, &refresh)
		require.NoError(t, err)
		require.Equal(t, accessMinutes, access, "%s access token lifetime in minutes", clientID)
		require.Equal(t, refreshMinutes, refresh, "%s refresh token lifetime in minutes", clientID)
	}
	assertExisting := func() {
		t.Helper()
		assertLifetimes("explicit", 60, 43200)
		assertLifetimes("custom", 42, 2160)
		assertLifetimes("inherit", -1, -1)
		assertLifetimes("mixed", -1, 43200)
	}

	require.NoError(t, os.WriteFile(filepath.Join(dir, lifetimeID), migration, 0o600))
	require.NoError(t, manager.Run(ctx))
	assertExisting()

	insertClient := func(clientID string) {
		t.Helper()
		_, err := db.pool.Exec(ctx, `
			INSERT INTO oidc.clients (client_id, name, application_type, redirect_uris)
			VALUES ($1, $1, 'web', '{}')
		`, clientID)
		require.NoError(t, err)
	}
	insertClient("after-up")
	assertLifetimes("after-up", -1, -1)

	require.NoError(t, manager.Rollback(ctx, 1))
	assertExisting()
	assertLifetimes("after-up", -1, -1)
	insertClient("after-down")
	assertLifetimes("after-down", 60, 43200)

	require.NoError(t, manager.Run(ctx))
	assertExisting()
	assertLifetimes("after-up", -1, -1)
	assertLifetimes("after-down", 60, 43200)
	require.Equal(t, []string{baselineID, lifetimeID}, appliedMigrationIDs(t, db.pool))
}

func TestOIDCAccessTokensMigration(t *testing.T) {
	const baselineID = "changes-0001-baseline.sql"
	const accessTokensID = "changes-1798887900-oidc-access-tokens.sql"
	files := map[string]string{}
	for _, id := range []string{baselineID, accessTokensID} {
		body, err := os.ReadFile(filepath.Join(sdkMigrationsDir, id))
		require.NoError(t, err)
		files[id] = string(body)
	}

	ctx := context.Background()
	db := newScratchDatabase(t, itf.LoadDBConfigFromEnv(), "oidc_access_tokens")
	manager := newManager(db.pool, writeMigrations(t, files))
	require.NoError(t, manager.Run(ctx))
	require.True(t, relationExists(t, db.pool, "oidc.access_tokens"))
	require.NoError(t, manager.Rollback(ctx, 1))
	require.False(t, relationExists(t, db.pool, "oidc.access_tokens"))
	require.NoError(t, manager.Run(ctx))
	require.True(t, relationExists(t, db.pool, "oidc.access_tokens"))
}
