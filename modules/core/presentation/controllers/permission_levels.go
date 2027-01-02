package controllers

import (
	"github.com/google/uuid"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/viewmodels"
	"github.com/iota-uz/iota-sdk/pkg/mapping"
	"github.com/iota-uz/iota-sdk/pkg/rbac"
)

type permissionPredicate func(permission.Permission) bool

func permissionSelector(selected []permission.Permission) permissionPredicate {
	ids := permissionIDs(selected)
	return func(candidate permission.Permission) bool {
		_, ok := ids[candidate.ID()]
		return ok
	}
}

func permissionIDs(permissions []permission.Permission) map[uuid.UUID]struct{} {
	ids := make(map[uuid.UUID]struct{}, len(permissions))
	for _, p := range permissions {
		ids[p.ID()] = struct{}{}
	}
	return ids
}

func filterPermissions(permissions []permission.Permission, keep permissionPredicate) []permission.Permission {
	result := make([]permission.Permission, 0, len(permissions))
	for _, p := range permissions {
		if keep(p) {
			result = append(result, p)
		}
	}
	return result
}

// uniquePermissions drops repeats, so a permission declared twice in a set
// gets one control.
func uniquePermissions(permissions []permission.Permission) []permission.Permission {
	seen := make(map[uuid.UUID]struct{}, len(permissions))
	return filterPermissions(permissions, func(p permission.Permission) bool {
		_, repeated := seen[p.ID()]
		seen[p.ID()] = struct{}{}
		return !repeated
	})
}

// mergePermissions returns base followed by the permissions of extra it lacks.
func mergePermissions(base, extra []permission.Permission) []permission.Permission {
	inBase := permissionSelector(base)
	missing := filterPermissions(extra, func(p permission.Permission) bool { return !inBase(p) })
	return append(append([]permission.Permission{}, base...), missing...)
}

func permissionNames(permissions []permission.Permission) []string {
	names := make([]string, 0, len(permissions))
	for _, p := range permissions {
		names = append(names, p.Name())
	}
	return names
}

// permissionsNotShown returns the held permissions the form has no control
// for. A submitted form says nothing about them, so saving must keep them.
func permissionsNotShown(groups []*viewmodels.ModulePermissionGroup, held []permission.Permission) []permission.Permission {
	shown := make(map[string]struct{})
	for _, module := range groups {
		for _, resource := range module.ResourceGroups {
			for _, set := range resource.PermissionSets {
				for _, item := range set.Permissions {
					shown[item.ID] = struct{}{}
				}
			}
		}
	}
	return filterPermissions(held, func(p permission.Permission) bool {
		_, ok := shown[p.ID().String()]
		return !ok
	})
}

func permissionResource(permissions []permission.Permission) string {
	for _, p := range permissions {
		if p.Resource() != "" {
			return string(p.Resource())
		}
	}
	return ""
}

func permissionItems(permissions []permission.Permission, isSelected permissionPredicate) []*viewmodels.PermissionItem {
	return mapping.MapViewModels(permissions, func(p permission.Permission) *viewmodels.PermissionItem {
		return &viewmodels.PermissionItem{ID: p.ID().String(), Name: p.Name(), Checked: isSelected(p)}
	})
}

func permissionLinks(links []rbac.PermissionLink) []viewmodels.PermissionLink {
	return mapping.MapViewModels(links, func(l rbac.PermissionLink) viewmodels.PermissionLink {
		return viewmodels.PermissionLink{Label: l.Label, URL: l.URL, Hint: l.Hint}
	})
}

// buildPermissionSetItem returns the toggle of set and the resource it is
// listed under, which is empty when no permission names one.
func buildPermissionSetItem(set rbac.PermissionSet, isSelected permissionPredicate) (*viewmodels.PermissionSetItem, string) {
	checked := len(filterPermissions(set.Permissions, isSelected))
	return &viewmodels.PermissionSetItem{
		Key:         set.Key,
		Label:       set.Label,
		Description: set.Description,
		Checked:     checked > 0 && checked == len(set.Permissions),
		Partial:     checked > 0 && checked < len(set.Permissions),
		Permissions: permissionItems(set.Permissions, isSelected),
		Links:       permissionLinks(set.Links),
	}, permissionResource(set.Permissions)
}

// buildModuleItem returns the control for the set at index with only the
// permissions grantable accepts. It returns nil when there are none, or when
// the control of another set already covers this one.
func buildModuleItem(schema *rbac.PermissionSchema, index int, isSelected, grantable permissionPredicate) (*viewmodels.PermissionSetItem, string) {
	if view, manage, ok := levelPair(schema, index); ok {
		if index != min(view, manage) {
			return nil, ""
		}
		return buildLevelsItem(schema.Sets[view], schema.Sets[manage], isSelected, grantable)
	}
	set := schema.Sets[index]
	all := uniquePermissions(set.Permissions)
	set.Permissions = filterPermissions(all, grantable)
	if len(all) > 0 && len(set.Permissions) == 0 {
		return nil, ""
	}
	item, resource := buildPermissionSetItem(set, isSelected)
	_, missing := countHidden(all, isSelected, grantable)
	item.Missing = missing > 0
	return item, resource
}

// countHidden counts the permissions grantable rejects, which get no control:
// first those isSelected accepts, then the rest.
func countHidden(permissions []permission.Permission, isSelected, grantable permissionPredicate) (int, int) {
	granted, missing := 0, 0
	for _, p := range permissions {
		switch {
		case grantable(p):
		case isSelected(p):
			granted++
		default:
			missing++
		}
	}
	return granted, missing
}

func buildLevel(set rbac.PermissionSet, permissions []permission.Permission, isSelected, grantable permissionPredicate) viewmodels.PermissionLevel {
	hiddenGranted, hiddenMissing := countHidden(permissions, isSelected, grantable)
	return viewmodels.PermissionLevel{
		Label:         set.Label,
		Description:   set.Description,
		Permissions:   permissionItems(filterPermissions(permissions, grantable), isSelected),
		HiddenGranted: hiddenGranted,
		HiddenMissing: hiddenMissing,
	}
}

// levelPair finds the view and manage sets of the section the set at index
// belongs to. Only the first set of each level forms the pair, so a repeated
// declaration stays a toggle of its own.
func levelPair(schema *rbac.PermissionSchema, index int) (int, int, bool) {
	set := schema.Sets[index]
	if set.Section == nil {
		return 0, 0, false
	}
	view, manage := -1, -1
	for i, candidate := range schema.Sets {
		if candidate.Section == nil || candidate.Section.Key != set.Section.Key || candidate.Module != set.Module {
			continue
		}
		switch {
		case candidate.Level == rbac.AccessView && view < 0:
			view = i
		case candidate.Level == rbac.AccessManage && manage < 0:
			manage = i
		}
	}
	if view < 0 || manage < 0 || (index != view && index != manage) {
		return 0, 0, false
	}
	viewPermissions := schema.Sets[view].Permissions
	added := len(mergePermissions(viewPermissions, schema.Sets[manage].Permissions)) - len(viewPermissions)
	return view, manage, len(viewPermissions) > 0 && added > 0
}

func buildLevelsItem(view, manage rbac.PermissionSet, isSelected, grantable permissionPredicate) (*viewmodels.PermissionSetItem, string) {
	view.Permissions = uniquePermissions(view.Permissions)
	all := mergePermissions(view.Permissions, uniquePermissions(manage.Permissions))
	added := all[len(view.Permissions):]
	resource := permissionResource(all)

	viewLevel := buildLevel(view, view.Permissions, isSelected, grantable)
	manageLevel := buildLevel(manage, added, isSelected, grantable)
	shown := len(viewLevel.Permissions) + len(manageLevel.Permissions)
	if shown == 0 {
		return nil, ""
	}

	granted := len(filterPermissions(all, isSelected))
	viewGranted := len(filterPermissions(view.Permissions, isSelected))
	state := viewmodels.AccessPartial
	switch {
	case granted == 0:
		state = viewmodels.AccessNone
	case granted == len(all):
		state = viewmodels.AccessManage
	case granted == viewGranted && viewGranted == len(view.Permissions):
		state = viewmodels.AccessView
	}

	levels := &viewmodels.PermissionLevels{
		State:     state,
		CanView:   len(viewLevel.Permissions) == len(view.Permissions),
		CanManage: shown == len(all),
		View:      viewLevel,
		Manage:    manageLevel,
		Granted:   granted,
		Total:     len(all),
	}
	links := append([]viewmodels.PermissionLink{}, permissionLinks(view.Links)...)
	for _, link := range permissionLinks(manage.Links) {
		if !containsLink(links, link) {
			links = append(links, link)
		}
	}
	section := view.Section
	return &viewmodels.PermissionSetItem{
		Key:         section.Key,
		Label:       section.Label,
		Description: section.Description,
		Checked:     state == viewmodels.AccessManage,
		Partial:     granted > 0 && granted < len(all),
		Permissions: append(append([]*viewmodels.PermissionItem{}, levels.View.Permissions...), levels.Manage.Permissions...),
		Links:       links,
		Levels:      levels,
		Missing:     viewLevel.HiddenMissing+manageLevel.HiddenMissing > 0,
	}, resource
}

func containsLink(links []viewmodels.PermissionLink, link viewmodels.PermissionLink) bool {
	for _, existing := range links {
		if existing == link {
			return true
		}
	}
	return false
}
