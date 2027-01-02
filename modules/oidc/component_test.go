package oidc_test

import (
	"context"
	"encoding/base64"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	corepersistence "github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	coreservices "github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/modules/oidc/domain/entities/client"
	"github.com/iota-uz/iota-sdk/modules/oidc/domain/entities/token"
	"github.com/iota-uz/iota-sdk/modules/oidc/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/oidc/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/iota-uz/iota-sdk/pkg/config"
	"github.com/iota-uz/iota-sdk/pkg/config/providers/static"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/itf"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

func TestMain(m *testing.M) {
	if err := os.Chdir("../../"); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

func setupOIDC(t *testing.T) *itf.TestEnvironment {
	t.Helper()
	source, err := config.Build(static.New(map[string]any{
		"oidc.issuerurl": "https://issuer.example.test/oidc",
		"oidc.cryptokey": base64.StdEncoding.EncodeToString(make([]byte, 32)),
	}))
	require.NoError(t, err)
	return itf.Setup(t, itf.WithComponents(modules.Components()...), itf.WithSource(source))
}

// Falsely green if the handlers are called directly and the service does not
// publish the event, or if it arrives after the next sign-in.
func TestChangePassword_RevokesTokensThroughTheEventBus(t *testing.T) {
	t.Parallel()
	env := setupOIDC(t)
	email, err := internet.NewEmail("own-password-" + uuid.NewString() + "@example.test")
	require.NoError(t, err)
	holder, err := user.New("Own", "Password", email, user.UILanguageEN, user.WithTenantID(env.TenantID())).SetPassword("OldPass123!")
	require.NoError(t, err)
	holder, err = corepersistence.NewUserRepository(corepersistence.NewUploadRepository()).Create(env.Ctx, holder)
	require.NoError(t, err)
	_, err = persistence.NewClientRepository().Create(env.Ctx,
		client.New("client", "client", "web", []string{"https://client.example.test/callback"}))
	require.NoError(t, err)
	refreshTokens, accessTokens := persistence.NewTokenRepository(), persistence.NewAccessTokenRepository()
	require.NoError(t, refreshTokens.Create(env.Ctx, token.New("refresh", "client", int(holder.ID()), env.TenantID(),
		[]string{"openid"}, time.Now(), time.Hour)))
	require.NoError(t, accessTokens.Create(env.Ctx, token.AccessToken{
		JTIHash: "access", UserID: int(holder.ID()), ClientID: "client", ExpiresAt: time.Now().Add(time.Hour),
	}))
	env.CommitTx(t)
	ctx := composables.WithUser(context.WithValue(env.Ctx, constants.TxKey, nil), holder)

	sessions := itf.GetService[coreservices.SessionService](env)
	signIn := func() string {
		name := uuid.NewString()
		require.NoError(t, sessions.Create(ctx, &session.CreateDTO{Token: name, UserID: holder.ID(), TenantID: env.TenantID()}))
		return name
	}
	before := signIn()
	passwordEvents, updatedEvents := 0, 0
	defer env.App.EventPublisher().Subscribe(func(*user.UpdatedPasswordEvent) { passwordEvents++ })()
	defer env.App.EventPublisher().Subscribe(func(*user.UpdatedEvent) { updatedEvents++ })()

	users := itf.GetService[coreservices.UserService](env)
	require.Error(t, users.ChangePassword(ctx, "wrong", "NewPass123!"))
	require.Zero(t, passwordEvents)
	require.NoError(t, users.ChangePassword(ctx, "OldPass123!", "NewPass123!"))
	after := signIn()

	require.Equal(t, 1, passwordEvents)
	require.Equal(t, 1, updatedEvents)
	_, err = refreshTokens.GetByTokenHash(ctx, "refresh")
	require.True(t, serrors.HasCode(err, serrors.NotFound), "%v", err)
	stored, err := accessTokens.GetByJTIHash(ctx, "access")
	require.NoError(t, err)
	require.NotNil(t, stored.RevokedAt)
	_, err = sessions.GetByToken(ctx, before)
	require.Error(t, err)
	_, err = sessions.GetByToken(ctx, after)
	require.NoError(t, err)
}

// Falsely green if the module wires the password handler without the access
// token store, or starts on a database that lacks its table.
func TestComponent_AccessTokenStoreWiring(t *testing.T) {
	t.Parallel()
	env := setupOIDC(t)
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
