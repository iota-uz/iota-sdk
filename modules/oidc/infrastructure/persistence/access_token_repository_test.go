package persistence_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/oidc/domain/entities/token"
	"github.com/iota-uz/iota-sdk/modules/oidc/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

func TestAccessTokenRepository_RevokeScopes(t *testing.T) {
	t.Parallel()
	env := setupTest(t)
	repo := persistence.NewAccessTokenRepository()
	expiresAt := time.Now().Add(time.Hour)
	for _, record := range []token.AccessToken{
		{JTIHash: "u1-a", UserID: 1, ClientID: "a", ExpiresAt: expiresAt},
		{JTIHash: "u1-b", UserID: 1, ClientID: "b", ExpiresAt: expiresAt},
		{JTIHash: "u2-a", UserID: 2, ClientID: "a", ExpiresAt: expiresAt},
	} {
		require.NoError(t, repo.Create(env.Ctx, record))
	}
	requireRevoked := func(want map[string]bool) {
		t.Helper()
		for hash, revoked := range want {
			stored, err := repo.GetByJTIHash(env.Ctx, hash)
			require.NoError(t, err)
			require.Equal(t, revoked, stored.RevokedAt != nil, hash)
		}
	}

	requireRevoked(map[string]bool{"u1-a": false, "u1-b": false, "u2-a": false})
	require.NoError(t, repo.RevokeByUserAndClient(env.Ctx, 1, "a"))
	requireRevoked(map[string]bool{"u1-a": true, "u1-b": false, "u2-a": false})
	require.NoError(t, repo.RevokeByUserID(env.Ctx, 1))
	requireRevoked(map[string]bool{"u1-a": true, "u1-b": true, "u2-a": false})
}

func TestAccessTokenRepository_RevokeIsIdempotent(t *testing.T) {
	t.Parallel()
	env := setupTest(t)
	repo := persistence.NewAccessTokenRepository()
	_, err := repo.GetByJTIHash(env.Ctx, "unrecorded")
	require.True(t, serrors.HasCode(err, serrors.NotFound))

	record := token.AccessToken{JTIHash: "unrecorded", UserID: 1, ClientID: "a", ExpiresAt: time.Now().Add(time.Hour)}
	require.NoError(t, repo.Revoke(env.Ctx, record))
	_, err = env.Tx.Exec(env.Ctx, `UPDATE oidc.access_tokens SET revoked_at = NOW() - INTERVAL '5 minutes'`)
	require.NoError(t, err)
	first, err := repo.GetByJTIHash(env.Ctx, "unrecorded")
	require.NoError(t, err)
	require.NoError(t, repo.Revoke(env.Ctx, record))
	second, err := repo.GetByJTIHash(env.Ctx, "unrecorded")
	require.NoError(t, err)
	require.Equal(t, first.RevokedAt, second.RevokedAt)
}

// Falsely green if a revoked token that is still alive, or one inside the
// clock skew margin, is purged with the expired ones.
func TestAccessTokenRepository_CreatePurgesExpiredInBatches(t *testing.T) {
	t.Parallel()
	env := setupTest(t)
	repo := persistence.NewAccessTokenRepository()
	now := time.Now()
	require.NoError(t, repo.Revoke(env.Ctx, token.AccessToken{JTIHash: "revoked", UserID: 1, ClientID: "a", ExpiresAt: now.Add(time.Hour)}))
	require.NoError(t, repo.Revoke(env.Ctx, token.AccessToken{JTIHash: "just-expired", UserID: 1, ClientID: "a", ExpiresAt: now.Add(-time.Minute)}))
	_, err := env.Tx.Exec(env.Ctx, `
		INSERT INTO oidc.access_tokens (jti_hash, user_id, client_id, expires_at)
		SELECT 'expired-' || n, 1, 'a', NOW() - INTERVAL '2 hours' FROM generate_series(1, 150) n`)
	require.NoError(t, err)

	for i, want := range []int{50, 0} {
		require.NoError(t, repo.Create(env.Ctx, token.AccessToken{
			JTIHash: fmt.Sprintf("new-%d", i), UserID: 1, ClientID: "a", ExpiresAt: now.Add(time.Hour),
		}))
		var left int
		require.NoError(t, env.Tx.QueryRow(env.Ctx,
			`SELECT count(*) FROM oidc.access_tokens WHERE jti_hash LIKE 'expired-%'`).Scan(&left))
		require.Equal(t, want, left)
	}
	for _, hash := range []string{"revoked", "just-expired", "new-0", "new-1"} {
		_, err := repo.GetByJTIHash(env.Ctx, hash)
		require.NoError(t, err, hash)
	}
}
