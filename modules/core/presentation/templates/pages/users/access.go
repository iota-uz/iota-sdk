package users

import (
	"context"

	"github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/viewmodels"
	"github.com/iota-uz/iota-sdk/pkg/composables"
)

// canSaveUser reports whether the editor renders the save form for u: u can
// be changed and a signed-in user holds User.Update. A render without a user
// in the context gets the read-only view.
func canSaveUser(ctx context.Context, u *viewmodels.User) bool {
	return u.CanUpdate && composables.CanUserStrict(ctx, permissions.UserUpdate) == nil
}

// canDeleteUser is canSaveUser for the delete form and its confirmation.
func canDeleteUser(ctx context.Context, props *EditFormProps) bool {
	return props.CanDelete && composables.CanUserStrict(ctx, permissions.UserDelete) == nil
}

// canUnblockUser is canSaveUser for the unblock confirmation of a blocked u.
func canUnblockUser(ctx context.Context, u *viewmodels.User) bool {
	return u.CanUpdate && u.IsBlocked && composables.CanUserStrict(ctx, permissions.UserUpdateBlockStatus) == nil
}
