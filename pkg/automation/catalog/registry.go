package catalog

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/google/uuid"

	"github.com/iota-uz/iota-sdk/pkg/automation/expr"
	"github.com/iota-uz/iota-sdk/pkg/automation/graph"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/spi"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

// Registry collects node types, trigger sources and connectors and builds the catalog of a tenant.
// Registration happens at composition; a duplicate node type, event key or connector kind is an error.
type Registry interface {
	RegisterNode(NodeType) error
	RegisterTriggers(TriggerSource) error
	RegisterConnector(ConnectorContribution) error
	// ForTenant is the catalog of a tenant. Without AsAuthor it is the system view (the engine, the
	// check when a graph is enabled): nothing is hidden by permission and payloads are whole.
	ForTenant(ctx context.Context, tenantID uuid.UUID, opts ...ViewOption) (View, error)
	// Node is the executable node of a type, whatever the availability.
	Node(nodeType string) (NodeType, bool)
}

// RegistryOption configures a registry.
type RegistryOption func(*registry)

// WithBehaviors is the behavior set the catalog is checked and viewed with (default: graph's).
func WithBehaviors(b *graph.Behaviors) RegistryOption {
	return func(r *registry) { r.behaviors = b }
}

// WithSubject declares the expression context of a subject entity. An entity events or nodes name and
// no option declares has an empty context.
func WithSubject(entity string, s graph.SubjectSpec) RegistryOption {
	return func(r *registry) { r.subjects[entity] = s }
}

// WithMixedSubject sets graph.Catalog.MixedSubject.
func WithMixedSubject(entity string) RegistryOption {
	return func(r *registry) { r.mixed = entity }
}

// WithParticipants tells the registry which participants an event offers a notify node: the recipient keys of
// its notification definition. It is called while a catalog is built, so it may resolve its source lazily.
func WithParticipants(f func(eventKey string) []string) RegistryOption {
	return func(r *registry) { r.participants = f }
}

// ViewOption configures ForTenant.
type ViewOption func(*viewOptions)

type viewOptions struct {
	author *spi.Subject
	locale string
}

// AsAuthor builds the catalog an author sees: node types and events without the author's permission
// are hidden and sensitive payload fields the author may not read are removed from the schema.
func AsAuthor(s spi.Subject) ViewOption {
	return func(o *viewOptions) { o.author = &s }
}

// WithLocale localizes titles and descriptions of nodes and events that support it.
func WithLocale(locale string) ViewOption {
	return func(o *viewOptions) { o.locale = locale }
}

// View is the catalog of a tenant.
type View struct {
	Catalog                   graph.Catalog
	disconnectedNodes         map[string]graph.NodeSpec
	disconnectedEvents        map[string]graph.EventSpec
	disconnectedEventRequires map[string][]ConnectorKind
	// Unavailable lists node types and event keys left out, with the reason
	// ("connection_unavailable", "permission").
	Unavailable map[string]string
	// UnavailableEvents and UnavailableNodes are the same by namespace: an event and a node type may share a
	// key, and the reason of one is not the other's. Unavailable holds both (a node type's reason wins a
	// shared key); a rule that is about one of them reads its own map.
	UnavailableEvents map[string]string
	UnavailableNodes  map[string]string
	// NodeRequires and EventRequires are the connector kinds each node type and event of the catalog
	// works with (any one of them).
	NodeRequires map[string][]ConnectorKind
	// UnavailableRequires are the connector kinds of the node types in Unavailable for want of a
	// connection: what they work with does not depend on whether the tenant has it now.
	UnavailableRequires map[string][]ConnectorKind
	EventRequires       map[string][]ConnectorKind
	// Connections are the tenant's working connections by kind, preferred first.
	Connections map[ConnectorKind][]ConnectionRef
	// TenantOnlyEvents are the events (TenantConnectionTriggers) and TenantOnlyNodes the node types
	// (TenantConnectionNode) that only the tenant's own connections serve; their keys are apart, since an
	// event and a node type may share one.
	TenantOnlyEvents map[string]bool
	TenantOnlyNodes  map[string]bool
	// PlatformWithheld are the kinds the application offers by platform credential that this tenant cannot
	// use now: a node of such a kind that is unavailable is unavailable for want of the platform key.
	PlatformWithheld map[ConnectorKind]bool
}

// OwnConnections are the refs of connected that are the tenant's own connections: no platform credential.
func OwnConnections(connected map[ConnectorKind][]ConnectionRef) map[ConnectorKind][]ConnectionRef {
	return ownRefs(connected)
}

// ownRefs are the refs of connected that are the tenant's own connections: no platform credential.
func ownRefs(connected map[ConnectorKind][]ConnectionRef) map[ConnectorKind][]ConnectionRef {
	out := make(map[ConnectorKind][]ConnectionRef, len(connected))
	for k, refs := range connected {
		for _, r := range refs {
			if !strings.HasPrefix(r.ID, PlatformPrefix) {
				out[k] = append(out[k], r)
			}
		}
	}
	return out
}

// JSON renders the executable catalog with the connector requirements of each node.
func (v View) JSON(b *graph.Behaviors) graph.CatalogView {
	cv := graph.View(v.Catalog, b)
	for i := range cv.Nodes {
		kinds := v.NodeRequires[cv.Nodes[i].Type]
		if len(kinds) == 0 {
			continue
		}
		req := make([]string, len(kinds))
		for j, k := range kinds {
			req[j] = string(k)
		}
		cv.Nodes[i].Requires = req
	}
	return cv
}

// AuthoringJSON also includes the projected specs of entries that need a connection.
func (v View) AuthoringJSON(b *graph.Behaviors) graph.CatalogView {
	if len(v.disconnectedNodes) == 0 && len(v.disconnectedEvents) == 0 {
		return v.JSON(b)
	}
	v.Catalog.Nodes = maps.Clone(v.Catalog.Nodes)
	v.Catalog.Events = maps.Clone(v.Catalog.Events)
	v.Catalog.Subjects = maps.Clone(v.Catalog.Subjects)
	inferSubjects(v.Catalog.Subjects, v.disconnectedEvents, v.disconnectedNodes)
	v.NodeRequires = maps.Clone(v.NodeRequires)
	maps.Copy(v.Catalog.Nodes, v.disconnectedNodes)
	maps.Copy(v.Catalog.Events, v.disconnectedEvents)
	maps.Copy(v.NodeRequires, v.UnavailableRequires)
	return v.JSON(b)
}

func inferSubjects(subjects map[string]graph.SubjectSpec, events map[string]graph.EventSpec, nodes map[string]graph.NodeSpec) {
	for _, event := range events {
		addInferredSubject(subjects, event.Subject)
	}
	for _, node := range nodes {
		for _, subject := range node.Subjects {
			addInferredSubject(subjects, subject)
		}
	}
}

func addInferredSubject(subjects map[string]graph.SubjectSpec, entity string) {
	if entity == "" || entity == graph.SubjectConversation || entity == graph.SubjectNone {
		return
	}
	if _, ok := subjects[entity]; !ok {
		subjects[entity] = graph.SubjectSpec{}
	}
}

// AuthoringEventRequires returns the connector kinds for an event visible to the author.
func (v View) AuthoringEventRequires(key string) []ConnectorKind {
	if kinds, ok := v.EventRequires[key]; ok {
		return kinds
	}
	return v.disconnectedEventRequires[key]
}

type nodeEntry struct {
	node     NodeType
	requires []ConnectorKind
}

type eventEntry struct {
	source   TriggerSource
	spec     graph.EventSpec
	requires []ConnectorKind
}

type registry struct {
	mu           sync.RWMutex
	avail        Availability
	behaviors    *graph.Behaviors
	subjects     map[string]graph.SubjectSpec
	mixed        string
	participants func(eventKey string) []string
	nodes        map[string]nodeEntry
	events       map[string]eventEntry
	connectors   map[ConnectorKind]bool
	revision     uint64
}

// Revisioned is an optional interface of a Registry: Revision changes whenever a registration changes the
// catalog, so a reader that caches a view of it (the events graphs can start on) knows when to read it again.
type Revisioned interface {
	Revision() uint64
}

// Revision counts the registrations that changed the catalog.
func (r *registry) Revision() uint64 {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.revision
}

// NewRegistry returns an empty registry over the tenants' availability (nil: no connector is ever
// connected).
func NewRegistry(a Availability, o ...RegistryOption) Registry {
	r := &registry{
		avail: a, subjects: map[string]graph.SubjectSpec{}, nodes: map[string]nodeEntry{},
		events: map[string]eventEntry{}, connectors: map[ConnectorKind]bool{},
	}
	for _, opt := range o {
		opt(r)
	}
	if r.behaviors == nil {
		r.behaviors = graph.DefaultBehaviors()
	}
	return r
}

func (r *registry) RegisterNode(n NodeType) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.checkNode(n, map[string]bool{}); err != nil {
		return serrors.Wrap("automation.catalog.RegisterNode", err)
	}
	r.addNode(n, "")
	r.revision++
	return nil
}

func (r *registry) RegisterTriggers(s TriggerSource) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.checkTriggers(s, map[string]bool{}); err != nil {
		return serrors.Wrap("automation.catalog.RegisterTriggers", err)
	}
	r.addTriggers(s, "")
	r.revision++
	return nil
}

func (r *registry) RegisterConnector(c ConnectorContribution) error {
	const op = serrors.Op("automation.catalog.RegisterConnector")
	if c == nil {
		return serrors.New(serrors.Invalid, "a nil connector").WithOp(op)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	kind := c.Kind()
	if kind == "" {
		return serrors.New(serrors.Invalid, "a connector without a kind").WithOp(op)
	}
	if r.connectors[kind] {
		return serrors.New(serrors.Invalid, fmt.Sprintf("connector %s is registered twice", kind)).WithOp(op)
	}
	// Check everything first, so a failing connector adds nothing.
	nodes, sources := c.Nodes(), c.Triggers()
	seenNodes, seenEvents := map[string]bool{}, map[string]bool{}
	for _, n := range nodes {
		if err := r.checkNode(n, seenNodes); err != nil {
			return serrors.Wrap(op, fmt.Errorf("connector %s: %w", kind, err))
		}
	}
	for _, s := range sources {
		if err := r.checkTriggers(s, seenEvents); err != nil {
			return serrors.Wrap(op, fmt.Errorf("connector %s: %w", kind, err))
		}
	}
	r.connectors[kind] = true
	for _, n := range nodes {
		r.addNode(n, kind)
	}
	for _, s := range sources {
		r.addTriggers(s, kind)
	}
	r.revision++
	return nil
}

func (r *registry) checkNode(n NodeType, seen map[string]bool) error {
	if n == nil {
		return fmt.Errorf("a nil node type")
	}
	spec := n.Spec()
	typ := spec.Type
	switch {
	case typ == "":
		return fmt.Errorf("a node type without a type")
	case r.nodes[typ].node != nil || seen[typ]:
		return fmt.Errorf("node type %s is registered twice", typ)
	case spec.Params == nil:
		return fmt.Errorf("node type %s: no params spec", typ)
	}
	if !slices.Contains(r.behaviors.Supported(), spec.Behavior) {
		return fmt.Errorf("node type %s: behavior %q is not supported", typ, spec.Behavior)
	}
	if declaresConnection(spec.Params) {
		return fmt.Errorf("node type %s: %s is a reserved param", typ, ConnectionParam)
	}
	if err := graph.CheckDryRun(spec); err != nil {
		return err
	}
	if err := spec.Output.Validate(); err != nil {
		return fmt.Errorf("node type %s: output: %w", typ, err)
	}
	seen[typ] = true
	return nil
}

func (r *registry) checkTriggers(s TriggerSource, seen map[string]bool) error {
	if s == nil {
		return fmt.Errorf("a nil trigger source")
	}
	if f, ok := s.(failing); ok {
		if err := f.buildError(); err != nil {
			return err
		}
	}
	for _, e := range s.Events() {
		switch {
		case e.Key == "":
			return fmt.Errorf("an event without a key")
		case r.events[e.Key].source != nil || seen[e.Key]:
			return fmt.Errorf("event %s is registered twice", e.Key)
		}
		if err := e.Payload.Validate(); err != nil {
			return fmt.Errorf("event %s: payload: %w", e.Key, err)
		}
		if _, ok := e.Payload.Get("kind"); ok {
			return fmt.Errorf("event %s: payload: kind is the event's own field; expose the payload's kind under another name (native.EventSpec.CatalogNames of a native event, graph.EventSpec.Rename of another source)", e.Key)
		}
		if err := checkRename(e); err != nil {
			return fmt.Errorf("event %s: payload: %w", e.Key, err)
		}
		// by_self is the engine's own field of inbound events (an optional bool it sets): a source may
		// declare it only as that.
		if f, ok := e.Payload.Get(BySelfField); ok && f.String() != expr.OptionalOf(expr.BoolField).String() {
			return fmt.Errorf("event %s: payload: %s is the engine's optional bool of inbound events", e.Key, BySelfField)
		}
		if declaresConnection(e.TriggerParams) {
			return fmt.Errorf("event %s: %s is a reserved param", e.Key, ConnectionParam)
		}
		if _, ok := e.Match[ConnectionParam]; ok {
			return fmt.Errorf("event %s: %s is a reserved param", e.Key, ConnectionParam)
		}
		if pt, ok := s.(PermissionedTriggers); ok {
			if access, ok := pt.Access(e.Key); ok {
				for path := range access.Sensitive {
					if err := sensitivePath(e.Payload, path); err != nil {
						return fmt.Errorf("event %s: sensitive %s: %w", e.Key, path, err)
					}
				}
			}
		}
		seen[e.Key] = true
	}
	return nil
}

// checkRename checks that every renamed field has one name of its own in the payload.
func checkRename(e graph.EventSpec) error {
	taken := map[string]bool{}
	for _, from := range slices.Sorted(maps.Keys(e.Rename)) {
		to := e.Rename[from]
		if _, ok := e.Payload.Get(from); ok {
			return fmt.Errorf("%s is renamed to %s and is a field too", from, to)
		}
		if _, ok := e.Payload.Get(to); !ok {
			return fmt.Errorf("%s is renamed to %q, which is not a field", from, to)
		}
		if to == BySelfField || taken[to] {
			return fmt.Errorf("%s is renamed to %s, which is taken", from, to)
		}
		taken[to] = true
	}
	return nil
}

func (r *registry) addNode(n NodeType, kind ConnectorKind) {
	r.nodes[n.Spec().Type] = nodeEntry{node: n, requires: requirements(n.Requires(), kind)}
}

func (r *registry) addTriggers(s TriggerSource, kind ConnectorKind) {
	req := requirements(s.Requires(), kind)
	for _, e := range s.Events() {
		if len(req) > 0 {
			e = withBySelf(e)
		}
		r.events[e.Key] = eventEntry{source: s, spec: e, requires: req}
	}
}

// BySelfField is the payload field the engine sets on an inbound event of a connector: true for a
// message the connector sent itself (its own bot, its own mailbox).
const BySelfField = "by_self"

// withBySelf declares by_self on an inbound event that does not declare it.
func withBySelf(e graph.EventSpec) graph.EventSpec {
	if _, ok := e.Payload.Get(BySelfField); ok {
		return e
	}
	e.Payload = append(e.Payload.Clone(), expr.Prop{Name: BySelfField, Field: expr.OptionalOf(expr.BoolField)})
	return e
}

// requirements are the declared kinds and the contributing connector's kind, each once.
func requirements(declared []ConnectorKind, kind ConnectorKind) []ConnectorKind {
	out := make([]ConnectorKind, 0, len(declared)+1)
	seen := map[ConnectorKind]bool{}
	for _, k := range append(append([]ConnectorKind{}, declared...), kind) {
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, k)
	}
	return out
}

func (r *registry) Node(nodeType string) (NodeType, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.nodes[nodeType]
	return e.node, ok
}

func (r *registry) ForTenant(ctx context.Context, tenantID uuid.UUID, opts ...ViewOption) (View, error) {
	const op = serrors.Op("automation.catalog.ForTenant")
	var o viewOptions
	for _, opt := range opts {
		opt(&o)
	}
	connected := map[ConnectorKind][]ConnectionRef{}
	if r.avail != nil {
		c, err := r.avail.Connected(ctx, tenantID)
		if err != nil {
			return View{}, serrors.Wrap(op, err)
		}
		for k, refs := range c {
			if len(refs) > 0 {
				connected[k] = append([]ConnectionRef(nil), refs...)
			}
		}
	}
	var withheld map[ConnectorKind]bool
	if po, ok := r.avail.(PlatformOffers); ok {
		w, err := po.PlatformWithheld(ctx, tenantID)
		if err != nil {
			return View{}, serrors.Wrap(op, err)
		}
		withheld = w
	}
	r.mu.RLock()
	defer r.mu.RUnlock()

	v := View{
		PlatformWithheld:          withheld,
		disconnectedNodes:         map[string]graph.NodeSpec{},
		disconnectedEvents:        map[string]graph.EventSpec{},
		disconnectedEventRequires: map[string][]ConnectorKind{},
		Catalog: graph.Catalog{
			Events: map[string]graph.EventSpec{}, Nodes: map[string]graph.NodeSpec{},
			Subjects: map[string]graph.SubjectSpec{}, MixedSubject: r.mixed,
		},
		Unavailable:         map[string]string{},
		UnavailableEvents:   map[string]string{},
		UnavailableNodes:    map[string]string{},
		NodeRequires:        map[string][]ConnectorKind{},
		UnavailableRequires: map[string][]ConnectorKind{},
		EventRequires:       map[string][]ConnectorKind{},
		Connections:         connected,
		TenantOnlyEvents:    map[string]bool{},
		TenantOnlyNodes:     map[string]bool{},
	}
	own := ownRefs(connected)
	reason := func(requires []ConnectorKind, permission string, from map[ConnectorKind][]ConnectionRef) string {
		if o.author != nil && !o.author.Has(permission) {
			return ReasonPermission
		}
		if len(requires) == 0 {
			return ""
		}
		for _, k := range requires {
			if len(from[k]) > 0 {
				return ""
			}
		}
		return ReasonConnectionUnavailable
	}

	for key, e := range r.events {
		var access EventAccess
		if pt, ok := e.source.(PermissionedTriggers); ok {
			access, _ = pt.Access(key)
		}
		from := connected
		if tc, ok := e.source.(TenantConnectionTriggers); ok && tc.TenantConnectionOnly(key) {
			from = own
			v.TenantOnlyEvents[key] = true
		}
		why := reason(e.requires, access.ReadPermission, from)
		if why != "" {
			v.Unavailable[key] = why
			v.UnavailableEvents[key] = why
		}
		if why == ReasonPermission {
			delete(v.TenantOnlyEvents, key)
			continue
		}
		spec := copyEvent(e.spec)
		if r.participants != nil {
			spec.Participants = r.participants(key)
		}
		if lt, ok := e.source.(LocalizedTriggers); ok && o.locale != "" {
			spec = lt.Localize(spec, o.locale)
			spec.Key = key
		}
		if o.author != nil {
			var hidden []string
			spec.Payload, hidden = project(spec.Payload, access.Sensitive, *o.author)
			dropMatches(&spec, hidden)
		}
		if len(e.requires) > 0 {
			base := spec.TriggerParams
			if base == nil && len(spec.Match) > 0 {
				p, err := graph.MatchParams(spec.Match)
				if err != nil {
					return View{}, serrors.Wrap(op, fmt.Errorf("event %s: %w", key, err))
				}
				base = p
			}
			spec.TriggerParams = withConnectionParam(base)
		}
		if why == ReasonConnectionUnavailable {
			v.disconnectedEvents[key] = spec
			v.disconnectedEventRequires[key] = slices.Clone(e.requires)
		} else {
			v.Catalog.Events[key] = spec
			if len(e.requires) > 0 {
				v.EventRequires[key] = slices.Clone(e.requires)
			}
		}
	}

	for typ, e := range r.nodes {
		perm := ""
		if pn, ok := e.node.(PermissionedNode); ok {
			perm = pn.Permission()
			if perm == "" {
				perm = "\x00" // a permissioned node without a permission is nobody's
			}
		}
		if o.author == nil {
			perm = ""
		}
		from := connected
		if tc, ok := e.node.(TenantConnectionNode); ok && tc.TenantConnectionOnly() {
			from = own
			v.TenantOnlyNodes[typ] = true
		}
		why := reason(e.requires, perm, from)
		spec := e.node.Spec()
		if why != ReasonPermission {
			if ln, ok := e.node.(LocalizedNode); ok && o.locale != "" {
				spec = ln.Localize(spec, o.locale)
			}
		}
		spec.Type = typ
		missingEvent := false
		if wait := spec.Wait; why != ReasonPermission && wait != nil && wait.Event.Value != "" {
			key := wait.Event.Value
			_, exists := r.events[key]
			switch {
			case v.UnavailableEvents[key] == ReasonPermission:
				why = ReasonPermission
			case !exists || v.UnavailableEvents[key] == ReasonConnectionUnavailable:
				why = ReasonConnectionUnavailable
				missingEvent = !exists
			}
		}
		if why != "" {
			v.Unavailable[typ] = why
			v.UnavailableNodes[typ] = why
		}
		if why == ReasonPermission || missingEvent {
			delete(v.TenantOnlyNodes, typ)
			continue
		}
		if len(e.requires) > 0 {
			spec.Params = withConnectionParam(spec.Params)
		}
		if why == ReasonConnectionUnavailable {
			v.disconnectedNodes[typ] = spec
			if len(e.requires) > 0 {
				v.UnavailableRequires[typ] = slices.Clone(e.requires)
			}
		} else {
			v.Catalog.Nodes[typ] = spec
			if len(e.requires) > 0 {
				v.NodeRequires[typ] = slices.Clone(e.requires)
			}
		}
	}

	for entity, s := range r.subjects {
		v.Catalog.Subjects[entity] = s
	}
	inferSubjects(v.Catalog.Subjects, v.Catalog.Events, v.Catalog.Nodes)
	addInferredSubject(v.Catalog.Subjects, r.mixed)

	if err := v.Catalog.Check(r.behaviors); err != nil {
		return View{}, serrors.Wrap(op, err)
	}
	v.Catalog.Revision = graph.Revision(v.Catalog, r.behaviors)
	return v, nil
}

func copyEvent(e graph.EventSpec) graph.EventSpec {
	e.Payload = e.Payload.Clone()
	e.Participants = append([]string(nil), e.Participants...)
	e.Rename = maps.Clone(e.Rename)
	if e.Match != nil {
		m := make(map[string]graph.MatchField, len(e.Match))
		for k, f := range e.Match {
			m[k] = f
		}
		e.Match = m
	}
	return e
}

// sensitivePath checks that a sensitive path names a field of the payload and that no dyn field is on
// the way: a field inside dyn cannot be removed from the schema, so the projection would not hide it.
func sensitivePath(payload expr.Fields, path string) error {
	parts := strings.Split(path, ".")
	f := expr.ObjectOf(payload)
	for i, part := range parts {
		for f.Kind == expr.Optional || f.Kind == expr.List || f.Kind == expr.Map {
			if f.Elem == nil {
				return fmt.Errorf("not a field of the payload")
			}
			f = *f.Elem
		}
		if f.Kind == expr.Dyn {
			return fmt.Errorf("%s is dyn: a field inside it cannot be hidden", strings.Join(parts[:i], "."))
		}
		next, ok := f.Prop(part)
		if !ok {
			return fmt.Errorf("not a field of the payload")
		}
		f = next
	}
	return nil
}

// dropMatches removes match fields that read a hidden payload field: matching by it would reveal it.
func dropMatches(spec *graph.EventSpec, hidden []string) {
	for name, m := range spec.Match {
		for _, h := range hidden {
			if m.Payload == h || strings.HasPrefix(m.Payload, h+".") {
				delete(spec.Match, name)
				break
			}
		}
	}
	if len(spec.Match) == 0 && spec.Match != nil {
		spec.Match = nil
	}
}

// project removes from a payload the sensitive fields the author may not read (a field needs all of
// its permissions) and returns the hidden paths.
func project(payload expr.Fields, sensitive map[string][]string, author spi.Subject) (expr.Fields, []string) {
	var hidden []string
	paths := make([]string, 0, len(sensitive))
	for p := range sensitive {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		allowed := true
		for _, perm := range sensitive[p] {
			if !author.Has(perm) {
				allowed = false
				break
			}
		}
		if !allowed {
			payload = removePath(payload, strings.Split(p, "."))
			hidden = append(hidden, p)
		}
	}
	return payload, hidden
}

// removePath removes the field at a dotted path; objects are looked into through optionals and the
// items of lists.
func removePath(fs expr.Fields, path []string) expr.Fields {
	if len(path) == 0 {
		return fs
	}
	out := make(expr.Fields, 0, len(fs))
	for _, p := range fs {
		if p.Name != path[0] {
			out = append(out, p)
			continue
		}
		if len(path) == 1 {
			continue
		}
		out = append(out, expr.Prop{Name: p.Name, Field: removeIn(p.Field, path[1:])})
	}
	return out
}

func removeIn(f expr.Field, path []string) expr.Field {
	switch f.Kind {
	case expr.Optional, expr.List, expr.Map:
		if f.Elem == nil {
			return f
		}
		e := removeIn(*f.Elem, path)
		f.Elem = &e
		return f
	case expr.Object:
		f.Props = []expr.Prop(removePath(expr.Fields(f.Props), path))
		return f
	case expr.String, expr.Int, expr.Double, expr.Bool, expr.Dyn, expr.Enum, expr.Timestamp:
		return f // no fields inside
	}
	return f
}
