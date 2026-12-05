package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/iota-uz/iota-sdk/pkg/automation/graph"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/events"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

// OriginMigration is the origin of a graph a data migration creates, saves and enables (Runtime.Migrations):
// never an origin of a session, an agent or the API, whose actors the Service refuses with it.
const OriginMigration Origin = "migration"

// AuthorScope lets the holders of another permission author, enable and read a kind of graph without
// Automations.Author, Enable or Read: for example the graphs of notifications, which an administrator of
// notifications manages (#1351). Admits judges the content of a version, so a graph belongs to the scope
// only while every version saved under it is one the scope admits: the check is the server's, on the version
// being saved or enabled, never the editor's.
type AuthorScope struct {
	// Name is stored with a graph whose latest version the scope admits (Automation.Scope); it matches
	// the id pattern of graphs.
	Name string
	// Permission authors, enables and disables the scope's graphs.
	Permission string
	// ReadPermission reads them; empty: Permission.
	ReadPermission string
	// Admits reports whether a version belongs to the scope.
	Admits func(g graph.Graph) bool
	// Refusal says why a version does not belong to the scope (S5: the node that leaves it), in words an
	// author acts on; nil or "": a generic reason.
	Refusal func(g graph.Graph) string
	// KeepsOwner: a graph of the scope runs as the owner who set it up. Enabling a version the scope admits
	// keeps the graph's owner, who must still hold Permission (or Automations.Enable) and read the triggers'
	// events; only EnableInput.TakeOwnership makes the enabler the owner. A graph without an owner gets the
	// enabler, as any graph does.
	KeepsOwner bool
	// Limits bound a version the scope admits instead of graph.DefaultLimits (at most graph.HardLimits);
	// nil: the default.
	Limits *graph.SizeLimits
}

func (sc AuthorScope) readPermission() string {
	if sc.ReadPermission != "" {
		return sc.ReadPermission
	}
	return sc.Permission
}

// ScopeError refuses a version that a scoped author may not save or enable: it leaves the scope whose
// permission the author holds instead of Automations.Author (or Enable). It is ErrForbidden.
type ScopeError struct {
	Scope  string
	Reason string
}

func (e *ScopeError) Error() string { return "automation engine: " + e.Message() }

// Message is the reason in an author's words.
func (e *ScopeError) Message() string {
	if e.Reason == "" {
		return fmt.Sprintf("the graph is not a %s graph: saving it needs %s", e.Scope, PermAuthor)
	}
	return e.Reason
}

// Unwrap makes a ScopeError ErrForbidden.
func (e *ScopeError) Unwrap() error { return ErrForbidden }

// scope is the scope named name; ok is false for "" and an unknown name.
func (r *Runtime) scope(name string) (AuthorScope, bool) {
	if name == "" {
		return AuthorScope{}, false
	}
	for _, sc := range r.cfg.Scopes {
		if sc.Name == name {
			return sc, true
		}
	}
	return AuthorScope{}, false
}

// scopeOf is the name of the first scope that admits g; "" when none does.
func (r *Runtime) scopeOf(g graph.Graph) string {
	for _, sc := range r.cfg.Scopes {
		if sc.Admits != nil && sc.Admits(g) {
			return sc.Name
		}
	}
	return ""
}

// scopesOf are the names of the scopes a reads (read) or authors (!read) through.
func (r *Runtime) scopesOf(a Actor, read bool) []string {
	var out []string
	for _, sc := range r.cfg.Scopes {
		p := sc.Permission
		if read {
			p = sc.readPermission()
		}
		if a.Subject.Has(p) || (read && a.Subject.Has(sc.Permission)) {
			out = append(out, sc.Name)
		}
	}
	return out
}

// authorizeNew admits the creator of a graph: an actor that holds base, else one that holds the permission
// of a scope that admits g. A scoped actor whose graph leaves the scope gets a *ScopeError with the reason.
func (s *service) authorizeNew(a Actor, base string, g *graph.Graph) error {
	return s.authorizeIn(a, base, s.r.cfg.Scopes, g)
}

// authorizeScoped admits an actor on an existing graph whose stored scope is stored: one that holds base,
// else one that holds the permission of that scope when g, if given, is a version it admits. A graph of no
// scope ("") is only base's: a scoped actor never reaches it, not even to replace it with a scoped version.
func (s *service) authorizeScoped(a Actor, base string, stored string, g *graph.Graph) error {
	if err := s.authorize(a); err != nil {
		return err
	}
	if a.Subject.Has(base) {
		return nil
	}
	sc, ok := s.r.scope(stored)
	if !ok {
		return fmt.Errorf("%w: %s is required", ErrForbidden, base)
	}
	return s.authorizeIn(a, base, []AuthorScope{sc}, g)
}

// authorizeIn admits an actor that holds base, else one that holds the permission of one of candidates when
// g, if given, is a version it admits.
func (s *service) authorizeIn(a Actor, base string, candidates []AuthorScope, g *graph.Graph) error {
	if err := s.authorize(a); err != nil {
		return err
	}
	if a.Subject.Has(base) {
		return nil
	}
	var refused *ScopeError
	for _, sc := range candidates {
		if !a.Subject.Has(sc.Permission) {
			continue
		}
		if g == nil || (sc.Admits != nil && sc.Admits(*g)) {
			return nil
		}
		reason := ""
		if sc.Refusal != nil {
			reason = sc.Refusal(*g)
		}
		refused = &ScopeError{Scope: sc.Name, Reason: reason}
	}
	if refused != nil {
		return refused
	}
	return fmt.Errorf("%w: %s is required", ErrForbidden, base)
}

// enabledScope is the scope of the version a graph runs: the stored scope follows the latest version, and a
// draft of another scope saved over a running graph must not change who may stop it. A graph that is not
// enabled answers its stored scope.
func (r *Runtime) enabledScope(ctx context.Context, q querier, tenant uuid.UUID, am automationRow) (string, error) {
	if am.EnabledVersion == nil || *am.EnabledVersion == am.LatestVersion {
		return am.Scope, nil
	}
	v, err := loadVersion(ctx, q, tenant, am.ID, *am.EnabledVersion)
	if err != nil {
		return "", err
	}
	g, errs := graph.Decode(v.Graph)
	if len(errs) > 0 {
		return "", nil
	}
	return r.scopeOf(g), nil
}

// mayEnable reports whether a enables g in the graph's stored scope (Automations.Enable or the scope's
// permission for a version it admits).
func (s *service) mayEnable(a Actor, stored string, g graph.Graph) bool {
	return s.authorizeScoped(a, PermEnable, stored, &g) == nil
}

// authorizeRead admits an actor that holds Automations.Read or Author, else one that reads the graph's
// stored scope.
func (s *service) authorizeRead(a Actor, stored string) error {
	if err := s.authorize(a); err != nil {
		return err
	}
	if a.Subject.Has(PermRead) || a.Subject.Has(PermAuthor) {
		return nil
	}
	if stored != "" && slices.Contains(s.r.scopesOf(a, true), stored) {
		return nil
	}
	return ErrForbidden
}

// decodeForAuth decodes a graph to judge its scope before it is validated; a graph that does not decode is
// judged by validation afterwards (nil).
func decodeForAuth(raw json.RawMessage) *graph.Graph {
	g, errs := graph.Decode(raw)
	if len(errs) > 0 {
		return nil
	}
	return &g
}

// Migrations is how a data migration creates and enables graphs on its own authority (#1351: the
// notification rules a person already enabled become graphs that run without a second decision). The
// actor's Origin must be OriginMigration; only graphs a migration created, which an AuthorScope admits, are
// enabled this way. It is not part of Service: no session, agent or API reaches it.
type Migrations interface {
	// Create saves a graph and its first version in tx. The graph must be admitted by a scope. It is
	// validated against the system catalog (an owner's permissions are judged when it is enabled); a.UserID
	// may be 0 when nobody will own it.
	Create(ctx context.Context, tx pgx.Tx, a Actor, in CreateInput) (Automation, error)
	// Enable pins version as the enabled one in tx, with a.UserID as its owner, and starts its triggers
	// after afterSeq (an outbox position): the events up to it are another path's.
	Enable(ctx context.Context, tx pgx.Tx, a Actor, id uuid.UUID, version int, afterSeq int64) error
	// Disable stops a graph a migration created, in tx: no trigger starts it any more. Runs it already started
	// (on events another path no longer delivers) finish.
	Disable(ctx context.Context, tx pgx.Tx, tenantID, id uuid.UUID) error
}

// EnableHook runs in the transaction of every enable of a graph's version, before its triggers are written,
// with the graph's row locked; its error refuses the enable. A product uses it to keep its own state
// consistent with an enable (the notification rule migration completes when a person enables one of its
// graphs; an event handed from the rules to the graphs starts where the trigger does). A non-nil afterSeq is
// the outbox position the version's new triggers start after, unless the enable names its own (a migration's
// cutover); the hook reads it in tx, so it is the position the hook records. A context passed to
// Migrations.Enable by the hook carries InHook, so the hook does not run again for it.
type EnableHook func(ctx context.Context, tx pgx.Tx, a Actor, id uuid.UUID, version int) (afterSeq *int64, err error)

type inHookKey struct{}

// InHook reports whether ctx is an enable the EnableHook itself started.
func InHook(ctx context.Context) bool { v, _ := ctx.Value(inHookKey{}).(bool); return v }

// WithInHook marks ctx as an enable the EnableHook started.
func WithInHook(ctx context.Context) context.Context {
	return context.WithValue(ctx, inHookKey{}, true)
}

// Migrations is the migration path of graphs; see Migrations.
func (r *Runtime) Migrations() Migrations { return migrations{r} }

type migrations struct{ r *Runtime }

var errNotMigration = fmt.Errorf("%w: only a migration actor may use the migration path", ErrForbidden)

func (m migrations) Create(ctx context.Context, tx pgx.Tx, a Actor, in CreateInput) (Automation, error) {
	if a.Origin != OriginMigration || a.TenantID == uuid.Nil || a.UserID < 0 {
		return Automation{}, errNotMigration
	}
	if errs := graph.ValidateLayout(in.Layout); len(errs) > 0 {
		return Automation{}, &ValidationError{Errors: errs}
	}
	ctx = WithTx(ctx, tx)
	v, err := m.r.validate(ctx, a, in.Graph, fillParams, systemView)
	if err != nil {
		return Automation{}, err
	}
	scope := m.r.scopeOf(v.g)
	if scope == "" {
		return Automation{}, fmt.Errorf("%w: a migration creates only graphs of an author scope", ErrForbidden)
	}
	layout, err := layoutJSON(graph.LayoutOf(v.g, in.Layout))
	if err != nil {
		return Automation{}, err
	}
	id := uuid.New()
	if _, err := tx.Exec(ctx, `
		INSERT INTO automation.automations (tenant_id, id, name, latest_version, layout, created_by, created_origin, scope)
		VALUES ($1, $2, $3, 1, $4, $5, $6, $7)`, a.TenantID, id, v.g.Name, layout, a.UserID, string(OriginMigration), scope); err != nil {
		return Automation{}, serrors.FromDB(opService, err)
	}
	if err := insertVersion(ctx, tx, a, id, 1, v, codeDigest(m.r.codeNodes(v.g)), in.Note); err != nil {
		return Automation{}, err
	}
	am, err := loadAutomation(ctx, tx, a.TenantID, id, false)
	return am.Automation, err
}

func (m migrations) Enable(ctx context.Context, tx pgx.Tx, a Actor, id uuid.UUID, version int, afterSeq int64) error {
	if a.Origin != OriginMigration || a.TenantID == uuid.Nil || a.UserID <= 0 {
		return errNotMigration
	}
	ctx = WithTx(ctx, tx)
	am, err := loadAutomation(ctx, tx, a.TenantID, id, true)
	if err != nil {
		return err
	}
	if am.CreatedOrigin != OriginMigration || am.Scope == "" {
		return fmt.Errorf("%w: the migration path enables only the scoped graphs a migration created", ErrForbidden)
	}
	v, err := loadVersion(ctx, tx, a.TenantID, id, version)
	if err != nil {
		return err
	}
	// The owner's catalog: a run as the owner reads what the owner may read.
	checked, err := m.r.validate(ctx, a, v.Graph, storedParams)
	if err != nil {
		return err
	}
	if m.r.scopeOf(checked.g) != am.Scope {
		return fmt.Errorf("%w: the version left the graph's scope", ErrForbidden)
	}
	if !triggersReadable(checked.view, checked.g) {
		return fmt.Errorf("%w: the triggers' events need a permission the owner does not have", ErrForbidden)
	}
	err = m.r.enableTx(ctx, tx, a, id, version, checked, &afterSeq)
	if errors.Is(err, errConnectionGone) {
		return fmt.Errorf("%w: the connections the version uses changed meanwhile", ErrInvalidInput)
	}
	return err
}

func (m migrations) Disable(ctx context.Context, tx pgx.Tx, tenantID, id uuid.UUID) error {
	am, err := loadAutomation(ctx, tx, tenantID, id, true)
	if err != nil {
		return err
	}
	if am.CreatedOrigin != OriginMigration {
		return fmt.Errorf("%w: the migration path disables only the graphs a migration created", ErrForbidden)
	}
	if _, err := tx.Exec(ctx, `UPDATE automation.automations SET enabled_version = NULL, updated_at = now() WHERE tenant_id = $1 AND id = $2`, tenantID, id); err != nil {
		return serrors.FromDB(opService, err)
	}
	_, err = tx.Exec(ctx, `DELETE FROM automation.triggers WHERE tenant_id = $1 AND automation_id = $2`, tenantID, id)
	return serrors.FromDB(opService, err)
}

// watermarkOr is afterSeq when given, else the outbox watermark in tx.
func watermarkOr(ctx context.Context, tx pgx.Tx, afterSeq *int64) (int64, error) {
	if afterSeq != nil {
		return *afterSeq, nil
	}
	return events.Watermark(ctx, tx)
}
