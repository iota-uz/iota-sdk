package oidc_test

import (
	"context"
	"encoding/base64"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/oidc/domain/entities/token"
	"github.com/iota-uz/iota-sdk/modules/oidc/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/oidc/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/iota-uz/iota-sdk/pkg/config"
	"github.com/iota-uz/iota-sdk/pkg/config/providers/static"
	"github.com/iota-uz/iota-sdk/pkg/itf"
)

func TestMain(m *testing.M) {
	if err := os.Chdir("../../"); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

// Falsely green if the module wires the password handler without the access
// token store, or starts on a database that lacks its table.
func TestComponent_AccessTokenStoreWiring(t *testing.T) {
	t.Parallel()
	source, err := config.Build(static.New(map[string]any{
		"oidc.issuerurl": "https://issuer.example.test/oidc",
		"oidc.cryptokey": base64.StdEncoding.EncodeToString(make([]byte, 32)),
	}))
	require.NoError(t, err)
	env := itf.Setup(t, itf.WithComponents(modules.Components()...), itf.WithSource(source))
	ctx := composables.WithPool(context.Background(), env.Pool)

	repo := persistence.NewAccessTokenRepository()
	require.NoError(t, repo.Create(ctx, token.AccessToken{
		JTIHash: "issued", UserID: 7, ClientID: "client", ExpiresAt: time.Now().Add(time.Hour),
	}))
	handler, err := composition.Resolve[*services.TokenRevocationHandler](env.Container)
	require.NoError(t, err)
	handler.OnPasswordUpdated(&user.UpdatedPasswordEvent{UserID: 7})
	stored, err := repo.GetByJTIHash(ctx, "issued")
	require.NoError(t, err)
	require.NotNil(t, stored.RevokedAt)

	start := func() error {
		for _, hook := range env.Container.Hooks() {
			if hook.Name == "oidc-bootstrap-keys" {
				_, err := hook.Start(context.Background())
				return err
			}
		}
		t.Fatal("the oidc start hook is not registered")
		return nil
	}
	_, err = env.Pool.Exec(ctx, `DROP TABLE oidc.access_tokens`)
	require.NoError(t, err)
	env.Pool.Reset() // drops the session lock the first start may still hold
	require.ErrorContains(t, start(), "apply the SDK migration")
}
