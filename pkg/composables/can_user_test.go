package composables

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/pkg/rbac"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

func TestPermissionChecksWithoutUser(t *testing.T) {
	t.Parallel()
	read := permission.MustCreate(uuid.New(), "Thing.Read", "thing", permission.ActionRead, permission.ModifierAll)
	write := permission.MustCreate(uuid.New(), "Thing.Update", "thing", permission.ActionUpdate, permission.ModifierAll)
	reader := user.New("Read", "Only", internet.MustParseEmail("reader@example.com"), user.UILanguageEN,
		user.WithPermissions([]permission.Permission{read}))

	checks := map[string]func(ctx context.Context, perms ...permission.Permission) error{
		"CanUser": func(ctx context.Context, perms ...permission.Permission) error {
			for _, p := range perms {
				if err := CanUser(ctx, p); err != nil {
					return err
				}
			}
			return nil
		},
		"CanUserAll": func(ctx context.Context, perms ...permission.Permission) error {
			return CanUserAll(ctx, rbacPerms(perms)...)
		},
		"CanUserAny": func(ctx context.Context, perms ...permission.Permission) error {
			return CanUserAny(ctx, rbacPerms(perms)...)
		},
	}
	for name, check := range checks {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()

			err := check(ctx, read)
			require.ErrorIs(t, err, ErrNoUserFound)
			require.Equal(t, serrors.Unauthenticated, serrors.CodeOf(err))
			require.ErrorIs(t, check(WithUser(ctx, nil), read), ErrNoUserFound)

			require.NoError(t, check(WithUser(ctx, reader), read))
			require.ErrorIs(t, check(WithUser(ctx, reader), write), ErrForbidden)

			system := WithSystemAccess(ctx)
			require.NoError(t, check(system, read))
			require.ErrorIs(t, check(WithUser(system, reader), write), ErrForbidden, "a user is checked in system work too")
		})
	}

	require.ErrorIs(t, CanUserAll(context.Background()), ErrNoUserFound)
	require.ErrorIs(t, CanUserAny(context.Background()), ErrNoUserFound)
	require.NoError(t, CanUserAll(WithUser(context.Background(), reader)))
	require.NoError(t, CanUserAny(WithUser(context.Background(), reader)))
	require.ErrorIs(t, CanUserStrict(WithSystemAccess(context.Background()), read), ErrNoUserFound)
}

func rbacPerms(perms []permission.Permission) []rbac.Permission {
	out := make([]rbac.Permission, 0, len(perms))
	for _, p := range perms {
		out = append(out, rbac.Perm(p))
	}
	return out
}
