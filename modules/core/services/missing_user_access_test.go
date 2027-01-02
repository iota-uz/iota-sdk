package services_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/department"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/group"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/userposition"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/interfaces/graph/authorizers"
	"github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/itf"
)

// TestServicesRefuseContextWithoutUser covers the services of identity data: a caller that lost
// the user gets a refusal, and only the lookup of the user a session belongs to still works.
func TestServicesRefuseContextWithoutUser(t *testing.T) {
	t.Parallel()
	f := setupTestWithPermissions(t, permissions.UserRead, permissions.GroupRead, permissions.DepartmentRead, permissions.PositionRead)
	users := itf.GetService[services.UserService](f)
	groups := itf.GetService[services.GroupService](f)
	departments := itf.GetService[services.DepartmentService](f)
	positions := itf.GetService[services.UserPositionService](f)
	tenantID, err := composables.UseTenantID(f.Ctx)
	require.NoError(t, err)
	stored, err := persistence.NewUserRepository(persistence.NewUploadRepository()).Create(f.Ctx, user.New(
		"Stored", "User", internet.MustParseEmail("stored@example.com"), user.UILanguageEN, user.WithTenantID(tenantID)))
	require.NoError(t, err)
	usersAuthorizer := authorizers.NewDefaultUsersAuthorizer(users)

	reads := map[string]func(ctx context.Context) error{
		"users page": func(ctx context.Context) error {
			_, err := users.GetPaginated(ctx, &user.FindParams{Limit: 1})
			return err
		},
		"users page with total": func(ctx context.Context) error {
			_, _, err := users.GetPaginatedWithTotal(ctx, &user.FindParams{Limit: 1})
			return err
		},
		"groups": func(ctx context.Context) error {
			_, err := groups.GetAll(ctx)
			return err
		},
		"groups page": func(ctx context.Context) error {
			_, err := groups.GetPaginated(ctx, &group.FindParams{Limit: 1})
			return err
		},
		"departments": func(ctx context.Context) error {
			_, err := departments.GetAll(ctx)
			return err
		},
		"departments count": func(ctx context.Context) error {
			_, err := departments.Count(ctx, &department.FindParams{})
			return err
		},
		"positions count": func(ctx context.Context) error {
			_, err := positions.Count(ctx, &userposition.FindParams{})
			return err
		},
		"GraphQL user": func(ctx context.Context) error {
			return usersAuthorizer.CanQueryUser(ctx, int64(stored.ID()))
		},
	}
	withoutUser := composables.WithUser(f.Ctx, nil)
	for name, read := range reads {
		require.NoError(t, read(f.Ctx), name)
		require.ErrorIs(t, read(withoutUser), composables.ErrNoUserFound, name)
	}
	_, err = departments.GetAll(composables.WithSystemAccess(withoutUser))
	require.NoError(t, err)

	require.ErrorIs(t, departments.Delete(withoutUser, uuid.New()), composables.ErrNoUserFound)
	require.ErrorIs(t, positions.Delete(withoutUser, uuid.New()), composables.ErrNoUserFound)

	sessionUser, err := users.GetByID(withoutUser, stored.ID())
	require.NoError(t, err)
	require.Equal(t, stored.ID(), sessionUser.ID())
	found, err := users.GetByIDs(withoutUser, []uint{stored.ID()})
	require.NoError(t, err)
	require.Len(t, found, 1)
}
