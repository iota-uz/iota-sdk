package middleware

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/pkg/accessrequest"
	"github.com/iota-uz/iota-sdk/pkg/accessrequest/accessrequesttest"
	"github.com/iota-uz/iota-sdk/pkg/types"
)

var (
	usersRead  = permission.MustCreate(uuid.New(), "User.Read", "user", permission.ActionRead, permission.ModifierAll)
	rolesRead  = permission.MustCreate(uuid.New(), "Role.Read", "role", permission.ActionRead, permission.ModifierAll)
	groupsRead = permission.MustCreate(uuid.New(), "Group.Read", "group", permission.ActionRead, permission.ModifierAll)
	auditRead  = permission.MustCreate(uuid.New(), "Audit.Read", "audit", permission.ActionRead, permission.ModifierAll)
)

func adminNav() []types.NavigationItem {
	return []types.NavigationItem{
		{Key: "admin", Name: "Administration", Children: []types.NavigationItem{
			{Key: "users", Name: "Users", Href: "/users", Permissions: []permission.Permission{usersRead}},
			{Key: "roles", Name: "Roles", Href: "/roles", Permissions: []permission.Permission{rolesRead}},
			{Key: "groups", Name: "Groups", Href: "/groups", Permissions: []permission.Permission{groupsRead}},
		}},
		{Key: "audit", Name: "Audit", Permissions: []permission.Permission{auditRead}, Children: []types.NavigationItem{
			{Key: "audit-log", Name: "Log", Href: "/audit/log?tenant=secret"},
		}},
	}
}

func TestWithLockedItemsShowsRequestableLeaves(t *testing.T) {
	t.Parallel()
	u := userWith(usersRead)
	items := adminNav()
	handler := accessrequesttest.New().Allow(accessrequest.Target{Action: "Role.Read"}, accessrequest.Target{Action: "Audit.Read"})
	ctx := accessrequest.WithHandler(context.Background(), handler)

	got := withLockedItems(ctx, items, filterItems(items, u), u)
	require.Len(t, got, 1, "a folder the user cannot open stays hidden")
	children := got[0].Children
	require.Len(t, children, 2)
	assert.Equal(t, "/users", children[0].Href)
	assert.Nil(t, children[0].Badge)
	assert.Equal(t, "Roles", children[1].Name)
	assert.Equal(t, "/access-requests?action=Role.Read&next=%2Froles", children[1].Href)
	assert.NotNil(t, children[1].Badge)
	assert.Equal(t, 1, handler.StateCalls(), "one batch for the sidebar")
}

func TestWithLockedItemsWithoutIntegrationKeepsFiltering(t *testing.T) {
	t.Parallel()
	u := userWith(usersRead)
	items := adminNav()
	filtered := filterItems(items, u)
	assert.Equal(t, filtered, withLockedItems(context.Background(), items, filtered, u))

	notGrantable := accessrequest.WithHandler(context.Background(), accessrequesttest.New())
	assert.Equal(t, filtered, withLockedItems(notGrantable, items, filtered, u))

	failing := accessrequesttest.New().Allow(accessrequest.Target{Action: "Role.Read"})
	failing.SetFail(true)
	assert.Equal(t, filtered, withLockedItems(accessrequest.WithHandler(context.Background(), failing), items, filtered, u))
}

func TestWithLockedItemsOffersAnyRequestableAlternative(t *testing.T) {
	t.Parallel()
	u := userWith(usersRead)
	items := []types.NavigationItem{{
		Key: "admin", Name: "Administration", Children: []types.NavigationItem{
			{Key: "users", Name: "Users", Href: "/users", Permissions: []permission.Permission{usersRead}},
			{
				Key: "access", Name: "Access", Href: "/access", Logic: types.PermissionLogicAny,
				Permissions: []permission.Permission{rolesRead, groupsRead},
			},
		},
	}}
	handler := accessrequesttest.New().Allow(accessrequest.Target{Action: "Group.Read"})
	got := withLockedItems(accessrequest.WithHandler(context.Background(), handler), items, filterItems(items, u), u)
	require.Len(t, got, 1)
	require.Len(t, got[0].Children, 2)
	assert.Equal(t, "/access-requests?action=Group.Read&next=%2Faccess", got[0].Children[1].Href,
		"the leaf asks for the alternative the host allows")
}

func TestWithLockedItemsSkipsUserWithoutPermissions(t *testing.T) {
	t.Parallel()
	u := userWith()
	items := adminNav()
	handler := accessrequesttest.New().Allow(accessrequest.Target{Action: "Role.Read"})
	got := withLockedItems(accessrequest.WithHandler(context.Background(), handler), items, nil, u)
	assert.Empty(t, got)
	assert.Zero(t, handler.StateCalls())
}

// A failed sidebar lookup is kept for the request, so a locked action or the
// 403 rendered after the sidebar shows nothing either and the Handler is not
// asked again.
func TestWithLockedItemsKeepsAFailedLookupForTheRequest(t *testing.T) {
	t.Parallel()
	u := userWith(usersRead)
	items := adminNav()
	handler := accessrequesttest.New().Allow(accessrequest.Target{Action: "Role.Read"})
	handler.SetFail(true)
	ctx := accessrequest.WithHandler(context.Background(), handler)
	withLockedItems(ctx, items, filterItems(items, u), u)
	calls := handler.StateCalls()

	handler.SetFail(false)
	state, err := accessrequest.Lookup(ctx, accessrequest.Target{Action: "Role.Read"})
	require.NoError(t, err)
	assert.False(t, state.Visible())
	assert.Equal(t, calls, handler.StateCalls())
}

// A failed sidebar lookup keeps the States the request already holds, such
// as one a NavItemsDecorator read through Shown.
func TestWithLockedItemsKeepsCachedStatesOnFailure(t *testing.T) {
	t.Parallel()
	u := userWith(usersRead)
	items := adminNav()
	roles := accessrequest.Target{Action: "Role.Read"}
	handler := accessrequesttest.New().Allow(roles)
	ctx := accessrequest.WithHandler(context.Background(), handler)
	accessrequest.Remember(ctx, roles, accessrequest.State{Requestable: true})

	handler.SetFail(true)
	got := withLockedItems(ctx, items, filterItems(items, u), u)
	handler.SetFail(false)

	children := got[0].Children
	require.Len(t, children, 2, "the leaf the request already holds as Visible stays locked, like its action")
	assert.Equal(t, "/access-requests?action=Role.Read&next=%2Froles", children[1].Href)
	assert.NotNil(t, children[1].Badge)

	state, err := accessrequest.Lookup(ctx, roles)
	require.NoError(t, err)
	assert.True(t, state.CanSubmit(), "the requestable Role.Read the request already showed stays")
	groups, err := accessrequest.Lookup(ctx, accessrequest.Target{Action: "Group.Read"})
	require.NoError(t, err)
	assert.False(t, groups.Visible(), "the failed Target reads as zero for the rest of the request")
}
