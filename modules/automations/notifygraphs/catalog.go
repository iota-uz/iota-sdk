// Package notifygraphs is the section «Notifications» of automations (#1351): the catalog of the events that
// have a notification, the notification graphs that deliver each of them, the graphs that cannot start, the
// test send of an event, and the migration of the tenants' notification rules into graphs.
//
// A notification graph is an ordinary automation graph whose event triggers lead to
// notifications.deliver_rule nodes (notify.IsNotificationGraph). One graph serves any number of events: each
// run starts on one of them, and its delivery node sends that event's own notice.
package notifygraphs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/iota-uz/iota-sdk/modules/core/notifications"
	"github.com/iota-uz/iota-sdk/pkg/automation/builtin/notify"
	"github.com/iota-uz/iota-sdk/pkg/automation/engine"
	"github.com/iota-uz/iota-sdk/pkg/automation/graph"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/events"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/host"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

// GraphRef is a graph that has an event as a trigger.
type GraphRef struct {
	ID      uuid.UUID
	Name    string
	Enabled bool
	// Delivers: a delivery node is reachable from the event's trigger. False for a trigger left
	// disconnected (a disabled rule migrated): the event shows in the graph and delivers nothing.
	Delivers bool
	// Scoped: the graph is a notification graph (notify.IsNotificationGraph).
	Scoped bool
}

// LegacyRule is the stored rule of an event without a native event, still routed by rules: read-only here.
type LegacyRule struct {
	Configured bool
	Enabled    bool
	Users      []string
	Groups     []string
	Roles      []string
	// RecipientKeys are the names of the event's recipients the rule names.
	RecipientKeys []string
	Channels      []notifications.Channel
	// Rule is the rule itself: what a new graph starts from, so nobody it reaches is lost.
	Rule notifications.Rule
}

// EventEntry is an event of the catalog.
type EventEntry struct {
	EventKey    string
	Module      string
	Title       string
	Description string
	// Native: the definition is built from a native event (notifications.FromEvent); graphs deliver it.
	// False: the prior rule routing delivers it (Legacy).
	Native bool
	Graphs []GraphRef
	// Legacy is the rule that delivers the event: an event that is not native, and a native one of a migrated
	// tenant that the cutover has not handed over yet (it became native after the migration) while its rule
	// delivers: the rule keeps delivering it until a graph's trigger delivering it is turned on.
	Legacy *LegacyRule
	// RecipientKeys are the recipients the event declares (key and localized name).
	RecipientKeys []RecipientKey
}

// RecipientKey is a recipient an event declares.
type RecipientKey struct {
	Key  string
	Name string
}

// DeliverNode is a notifications.deliver_rule node of a graph.
type DeliverNode struct {
	ID string
	// Events are the trigger events that reach it.
	Events []string
	// RecipientKeys are the keys the node names.
	RecipientKeys []string
}

// NotificationGraph is a graph a «Configure» dialog offers: a notification graph with its delivery nodes.
type NotificationGraph struct {
	ID            uuid.UUID
	Name          string
	Enabled       bool
	LatestVersion int
	Nodes         []DeliverNode
}

// AttentionReason is why a notification graph cannot start.
type AttentionReason string

const (
	// ReasonNoOwner: a graph the migration created could not be enabled: the tenant has nobody who manages
	// notification rules to own it.
	ReasonNoOwner AttentionReason = "no_owner"
	// ReasonOwnerLostAccess: the owner of an enabled graph is blocked or no longer manages notification rules.
	ReasonOwnerLostAccess AttentionReason = "owner_lost_access"
)

// AttentionItem is a notification graph that cannot start.
type AttentionItem struct {
	GraphRef
	Reason AttentionReason
	// Owner is the name of the owner who lost access (ReasonOwnerLostAccess).
	Owner string
}

// TestResult is what a test send of an event queued.
type TestResult struct {
	// Recipients are the people the test notice was queued for.
	Recipients int
	// ToSelf: nothing delivers the event yet, so the test went to the person who asked.
	ToSelf bool
	// SkippedKeys are recipient keys the test cannot resolve without a real event.
	SkippedKeys []string
}

// NotificationCatalog is the backend of the section «Notifications».
type NotificationCatalog interface {
	// List is every event with a notification: its graphs or, without a native event, its rule.
	List(ctx context.Context, a engine.Actor, locale string) ([]EventEntry, error)
	// Graphs are the notification graphs and their delivery nodes, for «Configure».
	Graphs(ctx context.Context, a engine.Actor) ([]NotificationGraph, error)
	// AddToGraph adds the event as a trigger of a graph, with an edge to its delivery node, as a new version
	// over expectedVersion (*engine.ConflictError when another version was saved since).
	AddToGraph(ctx context.Context, a engine.Actor, eventKey string, automationID uuid.UUID, deliverNodeID string, expectedVersion int) error
	// CreateGraph creates and, when the actor may, enables a graph trigger(event…) → deliver_rule → end.
	CreateGraph(ctx context.Context, a engine.Actor, name string, eventKeys []string, p notify.DeliverRuleParams) (uuid.UUID, error)
	// Attention are the notification graphs that cannot start.
	Attention(ctx context.Context, a engine.Actor) ([]AttentionItem, error)
	// TakeOwnership makes the actor the owner of a notification graph and enables its latest version.
	TakeOwnership(ctx context.Context, a engine.Actor, automationID uuid.UUID) error
	// TestSend queues the test notice (notifications.TestDefinition) to the people who receive the event.
	TestSend(ctx context.Context, a engine.Actor, eventKey string) (TestResult, error)
}

// RuleReader reads a tenant's stored rule of an event, with the definition's default recipients when the rule
// was never configured (services.NotificationRoutingService).
type RuleReader interface {
	Rule(ctx context.Context, key string) (notifications.Rule, error)
}

// Names are the display names of a rule's recipients (services.NotificationRoutingService).
type Names interface {
	RecipientsByIDs(ctx context.Context, ids []uint) ([]notifications.Recipient, error)
	Groups(ctx context.Context) ([]notifications.GroupOption, error)
	Roles(ctx context.Context) ([]notifications.RoleOption, error)
}

// Config is what the service depends on.
type Config struct {
	DB          *pgxpool.Pool
	Engine      engine.Service
	Migrations  engine.Migrations
	Definitions *notifications.Catalog
	Rules       RuleReader
	Names       Names
	Cutovers    notifications.CutoverRepository
	// Subjects loads the permissions of a graph's owner (the engine's subject loader).
	Subjects host.SubjectLoader
	// Sender queues the test notices.
	Sender notifications.AudienceSender
	// ManagePermission manages notification rules and graphs (NotificationRules.Manage).
	ManagePermission string
	// ReadPermission reads them (NotificationRules.Read).
	ReadPermission string
	// Routed tells the events graphs deliver: a definition of another event stays on rule routing (shown as
	// «Prior setup», never migrated). Nil: every event-backed definition.
	Routed notifications.GraphRoutedEvents
	// Redeliver delivers an outbox row by the rules in tx (the outbox bridge's Deliver): a rollback hands back
	// the rows the graphs have not routed. Nil: a tenant with a cutover is not rolled back.
	Redeliver func(ctx context.Context, tx pgx.Tx, ev events.Envelope) error
	// BridgeConsumerID is the outbox bridge's receipt key: a rollback settles for it the rows the graphs took.
	BridgeConsumerID string
	Logger           *slog.Logger
}

// Service implements NotificationCatalog and the migration.
type Service struct{ cfg Config }

var _ NotificationCatalog = (*Service)(nil)

// New builds the service.
func New(cfg Config) (*Service, error) {
	if cfg.DB == nil || cfg.Engine == nil || cfg.Definitions == nil || cfg.Rules == nil || cfg.Cutovers == nil {
		return nil, errors.New("notifygraphs: DB, Engine, Definitions, Rules and Cutovers are required")
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	return &Service{cfg: cfg}, nil
}

// ErrForbidden refuses an actor without the permission a method needs.
var ErrForbidden = engine.ErrForbidden

// ErrNotNative is returned for an event without a native event: no graph can start on it.
var ErrNotNative = errors.New("notifygraphs: the event is delivered by its rule: a graph cannot start on it")

// ErrUnknownEvent is returned for a key no notification definition has.
var ErrUnknownEvent = errors.New("notifygraphs: unknown notification event")

// ErrTriggerHasPath is returned when the event's trigger in the graph already leads somewhere other than an
// end node: adding the event would rewire the author's path.
var ErrTriggerHasPath = errors.New("notifygraphs: the event already has its own path in the graph: change it in the editor")

// ErrAlreadyDelivered is returned when the event's trigger already leads to the delivery node.
var ErrAlreadyDelivered = errors.New("notifygraphs: the delivery step already delivers the event")

// ErrNoDeliverNode is returned when the graph has no notifications.deliver_rule node with the id.
var ErrNoDeliverNode = errors.New("notifygraphs: the graph has no such delivery node")

func (s *Service) canRead(a engine.Actor) bool {
	return a.Subject.Has(engine.PermRead) || a.Subject.Has(s.cfg.ReadPermission) || a.Subject.Has(s.cfg.ManagePermission)
}

// listed reports whether a definition belongs to the catalog: an event's notification, not the test notice
// or the notice a notify node writes.
func listed(d notifications.Definition) bool {
	return d.Key != notifications.TestEventKey && d.Key != notify.EventKey
}

// graphOf is a decoded graph with its meta.
type graphOf struct {
	am engine.Automation
	g  graph.Graph
	// live is the enabled version when it is not the latest (nil: the latest runs, or nothing does).
	live *graph.Graph
}

// eventsOf are the events a graph starts on, each with whether a delivery node is reachable from it.
func eventsOf(g graph.Graph) map[string]bool {
	r := reaches(g)
	deliver := map[string]bool{}
	for _, n := range g.Nodes {
		if n.Type == notify.NodeDeliverRule {
			deliver[n.ID] = true
		}
	}
	out := map[string]bool{}
	for _, t := range g.Triggers {
		delivers := out[t.Event]
		for id := range r[t.ID] {
			delivers = delivers || deliver[id]
		}
		out[t.Event] = delivers
	}
	return out
}

// graphCache keeps the graphs of one request: the section reads them once for its catalog, its Configure
// choices and its «Needs attention» (WithGraphCache).
type graphCache struct {
	loaded bool
	gs     []graphOf
}

type graphCacheKey struct{}

// WithGraphCache makes the calls with the returned context read the actor's graphs once: one request of the
// section asks List, Graphs and Attention, which would each read every graph's latest version.
func WithGraphCache(ctx context.Context) context.Context {
	return context.WithValue(ctx, graphCacheKey{}, &graphCache{})
}

// graphs reads the graphs the actor may read that deliver notifications: the notification graphs and any
// graph with a delivery node. Every page of the list is read.
func (s *Service) graphs(ctx context.Context, a engine.Actor) ([]graphOf, error) {
	cache, _ := ctx.Value(graphCacheKey{}).(*graphCache)
	if cache != nil && cache.loaded {
		return cache.gs, nil
	}
	gs, err := s.loadGraphs(ctx, a)
	if err != nil {
		return nil, err
	}
	if cache != nil {
		cache.loaded, cache.gs = true, gs
	}
	return gs, nil
}

// liveGraphs are the enabled versions of the enabled graphs the actor may read: what runs now, whatever a
// draft saved after it holds (a test send reaches whom the running graphs name).
func (s *Service) liveGraphs(ctx context.Context, a engine.Actor) ([]graph.Graph, error) {
	var out []graph.Graph
	cursor := ""
	for {
		on := true
		page, err := s.cfg.Engine.List(ctx, a, engine.ListFilter{Cursor: cursor, Limit: 100, Enabled: &on})
		if err != nil {
			return nil, err
		}
		for _, am := range page.Items {
			if am.EnabledVersion == nil {
				continue
			}
			v, err := s.cfg.Engine.GetVersion(ctx, a, am.ID, *am.EnabledVersion)
			if err != nil {
				if errors.Is(err, engine.ErrNotFound) {
					continue
				}
				return nil, err
			}
			if g, errs := graph.Decode(v.Graph); len(errs) == 0 {
				out = append(out, g)
			}
		}
		if page.Next == "" {
			return out, nil
		}
		cursor = page.Next
	}
}

func (s *Service) loadGraphs(ctx context.Context, a engine.Actor) ([]graphOf, error) {
	var out []graphOf
	cursor := ""
	for {
		page, err := s.cfg.Engine.List(ctx, a, engine.ListFilter{Cursor: cursor, Limit: 100})
		if err != nil {
			return nil, err
		}
		for _, am := range page.Items {
			v, err := s.cfg.Engine.GetVersion(ctx, a, am.ID, am.LatestVersion)
			if err != nil {
				if errors.Is(err, engine.ErrNotFound) {
					continue
				}
				return nil, err
			}
			g, errs := graph.Decode(v.Graph)
			if len(errs) > 0 {
				continue
			}
			if am.Scope == notify.ScopeName || slices.ContainsFunc(g.Nodes, func(n graph.Node) bool { return n.Type == notify.NodeDeliverRule }) {
				gr := graphOf{am: am, g: g}
				if am.EnabledVersion != nil && *am.EnabledVersion != am.LatestVersion {
					if lv, err := s.cfg.Engine.GetVersion(ctx, a, am.ID, *am.EnabledVersion); err == nil {
						if live, errs := graph.Decode(lv.Graph); len(errs) == 0 {
							gr.live = &live
						}
					}
				}
				out = append(out, gr)
			}
		}
		if page.Next == "" {
			break
		}
		cursor = page.Next
	}
	return out, nil
}

// reaches is, per trigger id, the node ids reachable from it.
func reaches(g graph.Graph) map[string]map[string]bool {
	next := map[string][]string{}
	for _, e := range g.Edges {
		next[e.From.Node] = append(next[e.From.Node], e.To)
	}
	out := map[string]map[string]bool{}
	for _, t := range g.Triggers {
		seen := map[string]bool{t.ID: true}
		queue := []string{t.ID}
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			for _, to := range next[cur] {
				if !seen[to] {
					seen[to] = true
					queue = append(queue, to)
				}
			}
		}
		out[t.ID] = seen
	}
	return out
}

// deliverNodes are the delivery nodes of g with the trigger events that reach each.
func deliverNodes(g graph.Graph) []DeliverNode {
	r := reaches(g)
	out := make([]DeliverNode, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		if n.Type != notify.NodeDeliverRule {
			continue
		}
		dn := DeliverNode{ID: n.ID, Events: []string{}, RecipientKeys: []string{}}
		for _, t := range g.Triggers {
			if r[t.ID][n.ID] && !slices.Contains(dn.Events, t.Event) {
				dn.Events = append(dn.Events, t.Event)
			}
		}
		if p, err := notify.ParseDeliverRuleParams(n.Params); err == nil {
			dn.RecipientKeys = p.RecipientKeys
		}
		out = append(out, dn)
	}
	return out
}

func (s *Service) List(ctx context.Context, a engine.Actor, locale string) ([]EventEntry, error) {
	const op serrors.Op = "notifygraphs.List"
	if !s.canRead(a) {
		return nil, ErrForbidden
	}
	gs, err := s.graphs(ctx, a)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	// The associations of the latest version (what Configure edits) and of the running one: an event is
	// delivered «on» only when the running version starts on it.
	byEvent := map[string][]GraphRef{}
	for _, gr := range gs {
		latest := eventsOf(gr.g)
		running := map[string]bool{}
		if gr.am.EnabledVersion != nil {
			running = latest
			if gr.live != nil {
				running = eventsOf(*gr.live)
			}
		}
		scoped := gr.am.Scope == notify.ScopeName
		keys := make([]string, 0, len(latest)+len(running))
		for e := range latest {
			keys = append(keys, e)
		}
		for e := range running {
			if _, ok := latest[e]; !ok {
				keys = append(keys, e)
			}
		}
		sort.Strings(keys)
		for _, e := range keys {
			delivers := latest[e] || running[e]
			if !delivers && !scoped {
				continue
			}
			_, live := running[e]
			byEvent[e] = append(byEvent[e], GraphRef{ID: gr.am.ID, Name: gr.am.Name, Enabled: live, Delivers: delivers, Scoped: scoped})
		}
	}
	tctx, err := s.tenantCtx(ctx, a)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	cutover, cut, err := s.cutover(ctx, a.TenantID)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	var names *recipientNames
	out := []EventEntry{}
	for _, d := range s.cfg.Definitions.Definitions() {
		if !listed(d) {
			continue
		}
		native, err := s.isNative(ctx, d)
		if err != nil {
			return nil, serrors.Wrap(op, err)
		}
		e := EventEntry{
			EventKey: d.Key, Module: d.Module, Title: notifications.Localized(d.Name, locale),
			Description: notifications.Localized(d.Description, locale), Native: native,
			Graphs: byEvent[d.Key], RecipientKeys: []RecipientKey{},
		}
		if e.Title == "" {
			e.Title = d.Key
		}
		if e.Graphs == nil {
			e.Graphs = []GraphRef{}
		}
		for _, rk := range d.RecipientKeys {
			e.RecipientKeys = append(e.RecipientKeys, RecipientKey{Key: rk.Key, Name: notifications.Localized(rk.Name, locale)})
		}
		_, handed := cutover.Events[d.Key]
		if !e.Native || (cut && !handed) {
			rule, err := s.cfg.Rules.Rule(tctx, d.Key)
			if err != nil {
				return nil, serrors.Wrap(op, err)
			}
			if e.Native && !rule.Configured && !rule.Enabled {
				out = append(out, e) // the rule delivers nothing: there is no prior setup to show
				continue
			}
			if names == nil {
				if names, err = s.names(tctx); err != nil {
					return nil, serrors.Wrap(op, err)
				}
			}
			e.Legacy = names.legacy(tctx, s.cfg.Names, rule, d, locale)
		}
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Module != out[j].Module {
			return out[i].Module < out[j].Module
		}
		return out[i].Title < out[j].Title
	})
	return out, nil
}

// tenantCtx is a context with the actor's tenant and the service's pool, for the delivery layer's reads.
func (s *Service) tenantCtx(ctx context.Context, a engine.Actor) (context.Context, error) {
	if a.TenantID == uuid.Nil {
		return nil, ErrForbidden
	}
	ctx = composables.WithTenantID(ctx, a.TenantID)
	if _, err := composables.UsePool(ctx); err != nil {
		ctx = composables.WithPool(ctx, s.cfg.DB)
	}
	return ctx, nil
}

// recipientNames are the tenant's groups and roles by id.
type recipientNames struct {
	groups map[uuid.UUID]string
	roles  map[uint]string
}

func (s *Service) names(ctx context.Context) (*recipientNames, error) {
	out := &recipientNames{groups: map[uuid.UUID]string{}, roles: map[uint]string{}}
	if s.cfg.Names == nil {
		return out, nil
	}
	groups, err := s.cfg.Names.Groups(ctx)
	if err != nil {
		return nil, err
	}
	for _, g := range groups {
		out.groups[g.ID] = g.Name
	}
	roles, err := s.cfg.Names.Roles(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range roles {
		out.roles[r.ID] = r.Name
	}
	return out, nil
}

func (n *recipientNames) legacy(ctx context.Context, names Names, rule notifications.Rule, d notifications.Definition, locale string) *LegacyRule {
	l := &LegacyRule{Configured: rule.Configured, Enabled: rule.Enabled, Users: []string{}, Groups: []string{}, Roles: []string{}, RecipientKeys: []string{}, Channels: rule.EffectiveChannels(), Rule: rule}
	if names != nil && len(rule.UserIDs) > 0 {
		if people, err := names.RecipientsByIDs(ctx, rule.UserIDs); err == nil {
			for _, p := range people {
				l.Users = append(l.Users, p.Name)
			}
		}
	}
	for _, id := range rule.GroupIDs {
		if name, ok := n.groups[id]; ok {
			l.Groups = append(l.Groups, name)
		}
	}
	for _, id := range rule.RoleIDs {
		if name, ok := n.roles[id]; ok {
			l.Roles = append(l.Roles, name)
		}
	}
	for _, key := range rule.RecipientKeys {
		name := key
		for _, rk := range d.RecipientKeys {
			if rk.Key == key {
				name = notifications.Localized(rk.Name, locale)
			}
		}
		l.RecipientKeys = append(l.RecipientKeys, name)
	}
	return l
}

func (s *Service) Graphs(ctx context.Context, a engine.Actor) ([]NotificationGraph, error) {
	if !s.canRead(a) {
		return nil, ErrForbidden
	}
	gs, err := s.graphs(ctx, a)
	if err != nil {
		return nil, serrors.Wrap("notifygraphs.Graphs", err)
	}
	out := []NotificationGraph{}
	for _, gr := range gs {
		if gr.am.Scope != notify.ScopeName {
			continue
		}
		nodes := deliverNodes(gr.g)
		if nodes == nil {
			nodes = []DeliverNode{}
		}
		out = append(out, NotificationGraph{ID: gr.am.ID, Name: gr.am.Name, Enabled: gr.am.EnabledVersion != nil, LatestVersion: gr.am.LatestVersion, Nodes: nodes})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// isNative reports whether graphs deliver a definition: it is built from a native event a graph can start on.
func (s *Service) isNative(ctx context.Context, d notifications.Definition) (bool, error) {
	if d.Event == nil {
		return false, nil
	}
	if s.cfg.Routed == nil {
		return true, nil
	}
	return s.cfg.Routed.GraphRouted(ctx, d.Key)
}

// native is the definition of key that graphs deliver.
func (s *Service) native(ctx context.Context, key string) (notifications.Definition, error) {
	d, ok := s.cfg.Definitions.Get(key)
	if !ok || !listed(d) {
		return d, ErrUnknownEvent
	}
	native, err := s.isNative(ctx, d)
	if err != nil {
		return d, err
	}
	if !native {
		return d, ErrNotNative
	}
	return d, nil
}

// triggerID is a new trigger id for an event, unique among taken.
func triggerID(event string, taken map[string]bool) string {
	base := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			return r
		case r >= 'A' && r <= 'Z':
			return r + ('a' - 'A')
		}
		return '_'
	}, strings.TrimSuffix(event, ".v1"))
	base = strings.Trim(base, "_")
	if base == "" || base[0] < 'a' || base[0] > 'z' {
		base = "on_" + base
	}
	if len(base) > 34 {
		base = strings.TrimRight(base[:34], "_")
	}
	id := base
	for i := 2; taken[id]; i++ {
		id = fmt.Sprintf("%s_%d", base, i)
	}
	taken[id] = true
	return id
}

// ids are the trigger and node ids of g.
func ids(g graph.Graph) map[string]bool {
	out := map[string]bool{}
	for _, t := range g.Triggers {
		out[t.ID] = true
	}
	for _, n := range g.Nodes {
		out[n.ID] = true
	}
	return out
}

func (s *Service) AddToGraph(ctx context.Context, a engine.Actor, eventKey string, automationID uuid.UUID, deliverNodeID string, expectedVersion int) error {
	const op serrors.Op = "notifygraphs.AddToGraph"
	if _, err := s.native(ctx, eventKey); err != nil {
		return serrors.Wrap(op, err)
	}
	am, err := s.cfg.Engine.Get(ctx, a, automationID)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	if expectedVersion != am.LatestVersion {
		v, err := s.cfg.Engine.GetVersion(ctx, a, automationID, am.LatestVersion)
		if err != nil {
			return serrors.Wrap(op, err)
		}
		return serrors.Wrap(op, &engine.ConflictError{Latest: am.LatestVersion, By: v.SavedBy})
	}
	v, err := s.cfg.Engine.GetVersion(ctx, a, automationID, expectedVersion)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	g, errs := graph.Decode(v.Graph)
	if len(errs) > 0 {
		return serrors.Wrap(op, fmt.Errorf("version %d does not decode", expectedVersion))
	}
	if !slices.ContainsFunc(g.Nodes, func(n graph.Node) bool { return n.ID == deliverNodeID && n.Type == notify.NodeDeliverRule }) {
		return serrors.Wrap(op, ErrNoDeliverNode)
	}
	layout := graph.Layout{}
	var trigger string
	for _, t := range g.Triggers {
		if t.Event == eventKey && t.Filter == "" {
			trigger = t.ID
			break
		}
	}
	if trigger == "" {
		trigger = triggerID(eventKey, ids(g))
		g.Triggers = append(g.Triggers, graph.Trigger{ID: trigger, Event: eventKey})
		at := am.Layout[deliverNodeID]
		layout[trigger] = graph.XY{X: at.X - 360, Y: at.Y + float64(len(g.Triggers)*40)}
	}
	// A trigger that delivers nothing (it leads to an end node only: a disabled rule migrated) is pointed at
	// the delivery node instead. A trigger with any other path keeps it: its branch and deliveries are the
	// author's, and adding the event is refused rather than rewiring them.
	types := map[string]string{}
	for _, n := range g.Nodes {
		types[n.ID] = n.Type
	}
	edges := g.Edges[:0:0]
	for _, e := range g.Edges {
		if e.From.Node == trigger {
			if e.To == deliverNodeID {
				return serrors.Wrap(op, ErrAlreadyDelivered)
			}
			if types[e.To] != "end" {
				return serrors.Wrap(op, ErrTriggerHasPath)
			}
			continue
		}
		edges = append(edges, e)
	}
	g.Edges = append(edges, graph.Edge{From: graph.EdgeFrom{Node: trigger, Outcome: graph.TriggerOutcome}, To: deliverNodeID})
	raw, err := json.Marshal(g)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	_, err = s.cfg.Engine.SaveVersion(ctx, a, automationID, engine.SaveInput{BaseVersion: expectedVersion, Graph: raw, Layout: layout})
	return serrors.Wrap(op, err)
}

// Template builds the graph trigger(event…) → notifications.deliver_rule → end, with its layout.
func Template(name string, eventKeys []string, p notify.DeliverRuleParams) (graph.Graph, graph.Layout) {
	g := graph.Graph{Name: name, RunAs: graph.RunAsOwner}
	layout := graph.Layout{}
	taken := map[string]bool{"deliver": true, "done": true}
	for i, key := range eventKeys {
		id := triggerID(key, taken)
		g.Triggers = append(g.Triggers, graph.Trigger{ID: id, Event: key})
		g.Edges = append(g.Edges, graph.Edge{From: graph.EdgeFrom{Node: id, Outcome: graph.TriggerOutcome}, To: "deliver"})
		layout[id] = graph.XY{X: 0, Y: float64(i * 120)}
	}
	g.Nodes = []graph.Node{
		{ID: "deliver", Type: notify.NodeDeliverRule, Params: p.Params()},
		{ID: "done", Type: "end", Params: map[string]any{}},
	}
	g.Edges = append(g.Edges, deliverEdges("deliver", "done")...)
	mid := float64(max(len(eventKeys)-1, 0)*120) / 2
	layout["deliver"] = graph.XY{X: 380, Y: mid}
	layout["done"] = graph.XY{X: 760, Y: mid}
	return g, layout
}

// deliverEdges connect a delivery node's outcomes: sent and no_recipients end the run; failed is left to the
// engine (ignore), so a failed delivery is a failed run that needs attention.
func deliverEdges(node, end string) []graph.Edge {
	return []graph.Edge{
		{From: graph.EdgeFrom{Node: node, Outcome: notify.OutcomeSent}, To: end},
		{From: graph.EdgeFrom{Node: node, Outcome: notify.OutcomeNoRecipients}, To: end},
		{From: graph.EdgeFrom{Node: node, Outcome: notify.OutcomeFailed}, To: graph.Ignore},
	}
}

func (s *Service) CreateGraph(ctx context.Context, a engine.Actor, name string, eventKeys []string, p notify.DeliverRuleParams) (uuid.UUID, error) {
	const op serrors.Op = "notifygraphs.CreateGraph"
	if len(eventKeys) == 0 {
		return uuid.Nil, serrors.New(serrors.Invalid, "choose at least one event").WithOp(op)
	}
	for _, key := range eventKeys {
		if _, err := s.native(ctx, key); err != nil {
			return uuid.Nil, serrors.Wrap(op, err)
		}
	}
	g, layout := Template(strings.TrimSpace(name), eventKeys, p)
	raw, err := json.Marshal(g)
	if err != nil {
		return uuid.Nil, serrors.Wrap(op, err)
	}
	am, v, err := s.cfg.Engine.Create(ctx, a, engine.CreateInput{Graph: raw, Layout: layout})
	if err != nil {
		return uuid.Nil, serrors.Wrap(op, err)
	}
	// A person who may enable it turns it on: a notification graph delivers nothing while it is off. When it
	// stays off (an agent, or a person who may not enable it) the error goes back with its id, so the caller
	// says it was created and is off.
	if a.Origin != engine.OriginHuman {
		return am.ID, serrors.Wrap(op, engine.ErrHumanRequired)
	}
	if _, err := s.cfg.Engine.Enable(ctx, a, am.ID, engine.EnableInput{Version: v.Version, Latest: true}); err != nil {
		return am.ID, serrors.Wrap(op, err)
	}
	return am.ID, nil
}

func (s *Service) Attention(ctx context.Context, a engine.Actor) ([]AttentionItem, error) {
	const op serrors.Op = "notifygraphs.Attention"
	if !s.canRead(a) {
		return nil, ErrForbidden
	}
	gs, err := s.graphs(ctx, a)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	// The graphs of a pending migration wait for a person who may own them; the rules deliver meanwhile.
	pending := map[uuid.UUID]bool{}
	var waiting []uuid.UUID
	if err := s.cfg.DB.QueryRow(ctx, `SELECT coalesce((SELECT graphs FROM automation.notification_migrations WHERE tenant_id = $1 AND state = 'pending'), '{}')`, a.TenantID).Scan(&waiting); err != nil {
		return nil, serrors.Wrap(op, err)
	}
	for _, id := range waiting {
		pending[id] = true
	}
	out := []AttentionItem{}
	for _, gr := range gs {
		if gr.am.Scope != notify.ScopeName {
			continue
		}
		delivers := len(deliverNodes(gr.g)) > 0
		ref := GraphRef{ID: gr.am.ID, Name: gr.am.Name, Enabled: gr.am.EnabledVersion != nil, Delivers: delivers, Scoped: true}
		switch {
		case gr.am.EnabledVersion == nil && pending[gr.am.ID]:
			out = append(out, AttentionItem{GraphRef: ref, Reason: ReasonNoOwner})
		case gr.am.EnabledVersion != nil && gr.am.OwnerUserID != nil && s.cfg.Subjects != nil:
			name, ok, err := s.ownerCanManage(ctx, a.TenantID, *gr.am.OwnerUserID)
			if err != nil {
				return nil, serrors.Wrap(op, err)
			}
			if !ok {
				out = append(out, AttentionItem{GraphRef: ref, Reason: ReasonOwnerLostAccess, Owner: name})
			}
		}
	}
	return out, nil
}

// ownerCanManage reports whether the owner is an active user who manages notification rules or authors
// automations, with the owner's name. An employee (staff) and a service account (system) may own a graph.
func (s *Service) ownerCanManage(ctx context.Context, tenant uuid.UUID, owner int64) (string, bool, error) {
	var name string
	var active bool
	err := s.cfg.DB.QueryRow(ctx, `SELECT trim(first_name || ' ' || last_name), type IN ('user', 'staff', 'system') AND NOT is_blocked AND status = 'active'
		FROM users WHERE tenant_id = $1 AND id = $2`, tenant, owner).Scan(&name, &active)
	if err != nil {
		if errors.Is(err, errNoRows) {
			return "", false, nil
		}
		return "", false, err
	}
	if !active {
		return name, false, nil
	}
	sub, err := s.cfg.Subjects.LoadSubject(ctx, tenant, owner, "")
	if err != nil {
		return name, false, nil //nolint:nilerr // an owner whose rights cannot be loaded cannot run the graph
	}
	return name, sub.Has(s.cfg.ManagePermission) || sub.Has(engine.PermAuthor), nil
}

func (s *Service) TakeOwnership(ctx context.Context, a engine.Actor, automationID uuid.UUID) error {
	const op serrors.Op = "notifygraphs.TakeOwnership"
	am, err := s.cfg.Engine.Get(ctx, a, automationID)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	if am.Scope != notify.ScopeName {
		return serrors.Wrap(op, ErrForbidden)
	}
	_, err = s.cfg.Engine.Enable(ctx, a, automationID, engine.EnableInput{Version: am.LatestVersion, Latest: true, TakeOwnership: true})
	return serrors.Wrap(op, err)
}

func (s *Service) TestSend(ctx context.Context, a engine.Actor, eventKey string) (TestResult, error) {
	const op serrors.Op = "notifygraphs.TestSend"
	if !a.Subject.Has(s.cfg.ManagePermission) {
		return TestResult{}, ErrForbidden
	}
	if s.cfg.Sender == nil {
		return TestResult{}, serrors.New(serrors.FailedPrecondition, "test sends are not available").WithOp(op)
	}
	d, ok := s.cfg.Definitions.Get(eventKey)
	if !ok || !listed(d) {
		return TestResult{}, serrors.Wrap(op, ErrUnknownEvent)
	}
	tctx, err := s.tenantCtx(ctx, a)
	if err != nil {
		return TestResult{}, serrors.Wrap(op, err)
	}
	var rules []notifications.Rule
	native, err := s.isNative(ctx, d)
	if err != nil {
		return TestResult{}, serrors.Wrap(op, err)
	}
	// Until the tenant's cutover hands the event over the rules deliver it (a pending migration's graphs are
	// off; an event that became native after the migration stays on its rule until a trigger delivering it is
	// turned on).
	if native {
		if c, cut, err := s.cutover(ctx, a.TenantID); err != nil {
			return TestResult{}, serrors.Wrap(op, err)
		} else if _, handed := c.Events[eventKey]; !cut || !handed {
			native = false
		}
	}
	if native {
		live, err := s.liveGraphs(ctx, a)
		if err != nil {
			return TestResult{}, serrors.Wrap(op, err)
		}
		for _, g := range live {
			r := reaches(g)
			for _, n := range g.Nodes {
				if n.Type != notify.NodeDeliverRule {
					continue
				}
				fed := slices.ContainsFunc(g.Triggers, func(t graph.Trigger) bool { return t.Event == eventKey && r[t.ID][n.ID] })
				if !fed {
					continue
				}
				if p, err := notify.ParseDeliverRuleParams(n.Params); err == nil {
					rules = append(rules, p.Rule())
				}
			}
		}
	} else {
		rule, err := s.cfg.Rules.Rule(tctx, eventKey)
		if err != nil {
			return TestResult{}, serrors.Wrap(op, err)
		}
		if rule.Enabled {
			rules = append(rules, rule)
		}
	}
	res := TestResult{SkippedKeys: []string{}}
	// Every test notice of the event commits together: a failed one leaves none queued, so a retry never
	// reaches the same people twice.
	err = pgx.BeginFunc(tctx, s.cfg.DB, func(tx pgx.Tx) error {
		send := func(audience notifications.Audience, channels []notifications.Channel) (int, error) {
			receipt, err := s.cfg.Sender.SendTx(tctx, tx, notifications.AudienceRequest{
				Event:    notifications.Event{Key: notifications.TestEventKey, ID: uuid.NewString(), TenantID: a.TenantID, OccurredAt: time.Now()},
				Audience: audience, Channels: channels,
			})
			return receipt.Recipients, err
		}
		for _, rule := range rules {
			for _, key := range rule.RecipientKeys {
				if !slices.Contains(res.SkippedKeys, key) {
					res.SkippedKeys = append(res.SkippedKeys, key)
				}
			}
			audience := notifications.Audience{Users: rule.UserIDs, Groups: rule.GroupIDs, Roles: rule.RoleIDs}
			if audience.IsZero() {
				continue
			}
			n, err := send(audience, rule.EffectiveChannels())
			if err != nil {
				return err
			}
			res.Recipients += n
		}
		if len(rules) == 0 {
			n, err := send(notifications.Audience{Users: []uint{uint(a.UserID)}}, nil) //nolint:gosec // user IDs are serial integers
			if err != nil {
				return err
			}
			res.Recipients, res.ToSelf = n, true
		}
		return nil
	})
	if err != nil {
		return TestResult{}, serrors.Wrap(op, err)
	}
	return res, nil
}

// cutover reads the tenant's cutover for display, in a transaction of its own: the shared cutover lock Get
// takes is released at once, not held by the caller's transaction (a request's) while a migration or an
// enable that hands an event over waits for it.
func (s *Service) cutover(ctx context.Context, tenant uuid.UUID) (notifications.Cutover, bool, error) {
	var c notifications.Cutover
	var found bool
	err := pgx.BeginFunc(ctx, s.cfg.DB, func(tx pgx.Tx) error {
		var err error
		c, found, err = s.cfg.Cutovers.Get(composables.WithTx(composables.WithTenantID(composables.WithPool(ctx, s.cfg.DB), tenant), tx), tenant)
		return err
	})
	return c, found, err
}
