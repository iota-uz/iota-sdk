# Permission sets in the role editor

A host describes the role editor with `rbac.PermissionSchema`. Every
`rbac.PermissionSet` is a toggle. Two optional additions make a long list
readable; a set without them looks and works as before.

## Links

`Links` lists the places a set opens. `Label` and `Hint` are translation keys.
`URL` is an application path or an absolute external address. Every link opens
in a new tab and never changes the permission. Use `Hint` when the permission
opens an action on the page and not the page itself.

## Access levels

`rbac.AccessLevels` ties the view and manage sets of one section together. The
editor then shows one None / View / Manage choice.

```go
sets = append(sets, rbac.AccessLevels(
	rbac.PermissionSection{Key: "ali", Label: "PermissionSections.Ali"},
	rbac.PermissionSet{
		Key: "ali_view", Module: "Analytics",
		Label:       "PermissionSets.Analytics.AliView.Label",
		Permissions: []permission.Permission{AliRead},
		Links: []rbac.PermissionLink{
			{Label: "PermissionLinks.AnalyticsAli", URL: "/analytics/ali"},
		},
	},
	rbac.PermissionSet{
		Key: "ali_manage", Module: "Analytics",
		Label:       "PermissionSets.Analytics.AliManage.Label",
		Permissions: []permission.Permission{AliExport}, // view is added by the level
		Links: []rbac.PermissionLink{
			{Label: "PermissionLinks.AnalyticsAli", URL: "/analytics/ali", Hint: "PermissionLinks.ExportButton"},
		},
	},
)...)
```

- Section keys are unique within a module, and both sets name the same module.
  Otherwise, or when manage adds nothing to view, the sets stay two toggles.
- An empty section `Label` shows the resource name.
- Manage grants the permissions of both sets.
- A role that holds only a part of a level shows as partial access. Opening and
  saving it changes nothing. Every permission can still be changed on its own.
- A level that contains a permission the administrator lacks cannot be chosen.
  The server checks every submitted permission as before.
- A permission may belong to several sets. Lowering a level removes it unless
  another set is granted in full; the section then names that set.

The direct permissions tab of the user form shows links but keeps toggles.
