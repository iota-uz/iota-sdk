package services_test

import (
	"testing"
	"time"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/itf"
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
	for _, entry := range listed {
		reconstructed := session.New(entry.Token(), entry.UserID(), entry.TenantID(), "updated-ip", entry.UserAgent(), session.WithExpiresAt(expires.Add(time.Hour)))
		if entry.IsRestricted() {
			require.False(t, reconstructed.IsRestricted())
			require.ErrorIs(t, store.Update(f.Ctx, entry), session.ErrRestrictedSession)
			require.ErrorIs(t, store.Update(f.Ctx, reconstructed), session.ErrRestrictedSession)
			persisted, err := repository.GetByToken(f.Ctx, restrictedToken)
			require.NoError(t, err)
			require.True(t, persisted.IsRestricted())
			require.WithinDuration(t, expires, persisted.ExpiresAt(), time.Microsecond)
			require.NoError(t, store.Delete(f.Ctx, entry.Token()))
			_, err = repository.GetByToken(f.Ctx, restrictedToken)
			require.ErrorIs(t, err, persistence.ErrSessionNotFound)
		} else {
			require.NoError(t, store.Update(f.Ctx, reconstructed))
			persisted, err := repository.GetByToken(f.Ctx, "ordinary-security-test")
			require.NoError(t, err)
			require.Equal(t, "updated-ip", persisted.IP())
			require.WithinDuration(t, expires.Add(time.Hour), persisted.ExpiresAt(), time.Microsecond)
		}
	}
}
