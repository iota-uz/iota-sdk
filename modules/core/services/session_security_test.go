package services_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/cookies"
	"github.com/iota-uz/iota-sdk/pkg/eventbus"
	"github.com/iota-uz/iota-sdk/pkg/itf"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
)

func TestSessionServiceRejectsRestrictedReferenceUpdates(t *testing.T) {
	f := setupTestWithPermissions(t)
	persistAuthTestUser(t, f)
	store := itf.GetService[services.SessionService](f)
	repository := persistence.NewSessionRepository()
	expires := time.Now().Add(time.Minute)
	const restrictedToken = "restricted.security-test.binding"
	require.NoError(t, store.Create(f.Ctx, &session.CreateDTO{Token: restrictedToken, UserID: f.User.ID(), TenantID: f.Tenant.ID, ExpiresAt: expires}))
	require.NoError(t, store.Create(f.Ctx, &session.CreateDTO{Token: "ordinary-security-test", UserID: f.User.ID(), TenantID: f.Tenant.ID}))
	listed, err := store.GetByUserID(f.Ctx, f.User.ID())
	require.NoError(t, err)
	require.Len(t, listed, 2)
	expectedRestricted := map[string]bool{
		session.TokenReference(restrictedToken):          true,
		session.TokenReference("ordinary-security-test"): false,
	}
	for _, entry := range listed {
		restricted, ok := expectedRestricted[entry.Reference()]
		require.True(t, ok, "unexpected session reference")
		require.Equal(t, restricted, entry.IsRestricted())
		require.False(t, entry.HasCredential())
		delete(expectedRestricted, entry.Reference())
		reconstructed := session.New(entry.Token(), entry.UserID(), entry.TenantID(), "updated-ip", entry.UserAgent(), session.WithExpiresAt(expires.Add(time.Hour)))
		if restricted {
			require.False(t, reconstructed.IsRestricted())
			require.ErrorIs(t, store.UpdateByReference(f.Ctx, entry.Reference(), entry), session.ErrRestrictedSession)
			require.ErrorIs(t, store.UpdateByReference(f.Ctx, entry.Reference(), reconstructed), session.ErrRestrictedSession)
			persisted, err := repository.GetByToken(f.Ctx, restrictedToken)
			require.NoError(t, err)
			require.True(t, persisted.IsRestricted())
			require.WithinDuration(t, expires, persisted.ExpiresAt(), time.Microsecond)
			require.NoError(t, store.DeleteByReference(f.Ctx, entry.Reference()))
			_, err = repository.GetByToken(f.Ctx, restrictedToken)
			require.ErrorIs(t, err, persistence.ErrSessionNotFound)
		} else {
			require.NoError(t, store.UpdateByReference(f.Ctx, entry.Reference(), reconstructed))
			persisted, err := repository.GetByToken(f.Ctx, "ordinary-security-test")
			require.NoError(t, err)
			require.Equal(t, "updated-ip", persisted.IP())
			require.WithinDuration(t, expires.Add(time.Hour), persisted.ExpiresAt(), time.Microsecond)
		}
	}
	require.Empty(t, expectedRestricted)
}

func TestSessionCredentialReferencePrefixLifecycle(t *testing.T) {
	f := setupTestWithPermissions(t)
	persistAuthTestUser(t, f)
	store := itf.GetService[services.SessionService](f)
	browser := itf.GetService[services.BrowserSessionService](f)
	cookieConfig := itf.GetService[cookies.Config](f)
	for index, credential := range []string{"sha256:legacy", "sha256:" + strings.Repeat("a", 64)} {
		t.Run(fmt.Sprint(index), func(t *testing.T) {
			create := func(token string) {
				require.NoError(t, store.Create(f.Ctx, &session.CreateDTO{Token: token, UserID: f.User.ID(), TenantID: f.Tenant.ID}))
			}
			create(credential)
			resolved, err := store.GetByToken(f.Ctx, credential)
			require.NoError(t, err)
			require.Equal(t, credential, resolved.Token())
			require.True(t, resolved.HasCredential())
			require.Equal(t, session.TokenReference(credential), resolved.Reference())
			require.NoError(t, store.Update(f.Ctx, session.New(credential, f.User.ID(), f.Tenant.ID, "updated-ip", "test")))
			resolved, err = store.GetByToken(f.Ctx, credential)
			require.NoError(t, err)
			require.Equal(t, "updated-ip", resolved.IP())
			create(fmt.Sprintf("other-session-%d", index))
			count, err := store.TerminateOtherSessions(f.Ctx, f.User.ID(), credential)
			require.NoError(t, err)
			require.Equal(t, 1, count)
			_, err = store.GetByToken(f.Ctx, credential)
			require.NoError(t, err)
			reference := session.TokenReference(credential)
			_, err = store.GetByToken(f.Ctx, reference)
			require.ErrorIs(t, err, persistence.ErrSessionNotFound)
			require.NoError(t, store.DeleteByReference(f.Ctx, reference))
			_, err = store.GetByToken(f.Ctx, credential)
			require.ErrorIs(t, err, persistence.ErrSessionNotFound)
			create(credential)
			require.NoError(t, store.Delete(f.Ctx, credential))
			_, err = store.GetByToken(f.Ctx, credential)
			require.ErrorIs(t, err, persistence.ErrSessionNotFound)
			create(credential)
			request := httptest.NewRequest(http.MethodPost, "/logout", nil).WithContext(f.Ctx)
			request.AddCookie(&http.Cookie{Name: cookieConfig.SID, Value: credential})
			response := httptest.NewRecorder()
			remaining, err := browser.RemoveCurrent(response, request)
			require.NoError(t, err)
			require.Empty(t, remaining)
			_, err = store.GetByToken(f.Ctx, credential)
			require.ErrorIs(t, err, persistence.ErrSessionNotFound)
		})
	}
}

func TestSessionCredentialAndReferenceCanHaveIdenticalText(t *testing.T) {
	f := setupTestWithPermissions(t)
	persistAuthTestUser(t, f)
	store := itf.GetService[services.SessionService](f)
	first := "reference-owner-credential"
	second := session.TokenReference(first)
	for _, credential := range []string{first, second} {
		require.NoError(t, store.Create(f.Ctx, &session.CreateDTO{Token: credential, UserID: f.User.ID(), TenantID: f.Tenant.ID}))
	}
	managed, err := store.GetByReference(f.Ctx, second)
	require.NoError(t, err)
	require.Equal(t, session.TokenReference(first), managed.Reference())
	require.False(t, managed.HasCredential())
	authenticated, err := store.GetByToken(f.Ctx, second)
	require.NoError(t, err)
	require.Equal(t, session.TokenReference(second), authenticated.Reference())
	require.True(t, authenticated.HasCredential())
	require.NoError(t, store.DeleteByReference(f.Ctx, second))
	_, err = store.GetByToken(f.Ctx, first)
	require.ErrorIs(t, err, persistence.ErrSessionNotFound)
	_, err = store.GetByToken(f.Ctx, second)
	require.NoError(t, err)
	require.NoError(t, store.Delete(f.Ctx, second))
	_, err = store.GetByToken(f.Ctx, second)
	require.ErrorIs(t, err, persistence.ErrSessionNotFound)
}

// A restricted session written by a release before is_restricted stays
// restricted when managed by reference.
func TestSessionServiceRejectsLegacyRestrictedReferenceUpdates(t *testing.T) {
	f := setupTestWithPermissions(t)
	persistAuthTestUser(t, f)
	repository := persistence.NewSessionRepository(persistence.WithLegacyTokens(true))
	store := services.NewSessionService(repository, eventbus.NewEventPublisher(logrus.New()), nil)
	tx, err := composables.UseTx(f.Ctx)
	require.NoError(t, err)
	const legacyToken = "restricted.legacy-security-test.binding"
	_, err = tx.Exec(f.Ctx, `ALTER TABLE sessions DROP CONSTRAINT IF EXISTS sessions_token_hash_check`)
	require.NoError(t, err)
	_, err = tx.Exec(f.Ctx, `INSERT INTO sessions (token, user_id, expires_at, ip, user_agent, created_at, tenant_id, audience, status, is_restricted)
		VALUES ($1, $2, NOW() + interval '1 minute', 'legacy', 'legacy', NOW(), $3, 'test', 'active', false)`, legacyToken, f.User.ID(), f.Tenant.ID)
	require.NoError(t, err)
	reference := session.TokenReference(legacyToken)
	listed, err := store.GetByUserID(f.Ctx, f.User.ID())
	require.NoError(t, err)
	require.Len(t, listed, 1)
	require.Equal(t, reference, listed[0].Reference())
	require.True(t, listed[0].IsRestricted())
	reconstructed := session.New(listed[0].Token(), f.User.ID(), f.Tenant.ID, "updated-ip", "test", session.WithExpiresAt(time.Now().Add(time.Hour)))
	require.ErrorIs(t, store.UpdateByReference(f.Ctx, reference, reconstructed), session.ErrRestrictedSession)
	persisted, err := repository.GetByToken(f.Ctx, legacyToken)
	require.NoError(t, err)
	require.Equal(t, "legacy", persisted.IP())
	require.True(t, persisted.IsRestricted())
	require.NoError(t, store.DeleteByReference(f.Ctx, reference))
	_, err = repository.GetByToken(f.Ctx, legacyToken)
	require.ErrorIs(t, err, persistence.ErrSessionNotFound)
}
