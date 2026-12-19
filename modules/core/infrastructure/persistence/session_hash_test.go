package persistence_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/itf"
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

// insertLegacySession writes a row the way releases before hashed storage did:
// the raw credential in sessions.token and is_restricted left at its default.
func insertLegacySession(t *testing.T, f *itf.TestEnvironment, token string, userID uint, ip string) {
	t.Helper()
	tx, err := composables.UseTx(f.Ctx)
	require.NoError(t, err)
	_, err = tx.Exec(f.Ctx, `INSERT INTO sessions (token, user_id, expires_at, ip, user_agent, created_at, tenant_id, audience, status, is_restricted)
		VALUES ($1, $2, NOW() + interval '1 hour', $3, 'legacy', NOW(), $4, 'test', 'active', false)`, token, userID, ip, f.Tenant.ID)
	require.NoError(t, err)
}

// setupLegacySessions drops the hashed-token check, as during the expand phase
// of a rolling upgrade, and returns a user to own sessions.
func setupLegacySessions(t *testing.T) (*itf.TestEnvironment, uint) {
	t.Helper()
	f := setupTest(t)
	tx, err := composables.UseTx(f.Ctx)
	require.NoError(t, err)
	_, err = tx.Exec(f.Ctx, `ALTER TABLE sessions DROP CONSTRAINT IF EXISTS sessions_token_hash_check`)
	require.NoError(t, err)
	var userID uint
	err = tx.QueryRow(f.Ctx, `INSERT INTO users (type,first_name,last_name,email,phone,password,tenant_id,ui_language,created_at,updated_at) VALUES ('system','Legacy','User','legacy@example.com','','unused',$1,'en',NOW(),NOW()) RETURNING id`, f.Tenant.ID).Scan(&userID)
	require.NoError(t, err)
	return f, userID
}

func storedSessionCount(t *testing.T, f *itf.TestEnvironment, tokens ...string) int {
	t.Helper()
	tx, err := composables.UseTx(f.Ctx)
	require.NoError(t, err)
	var count int
	require.NoError(t, tx.QueryRow(f.Ctx, `SELECT count(*) FROM sessions WHERE token = ANY($1)`, tokens).Scan(&count))
	return count
}

func TestSessionLegacyTokensDisabledByDefault(t *testing.T) {
	f, userID := setupLegacySessions(t)
	repository := persistence.NewSessionRepository()
	const legacy = "legacy-session-without-opt-in"
	insertLegacySession(t, f, legacy, userID, "10.0.0.1")
	_, err := repository.GetByToken(f.Ctx, legacy)
	require.ErrorIs(t, err, persistence.ErrSessionNotFound)
	_, err = repository.GetByReference(f.Ctx, session.TokenReference(legacy))
	require.ErrorIs(t, err, persistence.ErrSessionNotFound)
	require.ErrorIs(t, repository.DeleteByReference(f.Ctx, session.TokenReference(legacy)), persistence.ErrSessionNotFound)
	// Lists still never expose the raw token.
	listed, err := repository.GetByUserID(f.Ctx, userID)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	require.Equal(t, session.TokenReference(legacy), listed[0].Reference())
}

func TestSessionLegacyRawTokenDualRead(t *testing.T) {
	f, userID := setupLegacySessions(t)
	repository := persistence.NewSessionRepository(persistence.WithLegacyTokens(true))
	const (
		legacy     = "legacy-browser-session-credential"
		restricted = session.RestrictedTokenPrefix + "legacy"
	)
	insertLegacySession(t, f, legacy, userID, "10.0.0.1")
	insertLegacySession(t, f, restricted, userID, "10.0.0.2")

	for _, token := range []string{legacy, restricted} {
		wantRestricted := token == restricted
		got, err := repository.GetByToken(f.Ctx, token)
		require.NoError(t, err)
		require.Equal(t, token, got.Token())
		require.Equal(t, wantRestricted, got.IsRestricted())
		got, err = repository.GetByToken(composables.WithTx(context.Background(), f.Tx), token)
		require.NoError(t, err, "lookup without tenant in context")
		require.Equal(t, token, got.Token())
		got, err = repository.GetByTokenAnyTenant(f.Ctx, token)
		require.NoError(t, err)
		require.Equal(t, token, got.Token())
		require.Equal(t, wantRestricted, got.IsRestricted())
		got, err = repository.GetByTokenAndAudience(f.Ctx, token, "test")
		require.NoError(t, err)
		require.Equal(t, token, got.Token())
		require.Equal(t, wantRestricted, got.IsRestricted())
		_, err = repository.GetByTokenAndAudience(f.Ctx, token, "other")
		require.ErrorIs(t, err, persistence.ErrSessionNotFound)
		_, err = repository.GetByToken(composables.WithTenantID(f.Ctx, uuid.New()), token)
		require.ErrorIs(t, err, persistence.ErrSessionNotFound)

		found, err := repository.GetPaginated(f.Ctx, &session.FindParams{Token: token})
		require.NoError(t, err)
		require.Len(t, found, 1)
		require.Equal(t, session.TokenReference(token), found[0].Reference())
		require.Equal(t, session.TokenReference(token), found[0].Token())
		require.False(t, found[0].HasCredential())
		require.Equal(t, wantRestricted, found[0].IsRestricted())
		count, err := repository.CountFound(f.Ctx, &session.FindParams{Token: token})
		require.NoError(t, err)
		require.EqualValues(t, 1, count)

		byReference, err := repository.GetByReference(f.Ctx, session.TokenReference(token))
		require.NoError(t, err)
		require.Equal(t, session.TokenReference(token), byReference.Reference())
		require.Equal(t, wantRestricted, byReference.IsRestricted())

		// Reference operations stay inside the tenant.
		otherTenant := composables.WithTenantID(f.Ctx, uuid.New())
		_, err = repository.GetByReference(otherTenant, session.TokenReference(token))
		require.ErrorIs(t, err, persistence.ErrSessionNotFound)
		require.NoError(t, repository.UpdateByReference(otherTenant, session.TokenReference(token), session.New(token, userID, f.Tenant.ID, "other-tenant", "test")))
		unchanged, err := repository.GetByToken(f.Ctx, token)
		require.NoError(t, err)
		require.NotEqual(t, "other-tenant", unchanged.IP())
		require.ErrorIs(t, repository.DeleteByReference(otherTenant, session.TokenReference(token)), persistence.ErrSessionNotFound)
		require.Equal(t, 1, storedSessionCount(t, f, token))
	}

	// Digests and references of legacy credentials never authenticate.
	for _, credential := range []string{session.HashToken(legacy), session.TokenReference(legacy)} {
		_, err := repository.GetByToken(f.Ctx, credential)
		require.ErrorIs(t, err, persistence.ErrSessionNotFound)
		_, err = repository.GetByTokenAnyTenant(f.Ctx, credential)
		require.ErrorIs(t, err, persistence.ErrSessionNotFound)
		_, err = repository.GetByTokenAndAudience(f.Ctx, credential, "test")
		require.ErrorIs(t, err, persistence.ErrSessionNotFound)
		found, err := repository.GetPaginated(f.Ctx, &session.FindParams{Token: credential})
		require.NoError(t, err)
		require.Empty(t, found)
	}

	all, err := repository.GetPaginated(f.Ctx, &session.FindParams{})
	require.NoError(t, err)
	require.Len(t, all, 2)
	total, err := repository.CountFound(f.Ctx, &session.FindParams{})
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	listed, err := repository.GetByUserID(f.Ctx, userID)
	require.NoError(t, err)
	require.Len(t, listed, 2)
	for _, s := range append(all, listed...) {
		require.NotContains(t, []string{legacy, restricted}, s.Token(), "raw legacy token leaked")
		require.Contains(t, []string{session.TokenReference(legacy), session.TokenReference(restricted)}, s.Reference())
	}

	// Update by credential and by reference reach the legacy rows.
	require.NoError(t, repository.Update(f.Ctx, session.New(legacy, userID, f.Tenant.ID, "updated", "test", session.WithAudience("test"))))
	got, err := repository.GetByToken(f.Ctx, legacy)
	require.NoError(t, err)
	require.Equal(t, "updated", got.IP())
	byReference, err := repository.GetByReference(f.Ctx, session.TokenReference(restricted))
	require.NoError(t, err)
	updated := session.New(restricted, userID, f.Tenant.ID, "by-reference", "test", session.WithAudience("test"))
	require.NoError(t, repository.UpdateByReference(f.Ctx, byReference.Reference(), updated))
	got, err = repository.GetByToken(f.Ctx, restricted)
	require.NoError(t, err)
	require.Equal(t, "by-reference", got.IP())
	require.True(t, got.IsRestricted())

	// Revoke the restricted legacy session by reference, as /settings/sessions does.
	require.NoError(t, repository.DeleteByReference(f.Ctx, session.TokenReference(restricted)))
	_, err = repository.GetByToken(f.Ctx, restricted)
	require.ErrorIs(t, err, persistence.ErrSessionNotFound)
	require.Zero(t, storedSessionCount(t, f, restricted))

	// Signing out other sessions keeps the current legacy one.
	const current = "fresh-hashed-session-credential"
	require.NoError(t, repository.Create(f.Ctx, session.New(current, userID, f.Tenant.ID, "127.0.0.1", "test", session.WithAudience("test"))))
	deleted, err := repository.DeleteAllExceptToken(f.Ctx, userID, legacy)
	require.NoError(t, err)
	require.Equal(t, 1, deleted)
	_, err = repository.GetByToken(f.Ctx, legacy)
	require.NoError(t, err)
	_, err = repository.GetByToken(f.Ctx, current)
	require.ErrorIs(t, err, persistence.ErrSessionNotFound)

	require.NoError(t, repository.Delete(f.Ctx, legacy))
	_, err = repository.GetByToken(f.Ctx, legacy)
	require.ErrorIs(t, err, persistence.ErrSessionNotFound)
	require.Zero(t, storedSessionCount(t, f, legacy))
}

// A credential stored in both formats is only possible when a host writes shadow
// rows; every operation still treats it as one session.
func TestSessionLegacyAndHashedRowsResolveToOneSession(t *testing.T) {
	f, userID := setupLegacySessions(t)
	repository := persistence.NewSessionRepository(persistence.WithLegacyTokens(true))
	const token = "credential-stored-in-both-formats"
	insertLegacySession(t, f, token, userID, "legacy-row")
	require.NoError(t, repository.Create(f.Ctx, session.New(token, userID, f.Tenant.ID, "hashed-row", "test", session.WithAudience("test"))))
	require.Equal(t, 2, storedSessionCount(t, f, token, session.HashToken(token)))

	got, err := repository.GetByToken(f.Ctx, token)
	require.NoError(t, err)
	require.Equal(t, "hashed-row", got.IP())
	got, err = repository.GetByTokenAnyTenant(f.Ctx, token)
	require.NoError(t, err)
	require.Equal(t, "hashed-row", got.IP())
	got, err = repository.GetByTokenAndAudience(f.Ctx, token, "test")
	require.NoError(t, err)
	require.Equal(t, "hashed-row", got.IP())
	got, err = repository.GetByReference(f.Ctx, session.TokenReference(token))
	require.NoError(t, err)
	require.Equal(t, "hashed-row", got.IP())

	found, err := repository.GetPaginated(f.Ctx, &session.FindParams{Token: token})
	require.NoError(t, err)
	require.Len(t, found, 1)
	require.Equal(t, "hashed-row", found[0].IP())
	count, err := repository.CountFound(f.Ctx, &session.FindParams{Token: token})
	require.NoError(t, err)
	require.EqualValues(t, 1, count)

	// Unfiltered lists and counts hold the session once, from its hashed row.
	all, err := repository.GetPaginated(f.Ctx, &session.FindParams{Limit: 1})
	require.NoError(t, err)
	require.Len(t, all, 1)
	require.Equal(t, "hashed-row", all[0].IP())
	next, err := repository.GetPaginated(f.Ctx, &session.FindParams{Limit: 1, Offset: 1})
	require.NoError(t, err)
	require.Empty(t, next)
	total, err := repository.CountFound(f.Ctx, &session.FindParams{})
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	listed, err := repository.GetByUserID(f.Ctx, userID)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	require.Equal(t, "hashed-row", listed[0].IP())
	listed, err = repository.GetAll(f.Ctx)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	tenantTotal, err := repository.Count(f.Ctx)
	require.NoError(t, err)
	require.EqualValues(t, 1, tenantTotal)

	// Updates and sign-out of other sessions treat both rows as the current session.
	require.NoError(t, repository.Update(f.Ctx, session.New(token, userID, f.Tenant.ID, "updated", "test", session.WithAudience("test"))))
	tx, err := composables.UseTx(f.Ctx)
	require.NoError(t, err)
	var updated int
	require.NoError(t, tx.QueryRow(f.Ctx, `SELECT count(*) FROM sessions WHERE token = ANY($1) AND ip = 'updated'`, []string{token, session.HashToken(token)}).Scan(&updated))
	require.Equal(t, 2, updated)
	deleted, err := repository.DeleteAllExceptToken(f.Ctx, userID, token)
	require.NoError(t, err)
	require.Zero(t, deleted)

	// Signing out another session stored in both formats removes both rows and
	// counts one session.
	const other = "other-credential-in-both-formats"
	insertLegacySession(t, f, other, userID, "legacy-row")
	require.NoError(t, repository.Create(f.Ctx, session.New(other, userID, f.Tenant.ID, "hashed-row", "test", session.WithAudience("test"))))
	deleted, err = repository.DeleteAllExceptToken(f.Ctx, userID, token)
	require.NoError(t, err)
	require.Equal(t, 1, deleted)
	require.Zero(t, storedSessionCount(t, f, other, session.HashToken(other)))
	require.Equal(t, 2, storedSessionCount(t, f, token, session.HashToken(token)))

	// Revocation removes both formats, so no replica keeps the session alive.
	require.NoError(t, repository.Delete(f.Ctx, token))
	require.Zero(t, storedSessionCount(t, f, token, session.HashToken(token)))

	// So does revocation by reference.
	insertLegacySession(t, f, token, userID, "legacy-row")
	require.NoError(t, repository.Create(f.Ctx, session.New(token, userID, f.Tenant.ID, "hashed-row", "test", session.WithAudience("test"))))
	require.NoError(t, repository.UpdateByReference(f.Ctx, session.TokenReference(token), session.New(token, userID, f.Tenant.ID, "by-reference", "test", session.WithAudience("test"))))
	require.NoError(t, tx.QueryRow(f.Ctx, `SELECT count(*) FROM sessions WHERE token = ANY($1) AND ip = 'by-reference'`, []string{token, session.HashToken(token)}).Scan(&updated))
	require.Equal(t, 2, updated)
	require.NoError(t, repository.DeleteByReference(f.Ctx, session.TokenReference(token)))
	_, err = repository.GetByToken(f.Ctx, token)
	require.ErrorIs(t, err, persistence.ErrSessionNotFound)
	require.Zero(t, storedSessionCount(t, f, token, session.HashToken(token)))
}

// Credentials PostgreSQL cannot hold as text still resolve by their hash.
func TestSessionLegacyTokensSkipCredentialsUnfitForText(t *testing.T) {
	f, userID := setupLegacySessions(t)
	repository := persistence.NewSessionRepository(persistence.WithLegacyTokens(true))
	for _, token := range []string{"nul\x00credential", "invalid-\xff-utf8"} {
		require.NoError(t, repository.Create(f.Ctx, session.New(token, userID, f.Tenant.ID, "127.0.0.1", "test", session.WithAudience("test"))))
		got, err := repository.GetByToken(f.Ctx, token)
		require.NoError(t, err)
		require.Equal(t, token, got.Token())
		found, err := repository.GetPaginated(f.Ctx, &session.FindParams{Token: token})
		require.NoError(t, err)
		require.Len(t, found, 1)
		require.NoError(t, repository.Update(f.Ctx, session.New(token, userID, f.Tenant.ID, "updated", "test", session.WithAudience("test"))))
		deleted, err := repository.DeleteAllExceptToken(f.Ctx, userID, token)
		require.NoError(t, err)
		require.Zero(t, deleted)
		require.NoError(t, repository.Delete(f.Ctx, token))
	}
}

// When one credential is stored for two users of a tenant, a management
// operation authorized for the owner of the hashed row never reaches the other
// user's legacy row.
func TestSessionLegacyReferenceOperationsStayWithTheHashedRowOwner(t *testing.T) {
	f, owner := setupLegacySessions(t)
	repository := persistence.NewSessionRepository(persistence.WithLegacyTokens(true))
	tx, err := composables.UseTx(f.Ctx)
	require.NoError(t, err)
	var otherUser uint
	err = tx.QueryRow(f.Ctx, `INSERT INTO users (type,first_name,last_name,email,phone,password,tenant_id,ui_language,created_at,updated_at) VALUES ('system','Other','User','other-legacy@example.com',NULL,'unused',$1,'en',NOW(),NOW()) RETURNING id`, f.Tenant.ID).Scan(&otherUser)
	require.NoError(t, err)
	const token = "credential-reused-across-users"
	insertLegacySession(t, f, token, otherUser, "other-user")
	require.NoError(t, repository.Create(f.Ctx, session.New(token, owner, f.Tenant.ID, "owner", "test", session.WithAudience("test"))))

	got, err := repository.GetByReference(f.Ctx, session.TokenReference(token))
	require.NoError(t, err)
	require.Equal(t, owner, got.UserID())
	require.NoError(t, repository.UpdateByReference(f.Ctx, session.TokenReference(token), session.New(token, owner, f.Tenant.ID, "updated", "test", session.WithAudience("test"))))
	require.NoError(t, repository.DeleteByReference(f.Ctx, session.TokenReference(token)))
	require.Zero(t, storedSessionCount(t, f, session.HashToken(token)))
	require.Equal(t, 1, storedSessionCount(t, f, token))
	listed, err := repository.GetByUserID(f.Ctx, otherUser)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	require.Equal(t, "other-user", listed[0].IP())
}
