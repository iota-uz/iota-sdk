package persistence_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/oidc/domain/entities/client"
	"github.com/iota-uz/iota-sdk/modules/oidc/infrastructure/persistence"
)

type explicitLifetimeClient interface {
	HasAccessTokenLifetime() bool
	HasRefreshTokenLifetime() bool
}

// Falsely green if ToDBClient persisted constructor fallback 1h/720h durations
// as explicit overrides and ToDomainClient lost the omitted-lifetime state.
func TestClientMapper_PreservesOmittedVsExplicitTokenLifetimes(t *testing.T) {
	t.Parallel()

	t.Run("omitted lifetimes map to nil in DB and stay omitted on reload", func(t *testing.T) {
		orig := client.New("omitted-client", "Omitted", "web", []string{"https://app.example.test/cb"})
		dbModel := persistence.ToDBClient(orig)
		require.Nil(t, dbModel.AccessTokenLifetime)
		require.Nil(t, dbModel.RefreshTokenLifetime)

		reloaded, err := persistence.ToDomainClient(dbModel)
		require.NoError(t, err)
		explicit, ok := reloaded.(explicitLifetimeClient)
		require.True(t, ok)
		require.False(t, explicit.HasAccessTokenLifetime())
		require.False(t, explicit.HasRefreshTokenLifetime())
		require.Equal(t, time.Hour, reloaded.AccessTokenLifetime())
		require.Equal(t, 720*time.Hour, reloaded.RefreshTokenLifetime())
	})

	t.Run("explicit default values 1h/720h persist and reload as explicit", func(t *testing.T) {
		orig := client.New(
			"explicit-default-client",
			"Explicit Default",
			"web",
			[]string{"https://app.example.test/cb"},
			client.WithAccessTokenLifetime(time.Hour),
			client.WithRefreshTokenLifetime(720*time.Hour),
		)
		dbModel := persistence.ToDBClient(orig)
		require.NotNil(t, dbModel.AccessTokenLifetime)
		require.Equal(t, time.Hour, *dbModel.AccessTokenLifetime)
		require.NotNil(t, dbModel.RefreshTokenLifetime)
		require.Equal(t, 720*time.Hour, *dbModel.RefreshTokenLifetime)

		reloaded, err := persistence.ToDomainClient(dbModel)
		require.NoError(t, err)
		explicit, ok := reloaded.(explicitLifetimeClient)
		require.True(t, ok)
		require.True(t, explicit.HasAccessTokenLifetime())
		require.True(t, explicit.HasRefreshTokenLifetime())
		require.Equal(t, time.Hour, reloaded.AccessTokenLifetime())
		require.Equal(t, 720*time.Hour, reloaded.RefreshTokenLifetime())
	})

	t.Run("explicit zero lifetimes map to nil in DB so CHECK constraints hold", func(t *testing.T) {
		orig := client.New(
			"zero-client",
			"Zero",
			"web",
			[]string{"https://app.example.test/cb"},
			client.WithAccessTokenLifetime(0),
			client.WithRefreshTokenLifetime(0),
		)
		dbModel := persistence.ToDBClient(orig)
		require.Nil(t, dbModel.AccessTokenLifetime)
		require.Nil(t, dbModel.RefreshTokenLifetime)

		reloaded, err := persistence.ToDomainClient(dbModel)
		require.NoError(t, err)
		explicit, ok := reloaded.(explicitLifetimeClient)
		require.True(t, ok)
		require.False(t, explicit.HasAccessTokenLifetime())
		require.False(t, explicit.HasRefreshTokenLifetime())
	})

	t.Run("custom lifetimes round-trip as explicit", func(t *testing.T) {
		orig := client.New(
			"custom-client",
			"Custom",
			"web",
			[]string{"https://app.example.test/cb"},
			client.WithAccessTokenLifetime(15*time.Minute),
			client.WithRefreshTokenLifetime(24*time.Hour),
		)
		dbModel := persistence.ToDBClient(orig)
		require.NotNil(t, dbModel.AccessTokenLifetime)
		require.Equal(t, 15*time.Minute, *dbModel.AccessTokenLifetime)
		require.NotNil(t, dbModel.RefreshTokenLifetime)
		require.Equal(t, 24*time.Hour, *dbModel.RefreshTokenLifetime)

		reloaded, err := persistence.ToDomainClient(dbModel)
		require.NoError(t, err)
		explicit, ok := reloaded.(explicitLifetimeClient)
		require.True(t, ok)
		require.True(t, explicit.HasAccessTokenLifetime())
		require.True(t, explicit.HasRefreshTokenLifetime())
		require.Equal(t, 15*time.Minute, reloaded.AccessTokenLifetime())
		require.Equal(t, 24*time.Hour, reloaded.RefreshTokenLifetime())
	})
}
