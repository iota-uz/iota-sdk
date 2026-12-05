package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/notification"
	"github.com/iota-uz/iota-sdk/modules/core/notifications"
	"github.com/iota-uz/iota-sdk/pkg/automation/catalog"
	"github.com/iota-uz/iota-sdk/pkg/automation/engine"
	"github.com/iota-uz/iota-sdk/pkg/automation/expr"
	"github.com/iota-uz/iota-sdk/pkg/automation/graph"
	"github.com/iota-uz/iota-sdk/pkg/composables"
)

// NodeDeliverRule is the node type that delivers the notification of the event that started the run, the
// way the tenant's notification rules did (#1351): the event definition's localized text, recipient guard,
// required permission and default level, to the recipients, on the channels and at the level the node names.
const NodeDeliverRule = "notifications.deliver_rule"

// Built-in node types a notification graph may hold besides NodeDeliverRule.
const (
	nodeBranch = "branch"
	nodeEnd    = "end"
)

// Codes of the deliver_rule node.
const (
	// CodeRecipientKeyNotDeclared: a recipient key of the node is not declared by one of the trigger events
	// that reach it. The message names the event; the author moves that event to its own delivery node.
	CodeRecipientKeyNotDeclared = "recipient_key_not_declared"
	// CodeNoNotificationDefinition: a trigger event that reaches the node has no notification definition
	// built from a native event (notifications.FromEvent).
	CodeNoNotificationDefinition = "no_notification_definition"
	// CodeNoRecipients: the node names nobody.
	CodeNoRecipients = "no_recipients"
)

// MaxDeliverRecipients bounds the users, groups, roles and recipient keys of one node together, as a rule's
// (NotificationRoutingService.SaveRule): each list may hold up to it, so every rule migrates to a node.
const MaxDeliverRecipients = 1000

const deliverRuleParamsSchema = `{
  "type": "object",
  "properties": {
    "recipients": {
      "type": "object",
      "properties": {
        "users": {"type": "array", "maxItems": 1000, "items": {"type": "integer", "minimum": 1, "maximum": 4294967295}, "description": "user IDs"},
        "groups": {"type": "array", "maxItems": 1000, "items": {"type": "string", "pattern": "^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$"}, "description": "group IDs"},
        "roles": {"type": "array", "maxItems": 1000, "items": {"type": "integer", "minimum": 1, "maximum": 4294967295}, "description": "role IDs"},
        "recipient_keys": {"type": "array", "maxItems": 1000, "items": {"type": "string", "minLength": 1, "maxLength": 100}, "x-event-participants": true, "description": "recipient keys every trigger event that reaches the node declares"}
      },
      "additionalProperties": false
    },
    "channels": {"type": "array", "maxItems": 10, "items": {"type": "string", "pattern": "^[a-z][a-z0-9_]{1,31}$"}, "description": "empty: in-app"},
    "level": {"enum": ["info", "success", "warning", "error"], "description": "absent: the event's default level"}
  },
  "required": ["recipients"],
  "additionalProperties": false
}`

// DeliverRuleParams are the params of a notifications.deliver_rule node.
type DeliverRuleParams struct {
	UserIDs  []uint
	GroupIDs []uuid.UUID
	RoleIDs  []uint
	// RecipientKeys must be declared by every trigger event that reaches the node.
	RecipientKeys []string
	// Channels: empty is in-app.
	Channels []notifications.Channel
	// Level: nil is the event definition's DefaultLevel.
	Level *notification.Level
}

// Empty reports whether the params name nobody.
func (p DeliverRuleParams) Empty() bool {
	return len(p.UserIDs)+len(p.GroupIDs)+len(p.RoleIDs)+len(p.RecipientKeys) == 0
}

// Params is the node's params map, the form a graph stores. Lists are sorted, so equal params compare equal.
func (p DeliverRuleParams) Params() map[string]any {
	users := make([]any, 0, len(p.UserIDs))
	for _, id := range sortedUints(p.UserIDs) {
		users = append(users, float64(id))
	}
	groups := make([]string, 0, len(p.GroupIDs))
	for _, id := range p.GroupIDs {
		groups = append(groups, id.String())
	}
	slices.Sort(groups)
	roles := make([]any, 0, len(p.RoleIDs))
	for _, id := range sortedUints(p.RoleIDs) {
		roles = append(roles, float64(id))
	}
	keys := slices.Clone(p.RecipientKeys)
	slices.Sort(keys)
	rec := map[string]any{}
	if len(users) > 0 {
		rec["users"] = users
	}
	if len(groups) > 0 {
		rec["groups"] = anyStrings(groups)
	}
	if len(roles) > 0 {
		rec["roles"] = roles
	}
	if len(keys) > 0 {
		rec["recipient_keys"] = anyStrings(keys)
	}
	out := map[string]any{"recipients": rec}
	channels := make([]string, 0, len(p.Channels))
	for _, c := range notifications.UniqueChannels(p.Channels) {
		channels = append(channels, string(c))
	}
	slices.Sort(channels)
	if len(channels) > 1 || (len(channels) == 1 && channels[0] != string(notifications.ChannelInApp)) {
		out["channels"] = anyStrings(channels)
	}
	if p.Level != nil && *p.Level != "" {
		out["level"] = string(*p.Level)
	}
	return out
}

// Rule is the audience as the delivery layer's rule.
func (p DeliverRuleParams) Rule() notifications.Rule {
	r := notifications.Rule{
		UserIDs: p.UserIDs, GroupIDs: p.GroupIDs, RoleIDs: p.RoleIDs, RecipientKeys: p.RecipientKeys,
		Channels: p.Channels, Enabled: true, Configured: true,
	}
	if p.Level != nil {
		r.Level = *p.Level
	}
	return r
}

// ParseDeliverRuleParams reads the params of a notifications.deliver_rule node.
func ParseDeliverRuleParams(params map[string]any) (DeliverRuleParams, error) {
	var p DeliverRuleParams
	rec, _ := params["recipients"].(map[string]any)
	users, err := userIDs(rec["users"])
	if err != nil {
		return p, err
	}
	p.UserIDs = users
	roles, err := userIDs(rec["roles"])
	if err != nil {
		return p, invalid("recipients.roles holds a value that is not a role ID")
	}
	p.RoleIDs = roles
	for _, s := range strs(rec["groups"]) {
		id, err := uuid.Parse(s)
		if err != nil || id == uuid.Nil {
			return p, invalid("group %q is not a group ID", s)
		}
		p.GroupIDs = append(p.GroupIDs, id)
	}
	p.RecipientKeys = strs(rec["recipient_keys"])
	for _, s := range strs(params["channels"]) {
		p.Channels = append(p.Channels, notifications.Channel(s))
	}
	if s, ok := params["level"].(string); ok && s != "" {
		l := notification.Level(s)
		if !l.Valid() {
			return p, invalid("level %q is not info, success, warning or error", s)
		}
		p.Level = &l
	}
	if len(p.UserIDs)+len(p.GroupIDs)+len(p.RoleIDs)+len(p.RecipientKeys) > MaxDeliverRecipients {
		return p, invalid("more than %d recipients", MaxDeliverRecipients)
	}
	return p, nil
}

// IsNotificationGraph reports whether g is a graph of notifications: its triggers are plain event triggers
// (no schedule, manual, call or inbound trigger), it runs as its owner, and its nodes are branch,
// notifications.deliver_rule and end only. Holders of the notification rules' permission author and enable
// such graphs without Automations.Author (NotificationScope).
func IsNotificationGraph(g graph.Graph) bool { return notificationGraphRefusal(g) == "" }

// engineEvents are the engine's own triggers and signals: a schedule, a manual start, a call by another
// graph, a run's end. A notification graph starts on business events only.
var engineEvents = []string{engine.EventSchedule, engine.EventManual, engine.EventCalled, engine.EventRunFinished, engine.EventRunFailed}

// notificationGraphRefusal says why g is not a notification graph ("" when it is).
func notificationGraphRefusal(g graph.Graph) string {
	if g.RunAs != "" && g.RunAs != graph.RunAsOwner {
		return "a notification graph runs as its owner"
	}
	if len(g.Triggers) == 0 {
		return "a notification graph starts on events"
	}
	for _, t := range g.Triggers {
		switch {
		case slices.Contains(engineEvents, t.Event):
			return fmt.Sprintf("trigger %s (%s) is not an event of a module: a notification graph starts only on events", t.ID, t.Event)
		case len(t.Params) > 0 || t.Collect != nil:
			return fmt.Sprintf("trigger %s (%s) has parameters: a notification graph starts only on plain events", t.ID, t.Event)
		}
	}
	for _, n := range g.Nodes {
		switch n.Type {
		case NodeDeliverRule, nodeBranch, nodeEnd:
		default:
			return fmt.Sprintf("node %s (%s) is not allowed in a notification graph, which holds only event triggers, branch, %s and end nodes: saving it needs Automations.Author", n.ID, n.Type, NodeDeliverRule)
		}
	}
	return ""
}

// ScopeName is the author scope of notification graphs.
const ScopeName = "notifications"

// NotificationScope is the engine's author scope of notification graphs: holders of permission (the
// notification rules' manage permission) author, enable and disable them, and holders of readPermission
// read them, without Automations.Author, Enable or Read.
func NotificationScope(permission, readPermission string) engine.AuthorScope {
	return engine.AuthorScope{
		// A notification graph runs as the person who set it up (or took it over): another manager's
		// enable keeps that owner.
		KeepsOwner: true,
		// A module's notification graph starts on each of its events, however many the module declares.
		Limits: &graph.HardLimits,
		Name:   ScopeName, Permission: permission, ReadPermission: readPermission,
		Admits: IsNotificationGraph, Refusal: notificationGraphRefusal,
	}
}

// deliverRuleNode is the node type notifications.deliver_rule.
type deliverRuleNode struct{ base }

// NewDeliverRule is the node type notifications.deliver_rule. cfg.Rules is required.
func NewDeliverRule(cfg Config) catalog.NodeType { return &deliverRuleNode{newBase(cfg)} }

var (
	_ engine.OutcomeEffectNode = (*deliverRuleNode)(nil)
	_ engine.EffectPreviewer   = (*deliverRuleNode)(nil)
	_ engine.GraphChecker      = (*deliverRuleNode)(nil)
)

func (*deliverRuleNode) Requires() []catalog.ConnectorKind { return nil }

func (*deliverRuleNode) Spec() graph.NodeSpec {
	return graph.NodeSpec{
		Type: NodeDeliverRule, Title: "Deliver notification", Behavior: graph.BehaviorEffect, DryRun: graph.DryRunCapture,
		Description: "Delivers the notification of the event that started the run: the event's own localized text, " +
			"to the chosen users, groups, roles and the event's recipients, on the chosen channels. no_recipients " +
			"when nobody is left after the audience is resolved.",
		Params:        graph.MustSchemaParams(deliverRuleParamsSchema),
		Outcomes:      []string{OutcomeSent, OutcomeNoRecipients, OutcomeFailed},
		DoneOutcome:   OutcomeSent,
		FailedOutcome: OutcomeFailed,
		Output: expr.Fields{
			{Name: "notice_id", Field: expr.StringField},
			{Name: "recipients", Field: expr.IntField},
			// Only a dry run fills it: who the audience resolves to.
			{Name: "resolved", Field: expr.OptionalOf(expr.ObjectOf(expr.Fields{
				{Name: "users", Field: expr.ListOf(expr.IntField)},
			}))},
		},
	}
}

// delivery is the rule-mode delivery of a step: the trigger event as the outbox bridge builds it, the
// node's audience, and the source (automation, node) of the step's dispatch job.
func (n *deliverRuleNode) delivery(run engine.StepContext, node graph.Node, params map[string]any) (notifications.RuleDelivery, error) {
	p, err := ParseDeliverRuleParams(params)
	if err != nil {
		return notifications.RuleDelivery{}, err
	}
	if _, err := n.channelsOf(params); err != nil {
		return notifications.RuleDelivery{}, err
	}
	t := run.Trigger
	if t == nil || t.Key == "" || t.ID == "" {
		return notifications.RuleDelivery{}, &engine.StepError{Code: CodeNoTriggerEvent, Message: "the node delivers the notification of the event that started the run, and this run has none"}
	}
	def, ok := n.cfg.Catalog.Get(t.Key)
	if !ok || def.Event == nil {
		return notifications.RuleDelivery{}, &engine.StepError{Code: CodeNoNotificationDefinition, Message: fmt.Sprintf("event %s has no notification definition", t.Key)}
	}
	data, err := def.DataOf(t.Payload)
	if err != nil {
		return notifications.RuleDelivery{}, invalid("the payload of %s: %v", t.Key, err)
	}
	ev := notifications.Event{
		Key: t.Key, ID: t.ID, TenantID: run.TenantID, Payload: t.Payload, Data: data,
		Subject: subjectRef(run), Producer: notifications.Producer{EventID: t.ID},
	}
	if t.ActorUserID > 0 && t.ActorUserID <= math.MaxUint32 {
		ev.ActorUserID = uint(t.ActorUserID)
	}
	if def.DedupeKey != nil {
		ev.DedupeKey = def.DedupeKey(ev)
	}
	// One job per graph and node: the step's identity is (tenant, automation, node, outbox event), so a
	// repeated step queues nothing new, and another graph's node queues its own recipients.
	source := RuleSource(run.AutomationID, node.ID)
	if run.AutomationID == uuid.Nil {
		source = "test:" + node.ID + ":" + uuid.NewString()
	}
	return notifications.RuleDelivery{Event: ev, Rule: p.Rule(), Source: source, Seq: t.Seq}, nil
}

// ApplyEffect is ApplyEffectResult without the outcome.
func (n *deliverRuleNode) ApplyEffect(ctx context.Context, tx pgx.Tx, run engine.StepContext, node graph.Node, e graph.Effect) (map[string]any, error) {
	res, err := n.ApplyEffectResult(ctx, tx, run, node, e)
	return res.Output, err
}

// ApplyEffectResult queues the delivery in the step's transaction.
func (n *deliverRuleNode) ApplyEffectResult(ctx context.Context, tx pgx.Tx, run engine.StepContext, node graph.Node, e graph.Effect) (engine.EffectResult, error) {
	d, err := n.delivery(run, node, e.Params)
	if err != nil {
		return engine.EffectResult{}, err
	}
	out := map[string]any{"notice_id": "", "recipients": 0}
	receipt, err := n.cfg.Rules.EnqueueRule(composables.WithTx(tenantCtx(ctx, run), tx), d)
	if err != nil {
		return engine.EffectResult{}, failure(err)
	}
	if receipt.Recipients == 0 {
		return result(OutcomeNoRecipients, out)
	}
	out["notice_id"] = receipt.NoticeID.String()
	out["recipients"] = receipt.Recipients
	return result(OutcomeSent, out)
}

// PreviewEffect is what a dry run shows: the audience as the delivery layer resolves it, without a send.
func (n *deliverRuleNode) PreviewEffect(ctx context.Context, run engine.StepContext, node graph.Node, e graph.Effect) (engine.EffectResult, error) {
	d, err := n.delivery(run, node, e.Params)
	if err != nil {
		return engine.EffectResult{}, err
	}
	ids, err := n.cfg.Rules.ResolveRule(n.readCtx(ctx, run), d)
	if err != nil {
		return engine.EffectResult{}, failure(err)
	}
	users := make([]any, 0, len(ids))
	for _, id := range ids {
		users = append(users, int64(id))
	}
	outcome := OutcomeSent
	if len(ids) == 0 {
		outcome = OutcomeNoRecipients
	}
	return result(outcome, map[string]any{"notice_id": "", "recipients": len(ids), "resolved": map[string]any{"users": users}})
}

// CheckNode checks the node while a graph is saved: it names somebody, its channels are known, every trigger
// event that reaches it has a notification definition, and every recipient key it names is declared by each
// of those events. A key some event lacks is an error naming the event: its recipient would be lost without
// a trace for that event, so the author moves the event to its own delivery node.
func (n *deliverRuleNode) CheckNode(g graph.Graph, index int, view catalog.View) []graph.GraphError {
	node := g.Nodes[index]
	at := fmt.Sprintf("nodes[%d].params", index)
	out := n.checkChannels(node.Params, at)
	p, err := ParseDeliverRuleParams(node.Params)
	if err != nil {
		var se *engine.StepError
		msg := err.Error()
		if ok := asStepError(err, &se); ok {
			msg = se.Message
		}
		return append(out, graph.GraphError{Path: at, Code: graph.CodeParams, Message: msg})
	}
	if p.Empty() {
		out = append(out, graph.GraphError{Path: at + ".recipients", Code: CodeNoRecipients, Message: "choose at least one recipient"})
	}
	for _, trigger := range triggersReaching(g, node.ID) {
		def, ok := n.definition(trigger.Event)
		if !ok {
			out = append(out, graph.GraphError{Path: at, Code: CodeNoNotificationDefinition,
				Message: fmt.Sprintf("trigger %s (%s) has no notification definition: only events with a notification can reach this node", trigger.ID, eventTitle(view, trigger.Event))})
			continue
		}
		declared := make(map[string]bool, len(def.RecipientKeys))
		for _, r := range def.RecipientKeys {
			declared[r.Key] = true
		}
		var missing, kept []string
		for _, key := range p.RecipientKeys {
			if declared[key] {
				kept = append(kept, key)
			} else {
				missing = append(missing, key)
			}
		}
		if len(missing) == 0 {
			continue
		}
		e := graph.GraphError{Path: at + ".recipients.recipient_keys", Code: CodeRecipientKeyNotDeclared,
			Message: fmt.Sprintf("event %q (trigger %s) has no recipient %s: move the event to its own delivery node", eventTitle(view, trigger.Event), trigger.ID, quoteAll(missing))}
		// The fix gives the event its own delivery node without the keys it lacks. It is offered only when
		// it resolves the error: the trigger leads straight to the node (a step between them is shared by
		// other events, so moving it is the author's), and the copy still names somebody.
		split := p
		split.RecipientKeys = kept
		if !split.Empty() && onlyDirectRoute(g, trigger.ID, node.ID) && !outputRead(g, node.ID) {
			e.Fix = &graph.Fix{Label: "Move the event to its own delivery node", Split: &graph.SplitFix{Trigger: trigger.ID, Event: trigger.Event, Node: node.ID,
				Drop:    map[string][]string{"recipients.recipient_keys": missing},
				Require: []string{"recipients.users", "recipients.groups", "recipients.roles", "recipients.recipient_keys"}}}
		}
		out = append(out, e)
	}
	return out
}

// definition is the notification definition of an event built from a native event.
func (n *deliverRuleNode) definition(event string) (notifications.Definition, bool) {
	if n.cfg.Catalog == nil {
		return notifications.Definition{}, false
	}
	def, ok := n.cfg.Catalog.Get(event)
	if !ok || def.Event == nil {
		return notifications.Definition{}, false
	}
	return def, true
}

// eventTitle is an event's title in the view, else its key.
func eventTitle(view catalog.View, key string) string {
	if spec, ok := view.Catalog.Events[key]; ok && spec.Title != "" {
		return spec.Title
	}
	return key
}

func asStepError(err error, target **engine.StepError) bool {
	se, ok := err.(*engine.StepError) //nolint:errorlint // the node's own errors are never wrapped
	if ok {
		*target = se
	}
	return ok
}

// outputRead reports whether a step or a trigger filter of the graph reads the node's output: a copy would
// not produce it on the moved event's path, so such a split is the author's to make.
func outputRead(g graph.Graph, nodeID string) bool {
	refs := []string{"nodes." + nodeID + ".", `nodes["` + nodeID + `"]`, "nodes['" + nodeID + "']"}
	reads := func(s string) bool {
		for _, ref := range refs {
			if strings.Contains(s, ref) {
				return true
			}
		}
		return false
	}
	for _, t := range g.Triggers {
		if reads(t.Filter) {
			return true
		}
	}
	for _, n := range g.Nodes {
		if raw, err := json.Marshal(n.Params); err == nil && reads(string(raw)) {
			return true
		}
	}
	return false
}

// onlyDirectRoute reports whether an edge leads from one id straight to another and no other path does:
// moving the direct edges then moves every way the trigger reaches the node.
func onlyDirectRoute(g graph.Graph, from, to string) bool {
	if !slices.ContainsFunc(g.Edges, func(e graph.Edge) bool { return e.From.Node == from && e.To == to }) {
		return false
	}
	next := map[string][]string{}
	for _, e := range g.Edges {
		if e.From.Node == from && e.To == to {
			continue
		}
		next[e.From.Node] = append(next[e.From.Node], e.To)
	}
	seen := map[string]bool{from: true}
	queue := []string{from}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, n := range next[cur] {
			if n == to {
				return false
			}
			if !seen[n] {
				seen[n] = true
				queue = append(queue, n)
			}
		}
	}
	return true
}

func quoteAll(keys []string) string {
	q := make([]string, 0, len(keys))
	for _, k := range keys {
		q = append(q, strconv.Quote(k))
	}
	return strings.Join(q, ", ")
}

func sortedUints(in []uint) []uint {
	out := slices.Clone(in)
	slices.Sort(out)
	return slices.Compact(out)
}

func anyStrings(in []string) []any {
	out := make([]any, 0, len(in))
	for _, s := range in {
		out = append(out, s)
	}
	return out
}

// RuleSource is the dispatch source of a notifications.deliver_rule node of a graph.
func RuleSource(automationID uuid.UUID, nodeID string) string {
	return "automation:" + automationID.String() + ":" + nodeID
}
