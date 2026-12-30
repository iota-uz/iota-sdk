package services_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/group"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/role"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// membersRefused is a group repository that cannot load the members of a group.
type membersRefused struct{ group.Repository }

func (membersRefused) GetByID(context.Context, uuid.UUID) (group.Group, error) {
	return nil, errors.New("the members of a group were loaded")
}

// Saving a user reads what the groups of the actor and of the user grant, never
// their members: a group of tens of thousands made every save take 40 seconds.
//
// Falsely green if the group grants are ignored: the ceiling is checked with a
// permission that only the group holds, for the actor and for the target.
func TestPrivilegeGrantPolicy_UserUpdateReadsGroupGrantsWithoutMembers(t *testing.T) {
	f := setupTest(t)
	tenantID := f.TenantID()
	permissionRepository := persistence.NewPermissionRepository()
	for _, p := range []permission.Permission{permissions.UserUpdate, permissions.DepartmentDelete, permissions.RoleDelete} {
		require.NoError(t, permissionRepository.Save(f.Ctx, p))
	}
	users := persistence.NewUserRepository(persistence.NewUploadRepository())
	roles := persistence.NewRoleRepository()
	groups := persistence.NewGroupRepository(users, roles)

	newGroup := func(name string, p permission.Permission) group.Group {
		t.Helper()
		r, err := roles.Create(f.Ctx, role.New(name, role.WithTenantID(tenantID), role.WithPermissions([]permission.Permission{p})))
		require.NoError(t, err)
		g, err := groups.Save(f.Ctx, group.New(name, group.WithTenantID(tenantID), group.WithRoles([]role.Role{r})))
		require.NoError(t, err)
		return g
	}
	held, stronger := newGroup("Held", permissions.DepartmentDelete), newGroup("Stronger", permissions.RoleDelete)

	newUser := func(address string, opts ...user.Option) user.User {
		t.Helper()
		email, err := internet.NewEmail(address)
		require.NoError(t, err)
		u, err := users.Create(f.Ctx, user.New("Group", "Member", email, user.UILanguageEN, append(opts, user.WithTenantID(tenantID))...))
		require.NoError(t, err)
		return u
	}
	actor := newUser("group-actor@example.com",
		user.WithPermissions([]permission.Permission{permissions.UserUpdate}), user.WithGroupIDs([]uuid.UUID{held.ID()}))
	target := newUser("group-target@example.com")

	policy := services.NewPrivilegeGrantPolicy(persistence.NewPrivilegeRepository(), users, roles, membersRefused{groups}, permissionRepository, logrus.New())
	ctx := composables.WithUser(f.Ctx, actor)

	allowed, err := policy.AuthorizeUserUpdate(ctx, target.SetGroupIDs([]uuid.UUID{held.ID()}))
	require.NoError(t, err)
	assert.Equal(t, []uuid.UUID{held.ID()}, allowed.GroupIDs())

	_, err = policy.AuthorizeUserUpdate(ctx, target.SetGroupIDs([]uuid.UUID{stronger.ID()}))
	require.ErrorIs(t, err, composables.ErrForbidden)

	_, err = policy.AuthorizeUserUpdate(ctx, target.SetGroupIDs([]uuid.UUID{uuid.New()}))
	require.ErrorIs(t, err, composables.ErrForbidden)
}
