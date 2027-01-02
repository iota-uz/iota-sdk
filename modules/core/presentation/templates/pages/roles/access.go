package roles

import (
	"context"

	"github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/viewmodels"
	"github.com/iota-uz/iota-sdk/pkg/composables"
)

// canSaveRole reports whether the editor renders the save form for role: the
// role can be changed and a signed-in user holds Role.Update. A render
// without a user in the context gets the read-only view.
func canSaveRole(ctx context.Context, role *viewmodels.Role) bool {
	return role.CanUpdate && composables.CanUserStrict(ctx, permissions.RoleUpdate) == nil
}

// canDeleteRole is canSaveRole for the delete form and its confirmation.
func canDeleteRole(ctx context.Context, role *viewmodels.Role) bool {
	return role.CanDelete && composables.CanUserStrict(ctx, permissions.RoleDelete) == nil
}
