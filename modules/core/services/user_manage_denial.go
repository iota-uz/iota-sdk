package services

import (
	"github.com/google/uuid"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
)

// UserManageDenialReason says why an actor may not manage a user.
type UserManageDenialReason string

const (
	UserDenialSelf               UserManageDenialReason = "self"
	UserDenialSystem             UserManageDenialReason = "system"
	UserDenialMissingPermissions UserManageDenialReason = "missing_permissions"
	UserDenialOther              UserManageDenialReason = "other" // no actor, or another tenant
)

// UserManageDenial explains a refusal of CanManageUser. Missing lists the
// permissions the target holds and the actor does not; show it only to an
// actor who may update users.
type UserManageDenial struct {
	Reason  UserManageDenialReason
	Missing []permission.Permission
}

// ExplainUserDenial returns why actor may not manage target, or nil when
// CanManageUser allows it.
func (p *PrivilegeGrantPolicy) ExplainUserDenial(actor user.User, target user.User) *UserManageDenial {
	if target == nil {
		return &UserManageDenial{Reason: UserDenialOther}
	}
	return p.ExplainUserProjectionDenial(actor, target.ID(), target.TenantID(), target.Type(), user.EffectivePermissions(target))
}

// ExplainUserProjectionDenial is ExplainUserDenial for CanManageUserProjection.
func (p *PrivilegeGrantPolicy) ExplainUserProjectionDenial(actor user.User, targetID uint, targetTenantID uuid.UUID, targetType user.Type, targetPermissions []permission.Permission) *UserManageDenial {
	switch {
	case actor == nil:
		return &UserManageDenial{Reason: UserDenialOther}
	case actor.ID() == targetID:
		return &UserManageDenial{Reason: UserDenialSelf}
	case targetType == user.TypeSystem:
		return &UserManageDenial{Reason: UserDenialSystem}
	case actor.TenantID() != targetTenantID:
		return &UserManageDenial{Reason: UserDenialOther}
	}
	if missing := missingPermissions(user.EffectivePermissions(actor), targetPermissions); len(missing) > 0 {
		return &UserManageDenial{Reason: UserDenialMissingPermissions, Missing: missing}
	}
	return nil
}

// missingPermissions returns the requested permissions actorPermissions do not
// dominate, each once.
func missingPermissions(actorPermissions, requestedPermissions []permission.Permission) []permission.Permission {
	missing := make([]permission.Permission, 0, len(requestedPermissions))
	seen := make(map[uuid.UUID]struct{})
	for _, requested := range requestedPermissions {
		if _, ok := seen[requested.ID()]; ok || Dominates(actorPermissions, []permission.Permission{requested}) {
			continue
		}
		seen[requested.ID()] = struct{}{}
		missing = append(missing, requested)
	}
	return missing
}
