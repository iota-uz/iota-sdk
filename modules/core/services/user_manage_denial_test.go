package services_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/modules/core/services"
)

func TestPrivilegeGrantPolicy_ExplainUserDenial(t *testing.T) {
	t.Parallel()

	tenantID := uuid.New()
	account := func(id uint, tenant uuid.UUID, kind user.Type, held ...permission.Permission) user.User {
		return user.New("Test", "User", internet.MustParseEmail("denial@example.com"), user.UILanguageEN,
			user.WithID(id), user.WithTenantID(tenant), user.WithType(kind), user.WithPermissions(held))
	}
	actor := account(1, tenantID, user.TypeUser, permissions.UserRead, permissions.UserUpdate)
	policy := &services.PrivilegeGrantPolicy{}

	for _, tc := range []struct {
		name    string
		actor   user.User
		target  user.User
		reason  services.UserManageDenialReason
		missing []permission.Permission
	}{
		{name: "allowed", actor: actor, target: account(2, tenantID, user.TypeUser, permissions.UserRead)},
		{name: "self", actor: actor, target: actor, reason: services.UserDenialSelf},
		{name: "system account", actor: actor, target: account(2, tenantID, user.TypeSystem, permissions.UserDelete), reason: services.UserDenialSystem},
		{
			name: "stronger user", actor: actor,
			target:  account(2, tenantID, user.TypeUser, permissions.UserRead, permissions.UserDelete, permissions.RoleRead, permissions.UserDelete),
			reason:  services.UserDenialMissingPermissions,
			missing: []permission.Permission{permissions.UserDelete, permissions.RoleRead},
		},
		{name: "another tenant", actor: actor, target: account(2, uuid.New(), user.TypeUser, permissions.UserDelete), reason: services.UserDenialOther},
		{name: "no actor", target: actor, reason: services.UserDenialOther},
		{name: "no target", actor: actor, reason: services.UserDenialOther},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			denial := policy.ExplainUserDenial(tc.actor, tc.target)
			assert.Equal(t, denial == nil, policy.CanManageUser(tc.actor, tc.target), "the reason and the decision agree")
			if tc.reason == "" {
				assert.Nil(t, denial)
				return
			}
			require.NotNil(t, denial)
			assert.Equal(t, tc.reason, denial.Reason)
			assert.Equal(t, tc.missing, denial.Missing)
		})
	}
}
