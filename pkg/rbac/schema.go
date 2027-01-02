// Package rbac provides this package.
package rbac

import (
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
)

// PermissionSchema defines how permissions are organized into sets
type PermissionSchema struct {
	Sets []PermissionSet
}

// PermissionSet defines a group of permissions that are managed together
type PermissionSet struct {
	Key         string                  // Unique identifier (e.g., "view", "manage")
	Label       string                  // Display name
	Description string                  // Optional description
	Module      string                  // Module name (e.g., "Core", "Finance", "CRM")
	Permissions []permission.Permission // The actual permissions in this set
	Links       []PermissionLink        // Optional places in the app the set opens
	Section     *PermissionSection      // Optional section the set is an access level of; see AccessLevels
	Level       AccessLevel             // The level of Section this set grants
}

// PermissionLink points at a place in the application a permission set opens.
type PermissionLink struct {
	Label string // Translation key of the path, e.g. "Analytics → Ali"
	URL   string // Application path or absolute external address
	Hint  string // Optional translation key, e.g. `the "Export" button`
}

// PermissionSection is an area of the application with a view and a manage
// set. The role editor offers one None / View / Manage choice for it.
type PermissionSection struct {
	Key         string // Unique within the module
	Label       string // Translation key; empty shows the resource name
	Description string // Optional translation key
}

// AccessLevel is the level of a PermissionSection a set grants.
type AccessLevel string

const (
	AccessView   AccessLevel = "view"
	AccessManage AccessLevel = "manage"
)

// AccessLevels declares view and manage as the two levels of section. The
// manage level always grants the permissions of view too, so manage may list
// only what it adds. Both sets must belong to the same module; otherwise, or
// when manage adds nothing to view, the editor keeps them as two toggles.
func AccessLevels(section PermissionSection, view, manage PermissionSet) []PermissionSet {
	view.Section, view.Level = &section, AccessView
	manage.Section, manage.Level = &section, AccessManage
	return []PermissionSet{view, manage}
}
