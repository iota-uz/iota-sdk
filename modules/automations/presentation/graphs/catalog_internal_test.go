package graphs

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/automation/catalog"
	"github.com/iota-uz/iota-sdk/pkg/automation/connectors/telegram"
	"github.com/iota-uz/iota-sdk/pkg/automation/graph"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/spi"
)

func TestEditorCatalogGroupsActionsByModuleAndSendsTheirRules(t *testing.T) {
	view := catalog.View{Catalog: graph.Catalog{
		Events: map[string]graph.EventSpec{
			"core.user.created":  {Title: "User created", Group: "core.users"},
			"core.group.created": {Title: "Group created", Group: "core.groups"},
			"crm.client.created": {Title: "Client created", Group: "crm.clients"},
		},
		Nodes: map[string]graph.NodeSpec{
			"action": {Title: "Action", Behavior: graph.BehaviorCall, Dispatch: &graph.Dispatch{Param: "action", Prefix: "action."}},
			"action.core.user.block": {
				Title: "Block user", Behavior: graph.BehaviorCall, Group: "users",
				Templates: []string{"args.reason"}, Values: []string{"args.user_id"},
			},
			"action.crm.chat.send_message": {Title: "Send chat message", Behavior: graph.BehaviorCall, Group: "crm"},
		},
	}}
	out := editorCatalog(context.Background(), view, nil, nil)
	nodes := map[string]CatalogNode{}
	for _, n := range out.Nodes {
		nodes[n.Type] = n
	}
	// A registered action sits under its module, not under one "Action" heading.
	assert.Equal(t, groupFallback("core"), nodes["action.core.user.block"].Group)
	assert.Equal(t, groupFallback("crm"), nodes["action.crm.chat.send_message"].Group)
	// Its CEL args are CEL to the editor; the front type says which param names the action.
	assert.Contains(t, nodes["action.core.user.block"].Expressions, ExpressionParam{Param: "args.user_id", Type: ExprDyn})
	assert.Equal(t, []string{"args.reason"}, nodes["action.core.user.block"].Templates)
	require.NotNil(t, nodes["action"].Dispatch)
	assert.Equal(t, CatalogDispatch{Param: "action", Prefix: "action."}, *nodes["action"].Dispatch)
	assert.Nil(t, nodes["action.core.user.block"].Dispatch)
	// Events are grouped by module (core.users and core.groups together).
	groups := map[string]string{}
	for _, e := range out.Events {
		groups[e.Key] = e.Group
	}
	assert.Equal(t, groups["core.user.created"], groups["core.group.created"])
	assert.Equal(t, groupFallback("core"), groups["core.user.created"])
	assert.Equal(t, groupFallback("crm"), groups["crm.client.created"])
}

type editorAvailability []catalog.ConnectionRef

func (a editorAvailability) Connected(context.Context, uuid.UUID) (map[catalog.ConnectorKind][]catalog.ConnectionRef, error) {
	return map[catalog.ConnectorKind][]catalog.ConnectionRef{telegram.Kind: a}, nil
}

type privateNode struct{ catalog.NodeType }

func (privateNode) Permission() string { return "Private.Use" }

func (n privateNode) Spec() graph.NodeSpec {
	spec := n.NodeType.Spec()
	spec.Type = "private.send"
	return spec
}

type privateEvents struct{ catalog.TriggerSource }

func (s privateEvents) Events() []graph.EventSpec {
	spec := s.TriggerSource.Events()[0]
	spec.Key = "private.received.v1"
	return []graph.EventSpec{spec}
}

func (privateEvents) Access(string) (catalog.EventAccess, bool) {
	return catalog.EventAccess{ReadPermission: "Private.Use"}, true
}

func TestEditorCatalogIncludesOnlyAuthorableDisconnectedEntries(t *testing.T) {
	platform := catalog.ConnectionRef{ID: catalog.PlatformConnectionID(telegram.Kind)}
	tenant := catalog.ConnectionRef{ID: uuid.NewString()}
	for _, tt := range []struct {
		name       string
		available  editorAvailability
		send, read bool
	}{
		{name: "no connections"},
		{name: "platform only", available: editorAvailability{platform}, send: true},
		{name: "tenant bot", available: editorAvailability{tenant, platform}, send: true, read: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			reg := catalog.NewRegistry(tt.available)
			conn := telegram.New(telegram.Config{})
			require.NoError(t, reg.RegisterConnector(conn))
			send, ok := reg.Node(telegram.NodeSend)
			require.True(t, ok)
			require.NoError(t, reg.RegisterNode(privateNode{send}))
			require.NoError(t, reg.RegisterTriggers(privateEvents{conn.Triggers()[0]}))
			view, err := reg.ForTenant(ctx, uuid.New(), catalog.AsAuthor(spi.Subject{}))
			require.NoError(t, err)

			out := editorCatalog(ctx, view, nil, reg)
			nodes := map[string]CatalogNode{}
			for _, n := range out.Nodes {
				nodes[n.Type] = n
			}
			events := map[string]CatalogEvent{}
			for _, event := range out.Events {
				events[event.Key] = event
			}
			require.Contains(t, nodes, telegram.NodeSend)
			require.Contains(t, nodes, telegram.NodeRead)
			require.Contains(t, events, telegram.EventMessage)
			assert.NotContains(t, nodes, "private.send")
			assert.NotContains(t, events, "private.received.v1")

			sending := nodes[telegram.NodeSend]
			assert.Equal(t, tt.send, sending.Connected)
			assert.Contains(t, sending.Params["properties"], catalog.ConnectionParam)
			assert.Contains(t, sending.Requires, string(telegram.Kind))
			assert.NotEmpty(t, sending.Outcomes)
			assert.NotNil(t, sending.Output)

			trigger := events[telegram.EventMessage]
			assert.Equal(t, tt.read, trigger.Connected)
			assert.True(t, trigger.TenantConnectionOnly)
			assert.Equal(t, tt.read, nodes[telegram.NodeRead].Connected)
			assert.True(t, nodes[telegram.NodeRead].TenantConnectionOnly)
			require.NotNil(t, trigger.TriggerParams)
			assert.Contains(t, (*trigger.TriggerParams)["properties"], catalog.ConnectionParam)
			assert.Contains(t, trigger.Payload["properties"], "by_self")
			assert.Contains(t, trigger.Requires, string(telegram.Kind))

			_, executable := view.Catalog.Events[telegram.EventMessage]
			assert.Equal(t, tt.read, executable)
			issues := catalog.ConnectionRule(view)(graph.Graph{Triggers: []graph.Trigger{{Event: telegram.EventMessage}}})
			if tt.read {
				assert.Empty(t, issues)
			} else {
				require.Len(t, issues, 1)
				assert.Equal(t, catalog.CodeConnectionUnavailable, issues[0].Code)
			}
		})
	}
}
