package notifygraphs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/notification"
	"github.com/iota-uz/iota-sdk/modules/core/notifications"
	"github.com/iota-uz/iota-sdk/pkg/automation/builtin/notify"
	"github.com/iota-uz/iota-sdk/pkg/automation/engine"
	"github.com/iota-uz/iota-sdk/pkg/automation/graph"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/events"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/spi"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

var pgxNoRows = pgx.ErrNoRows

// MigrationStatus is what Migrate did for a tenant.
type MigrationStatus string

const (
	// StatusMigrated: the graphs and the cutover were written.
	StatusMigrated MigrationStatus = "migrated"
	// StatusAlreadyMigrated: the tenant has a cutover; nothing was written.
	StatusAlreadyMigrated MigrationStatus = "already_migrated"
	// StatusRolledBack: the tenant has graphs of an earlier migration but no cutover (Rollback): it stays on
	// rule routing until a person enables its graphs and runs the migration with Force.
	StatusRolledBack MigrationStatus = "rolled_back"
)

// MigrationResult reports a tenant's migration.
type MigrationResult struct {
	TenantID   uuid.UUID
	Status     MigrationStatus
	CutoverSeq int64
	// Graphs are the graphs created, one per module.
	Graphs []uuid.UUID
	// Enabled are those of them that were enabled.
	Enabled []uuid.UUID
	// Owner is the user the graphs run as (0: nobody could own them; they wait in «Needs attention»).
	Owner int64
}

// MigrateOptions adjusts Migrate.
type MigrateOptions struct {
	// Force migrates a tenant that was rolled back: new graphs are created from the rules as they are now.
	Force bool
}

// rule is a migrated rule: its definition and effective rule.
type rule struct {
	def  notifications.Definition
	rule notifications.Rule
}

// graphNames are the names of a migrated graph, by language: «Notifications: <module>».
var graphNames = map[string]string{
	"en": "Notifications: %s", "ru": "Уведомления: %s", "uz": "Bildirishnomalar: %s", "uz-Cyrl": "Билдиришномалар: %s",
}

// MigrateAll migrates every tenant (Migrate); a tenant that fails is logged and the others go on.
func (s *Service) MigrateAll(ctx context.Context) ([]MigrationResult, error) {
	rows, err := s.cfg.DB.Query(ctx, `SELECT id FROM tenants ORDER BY id`)
	if err != nil {
		return nil, serrors.Wrap("notifygraphs.MigrateAll", err)
	}
	tenants, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, serrors.Wrap("notifygraphs.MigrateAll", err)
	}
	var out []MigrationResult
	var failed []error
	for _, t := range tenants {
		res, err := s.Migrate(ctx, t, MigrateOptions{})
		if err != nil {
			s.cfg.Logger.Error("notifygraphs: the notification rules of a tenant were not migrated", "tenant", t, "error", err)
			failed = append(failed, fmt.Errorf("tenant %s: %w", t, err))
			continue
		}
		if res.Status == StatusMigrated {
			s.cfg.Logger.Info("notifygraphs: notification rules migrated to graphs", "tenant", t, "graphs", len(res.Graphs), "enabled", len(res.Enabled), "cutover_seq", res.CutoverSeq)
		}
		out = append(out, res)
	}
	return out, errors.Join(failed...)
}

// Migrate moves a tenant's notification rules of events with a native event into notification graphs, in
// one transaction: one graph per module of the events' definitions, each rule a trigger of its event; rules
// with equal recipients, channels and level share a delivery node; a disabled rule is a trigger that leads
// to the end node only. The tenant's cutover is the outbox position of the transaction: the outbox bridge
// delivers the rows up to it by the rules, the graphs' triggers start after it. A graph with an enabled rule
// is enabled with the owner: the active user of the tenant who manages notification rules with the lowest
// id; without one the graphs stay disabled and wait in «Needs attention».
//
// A tenant with a cutover is skipped; so is one that was rolled back, unless opts.Force. The rules are never
// changed: they are the source of a rollback.
func (s *Service) Migrate(ctx context.Context, tenantID uuid.UUID, opts MigrateOptions) (MigrationResult, error) {
	const op serrors.Op = "notifygraphs.Migrate"
	if s.cfg.Migrations == nil {
		return MigrationResult{}, serrors.New(serrors.FailedPrecondition, "the engine's migration path is not configured").WithOp(op)
	}
	res := MigrationResult{TenantID: tenantID}
	err := pgx.BeginFunc(ctx, s.cfg.DB, func(tx pgx.Tx) error {
		tctx := composables.WithTx(composables.WithTenantID(composables.WithPool(ctx, s.cfg.DB), tenantID), tx)
		// The cutover lock first: the outbox position read below is then at or above every row the bridge
		// delivered by the rules in a transaction still open.
		if err := s.cfg.Cutovers.Lock(tctx, tenantID); err != nil {
			return err
		}
		if c, found, err := s.cfg.Cutovers.Get(tctx, tenantID); err != nil {
			return err
		} else if found {
			res.Status, res.CutoverSeq = StatusAlreadyMigrated, c.Seq
			return nil
		}
		if !opts.Force {
			var earlier bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM automation.automations WHERE tenant_id = $1 AND created_origin = 'migration' AND scope = $2)`,
				tenantID, notify.ScopeName).Scan(&earlier); err != nil {
				return err
			}
			if earlier {
				res.Status = StatusRolledBack
				return nil
			}
		}
		seq, err := events.Watermark(ctx, tx)
		if err != nil {
			return err
		}
		owner, subject, language, err := s.owner(ctx, tx, tenantID)
		if err != nil {
			return err
		}
		res.Owner = owner
		rules, err := s.rules(tctx)
		if err != nil {
			return err
		}
		actor := engine.Actor{TenantID: tenantID, UserID: owner, Origin: engine.OriginMigration, Subject: subject}
		for _, module := range modulesOf(rules) {
			g, layout, delivers := migratedGraph(fmt.Sprintf(nameIn(language), module), rulesOf(rules, module))
			raw, err := json.Marshal(g)
			if err != nil {
				return err
			}
			am, err := s.cfg.Migrations.Create(ctx, tx, actor, engine.CreateInput{Graph: raw, Layout: layout, Note: "Migrated from the notification rules"})
			if err != nil {
				return fmt.Errorf("module %s: %w", module, err)
			}
			res.Graphs = append(res.Graphs, am.ID)
			if !delivers || owner == 0 {
				continue
			}
			// The enable runs in a savepoint: an owner who may not read an event leaves the graph disabled, in
			// «Needs attention», and the others still migrate.
			sp, err := tx.Begin(ctx)
			if err != nil {
				return err
			}
			if err := s.cfg.Migrations.Enable(ctx, sp, actor, am.ID, 1, seq); err != nil {
				if rbErr := sp.Rollback(ctx); rbErr != nil {
					return rbErr
				}
				if !errors.Is(err, engine.ErrForbidden) {
					var verr *engine.ValidationError
					if !errors.As(err, &verr) {
						return fmt.Errorf("module %s: %w", module, err)
					}
				}
				s.cfg.Logger.Warn("notifygraphs: a migrated graph stays disabled", "tenant", tenantID, "module", module, "error", err)
				continue
			}
			if err := sp.Commit(ctx); err != nil {
				return err
			}
			res.Enabled = append(res.Enabled, am.ID)
		}
		if _, err := s.cfg.Cutovers.Create(tctx, notifications.Cutover{TenantID: tenantID, Seq: seq}); err != nil {
			return err
		}
		res.Status, res.CutoverSeq = StatusMigrated, seq
		return nil
	})
	if err != nil {
		return MigrationResult{}, serrors.Wrap(op, err)
	}
	return res, nil
}

// Rollback returns a tenant to rule routing: its cutover is deleted and the graphs the migration created are
// disabled, in one transaction. The rules were never changed, so every outbox row after it is delivered by
// them again. It reports whether the tenant had a cutover.
func (s *Service) Rollback(ctx context.Context, tenantID uuid.UUID) (bool, error) {
	const op serrors.Op = "notifygraphs.Rollback"
	var deleted bool
	err := pgx.BeginFunc(ctx, s.cfg.DB, func(tx pgx.Tx) error {
		tctx := composables.WithTx(composables.WithTenantID(ctx, tenantID), tx)
		if err := s.cfg.Cutovers.Lock(tctx, tenantID); err != nil {
			return err
		}
		var err error
		if deleted, err = s.cfg.Cutovers.Delete(tctx, tenantID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id FROM automation.automations WHERE tenant_id = $1 AND created_origin = 'migration' AND scope = $2 AND deleted_at IS NULL AND enabled_version IS NOT NULL ORDER BY id`,
			tenantID, notify.ScopeName)
		if err != nil {
			return err
		}
		graphs, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		for _, id := range graphs {
			if err := s.cfg.Migrations.Disable(ctx, tx, tenantID, id); err != nil {
				return err
			}
		}
		return nil
	})
	return deleted, serrors.Wrap(op, err)
}

func nameIn(language string) string {
	if n, ok := graphNames[language]; ok {
		return n
	}
	return graphNames["ru"]
}

// owner is the active user of the tenant who manages notification rules with the lowest id, with their
// rights and language; 0 when there is none.
func (s *Service) owner(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) (int64, spi.Subject, string, error) {
	rows, err := tx.Query(ctx, `
		SELECT u.id, u.ui_language FROM users u
		WHERE u.tenant_id = $1 AND u.type = 'user' AND NOT u.is_blocked AND u.status = 'active'
		  AND EXISTS (SELECT 1 FROM permissions p WHERE p.name = $2 AND (
		    EXISTS (SELECT 1 FROM user_permissions up WHERE up.user_id = u.id AND up.permission_id = p.id)
		    OR EXISTS (SELECT 1 FROM user_roles ur JOIN role_permissions rp ON rp.role_id = ur.role_id WHERE ur.user_id = u.id AND rp.permission_id = p.id)
		    OR EXISTS (SELECT 1 FROM group_users gu JOIN group_roles gr ON gr.group_id = gu.group_id JOIN role_permissions rp ON rp.role_id = gr.role_id
		               WHERE gu.user_id = u.id AND rp.permission_id = p.id)))
		ORDER BY u.id LIMIT 20`, tenant, s.cfg.ManagePermission)
	if err != nil {
		return 0, spi.Subject{}, "", err
	}
	type candidate struct {
		id       int64
		language string
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (candidate, error) {
		var c candidate
		return c, r.Scan(&c.id, &c.language)
	})
	if err != nil {
		return 0, spi.Subject{}, "", err
	}
	for _, c := range list {
		if s.cfg.Subjects == nil {
			return c.id, spi.Subject{TenantID: tenant, UserID: c.id, Kind: spi.SubjectOwner, Permissions: []string{s.cfg.ManagePermission}}, c.language, nil
		}
		sub, err := s.cfg.Subjects.LoadSubject(ctx, tenant, c.id, spi.SubjectOwner)
		if err != nil || !sub.Has(s.cfg.ManagePermission) {
			continue
		}
		return c.id, sub, c.language, nil
	}
	return 0, spi.Subject{TenantID: tenant}, "", nil
}

// rules are the tenant's rules of events with a native event that deliver or are configured: an event that
// was never configured and has no default recipients delivers nothing and migrates to nothing.
func (s *Service) rules(ctx context.Context) ([]rule, error) {
	var out []rule
	for _, d := range s.cfg.Definitions.Definitions() {
		if !listed(d) {
			continue
		}
		// An event no graph can start on stays on rule routing: the bridge keeps delivering it.
		if native, err := s.isNative(ctx, d); err != nil {
			return nil, err
		} else if !native {
			continue
		}
		r, err := s.cfg.Rules.Rule(ctx, d.Key)
		if err != nil {
			return nil, err
		}
		if !r.Configured && !r.Enabled {
			continue
		}
		out = append(out, rule{def: d, rule: r})
	}
	return out, nil
}

func modulesOf(rules []rule) []string {
	var out []string
	for _, r := range rules {
		m := r.def.Module
		if m == "" {
			m = "other"
		}
		if !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	sort.Strings(out)
	return out
}

func rulesOf(rules []rule, module string) []rule {
	var out []rule
	for _, r := range rules {
		m := r.def.Module
		if m == "" {
			m = "other"
		}
		if m == module {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].def.Key < out[j].def.Key })
	return out
}

// paramsOf are the delivery params of a rule: its recipients, channels (empty: in-app) and level.
func paramsOf(r notifications.Rule) notify.DeliverRuleParams {
	p := notify.DeliverRuleParams{UserIDs: r.UserIDs, GroupIDs: r.GroupIDs, RoleIDs: r.RoleIDs, RecipientKeys: r.RecipientKeys, Channels: r.EffectiveChannels()}
	if r.Level != "" {
		l := notification.Level(r.Level)
		p.Level = &l
	}
	return p
}

// migratedGraph is the graph of a module's rules. Enabled rules with equal params (recipients, recipient
// keys, channels and level) lead to one delivery node: a recipient key is declared by the event of every
// rule that names it (the rules API checked it), so the keys hold for every trigger of the node. A disabled
// rule leads to the end node only. delivers is true when some rule is enabled.
func migratedGraph(name string, rules []rule) (graph.Graph, graph.Layout, bool) {
	g := graph.Graph{Name: name, RunAs: graph.RunAsOwner, Description: "Migrated from the notification rules."}
	layout := graph.Layout{}
	taken := map[string]bool{"done": true}
	type group struct {
		id     string
		params map[string]any
		key    string
	}
	var groups []*group
	byKey := map[string]*group{}
	delivers := false
	for i, r := range rules {
		id := triggerID(r.def.Key, taken)
		g.Triggers = append(g.Triggers, graph.Trigger{ID: id, Event: r.def.Key})
		layout[id] = graph.XY{X: 0, Y: float64(i * 120)}
		p := paramsOf(r.rule)
		if !r.rule.Enabled || p.Empty() {
			g.Edges = append(g.Edges, graph.Edge{From: graph.EdgeFrom{Node: id, Outcome: graph.TriggerOutcome}, To: "done"})
			continue
		}
		delivers = true
		params := p.Params()
		raw, _ := json.Marshal(params) //nolint:errchkjson // a map of strings, numbers and lists
		key := string(raw)
		gr, ok := byKey[key]
		if !ok {
			gr = &group{id: nodeID(len(groups), taken), params: params, key: key}
			byKey[key] = gr
			groups = append(groups, gr)
		}
		g.Edges = append(g.Edges, graph.Edge{From: graph.EdgeFrom{Node: id, Outcome: graph.TriggerOutcome}, To: gr.id})
	}
	for i, gr := range groups {
		g.Nodes = append(g.Nodes, graph.Node{ID: gr.id, Type: notify.NodeDeliverRule, Params: gr.params})
		g.Edges = append(g.Edges, deliverEdges(gr.id, "done")...)
		layout[gr.id] = graph.XY{X: 380, Y: float64(i * 160)}
	}
	g.Nodes = append(g.Nodes, graph.Node{ID: "done", Type: "end", Params: map[string]any{}})
	layout["done"] = graph.XY{X: 760, Y: float64(max(len(rules)-1, 0)*120) / 2}
	return g, layout, delivers
}

func nodeID(i int, taken map[string]bool) string {
	id := "deliver"
	if i > 0 {
		id = fmt.Sprintf("deliver_%d", i+1)
	}
	for n := i + 2; taken[id]; n++ {
		id = fmt.Sprintf("deliver_%d", n)
	}
	taken[id] = true
	return strings.ToLower(id)
}
