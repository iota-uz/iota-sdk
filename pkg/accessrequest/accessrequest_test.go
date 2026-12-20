package accessrequest_test

import (
	"context"
	"net/url"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/pkg/accessrequest"
	"github.com/iota-uz/iota-sdk/pkg/accessrequest/accessrequesttest"
)

func TestTargetValidate(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		target accessrequest.Target
		valid  bool
	}{
		{"permission name", accessrequest.Target{Action: "User.Create"}, true},
		{"with scope", accessrequest.Target{Action: "edo.sign", Scope: "edo:outgoing"}, true},
		{"empty action", accessrequest.Target{}, false},
		{"url", accessrequest.Target{Action: "/users/42/edit?token=secret"}, false},
		{"spaces", accessrequest.Target{Action: "Delete user John"}, false},
		{"query in scope", accessrequest.Target{Action: "User.Read", Scope: "id=42&x"}, false},
		{"too long", accessrequest.Target{Action: string(make([]byte, 200))}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if tc.valid {
				require.NoError(t, tc.target.Validate())
			} else {
				require.ErrorIs(t, tc.target.Validate(), accessrequest.ErrInvalidTarget)
			}
		})
	}
}

func TestTargetFromValuesRoundTrip(t *testing.T) {
	t.Parallel()
	target := accessrequest.Target{Action: "Role.Update", Scope: "core"}
	parsed, err := accessrequest.TargetFromValues(target.Query())
	require.NoError(t, err)
	assert.Equal(t, target, parsed)
	assert.Equal(t, "/access-requests?action=Role.Update&scope=core", target.PageURL())

	_, err = accessrequest.TargetFromValues(url.Values{"action": {"<script>"}})
	require.ErrorIs(t, err, accessrequest.ErrInvalidTarget)
}

func TestPageURLReturningKeepsOnlyLocalPaths(t *testing.T) {
	t.Parallel()
	target := accessrequest.Target{Action: "Role.Read"}
	assert.Equal(t, "/access-requests?action=Role.Read&next=%2Froles", target.PageURLReturning("/roles"))
	assert.Equal(t, "/access-requests?action=Role.Read&next=%2Faudit%2Flog", target.PageURLReturning("/audit/log?tenant=secret#x"))
	for _, unsafe := range []string{"", "roles", "//evil.example", "/\\evil.example", "https://evil.example/roles", "/access-requests", "/access-requests/state"} {
		assert.Equal(t, target.PageURL(), target.PageURLReturning(unsafe), unsafe)
	}
}

func TestStateVisibility(t *testing.T) {
	t.Parallel()
	assert.False(t, accessrequest.State{}.Visible(), "a denial nobody can lift shows nothing")
	assert.True(t, accessrequest.State{Requestable: true}.Visible())
	assert.True(t, accessrequest.State{Requestable: true}.CanSubmit())
	pending := accessrequest.State{Requestable: true, Status: accessrequest.StatusPending}
	assert.True(t, pending.Visible())
	assert.False(t, pending.CanSubmit(), "no second submission while pending")
	assert.True(t, accessrequest.State{Status: accessrequest.StatusRejected}.Visible())
	assert.False(t, accessrequest.State{Status: accessrequest.StatusRejected}.CanSubmit())
	approved := accessrequest.State{Requestable: true, Status: accessrequest.StatusApproved}
	assert.True(t, approved.Visible())
	assert.False(t, approved.CanSubmit(), "an approved request is not submitted again")
}

// countingHandler is a Handler without the batch extension.
type countingHandler struct{ calls map[accessrequest.Target]int }

func (h *countingHandler) State(_ context.Context, target accessrequest.Target) (accessrequest.State, error) {
	h.calls[target]++
	return accessrequest.State{Requestable: true}, nil
}

func (h *countingHandler) Request(_ context.Context, _ accessrequest.Target) (accessrequest.State, error) {
	return accessrequest.State{}, nil
}

func TestLookupManyAsksOncePerTarget(t *testing.T) {
	t.Parallel()
	handler := &countingHandler{calls: map[accessrequest.Target]int{}}
	ctx := accessrequest.WithHandler(context.Background(), handler)
	role := accessrequest.Target{Action: "Role.Read"}
	group := accessrequest.Target{Action: "Group.Read"}

	states, err := accessrequest.LookupMany(ctx, []accessrequest.Target{role, group, role})
	require.NoError(t, err)
	require.Len(t, states, 3)
	assert.True(t, states[0].Requestable)
	assert.True(t, states[2].Requestable, "a repeated Target gets the same State")
	assert.Equal(t, map[accessrequest.Target]int{role: 1, group: 1}, handler.calls)
}

func TestNextKeepsOnlyLocalPaths(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	assert.Equal(t, "/groups", accessrequest.NextFrom(accessrequest.WithNext(ctx, "/groups?tab=1")))
	assert.Empty(t, accessrequest.NextFrom(accessrequest.WithNext(ctx, "https://evil.example")))
}

type permitter map[string]bool

func (p permitter) Can(perm permission.Permission) bool { return p[perm.Name()] }

func perm(name string) permission.Permission {
	return permission.MustCreate(uuid.New(), name, "test", permission.ActionRead, permission.ModifierAll)
}

func TestMissing(t *testing.T) {
	t.Parallel()
	read, update := perm("Doc.Read"), perm("Doc.Update")
	perms := []permission.Permission{read, update}

	_, denied := accessrequest.Missing(permitter{"Doc.Read": true, "Doc.Update": true}, perms, false)
	assert.False(t, denied)

	target, denied := accessrequest.Missing(permitter{"Doc.Read": true}, perms, false)
	assert.True(t, denied)
	assert.Equal(t, accessrequest.Target{Action: "Doc.Update"}, target, "names the permission the user lacks")

	_, denied = accessrequest.Missing(permitter{"Doc.Update": true}, perms, true)
	assert.False(t, denied, "one permission is enough with any")

	target, denied = accessrequest.Missing(permitter{}, perms, true)
	assert.True(t, denied)
	assert.Equal(t, "Doc.Read", target.Action)

	target, denied = accessrequest.Missing(nil, perms, false)
	assert.True(t, denied, "no user lacks every permission")
	assert.Equal(t, "Doc.Read", target.Action)

	_, denied = accessrequest.Missing(nil, nil, false)
	assert.False(t, denied, "no permission required")
}

func TestLookupWithoutHandler(t *testing.T) {
	t.Parallel()
	state, err := accessrequest.Lookup(context.Background(), accessrequest.Target{Action: "User.Create"})
	require.NoError(t, err)
	assert.False(t, state.Visible())
	assert.False(t, accessrequest.Enabled(context.Background()))
}

func TestLookupMemoizesPerRequest(t *testing.T) {
	t.Parallel()
	target := accessrequest.Target{Action: "User.Create"}
	handler := accessrequesttest.New().Allow(target)
	ctx := accessrequest.WithHandler(context.Background(), handler)

	for range 3 {
		state, err := accessrequest.Lookup(ctx, target)
		require.NoError(t, err)
		assert.True(t, state.CanSubmit())
	}
	assert.Equal(t, 1, handler.StateCalls())

	states, err := accessrequest.LookupMany(ctx, []accessrequest.Target{target, {Action: "Role.Read"}, {Action: "bad target"}})
	require.NoError(t, err)
	assert.True(t, states[0].Requestable)
	assert.False(t, states[1].Visible())
	assert.False(t, states[2].Visible(), "invalid targets never reach the handler")
	assert.Equal(t, 2, handler.StateCalls())

	accessrequest.Remember(ctx, target, accessrequest.State{Status: accessrequest.StatusPending})
	state, err := accessrequest.Lookup(ctx, target)
	require.NoError(t, err)
	assert.Equal(t, accessrequest.StatusPending, state.Status)
}

func TestLookupReportsHandlerError(t *testing.T) {
	t.Parallel()
	handler := accessrequesttest.New()
	handler.SetFail(true)
	ctx := accessrequest.WithHandler(context.Background(), handler)
	_, err := accessrequest.Lookup(ctx, accessrequest.Target{Action: "User.Create"})
	require.ErrorIs(t, err, accessrequesttest.ErrUnavailable)
}

func TestDeniedTarget(t *testing.T) {
	t.Parallel()
	ctx := accessrequest.WithDenied(context.Background(), accessrequest.Target{Action: "/secret?id=1"})
	_, ok := accessrequest.DeniedFrom(ctx)
	assert.False(t, ok, "unsafe targets are dropped")

	ctx = accessrequest.WithDenied(context.Background(), accessrequest.Target{Action: "Role.Read"})
	target, ok := accessrequest.DeniedFrom(ctx)
	assert.True(t, ok)
	assert.Equal(t, "Role.Read", target.Action)
}

func TestStateSeen(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "none", accessrequest.State{}.Seen())
	assert.Equal(t, "rejected", accessrequest.State{Status: accessrequest.StatusRejected}.Seen())
	assert.Equal(t, "rejected:7", accessrequest.State{Status: accessrequest.StatusRejected, Revision: "7"}.Seen())
	assert.NotEqual(t,
		accessrequest.State{Status: accessrequest.StatusRejected, Revision: "7"}.Seen(),
		accessrequest.State{Status: accessrequest.StatusRejected, Revision: "9"}.Seen(),
		"a second decision does not accept a form of the first")
}

func TestChooseOffersTheFirstVisibleAlternative(t *testing.T) {
	t.Parallel()
	read, update := perm("Doc.Read"), perm("Doc.Update")
	candidates := accessrequest.Candidates(permitter{}, []permission.Permission{read, update}, true)
	require.Equal(t, []accessrequest.Target{{Action: "Doc.Read"}, {Action: "Doc.Update"}}, candidates)
	assert.Empty(t, accessrequest.Candidates(permitter{"Doc.Update": true}, []permission.Permission{read, update}, true))
	assert.Equal(t, []accessrequest.Target{{Action: "Doc.Update"}},
		accessrequest.Candidates(permitter{"Doc.Read": true}, []permission.Permission{read, update}, false))

	target, err := accessrequest.Choose(context.Background(), candidates)
	require.NoError(t, err)
	assert.Equal(t, "Doc.Read", target.Action, "without a Handler the first alternative")

	handler := accessrequesttest.New().Allow(accessrequest.Target{Action: "Doc.Update"})
	ctx := accessrequest.WithHandler(context.Background(), handler)
	target, err = accessrequest.Choose(ctx, candidates)
	require.NoError(t, err)
	assert.Equal(t, "Doc.Update", target.Action, "the alternative the host offers")
	state, err := accessrequest.Lookup(ctx, target)
	require.NoError(t, err)
	assert.True(t, state.CanSubmit())
	assert.Equal(t, 1, handler.StateCalls(), "the States stay cached for the request")

	target, err = accessrequest.Choose(accessrequest.WithHandler(context.Background(), accessrequesttest.New()), candidates)
	require.NoError(t, err)
	assert.Equal(t, "Doc.Read", target.Action, "none offered: the first alternative")

	failing := accessrequesttest.New()
	failing.SetFail(true)
	target, err = accessrequest.Choose(accessrequest.WithHandler(context.Background(), failing), candidates)
	require.Error(t, err)
	assert.Equal(t, "Doc.Read", target.Action)
}
