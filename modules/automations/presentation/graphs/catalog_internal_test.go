package graphs

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/iota-uz/go-i18n/v2/i18n"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/language"

	"github.com/iota-uz/iota-sdk/modules/core/notifications"
	"github.com/iota-uz/iota-sdk/pkg/automation/catalog"
	"github.com/iota-uz/iota-sdk/pkg/automation/connectors"
	"github.com/iota-uz/iota-sdk/pkg/automation/connectors/sms"
	"github.com/iota-uz/iota-sdk/pkg/automation/connectors/telegram"
	"github.com/iota-uz/iota-sdk/pkg/automation/graph"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/spi"
	"github.com/iota-uz/iota-sdk/pkg/intl"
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

func TestEditorCatalogLocalizesNodeTitlesAndPreservesOutcomeCodes(t *testing.T) {
	reg := catalog.NewRegistry(nil)
	for _, connector := range []connectors.Connector{sms.NewEskiz(), sms.NewTwilio(), telegram.New(telegram.Config{})} {
		require.NoError(t, reg.RegisterConnector(connector))
	}
	view, err := reg.ForTenant(t.Context(), uuid.New(), catalog.AsAuthor(spi.Subject{}))
	require.NoError(t, err)
	for _, spec := range graph.BuiltinNodes(nil, nil) {
		view.Catalog.Nodes[spec.Type] = spec
	}
	// A consumer-defined node can use the same delivery codes and can introduce its own.
	view.Catalog.Nodes["custom.delivery"] = graph.NodeSpec{
		Type: "custom.delivery", Title: "Custom delivery", Behavior: graph.BehaviorCall,
		Outcomes: []string{"not_sent", "custom_code"},
	}

	for _, tc := range []struct {
		locale                                   string
		titles                                   []string
		sent, failed, notSent, received, timeout string
	}{
		{"en", []string{"Send SMS (Eskiz)", "Send SMS (Twilio)", "Telegram: send a message", "Telegram: ask with buttons", "Telegram: wait for a message", "End"}, "Sent", "Failed", "Not sent", "Received", "Timed out"},
		{"ru", []string{"Отправить СМС (Eskiz)", "Отправить СМС (Twilio)", "Telegram: отправить сообщение", "Telegram: задать вопрос с кнопками", "Telegram: ожидать сообщение", "Завершить"}, "Отправлено", "Ошибка", "Не отправлено", "Получено", "Время истекло"},
		{"uz", []string{"SMS yuborish (Eskiz)", "SMS yuborish (Twilio)", "Telegram: xabar yuborish", "Telegram: tugmalar bilan savol berish", "Telegram: xabarni kutish", "Yakunlash"}, "Yuborildi", "Xatolik", "Yuborilmadi", "Qabul qilindi", "Vaqt tugadi"},
		{"uz-Cyrl", []string{"СМС юбориш (Eskiz)", "СМС юбориш (Twilio)", "Telegram: хабар юбориш", "Telegram: тугмалар билан савол бериш", "Telegram: хабарни кутиш", "Якунлаш"}, "Юборилди", "Хатолик", "Юборилмади", "Қабул қилинди", "Вақт тугади"},
	} {
		t.Run(tc.locale, func(t *testing.T) {
			bundle := i18n.NewBundle(language.English)
			_, err := bundle.LoadMessageFile("../locales/" + tc.locale + ".json")
			require.NoError(t, err)
			ctx := intl.WithLocalizer(t.Context(), i18n.NewLocalizer(bundle, tc.locale))
			nodes := map[string]CatalogNode{}
			out := editorCatalog(ctx, view, nil, reg)
			for _, n := range out.Nodes {
				nodes[n.Type] = n
			}
			for i, typ := range []string{sms.NodeEskizSend, sms.NodeTwilioSend, telegram.NodeSend, telegram.NodeAsk, telegram.NodeRead, "end"} {
				assert.Equal(t, tc.titles[i], nodes[typ].Title, typ)
			}
			for _, typ := range []string{sms.NodeEskizSend, sms.NodeTwilioSend, telegram.NodeSend} {
				node := nodes[typ]
				assert.Equal(t, []string{"sent", "failed"}, node.Outcomes, typ)
				assert.Equal(t, node.Outcomes, node.OutcomeRule.Fixed, typ)
			}
			read := nodes[telegram.NodeRead]
			require.NotNil(t, read.OutcomeRule.Optional)
			assert.Equal(t, "timeout", read.OutcomeRule.Optional.Outcome)
			custom := nodes["custom.delivery"]
			assert.Equal(t, "Custom delivery", custom.Title)
			assert.Equal(t, []string{"not_sent", "custom_code"}, custom.Outcomes)
			assert.Equal(t, map[string]string{
				"sent": tc.sent, "failed": tc.failed, "not_sent": tc.notSent,
				"received": tc.received, "timeout": tc.timeout,
			}, out.OutcomeLabels)
		})
	}
}

// The dialog starts a new graph from the current rule, so the params carry
// identifiers where the shown rule carries names.
func TestLegacyParamsKeepEveryRecipientAndChannel(t *testing.T) {
	group := uuid.New()
	rule := notifications.Rule{Enabled: true, UserIDs: []uint{7}, GroupIDs: []uuid.UUID{group}, RoleIDs: []uint{3}, RecipientKeys: []string{"approvers"}}
	got := legacyParams(rule, []string{"in_app", "email"})
	assert.Equal(t, DeliverParams{Users: []int64{7}, Groups: []string{group.String()}, Roles: []int64{3}, RecipientKeys: []string{"approvers"}, Channels: []string{"in_app", "email"}}, got)

	back, err := deliverParams(got)
	require.NoError(t, err)
	assert.Equal(t, rule.UserIDs, back.UserIDs)
	assert.Equal(t, rule.GroupIDs, back.GroupIDs)
	assert.Equal(t, rule.RoleIDs, back.RoleIDs)
	assert.Equal(t, rule.RecipientKeys, back.RecipientKeys)
}
