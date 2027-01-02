package persistence_test

import (
	"context"
	"testing"

	"github.com/gabriel-vasile/mimetype"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/itf"
)

func storeUpload(t *testing.T, ctx context.Context, hash string) upload.Upload {
	t.Helper()
	created, err := persistence.NewUploadRepository().Create(ctx,
		upload.New(hash, "static/"+hash+".png", "photo.png", hash, 10, mimetype.Lookup("image/png")))
	require.NoError(t, err)
	return created
}

func TestUploadRepository_ReadsOnlyTheTenantOfTheContext(t *testing.T) {
	t.Parallel()
	f := setupTest(t)
	other, err := itf.CreateTestTenant(f.Ctx, f.Pool)
	require.NoError(t, err)
	otherCtx := composables.WithTenantID(f.Ctx, other.ID)
	noTenant := composables.WithTenantID(f.Ctx, uuid.Nil)
	repo := persistence.NewUploadRepository()

	own := storeUpload(t, f.Ctx, "own")
	foreign := storeUpload(t, otherCtx, "foreign")

	reads := map[string]func(ctx context.Context, u upload.Upload) error{
		"GetByID":   func(ctx context.Context, u upload.Upload) error { _, err := repo.GetByID(ctx, u.ID()); return err },
		"GetByHash": func(ctx context.Context, u upload.Upload) error { _, err := repo.GetByHash(ctx, u.Hash()); return err },
		"GetBySlug": func(ctx context.Context, u upload.Upload) error { _, err := repo.GetBySlug(ctx, u.Slug()); return err },
	}
	for name, read := range reads {
		require.NoError(t, read(f.Ctx, own), name)
		require.NoError(t, read(otherCtx, foreign), name)
		require.Equal(t, persistence.ErrUploadNotFound, read(f.Ctx, foreign), name)
		require.ErrorIs(t, read(noTenant, own), composables.ErrNoTenantIDFound, name)
	}

	all, err := repo.GetAll(f.Ctx)
	require.NoError(t, err)
	require.Len(t, all, 1)
	require.Equal(t, own.ID(), all[0].ID())
	_, err = repo.GetAll(noTenant)
	require.ErrorIs(t, err, composables.ErrNoTenantIDFound)

	require.NoError(t, repo.Delete(f.Ctx, foreign.ID()))
	_, err = repo.GetByID(otherCtx, foreign.ID())
	require.NoError(t, err, "another tenant cannot delete the upload")
}

func TestUserRepository_LoadsTheAvatarOfTheUsersTenant(t *testing.T) {
	t.Parallel()
	f := setupTest(t)
	other, err := itf.CreateTestTenant(f.Ctx, f.Pool)
	require.NoError(t, err)
	users := persistence.NewUserRepository(persistence.NewUploadRepository())
	avatar := storeUpload(t, f.Ctx, "avatar")
	foreign := storeUpload(t, composables.WithTenantID(f.Ctx, other.ID), "foreign-avatar")

	email, err := internet.NewEmail("avatar-scope@example.com")
	require.NoError(t, err)
	created, err := users.Create(f.Ctx, user.New("Ada", "Example", email, user.UILanguageEN,
		user.WithTenantID(f.TenantID()), user.WithAvatarID(avatar.ID())))
	require.NoError(t, err)

	noTenant := composables.WithTenantID(f.Ctx, uuid.Nil)
	lookups := map[string]func() (user.User, error){
		"sign-in by e-mail":     func() (user.User, error) { return users.GetByEmail(noTenant, email.Value()) },
		"session resolving":     func() (user.User, error) { return users.GetByID(noTenant, created.ID()) },
		"request of the tenant": func() (user.User, error) { return users.GetByID(f.Ctx, created.ID()) },
	}
	for name, lookup := range lookups {
		found, err := lookup()
		require.NoError(t, err, name)
		require.NotNil(t, found.Avatar(), name)
		require.Equal(t, avatar.ID(), found.Avatar().ID(), name)
	}

	_, err = f.Tx.Exec(f.Ctx, "UPDATE users SET avatar_id = $1 WHERE id = $2", foreign.ID(), created.ID())
	require.NoError(t, err)
	for name, lookup := range lookups {
		found, err := lookup()
		require.NoError(t, err, name)
		require.Nil(t, found.Avatar(), name)
	}
}
