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

	"github.com/iota-uz/iota-sdk/modules/core/notifications"
	"github.com/iota-uz/iota-sdk/pkg/automation/builtin/notify"
	"github.com/iota-uz/iota-sdk/pkg/automation/engine"
	"github.com/iota-uz/iota-sdk/pkg/automation/graph"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/events"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/spi"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

var errNoRows = pgx.ErrNoRows

// MigrationStatus is where Migrate left a tenant.
type MigrationStatus string

const (
	// StatusMigrated: the graphs are enabled and the cutover is written now.
	StatusMigrated MigrationStatus = "migrated"
	// StatusPending: the graphs exist but cannot all be enabled (nobody who manages notification rules may
	// own them): the rules keep delivering, and the graphs wait in «Needs attention» until a person enables
	// one of them (which completes the migration) or a later run finds an owner.
	StatusPending MigrationStatus = "pending"
	// StatusAlreadyMigrated: the tenant has a cutover; nothing was written.
	StatusAlreadyMigrated MigrationStatus = "already_migrated"
	// StatusRolledBack: the tenant was rolled back (Rollback): it stays on rule routing until Migrate runs with
	// Force.
	StatusRolledBack MigrationStatus = "rolled_back"
)

// States of automation.notification_migrations.
const (
	statePending    = "pending"
	stateMigrated   = "migrated"
	stateRolledBack = "rolled_back"
)

// MigrationResult reports a tenant's migration.
type MigrationResult struct {
	TenantID   uuid.UUID
	Status     MigrationStatus
	CutoverSeq int64
	// Graphs are the migrated graphs that deliver: created now or by an earlier pending run.
	Graphs []uuid.UUID
	// Created are the graphs this run created, one per module (those that deliver nothing included).
	Created []uuid.UUID
	// Owner is the user the graphs run as (0: nobody could own them).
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

// MigrateAll migrates every tenant that has not completed or been rolled back (Migrate); a tenant that fails
// is logged and the others go on.
func (s *Service) MigrateAll(ctx context.Context) ([]MigrationResult, error) {
	rows, err := s.cfg.DB.Query(ctx, `
		SELECT t.id FROM tenants t
		WHERE NOT EXISTS (SELECT 1 FROM core.notification_cutovers c WHERE c.tenant_id = t.id)
		  AND NOT EXISTS (SELECT 1 FROM automation.notification_migrations m WHERE m.tenant_id = t.id AND m.state = 'rolled_back')
		ORDER BY t.id`)
	if err != nil {
		return nil, serrors.Wrap("notifygraphs.MigrateAll", err)
	}
	tenants, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, serrors.Wrap("notifygraphs.MigrateAll", err)
	}
	out := make([]MigrationResult, 0, len(tenants))
	var failed []error
	for _, t := range tenants {
		res, err := s.Migrate(ctx, t, MigrateOptions{})
		if err != nil {
			s.cfg.Logger.Error("notifygraphs: the notification rules of a tenant were not migrated", "tenant", t, "error", err)
			failed = append(failed, fmt.Errorf("tenant %s: %w", t, err))
			continue
		}
		switch res.Status {
		case StatusMigrated:
			s.cfg.Logger.Info("notifygraphs: notification rules migrated to graphs", "tenant", t, "graphs", len(res.Graphs), "cutover_seq", res.CutoverSeq)
		case StatusPending:
			s.cfg.Logger.Warn("notifygraphs: notification graphs wait for an owner; the rules keep delivering", "tenant", t, "graphs", len(res.Graphs))
		case StatusAlreadyMigrated, StatusRolledBack:
		}
		out = append(out, res)
	}
	return out, errors.Join(failed...)
}

// migrationState is a tenant's row of automation.notification_migrations ("" state: none).
func migrationState(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) (string, []uuid.UUID, error) {
	var state string
	var graphs []uuid.UUID
	err := tx.QueryRow(ctx, `SELECT state, graphs FROM automation.notification_migrations WHERE tenant_id = $1 FOR UPDATE`, tenant).Scan(&state, &graphs)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, nil
	}
	return state, graphs, err
}

func setMigrationState(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, state string, graphs []uuid.UUID) error {
	if graphs == nil {
		graphs = []uuid.UUID{}
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO automation.notification_migrations (tenant_id, state, graphs) VALUES ($1, $2, $3)
		ON CONFLICT (tenant_id) DO UPDATE SET state = EXCLUDED.state, graphs = EXCLUDED.graphs, updated_at = now()`, tenant, state, graphs)
	return err
}

// Migrate moves a tenant's notification rules of events graphs deliver into notification graphs: one graph per
// module of the events' definitions, each rule a trigger of its event; rules with equal recipients, channels
// and level share a delivery node; a disabled rule is a trigger that leads to the end node only. The graphs
// that deliver are then enabled together, with the owner (the active user of the tenant who manages
// notification rules with the lowest id), and the tenant's cutover is written at the outbox position of the
// transaction: the bridge delivers the rows up to it by the rules, the graphs' triggers start after it. When
// they cannot all be enabled the migration stays pending: nothing is enabled and no cutover is written, so the
// rules keep delivering, and the graphs wait in «Needs attention» (a person enabling one completes it).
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
		// The cutover lock first: the outbox position read when the cutover is written is then at or above
		// every row the bridge delivered by the rules in a transaction still open.
		if err := s.cfg.Cutovers.Lock(tctx, tenantID); err != nil {
			return err
		}
		if c, found, err := s.cfg.Cutovers.Get(tctx, tenantID); err != nil {
			return err
		} else if found {
			res.Status, res.CutoverSeq = StatusAlreadyMigrated, c.Seq
			return nil
		}
		state, graphs, err := migrationState(ctx, tx, tenantID)
		if err != nil {
			return err
		}
		if state == stateRolledBack && !opts.Force {
			res.Status = StatusRolledBack
			return nil
		}
		owner, subject, language, err := s.owner(ctx, tx, tenantID)
		if err != nil {
			return err
		}
		res.Owner = owner
		if state != statePending || opts.Force {
			rules, err := s.rules(tctx)
			if err != nil {
				return err
			}
			creator := engine.Actor{TenantID: tenantID, UserID: owner, Origin: engine.OriginMigration, Subject: subject}
			graphs = nil
			for _, module := range modulesOf(rules) {
				g, layout, delivers := migratedGraph(fmt.Sprintf(nameIn(language), module), rulesOf(rules, module))
				raw, err := json.Marshal(g)
				if err != nil {
					return err
				}
				am, err := s.cfg.Migrations.Create(ctx, tx, creator, engine.CreateInput{Graph: raw, Layout: layout, Note: "Migrated from the notification rules"})
				if err != nil {
					return fmt.Errorf("module %s: %w", module, err)
				}
				res.Created = append(res.Created, am.ID)
				if delivers {
					graphs = append(graphs, am.ID)
				}
			}
		}
		res.Graphs = graphs
		if err := setMigrationState(ctx, tx, tenantID, statePending, graphs); err != nil {
			return err
		}
		if owner == 0 && len(graphs) > 0 {
			res.Status = StatusPending
			return nil
		}
		actor := engine.Actor{TenantID: tenantID, UserID: owner, Origin: engine.OriginMigration, Subject: subject}
		done, seq, err := s.complete(tctx, tx, actor, graphs)
		if err != nil {
			return err
		}
		res.CutoverSeq = seq
		res.Status = StatusPending
		if done {
			res.Status = StatusMigrated
		}
		return nil
	})
	if err != nil {
		return MigrationResult{}, serrors.Wrap(op, err)
	}
	return res, nil
}

// complete enables the pending migration's graphs with the actor as their owner and writes the cutover, in tx,
// whose context holds the tenant's cutover lock. All or nothing: when one graph cannot be enabled (its owner
// may not read one of its events) none is, and the migration stays pending. done reports whether it completed.
func (s *Service) complete(ctx context.Context, tx pgx.Tx, owner engine.Actor, graphs []uuid.UUID) (bool, int64, error) {
	seq, err := events.Watermark(ctx, tx)
	if err != nil {
		return false, 0, err
	}
	if len(graphs) > 0 {
		sp, err := tx.Begin(ctx)
		if err != nil {
			return false, 0, err
		}
		hookCtx := engine.WithInHook(ctx)
		for _, id := range graphs {
			var version int
			var deleted bool
			if err := sp.QueryRow(ctx, `SELECT latest_version, deleted_at IS NOT NULL FROM automation.automations WHERE tenant_id = $1 AND id = $2`, owner.TenantID, id).Scan(&version, &deleted); err != nil {
				_ = sp.Rollback(ctx)
				return false, 0, err
			}
			if deleted {
				continue
			}
			if err := s.cfg.Migrations.Enable(hookCtx, sp, owner, id, version, seq); err != nil {
				if rbErr := sp.Rollback(ctx); rbErr != nil {
					return false, 0, rbErr
				}
				var verr *engine.ValidationError
				if errors.Is(err, engine.ErrForbidden) || errors.As(err, &verr) || errors.Is(err, engine.ErrInvalidInput) {
					s.cfg.Logger.Warn("notifygraphs: the migration stays pending: a graph cannot be enabled", "tenant", owner.TenantID, "graph", id, "error", err)
					return false, 0, nil
				}
				return false, 0, err
			}
		}
		if err := sp.Commit(ctx); err != nil {
			return false, 0, err
		}
	}
	if _, err := s.cfg.Cutovers.Create(ctx, notifications.Cutover{TenantID: owner.TenantID, Seq: seq}); err != nil {
		return false, 0, err
	}
	if err := setMigrationState(ctx, tx, owner.TenantID, stateMigrated, graphs); err != nil {
		return false, 0, err
	}
	return true, seq, nil
}

// EnableHook completes a pending migration when a person enables one of its graphs (engine.Config.OnEnable):
// every graph of the migration is enabled with that person as the owner and the cutover is written in the
// enable's transaction. Enabling one alone would deliver its events by the graph and by the rules at once.
// When the person may not enable them all, the enable is refused.
func (s *Service) EnableHook(ctx context.Context, tx pgx.Tx, a engine.Actor, id uuid.UUID) error {
	var pending bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM automation.notification_migrations WHERE tenant_id = $1 AND state = 'pending' AND $2 = ANY(graphs))`, a.TenantID, id).Scan(&pending); err != nil {
		return err
	}
	if !pending {
		return nil
	}
	tctx := composables.WithTx(composables.WithTenantID(composables.WithPool(ctx, s.cfg.DB), a.TenantID), tx)
	if err := s.cfg.Cutovers.Lock(tctx, a.TenantID); err != nil {
		return err
	}
	if _, found, err := s.cfg.Cutovers.Get(tctx, a.TenantID); err != nil || found {
		return err
	}
	state, graphs, err := migrationState(ctx, tx, a.TenantID)
	if err != nil || state != statePending {
		return err
	}
	owner := a
	owner.Origin = engine.OriginMigration
	done, _, err := s.complete(tctx, tx, owner, graphs)
	if err != nil {
		return err
	}
	if !done {
		return fmt.Errorf("%w: the notification graphs of the migration are enabled together, and one of them needs a permission you do not have", engine.ErrForbidden)
	}
	return nil
}

// Rollback returns a tenant to rule routing in one transaction: its cutover is deleted and the graphs the
// migration created are disabled (runs they already started finish). The rows after the cutover that the
// graphs have not routed yet are delivered by the rules now (Redeliver), and the router will not take them;
// the rows after this transaction are the rules' as they were before the migration. The rules were never
// changed. The tenant stays rolled back until Migrate runs with Force. It reports whether there was a cutover.
func (s *Service) Rollback(ctx context.Context, tenantID uuid.UUID) (bool, error) {
	const op serrors.Op = "notifygraphs.Rollback"
	if s.cfg.Migrations == nil {
		return false, serrors.New(serrors.FailedPrecondition, "the engine's migration path is not configured").WithOp(op)
	}
	var deleted bool
	err := pgx.BeginFunc(ctx, s.cfg.DB, func(tx pgx.Tx) error {
		tctx := composables.WithTx(composables.WithTenantID(composables.WithPool(ctx, s.cfg.DB), tenantID), tx)
		if err := s.cfg.Cutovers.Lock(tctx, tenantID); err != nil {
			return err
		}
		cutover, found, err := s.cfg.Cutovers.Get(tctx, tenantID)
		if err != nil {
			return err
		}
		// The graphs are disabled first: their rows are locked for update, so a start of the router that
		// selected one of them waits for this transaction and then finds it disabled (it starts nothing).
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
		if found {
			if err := s.redeliver(tctx, tx, tenantID, cutover.Seq); err != nil {
				return err
			}
			if deleted, err = s.cfg.Cutovers.Delete(tctx, tenantID); err != nil {
				return err
			}
		}
		_, previous, err := migrationState(ctx, tx, tenantID)
		if err != nil {
			return err
		}
		return setMigrationState(ctx, tx, tenantID, stateRolledBack, previous)
	})
	return deleted, serrors.Wrap(op, err)
}

// redeliver hands the rows after the cutover that the engine's router has not delivered back to the rules: a
// row without a done receipt of the router's subscription (none yet, or failed or blocked and waiting for a
// retry) is delivered by the rules now. The router's receipt is left alone: the router still delivers the row
// to the other graphs and waits it concerns, and the migrated graphs, disabled before this runs, start
// nothing for it. A row the router delivered (done) is left to the runs it started. The rules' delivery shares
// the outbox bridge's identity, so the bridge delivering the row again is a no-op.
func (s *Service) redeliver(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, cutover int64) error {
	if s.cfg.Redeliver == nil {
		return nil
	}
	var routed []string
	for _, d := range s.cfg.Definitions.Definitions() {
		if ok, err := s.isNative(ctx, d); err != nil {
			return err
		} else if ok {
			routed = append(routed, d.Key)
		}
	}
	if len(routed) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `
		SELECT id::text, seq, event, subject_entity, subject_key, payload, initiator_user_id, occurred_at
		FROM extruntime.outbox_events o WHERE o.tenant_id = $1 AND o.seq > $2 AND o.event = ANY($3)
		  AND NOT EXISTS (SELECT 1 FROM extruntime.subscription_receipts r WHERE r.subscription = $4 AND r.event_id = o.id AND r.status = 'done')
		ORDER BY o.seq`, tenant, cutover, routed, engine.ConsumerID)
	if err != nil {
		return err
	}
	var envs []events.Envelope
	for rows.Next() {
		ev := events.Envelope{TenantID: tenant}
		var entity, key *string
		if err := rows.Scan(&ev.ID, &ev.Seq, &ev.Event, &entity, &key, &ev.Payload, &ev.InitiatorUserID, &ev.OccurredAt); err != nil {
			rows.Close()
			return err
		}
		if entity != nil && key != nil && *entity != "" {
			ev.Subject = &spi.ObjectRef{Entity: *entity, Key: *key}
		}
		envs = append(envs, ev)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, ev := range envs {
		if err := s.cfg.Redeliver(ctx, tx, ev); err != nil {
			return fmt.Errorf("redeliver %s: %w", ev.ID, err)
		}
	}
	return nil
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
	out := make([]rule, 0, len(s.cfg.Definitions.Definitions()))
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
		l := r.Level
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
