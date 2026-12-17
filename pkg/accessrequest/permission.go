package accessrequest

import "github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"

// Permitter is the part of a user that answers permission checks.
type Permitter interface {
	Can(permission.Permission) bool
}

// ForPermission is the SDK's Target for an operation guarded by perm: its
// Action is the permission name.
func ForPermission(perm permission.Permission) Target {
	if perm == nil {
		return Target{}
	}
	return Target{Action: perm.Name()}
}

// Missing returns the Target of the permission u lacks among perms, and false
// when u may perform the operation. With anyOf set, one held permission is
// enough and the Target names the first of perms; otherwise it names the
// first permission u lacks. A nil u lacks every permission.
func Missing(u Permitter, perms []permission.Permission, anyOf bool) (Target, bool) {
	var first permission.Permission
	for _, perm := range perms {
		if perm == nil {
			continue
		}
		if first == nil {
			first = perm
		}
		held := u != nil && u.Can(perm)
		if anyOf && held {
			return Target{}, false
		}
		if !anyOf && !held {
			return ForPermission(perm), true
		}
	}
	if anyOf && first != nil {
		return ForPermission(first), true
	}
	return Target{}, false
}
