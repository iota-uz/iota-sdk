package middleware

import (
	"context"

	accesscomponents "github.com/iota-uz/iota-sdk/components/accessrequest"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/pkg/accessrequest"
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
		accesscomponents.LogError(ctx, err, accessrequest.Target{}, "access request states for navigation failed")
		// Like a failed lookup for an action: the zero State is kept for the
		// request, so the actions and the 403 rendered after the sidebar show
		// nothing either and the Handler is not asked again. States the
		// request already holds (a NavItemsDecorator calling Shown) stay, and
		// the sidebar locks their leaves just as those actions show them.
		states = accessrequest.RememberFailed(ctx, targets...)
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

// deniedLeafTargets returns the Targets that would open a leaf the user
// cannot open (accessrequest.Candidates): the first missing permission, or
// every alternative of a leaf that needs any one of its permissions. The leaf
// offers the first of them the host shows, like accessrequest.Choose.
func deniedLeafTargets(item types.NavigationItem, u user.User) []accessrequest.Target {
	if len(item.Children) > 0 || item.Href == "" || item.HasPermission(u) {
		return nil
	}
	return accessrequest.Candidates(u, item.Permissions, item.Logic == types.PermissionLogicAny)
}

func collectDeniedLeaves(items []types.NavigationItem, u user.User, targets *[]accessrequest.Target) {
	for _, item := range items {
		if len(item.Children) > 0 {
			if item.HasPermission(u) {
				collectDeniedLeaves(item.Children, u, targets)
			}
			continue
		}
		*targets = append(*targets, deniedLeafTargets(item, u)...)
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
			candidates := deniedLeafTargets(item, u)
			states := make([]accessrequest.State, len(candidates))
			for i, candidate := range candidates {
				states[i] = visible[candidate]
			}
			target, state, ok := accessrequest.FirstVisible(candidates, states)
			if !ok {
				continue
			}
			item.Href = target.PageURLReturning(item.Href)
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
