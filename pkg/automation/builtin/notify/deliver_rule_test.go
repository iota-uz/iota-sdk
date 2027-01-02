package notify_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/notification"
	"github.com/iota-uz/iota-sdk/modules/core/notifications"
	"github.com/iota-uz/iota-sdk/pkg/automation/builtin/notify"
	"github.com/iota-uz/iota-sdk/pkg/automation/catalog"
	"github.com/iota-uz/iota-sdk/pkg/automation/engine"
	"github.com/iota-uz/iota-sdk/pkg/automation/expr"
	"github.com/iota-uz/iota-sdk/pkg/automation/graph"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/manifest"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/native"
)

type policyPayload struct {
	PolicyID int64 `json:"policyId,string" wire:"int64"`
}

var (
	policyIssued = native.Event[policyPayload]("kasko.policy.issued.v1", native.EventSpec{
		Subject: "kasko.policy", Label: manifest.Label{"en": "Policy issued", "ru": "Полис выпущен"},
	})
	policyPaid = native.Event[policyPayload]("kasko.policy.paid.v1", native.EventSpec{
		Subject: "kasko.policy", Label: manifest.Label{"en": "Policy paid", "ru": "Полис оплачен"},
	})
	claimFiled = native.Event[policyPayload]("kasko.claim.filed.v1", native.EventSpec{
		Subject: "kasko.policy", Label: manifest.Label{"en": "Claim filed", "ru": "Заявлен убыток"},
	})
)

// kaskoEvents is the trigger source of the three KASKO events.
type kaskoEvents struct{}

func (kaskoEvents) Requires() []catalog.ConnectorKind { return nil }
func (kaskoEvents) Events() []graph.EventSpec {
	payload := expr.Fields{{Name: "policyId", Field: expr.StringField}}
	return []graph.EventSpec{
		{Key: policyIssued.ID(), Title: "Policy issued", Group: "kasko", Subject: "kasko.policy", Payload: payload},
		{Key: policyPaid.ID(), Title: "Policy paid", Group: "kasko", Subject: "kasko.policy", Payload: payload},
		{Key: claimFiled.ID(), Title: "Claim filed", Group: "kasko", Subject: "kasko.policy", Payload: payload},
	}
}

func buyer() notifications.RecipientDefinition {
	return notifications.RecipientDefinition{Key: "buyer", Name: map[string]string{"en": "Buyer"},
		Resolve: func(context.Context, notifications.Event) ([]uint, error) { return []uint{7}, nil }}
}

// kaskoCatalog: issued and paid declare the buyer, the claim does not.
func kaskoCatalog(t *testing.T) *notifications.Catalog {
	t.Helper()
	cat := notifications.NewCatalog()
	require.NoError(t, cat.Register(notifications.FromEvent(policyIssued, notifications.WithModule("kasko"), notifications.WithRecipients(buyer()))))
	require.NoError(t, cat.Register(notifications.FromEvent(policyPaid, notifications.WithModule("kasko"), notifications.WithRecipients(buyer()))))
	require.NoError(t, cat.Register(notifications.FromEvent(claimFiled, notifications.WithModule("kasko"))))
	require.NoError(t, cat.Register(notifications.Definition{Module: "acme", Key: "acme.legacy.v1", Name: map[string]string{"en": "Legacy"}}))
	return cat
}

// rules is a RuleSender double.
type rules struct {
	receipt notifications.RuleReceipt
	queued  []notifications.RuleDelivery
	tenants []uuid.UUID
}

func (r *rules) EnqueueRule(ctx context.Context, d notifications.RuleDelivery) (notifications.RuleReceipt, error) {
	r.queued = append(r.queued, d)
	id, _ := composables.UseTenantID(ctx)
	r.tenants = append(r.tenants, id)
	return r.receipt, nil
}

func (r *rules) ResolveRule(context.Context, notifications.RuleDelivery) ([]uint, error) {
	return []uint{1, 2}, nil
}

type deliverSetup struct {
	reg   catalog.Registry
	rules *rules
	view  catalog.View
}

func newDeliverSetup(t *testing.T) *deliverSetup {
	t.Helper()
	cat := kaskoCatalog(t)
	s := &deliverSetup{rules: &rules{}, reg: catalog.NewRegistry(nil)}
	require.NoError(t, s.reg.RegisterTriggers(engine.Triggers()))
	require.NoError(t, s.reg.RegisterTriggers(kaskoEvents{}))
	for _, spec := range graph.BuiltinNodes(nil, nil) {
		require.NoError(t, s.reg.RegisterNode(specNode{spec}))
	}
	require.NoError(t, notify.Register(s.reg, notify.Config{Sender: &sender{}, Catalog: cat, Pool: new(pgxpool.Pool), Rules: s.rules}))
	view, err := s.reg.ForTenant(context.Background(), tenant)
	require.NoError(t, err)
	s.view = view
	return s
}

func (s *deliverSetup) node(t *testing.T) catalog.NodeType {
	t.Helper()
	nt, ok := s.reg.Node(notify.NodeDeliverRule)
	require.True(t, ok, "notifications.deliver_rule is registered with Config.Rules")
	return nt
}

// check runs the node's graph check on the delivery node of g.
func (s *deliverSetup) check(t *testing.T, g graph.Graph) []graph.GraphError {
	t.Helper()
	for i, n := range g.Nodes {
		if n.Type == notify.NodeDeliverRule {
			return s.node(t).(engine.GraphChecker).CheckNode(g, i, s.view)
		}
	}
	t.Fatal("no delivery node")
	return nil
}

// kaskoGraph is «KASKO notifications»: the given events → one delivery node → end.
func kaskoGraph(params map[string]any, events ...string) graph.Graph {
	g := graph.Graph{Name: "KASKO notifications", RunAs: graph.RunAsOwner}
	for i, e := range events {
		id := []string{"issued", "paid", "claim"}[i]
		g.Triggers = append(g.Triggers, graph.Trigger{ID: id, Event: e})
		g.Edges = append(g.Edges, graph.Edge{From: graph.EdgeFrom{Node: id, Outcome: graph.TriggerOutcome}, To: "deliver"})
	}
	g.Nodes = []graph.Node{{ID: "deliver", Type: notify.NodeDeliverRule, Params: params}, {ID: "done", Type: "end", Params: map[string]any{}}}
	g.Edges = append(g.Edges,
		graph.Edge{From: graph.EdgeFrom{Node: "deliver", Outcome: notify.OutcomeSent}, To: "done"},
		graph.Edge{From: graph.EdgeFrom{Node: "deliver", Outcome: notify.OutcomeNoRecipients}, To: "done"},
		graph.Edge{From: graph.EdgeFrom{Node: "deliver", Outcome: notify.OutcomeFailed}, To: graph.Ignore})
	return g
}

func TestDeliverRuleParamsRoundTrip(t *testing.T) {
	level := notification.LevelWarning
	group := uuid.MustParse("6f1c3f9e-2d4b-4d0a-9a51-1b9e7b9d2c11")
	p := notify.DeliverRuleParams{UserIDs: []uint{9, 3, 3}, GroupIDs: []uuid.UUID{group}, RoleIDs: []uint{2}, RecipientKeys: []string{"buyer"},
		Channels: []notifications.Channel{notifications.ChannelEmail, notifications.ChannelInApp}, Level: &level}
	raw, err := json.Marshal(p.Params())
	require.NoError(t, err)
	var params map[string]any
	require.NoError(t, expr.UnmarshalJSON(raw, &params))
	got, err := notify.ParseDeliverRuleParams(params)
	require.NoError(t, err)
	assert.Equal(t, []uint{3, 9}, got.UserIDs, "users are sorted and unique")
	assert.Equal(t, []uuid.UUID{group}, got.GroupIDs)
	assert.Equal(t, []uint{2}, got.RoleIDs)
	assert.Equal(t, []string{"buyer"}, got.RecipientKeys)
	assert.Equal(t, []notifications.Channel{notifications.ChannelEmail, notifications.ChannelInApp}, got.Channels)
	require.NotNil(t, got.Level)
	assert.Equal(t, level, *got.Level)

	inApp := notify.DeliverRuleParams{UserIDs: []uint{1}, Channels: []notifications.Channel{notifications.ChannelInApp}}.Params()
	assert.NotContains(t, inApp, "channels", "in-app alone is the default: equal rules compare equal")
	assert.NotContains(t, inApp, "level", "no level: the event's default")
}

func TestIsNotificationGraph(t *testing.T) {
	params := notify.DeliverRuleParams{UserIDs: []uint{1}}.Params()
	g := kaskoGraph(params, policyIssued.ID(), policyPaid.ID())
	assert.True(t, notify.IsNotificationGraph(g))

	branch := g
	branch.Nodes = append(append([]graph.Node{}, g.Nodes...), graph.Node{ID: "vip", Type: "branch", Params: map[string]any{"expression": "true"}})
	assert.True(t, notify.IsNotificationGraph(branch), "a branch filters events")

	code := g
	code.Nodes = append(append([]graph.Node{}, g.Nodes...), graph.Node{ID: "script", Type: "code", Params: map[string]any{}})
	assert.False(t, notify.IsNotificationGraph(code), "any other node needs Automations.Author")
	scope := notify.NotificationScope("NotificationRules.Manage", "NotificationRules.Read")
	assert.Contains(t, scope.Refusal(code), "node script (code) is not allowed in a notification graph")

	manual := g
	manual.Triggers = append(append([]graph.Trigger{}, g.Triggers...), graph.Trigger{ID: "run", Event: engine.EventManual})
	assert.False(t, notify.IsNotificationGraph(manual), "a notification graph starts on events only")

	initiator := g
	initiator.RunAs = graph.RunAsInitiator
	assert.False(t, notify.IsNotificationGraph(initiator), "a notification graph runs as its owner")
}

func TestDeliverRuleRecipientKeyMustBeDeclaredByEveryEvent(t *testing.T) {
	s := newDeliverSetup(t)
	params := notify.DeliverRuleParams{RoleIDs: []uint{4}, RecipientKeys: []string{"buyer"}}.Params()

	assert.Empty(t, s.check(t, kaskoGraph(params, policyIssued.ID(), policyPaid.ID())), "both events declare the buyer")

	errs := s.check(t, kaskoGraph(params, policyIssued.ID(), policyPaid.ID(), claimFiled.ID()))
	require.Len(t, errs, 1, "the claim does not declare the buyer: the recipient would be lost for it")
	e := errs[0]
	assert.Equal(t, notify.CodeRecipientKeyNotDeclared, e.Code)
	assert.Equal(t, "nodes[0].params.recipients.recipient_keys", e.Path)
	assert.Contains(t, e.Message, "Claim filed", "the error names the event")
	assert.Contains(t, e.Message, `"buyer"`)
	require.NotNil(t, e.Fix)
	require.NotNil(t, e.Fix.Split, "the fix moves the event to its own delivery node")
	assert.Equal(t, "claim", e.Fix.Split.Trigger)
	assert.Equal(t, "deliver", e.Fix.Split.Node)
	assert.Equal(t, claimFiled.ID(), e.Fix.Split.Event, "the split names the event it was judged for")
	assert.Equal(t, map[string][]string{"recipients.recipient_keys": {"buyer"}}, e.Fix.Split.Drop, "the copy drops only what the event lacks")
	assert.Contains(t, e.Fix.Split.Require, "recipients.roles", "the copy must keep a recipient")

	// A copy that would name nobody resolves nothing: the error stays, without the fix.
	onlyKey := notify.DeliverRuleParams{RecipientKeys: []string{"buyer"}}.Params()
	errs = s.check(t, kaskoGraph(onlyKey, policyIssued.ID(), policyPaid.ID(), claimFiled.ID()))
	require.Len(t, errs, 1)
	assert.Nil(t, errs[0].Fix)

	// Through a shared branch the trigger has no edge of its own to move: no fix either.
	g := kaskoGraph(params, policyIssued.ID(), policyPaid.ID(), claimFiled.ID())
	g.Nodes = append(g.Nodes, graph.Node{ID: "vip", Type: "branch", Params: map[string]any{"expression": "true"}})
	for i, ed := range g.Edges {
		if ed.From.Node == "claim" {
			g.Edges[i].To = "vip"
		}
	}
	g.Edges = append(g.Edges, graph.Edge{From: graph.EdgeFrom{Node: "vip", Outcome: "true"}, To: "deliver"}, graph.Edge{From: graph.EdgeFrom{Node: "vip", Outcome: "false"}, To: "done"})
	errs = s.check(t, g)
	require.Len(t, errs, 1)
	assert.Nil(t, errs[0].Fix)

	// A direct edge and another route as well: moving the direct edge would leave the event on the node.
	both := kaskoGraph(params, policyIssued.ID(), policyPaid.ID(), claimFiled.ID())
	both.Nodes = append(both.Nodes, graph.Node{ID: "vip", Type: "branch", Params: map[string]any{"expression": "true"}})
	both.Edges = append(both.Edges, graph.Edge{From: graph.EdgeFrom{Node: "claim", Outcome: graph.TriggerOutcome}, To: "vip"},
		graph.Edge{From: graph.EdgeFrom{Node: "vip", Outcome: "true"}, To: "deliver"}, graph.Edge{From: graph.EdgeFrom{Node: "vip", Outcome: "false"}, To: "done"})
	errs = s.check(t, both)
	require.Len(t, errs, 1)
	assert.Nil(t, errs[0].Fix)

	// A step that reads the delivery step's output: the copy would not produce it on the event's path.
	reads := kaskoGraph(params, policyIssued.ID(), policyPaid.ID(), claimFiled.ID())
	reads.Nodes = append(reads.Nodes, graph.Node{ID: "many", Type: "branch", Params: map[string]any{"expression": "nodes.deliver.output.recipients > 3"}})
	errs = s.check(t, reads)
	require.NotEmpty(t, errs)
	assert.Nil(t, errs[0].Fix)
}

func TestDeliverRuleNeedsRecipientsAndNotificationEvents(t *testing.T) {
	s := newDeliverSetup(t)
	errs := s.check(t, kaskoGraph(map[string]any{"recipients": map[string]any{}}, policyIssued.ID()))
	require.Len(t, errs, 1)
	assert.Equal(t, notify.CodeNoRecipients, errs[0].Code)

	g := kaskoGraph(notify.DeliverRuleParams{UserIDs: []uint{1}}.Params(), policyIssued.ID())
	g.Triggers[0].Event = engine.EventSchedule
	errs = s.check(t, g)
	require.Len(t, errs, 1)
	assert.Equal(t, notify.CodeNoNotificationDefinition, errs[0].Code)
}

func TestDeliverRuleQueuesTheEventsOwnNoticeInTheStep(t *testing.T) {
	s := newDeliverSetup(t)
	s.rules.receipt = notifications.RuleReceipt{NoticeID: notice, Recipients: 2}
	automation := uuid.MustParse("00000000-0000-0000-0000-0000000000ee")
	run := step()
	run.AutomationID = automation
	run.Subject = engine.SubjectRef{Entity: "kasko.policy", Key: "42"}
	run.Trigger = &engine.TriggerEvent{Key: policyPaid.ID(), ID: "0b6f2c56-8b0d-4c1e-9f7e-3f3c9a1d2e44", Payload: json.RawMessage(`{"policyId":"42"}`), ActorUserID: 5}
	level := notification.LevelError
	res, err := apply(t, s.node(t), run, notify.DeliverRuleParams{UserIDs: []uint{3}, RecipientKeys: []string{"buyer"}, Level: &level}.Params())
	require.NoError(t, err)
	assert.Equal(t, notify.OutcomeSent, res.Outcome)
	assert.Equal(t, json.Number("2"), res.Output["recipients"])
	require.Len(t, s.rules.queued, 1)
	d := s.rules.queued[0]
	assert.Equal(t, policyPaid.ID(), d.Event.Key, "the notice of the event that started the run")
	assert.Equal(t, run.Trigger.ID, d.Event.ID, "the outbox row's id: the bridge's identity")
	assert.Equal(t, map[string]string{"policy_id": "42"}, d.Event.Data)
	assert.Equal(t, uint(5), d.Event.ActorUserID)
	assert.Equal(t, notifications.SubjectReference{Type: "kasko.policy", ID: "42"}, d.Event.Subject)
	assert.Equal(t, "automation:"+automation.String()+":ping", d.Source, "one job per graph and node")
	assert.Equal(t, []uint{3}, d.Rule.UserIDs)
	assert.Equal(t, []string{"buyer"}, d.Rule.RecipientKeys)
	assert.Equal(t, notification.LevelError, d.Rule.Level)
	assert.Equal(t, []uuid.UUID{tenant}, s.rules.tenants)

	s.rules.receipt = notifications.RuleReceipt{}
	res, err = apply(t, s.node(t), run, notify.DeliverRuleParams{UserIDs: []uint{3}}.Params())
	require.NoError(t, err)
	assert.Equal(t, notify.OutcomeNoRecipients, res.Outcome)

	run.Trigger = nil
	_, err = apply(t, s.node(t), run, notify.DeliverRuleParams{UserIDs: []uint{3}}.Params())
	var se *engine.StepError
	require.ErrorAs(t, err, &se)
	assert.Equal(t, notify.CodeNoTriggerEvent, se.Code)

	run.Trigger = &engine.TriggerEvent{Key: "acme.legacy.v1", ID: uuid.NewString()}
	_, err = apply(t, s.node(t), run, notify.DeliverRuleParams{UserIDs: []uint{3}}.Params())
	require.ErrorAs(t, err, &se)
	assert.Equal(t, notify.CodeNoNotificationDefinition, se.Code, "a key without a native event stays on rule routing")
	assert.Contains(t, se.Message, "acme.legacy.v1")
}
