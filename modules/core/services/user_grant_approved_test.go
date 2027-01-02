package services_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/itf"
)

// An approver without User.Update, holding less than the user, adds exactly the
// approved permission; Update refuses the same grant. Falsely green if the
// approver could do it through Update as well, so that is asserted first.
func TestUserService_GrantApprovedPermissions(t *testing.T) {
	f := setupTest(t)
	held, granted := permissions.RoleRead, permissions.DepartmentDelete
	permissionRepository := persistence.NewPermissionRepository()
	for _, p := range []permission.Permission{held, granted} {
		require.NoError(t, permissionRepository.Save(f.Ctx, p))
	}
	users := persistence.NewUserRepository(persistence.NewUploadRepository())
	create := func(email string, opts ...user.Option) user.User {
		address, err := internet.NewEmail(email)
		require.NoError(t, err)
		u, err := users.Create(f.Ctx, user.New("Name", "Surname", address, user.UILanguageEN, append(opts, user.WithTenantID(f.TenantID()))...))
		require.NoError(t, err)
		return u
	}
	approver := create("approver@example.com")
	employee := create("employee@example.com", user.WithPermissions([]permission.Permission{held}))
	system := create("system@example.com", user.WithType(user.TypeSystem))
	ctx := composables.WithUser(f.Ctx, approver)
	svc := itf.GetService[services.UserService](f)

	_, err := svc.Update(ctx, employee.AddPermission(granted))
	require.ErrorIs(t, err, composables.ErrForbidden)

	for range 2 { // a repeated grant changes nothing
		_, err = svc.GrantApprovedPermissions(ctx, employee.ID(), []permission.Permission{granted})
		require.NoError(t, err)
	}
	after, err := users.GetByID(ctx, employee.ID())
	require.NoError(t, err)
	names := make([]string, 0, 2)
	for _, p := range after.Permissions() {
		names = append(names, p.Name())
	}
	assert.ElementsMatch(t, []string{held.Name(), granted.Name()}, names)

	for _, id := range []uint{approver.ID(), system.ID()} {
		_, err = svc.GrantApprovedPermissions(ctx, id, []permission.Permission{granted})
		require.ErrorIs(t, err, composables.ErrForbidden)
	}
}
