// Package viewmodels provides this package.
package viewmodels

type Permission struct {
	ID       string
	Name     string
	Resource string
	Action   string
	Modifier string
}

func (p *Permission) DisplayName() string {
	if p.Name != "" {
		return p.Name
	}

	return p.Action + " " + p.Resource + " (" + p.Modifier + ")"
}

// PermissionItem represents a single permission with its selection state
// Used for UI rendering in forms
type PermissionItem struct {
	ID      string
	Name    string
	Checked bool
}

// PermissionGroup represents a group of permissions categorized by resource
// Used for UI rendering in forms
type PermissionGroup struct {
	Resource    string
	Permissions []*PermissionItem
}

// PermissionSetItem represents a permission set with its selection state
// Used when RBAC has a schema configured
type PermissionSetItem struct {
	Key         string
	Label       string
	Description string
	Checked     bool
	Partial     bool              // True if only some permissions in the set are checked
	Permissions []*PermissionItem // Child permissions in this set
	Links       []PermissionLink  // Places in the app this set opens
	Levels      *PermissionLevels // Set when the item is a None / View / Manage choice
	Missing     bool              // Lacks a permission that is not in Permissions, because the current user may not grant it
}

// PermissionLink is a place in the application a permission set opens. Label
// and Hint are translation keys.
type PermissionLink struct {
	Label string
	URL   string
	Hint  string
}

// Access states of a section with view and manage levels. AccessPartial means
// the permissions held match no level exactly.
const (
	AccessNone    = "none"
	AccessView    = "view"
	AccessManage  = "manage"
	AccessPartial = "partial"
)

// PermissionLevels is the None / View / Manage choice of a section. Granted
// and Total count every permission of the section, View and Manage list only
// those the current user may grant.
type PermissionLevels struct {
	State     string
	CanView   bool // The current user may grant every permission of the view level
	CanManage bool // The current user may grant every permission of the manage level
	View      PermissionLevel
	Manage    PermissionLevel // Only what the level adds to View
	Granted   int
	Total     int
}

// Hidden is the number of permissions the current user may not grant.
func (l *PermissionLevels) Hidden() int {
	return l.Total - len(l.View.Permissions) - len(l.Manage.Permissions)
}

// PermissionLevel is one level of PermissionLevels.
type PermissionLevel struct {
	Label         string
	Description   string
	Permissions   []*PermissionItem
	HiddenGranted int // Granted permissions of the level that are not in Permissions
	HiddenMissing int // Permissions of the level that are neither granted nor in Permissions
}

// ResourcePermissionGroup represents permissions grouped by resource
// Each resource can have multiple permission sets
type ResourcePermissionGroup struct {
	Resource       string
	PermissionSets []*PermissionSetItem
}

// ModulePermissionGroup represents permissions grouped by module
// Each module contains resource groups to maintain the hierarchical structure
type ModulePermissionGroup struct {
	Module         string
	ResourceGroups []*ResourcePermissionGroup
}
