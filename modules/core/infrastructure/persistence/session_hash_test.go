package persistence_test

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/stretchr/testify/require"
)

func TestSessionHashedStorage(t *testing.T) {
	f := setupTest(t)
	tx, err := composables.UseTx(f.Ctx)
	require.NoError(t, err)
	var userID uint
	err = tx.QueryRow(f.Ctx, `INSERT INTO users (type,first_name,last_name,email,phone,password,tenant_id,ui_language,created_at,updated_at) VALUES ('system','Test','User','hash@example.com','','unused',$1,'en',NOW(),NOW()) RETURNING id`, f.Tenant.ID).Scan(&userID)
	require.NoError(t, err)
	repository := persistence.NewSessionRepository()
	const token = "fake-browser-session-credential"
	entity := session.New(token, userID, f.Tenant.ID, "127.0.0.1", "test", session.WithAudience("test"))
	require.NoError(t, repository.Create(f.Ctx, entity))
	var stored string
	require.NoError(t, tx.QueryRow(f.Ctx, `SELECT token FROM sessions WHERE user_id=$1 AND tenant_id=$2`, userID, f.Tenant.ID).Scan(&stored))
	require.Equal(t, session.HashToken(token), stored)
	require.NotEqual(t, token, stored)
	for _, credential := range []string{stored, "sha256:" + stored} {
		_, err := repository.GetByToken(f.Ctx, credential)
		require.ErrorIs(t, err, persistence.ErrSessionNotFound)
		_, err = repository.GetByTokenAnyTenant(f.Ctx, credential)
		require.ErrorIs(t, err, persistence.ErrSessionNotFound)
		_, err = repository.GetByTokenAndAudience(f.Ctx, credential, "test")
		require.ErrorIs(t, err, persistence.ErrSessionNotFound)
	}
	got, err := repository.GetByToken(f.Ctx, token)
	require.NoError(t, err)
	require.Equal(t, token, got.Token())
	got, err = repository.GetByTokenAnyTenant(f.Ctx, token)
	require.NoError(t, err)
	require.Equal(t, token, got.Token())
	got, err = repository.GetByTokenAndAudience(f.Ctx, token, "test")
	require.NoError(t, err)
	require.Equal(t, token, got.Token())
	listed, err := repository.GetByUserID(f.Ctx, userID)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	require.Equal(t, session.TokenReference(token), listed[0].Token())
	require.NoError(t, repository.Update(f.Ctx, session.New(token, userID, f.Tenant.ID, "updated", "test", session.WithExpiresAt(time.Now().Add(time.Hour)))))
	_, err = repository.GetByReference(composables.WithTenantID(f.Ctx, uuid.New()), listed[0].Token())
	require.ErrorIs(t, err, persistence.ErrSessionNotFound)
	require.NoError(t, repository.UpdateByReference(f.Ctx, listed[0].Reference(), listed[0]))
	found, err := repository.GetPaginated(f.Ctx, &session.FindParams{Token: token})
	require.NoError(t, err)
	require.Len(t, found, 1)
	count, err := repository.DeleteAllExceptToken(f.Ctx, userID, token)
	require.NoError(t, err)
	require.Zero(t, count)
	require.NoError(t, repository.DeleteByReference(f.Ctx, listed[0].Reference()))
	_, err = repository.GetByToken(f.Ctx, token)
	require.ErrorIs(t, err, persistence.ErrSessionNotFound)
}

func TestSessionHashMigration(t *testing.T) {
	f := setupTest(t)
	tx, err := composables.UseTx(f.Ctx)
	require.NoError(t, err)
	_, err = tx.Exec(f.Ctx, `CREATE TEMP TABLE sessions (token text PRIMARY KEY); INSERT INTO sessions VALUES ('legacy-session-token'), ('restricted.legacy-token')`)
	require.NoError(t, err)
	migration, err := os.ReadFile("migrations/changes-1796700000.sql")
	require.NoError(t, err)
	up, down, ok := strings.Cut(string(migration), "-- +migrate Down")
	require.True(t, ok)
	_, err = tx.Exec(f.Ctx, up)
	require.NoError(t, err)
	var stored string
	require.NoError(t, tx.QueryRow(f.Ctx, `SELECT token FROM sessions WHERE token = $1`, session.HashToken("legacy-session-token")).Scan(&stored))
	require.Equal(t, session.HashToken("legacy-session-token"), stored)
	var restricted bool
	require.NoError(t, tx.QueryRow(f.Ctx, `SELECT is_restricted FROM sessions WHERE token = $1`, session.HashToken("restricted.legacy-token")).Scan(&restricted))
	require.True(t, restricted)
	require.NoError(t, tx.QueryRow(f.Ctx, `SELECT is_restricted FROM sessions WHERE token = $1`, stored).Scan(&restricted))
	require.False(t, restricted)
	_, err = tx.Exec(f.Ctx, down)
	require.NoError(t, err)
	var count int
	require.NoError(t, tx.QueryRow(f.Ctx, `SELECT count(*) FROM sessions`).Scan(&count))
	require.Zero(t, count)
}
