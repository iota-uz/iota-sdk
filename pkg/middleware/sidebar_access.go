package middleware

import (
	"context"

	accesscomponents "github.com/iota-uz/iota-sdk/components/accessrequest"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/pkg/accessrequest"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/types"
)

// withLockedItems returns filtered extended with the leaves of items the user
// cannot open but may request: each keeps its name and icon, links to the
// access request page and carries a lock badge. Folders the user cannot open
// stay hidden, and so does everything when the host has no access request
// Handler or the user holds no permission at all.
func withLockedItems(ctx context.Context, items, filtered []types.NavigationItem, u user.User) []types.NavigationItem {
	if !accessrequest.Enabled(ctx) || len(user.EffectivePermissions(u)) == 0 {
		return filtered
	}
	var targets []accessrequest.Target
	collectDeniedLeaves(items, u, &targets)
	if len(targets) == 0 {
		return filtered
	}
	states, err := accessrequest.LookupMany(ctx, targets)
	if err != nil {
		composables.UseLogger(ctx).WithError(err).Warn("access request states for navigation failed")
		return filtered
	}
	visible := make(map[accessrequest.Target]accessrequest.State, len(targets))
	for i, target := range targets {
		if states[i].Visible() {
			visible[target] = states[i]
		}
	}
	if len(visible) == 0 {
		return filtered
	}
	return lockItems(items, u, visible)
}

func deniedLeafTarget(item types.NavigationItem, u user.User) (accessrequest.Target, bool) {
	if len(item.Children) > 0 || item.Href == "" || item.HasPermission(u) {
		return accessrequest.Target{}, false
	}
	return accessrequest.Missing(u, item.Permissions, item.Logic == types.PermissionLogicAny)
}

func collectDeniedLeaves(items []types.NavigationItem, u user.User, targets *[]accessrequest.Target) {
	for _, item := range items {
		if len(item.Children) > 0 {
			if item.HasPermission(u) {
				collectDeniedLeaves(item.Children, u, targets)
			}
			continue
		}
		if target, denied := deniedLeafTarget(item, u); denied {
			*targets = append(*targets, target)
		}
	}
}

// lockItems mirrors filterItems, keeping the denied leaves found in visible
// as locked links.
func lockItems(items []types.NavigationItem, u user.User, visible map[accessrequest.Target]accessrequest.State) []types.NavigationItem {
	out := make([]types.NavigationItem, 0, len(items))
	for _, item := range items {
		if len(item.Children) == 0 {
			if item.HasPermission(u) {
				out = append(out, filterItems([]types.NavigationItem{item}, u)...)
				continue
			}
			target, denied := deniedLeafTarget(item, u)
			state, ok := visible[target]
			if !denied || !ok {
				continue
			}
			item.Href = target.PageURL()
			item.Badge = accesscomponents.NavBadge(state)
			item.Keywords = append([]string(nil), item.Keywords...)
			out = append(out, item)
			continue
		}
		if !item.HasPermission(u) {
			continue
		}
		children := lockItems(item.Children, u, visible)
		if len(children) == 0 {
			continue
		}
		kept := filterItems([]types.NavigationItem{{
			Key: item.Key, Name: item.Name, Workspace: item.Workspace, Pinned: item.Pinned, Href: item.Href,
			Keywords: item.Keywords, Icon: item.Icon, Permissions: item.Permissions, Logic: item.Logic,
			IsBeta: item.IsBeta, Badge: item.Badge, ForEveryone: item.ForEveryone,
		}}, u)
		if len(kept) == 0 {
			continue
		}
		kept[0].Children = children
		out = append(out, kept[0])
	}
	return out
}
