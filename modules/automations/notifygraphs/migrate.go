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

// setPlannedEvents stores the events a new plan was made for (the tenant's row exists).
func setPlannedEvents(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, events []string) error {
	if events == nil {
		events = []string{}
	}
	_, err := tx.Exec(ctx, `UPDATE automation.notification_migrations SET events = $2 WHERE tenant_id = $1`, tenant, events)
	return err
}

// plannedEvents are the events the tenant's migration was planned for: the ones its cutover hands over.
func plannedEvents(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) ([]string, error) {
	var events []string
	err := tx.QueryRow(ctx, `SELECT events FROM automation.notification_migrations WHERE tenant_id = $1`, tenant).Scan(&events)
	return events, err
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
		owners, err := s.owners(ctx, tx, tenantID)
		if err != nil {
			return err
		}
		creator := engine.Actor{TenantID: tenantID, Origin: engine.OriginMigration, Subject: spi.Subject{TenantID: tenantID}}
		language := ""
		if len(owners) > 0 {
			creator.UserID, creator.Subject, language = owners[0].id, owners[0].subject, owners[0].language
		}
		// A pending migration keeps its graphs and the events it was planned for (Force included): only a first
		// or a rolled back one plans anew, for the events graphs can start on now.
		var planned []string
		if state != statePending {
			if planned, err = s.routedKeys(tctx); err != nil {
				return err
			}
			planned = append([]string{}, planned...) // stored even when empty: a new plan replaces the last one's
			rules, err := s.rules(tctx)
			if err != nil {
				return err
			}
			graphs = nil
			for _, part := range planGraphs(rules) {
				module := part.module
				g, layout, delivers := migratedGraph(fmt.Sprintf(nameIn(language), part.name), part.rules)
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
		if planned != nil {
			if err := setPlannedEvents(ctx, tx, tenantID, planned); err != nil {
				return err
			}
		}
		res.Status = StatusPending
		if len(graphs) == 0 {
			// Nothing delivers: the cutover alone moves the tenant to graphs.
			done, seq, err := s.complete(tctx, tx, creator, nil)
			if err != nil {
				return err
			}
			if done {
				res.Status, res.CutoverSeq = StatusMigrated, seq
			}
			return nil
		}
		// The managers in id order: the first who may enable every graph owns them.
		for _, o := range owners {
			actor := engine.Actor{TenantID: tenantID, UserID: o.id, Origin: engine.OriginMigration, Subject: o.subject}
			done, seq, err := s.complete(tctx, tx, actor, graphs)
			if err != nil {
				return err
			}
			if done {
				res.Status, res.CutoverSeq, res.Owner = StatusMigrated, seq, o.id
				return nil
			}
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
				// A graph of the plan is gone (deleted before the delete was refused for it): its events would
				// lose their delivery with the cutover. The migration stays pending until rolled back.
				if rbErr := sp.Rollback(ctx); rbErr != nil {
					return false, 0, rbErr
				}
				s.cfg.Logger.Warn("notifygraphs: the migration stays pending: a graph of it was deleted", "tenant", owner.TenantID, "graph", id)
				return false, 0, nil
			}
			if missing, err := missingPlanned(ctx, sp, owner.TenantID, id, version); err != nil {
				_ = sp.Rollback(ctx)
				return false, 0, err
			} else if missing != "" {
				// An edit removed an event the migration planned: with the cutover it would lose its delivery.
				if rbErr := sp.Rollback(ctx); rbErr != nil {
					return false, 0, rbErr
				}
				s.cfg.Logger.Warn("notifygraphs: the migration stays pending: a graph of it no longer starts on a planned event", "tenant", owner.TenantID, "graph", id, "event", missing)
				return false, 0, nil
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
	// The events the migration was planned for are handed over at the cutover, not the catalog's now: an event
	// that became one a graph can start on while the migration waited has no trigger in its graphs, so it stays
	// on its rule until a trigger delivering it is enabled (EnableHook).
	keys, err := plannedEvents(ctx, tx, owner.TenantID)
	if err != nil {
		return false, 0, err
	}
	handed := make(map[string]int64, len(keys))
	for _, k := range keys {
		handed[k] = seq
	}
	if _, err := s.cfg.Cutovers.Create(ctx, notifications.Cutover{TenantID: owner.TenantID, Seq: seq, Events: handed}); err != nil {
		return false, 0, err
	}
	if err := setMigrationState(ctx, tx, owner.TenantID, stateMigrated, graphs); err != nil {
		return false, 0, err
	}
	return true, seq, nil
}

// EnableHook runs in every enable's transaction (engine.Config.OnEnable).
//
// It completes a pending migration when a person enables one of its graphs: every graph of the migration is
// enabled with that person as the owner and the cutover is written in the enable's transaction. Enabling one
// alone would deliver its events by the graph and by the rules at once. When the person may not enable them
// all, the enable is refused.
//
// For a tenant with a cutover it hands over the events the version delivers (a trigger of it reaches a
// notifications.deliver_rule node) that the cutover has not: events that became ones a graph can start on
// after the migration, which the rules deliver until then. They are handed over at the outbox position the
// version's new triggers start after, returned to the engine: the rules deliver the event's rows up to it,
// the trigger the ones after, so none is lost or delivered twice.
func (s *Service) EnableHook(ctx context.Context, tx pgx.Tx, a engine.Actor, id uuid.UUID, version int) (*int64, error) {
	var pending bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM automation.notification_migrations WHERE tenant_id = $1 AND state = 'pending' AND $2 = ANY(graphs))`, a.TenantID, id).Scan(&pending); err != nil {
		return nil, err
	}
	tctx := composables.WithTx(composables.WithTenantID(composables.WithPool(ctx, s.cfg.DB), a.TenantID), tx)
	if !pending {
		return s.handOff(ctx, tctx, tx, a.TenantID, id, version)
	}
	if err := s.cfg.Cutovers.Lock(tctx, a.TenantID); err != nil {
		return nil, err
	}
	if _, found, err := s.cfg.Cutovers.Get(tctx, a.TenantID); err != nil || found {
		return nil, err
	}
	state, graphs, err := migrationState(ctx, tx, a.TenantID)
	if err != nil || state != statePending {
		return nil, err
	}
	owner := a
	owner.Origin = engine.OriginMigration
	done, _, err := s.complete(tctx, tx, owner, graphs)
	if err != nil {
		return nil, err
	}
	if !done {
		return nil, fmt.Errorf("%w: the notification graphs of the migration are enabled together, and one of them needs a permission you do not have", engine.ErrForbidden)
	}
	return nil, nil //nolint:nilnil // no position: the triggers start where the engine puts them
}

// handOff hands over to the graphs, at the current outbox position, the events version `version` of graph id
// delivers that the tenant's cutover has not (EnableHook). It returns that position, or nil when the tenant
// has no cutover or there is nothing to hand over.
func (s *Service) handOff(ctx, tctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, version int) (*int64, error) {
	var cut bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM core.notification_cutovers WHERE tenant_id = $1)`, tenant).Scan(&cut); err != nil || !cut {
		return nil, err
	}
	g, err := versionGraph(ctx, tx, tenant, id, version)
	if err != nil {
		return nil, err
	}
	delivered := deliveredEvents(g)
	if len(delivered) == 0 {
		return nil, nil //nolint:nilnil // nothing to hand over: no position
	}
	// The lock first: the position read below is then at or above every row the bridge delivered by the rules
	// in a transaction still open, and a row the bridge reads after this commits sees the hand-over.
	if err := s.cfg.Cutovers.Lock(tctx, tenant); err != nil {
		return nil, err
	}
	cutover, found, err := s.cfg.Cutovers.Get(tctx, tenant)
	if err != nil || !found {
		return nil, err
	}
	var keys []string
	for _, key := range delivered {
		if _, ok := cutover.Events[key]; ok {
			continue
		}
		if routed, err := s.routed(ctx, key); err != nil {
			return nil, err
		} else if routed {
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		return nil, nil //nolint:nilnil // nothing to hand over: no position
	}
	seq, err := events.Watermark(ctx, tx)
	if err != nil {
		return nil, err
	}
	handed := make(map[string]int64, len(keys))
	for _, key := range keys {
		handed[key] = seq
	}
	if err := s.cfg.Cutovers.HandOff(tctx, tenant, handed); err != nil {
		return nil, err
	}
	return &seq, nil
}

// versionGraph is the graph of a version of an automation.
func versionGraph(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, version int) (graph.Graph, error) {
	var raw []byte
	if err := tx.QueryRow(ctx, `SELECT graph FROM automation.versions WHERE tenant_id = $1 AND automation_id = $2 AND version = $3`, tenant, id, version).Scan(&raw); err != nil {
		return graph.Graph{}, err
	}
	var g graph.Graph
	return g, json.Unmarshal(raw, &g)
}

// deliveredEvents are the events of the graph's triggers that reach a notifications.deliver_rule node, sorted.
func deliveredEvents(g graph.Graph) []string {
	r := reaches(g)
	var out []string
	for _, t := range g.Triggers {
		if t.Event == "" || slices.Contains(out, t.Event) {
			continue
		}
		if slices.ContainsFunc(g.Nodes, func(n graph.Node) bool { return n.Type == notify.NodeDeliverRule && r[t.ID][n.ID] }) {
			out = append(out, t.Event)
		}
	}
	sort.Strings(out)
	return out
}

// DeleteHook refuses deleting a graph a pending migration still plans to enable (engine.Config.OnDelete):
// its events would lose their delivery with the cutover.
func (s *Service) DeleteHook(ctx context.Context, tx pgx.Tx, a engine.Actor, id uuid.UUID) error {
	var pending bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM automation.notification_migrations WHERE tenant_id = $1 AND state = 'pending' AND $2 = ANY(graphs))`, a.TenantID, id).Scan(&pending); err != nil {
		return err
	}
	if pending {
		return fmt.Errorf("%w: the graph belongs to a notification migration that waits for an owner: take it over (enable it) or roll the migration back first", engine.ErrForbidden)
	}
	return nil
}

// RouteHook makes the engine's delivery of a graph-routed event wait for the tenant's cutover lock
// (engine.Config.BeforeRoute): a migration or a rollback in progress commits its triggers first, so the
// router never settles an event above a new cutover against triggers it cannot see yet.
func (s *Service) RouteHook(ctx context.Context, tx pgx.Tx, ev events.Envelope) error {
	if s.cfg.Routed != nil {
		if routed, err := s.cfg.Routed.GraphRouted(ctx, ev.Event); err != nil || !routed {
			return err
		}
	}
	_, _, err := s.cfg.Cutovers.Get(composables.WithTx(composables.WithTenantID(ctx, ev.TenantID), tx), ev.TenantID)
	return err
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
		if found && s.cfg.Redeliver == nil {
			// The rows after the cutover the graphs did not take would have no delivery left.
			return serrors.New(serrors.FailedPrecondition, "rollback needs the rules' redelivery (Config.Redeliver)")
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
			if err := s.redeliver(tctx, tx, tenantID, cutover.Events); err != nil {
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

// redeliver hands back to the rules every row after the cutover that no migrated graph has taken: a row is
// the graphs' only when a run of a migrated graph started on it (it has an instance) or waits in its subject's
// queue (it starts later); such a run finishes and delivers. Any other row (not routed yet, its routing
// failed, or routed to a run that did not start: blocked without an owner, refused by its filter, cancelled)
// is delivered by the rules now. The router's receipts are left alone: the router still delivers a row to the
// other graphs and waits it concerns, and the migrated graphs, disabled before this runs (and the router
// waiting for the cutover lock this transaction holds), start nothing for it. The rules' delivery shares the
// outbox bridge's identity, so the bridge delivering the row again is a no-op.
func (s *Service) redeliver(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, handed map[string]int64) error {
	if s.cfg.Redeliver == nil || len(handed) == 0 {
		return nil
	}
	// The events the cutover handed over, each after its own position.
	keys := make([]string, 0, len(handed))
	seqs := make([]int64, 0, len(handed))
	cutover := int64(-1)
	for key, seq := range handed {
		keys, seqs = append(keys, key), append(seqs, seq)
		if cutover < 0 || seq < cutover {
			cutover = seq
		}
	}
	// The rows a migrated graph's run took are settled for the outbox bridge: without the cutover it would
	// deliver them by the rules as well. A row the bridge already settled keeps its receipt.
	if s.cfg.BridgeConsumerID != "" {
		if _, err := tx.Exec(ctx, `
			INSERT INTO extruntime.subscription_receipts (subscription, event_id, tenant_id, status, attempts)
			SELECT $5, o.id, o.tenant_id, 'done', 1 FROM extruntime.outbox_events o
			WHERE o.tenant_id = $1 AND `+handedOver+` AND `+takenByGraph+`
			ON CONFLICT (subscription, event_id) DO NOTHING`, tenant, keys, seqs, notify.ScopeName, s.cfg.BridgeConsumerID); err != nil {
			return err
		}
	}
	// Bounded pages in seq order: a tenant's retained history is never held at once.
	after := cutover
	for {
		envs, err := redeliverPage(ctx, tx, tenant, after, keys, seqs)
		if err != nil {
			return err
		}
		if len(envs) == 0 {
			return nil
		}
		for _, ev := range envs {
			if err := s.cfg.Redeliver(ctx, tx, ev); err != nil {
				return fmt.Errorf("redeliver %s: %w", ev.ID, err)
			}
		}
		after = envs[len(envs)-1].Seq
	}
}

// handedOver is true for an outbox row o of an event the cutover handed over ($2: the events, $3: their
// positions) after its event's position.
const handedOver = `EXISTS (SELECT 1 FROM unnest($2::text[], $3::bigint[]) AS h(event, seq) WHERE h.event = o.event AND o.seq > h.seq)`

// takenByGraph is true for an outbox row o that a run of a migrated notification graph took ($4: the scope):
// the run started or waits in its subject's queue.
const takenByGraph = `EXISTS (
		    SELECT 1 FROM automation.runs r JOIN automation.automations a ON a.tenant_id = r.tenant_id AND a.id = r.automation_id
		    WHERE r.tenant_id = o.tenant_id AND r.trigger_event_id = o.id::text
		      AND a.created_origin = 'migration' AND a.scope = $4
		      AND (r.instance_id IS NOT NULL OR r.start_state = 'queued'))`

// redeliverPageSize bounds the outbox rows one page of a rollback reads.
const redeliverPageSize = 200

// redeliverPage is the next page, after seq `after`, of the handed over rows no migrated graph took.
func redeliverPage(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, after int64, keys []string, seqs []int64) ([]events.Envelope, error) {
	rows, err := tx.Query(ctx, `
		SELECT id::text, seq, event, subject_entity, subject_key, payload, initiator_user_id, occurred_at
		FROM extruntime.outbox_events o WHERE o.tenant_id = $1 AND o.seq > $5 AND `+handedOver+`
		  AND NOT `+takenByGraph+`
		ORDER BY o.seq LIMIT $6`, tenant, keys, seqs, notify.ScopeName, after, redeliverPageSize)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var envs []events.Envelope
	for rows.Next() {
		ev := events.Envelope{TenantID: tenant}
		var entity, key *string
		if err := rows.Scan(&ev.ID, &ev.Seq, &ev.Event, &entity, &key, &ev.Payload, &ev.InitiatorUserID, &ev.OccurredAt); err != nil {
			return nil, err
		}
		if entity != nil && key != nil && *entity != "" {
			ev.Subject = &spi.ObjectRef{Entity: *entity, Key: *key}
		}
		envs = append(envs, ev)
	}
	return envs, rows.Err()
}

func nameIn(language string) string {
	if n, ok := graphNames[language]; ok {
		return n
	}
	return graphNames["ru"]
}

// candidate is a user who may own a tenant's migrated graphs.
type candidate struct {
	id       int64
	subject  spi.Subject
	language string
}

// owners are the active users of the tenant who manage notification rules, in id order, with their rights and
// language. They are read in pages, so every manager is a candidate.
func (s *Service) owners(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) ([]candidate, error) {
	var out []candidate
	after := int64(0)
	for {
		page, last, err := s.ownersPage(ctx, tx, tenant, after)
		if err != nil {
			return nil, err
		}
		out = append(out, page...)
		if last == 0 {
			return out, nil
		}
		after = last
	}
}

// ownersPageSize bounds the managers one page reads.
const ownersPageSize = 50

// ownersPage is the eligible managers among the next page after id; last is the page's last id (0: no more).
func (s *Service) ownersPage(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, after int64) ([]candidate, int64, error) {
	rows, err := tx.Query(ctx, `
		SELECT u.id, u.ui_language FROM users u
		WHERE u.tenant_id = $1 AND u.type IN ('user', 'staff') AND NOT u.is_blocked AND u.status = 'active'
		  AND EXISTS (SELECT 1 FROM permissions p WHERE p.name = $2 AND (
		    EXISTS (SELECT 1 FROM user_permissions up WHERE up.user_id = u.id AND up.permission_id = p.id)
		    OR EXISTS (SELECT 1 FROM user_roles ur JOIN role_permissions rp ON rp.role_id = ur.role_id WHERE ur.user_id = u.id AND rp.permission_id = p.id)
		    OR EXISTS (SELECT 1 FROM group_users gu JOIN group_roles gr ON gr.group_id = gu.group_id JOIN role_permissions rp ON rp.role_id = gr.role_id
		               WHERE gu.user_id = u.id AND rp.permission_id = p.id)))
		  AND u.id > $3
		ORDER BY u.id LIMIT $4`, tenant, s.cfg.ManagePermission, after, ownersPageSize)
	if err != nil {
		return nil, 0, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (candidate, error) {
		var c candidate
		return c, r.Scan(&c.id, &c.language)
	})
	if err != nil {
		return nil, 0, err
	}
	var last int64
	if len(list) == ownersPageSize {
		last = list[len(list)-1].id
	}
	out := make([]candidate, 0, len(list))
	for _, c := range list {
		if s.cfg.Subjects == nil {
			c.subject = spi.Subject{TenantID: tenant, UserID: c.id, Kind: spi.SubjectOwner, Permissions: []string{s.cfg.ManagePermission}}
			out = append(out, c)
			continue
		}
		sub, err := s.cfg.Subjects.LoadSubject(ctx, tenant, c.id, spi.SubjectOwner)
		if err != nil || !sub.Has(s.cfg.ManagePermission) {
			continue
		}
		c.subject = sub
		out = append(out, c)
	}
	return out, last, nil
}

// graphPlan is one migrated graph: its module, its name's part, and its rules.
type graphPlan struct {
	module, name string
	rules        []rule
}

// planGraphs puts the rules into graphs: one per module, named after it. A module's rules fit one graph:
// a graph holds as many triggers as nodes (graph.MaxTriggers), one per event of the module.
func planGraphs(rules []rule) []graphPlan {
	modules := modulesOf(rules)
	out := make([]graphPlan, 0, len(modules))
	for _, module := range modules {
		out = append(out, graphPlan{module: module, name: module, rules: rulesOf(rules, module)})
	}
	return out
}

// missingPlanned is an event the first version of a migrated graph starts on that its version `version` does
// not ("" when it starts on every one).
func missingPlanned(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, version int) (string, error) {
	if version == 1 {
		return "", nil
	}
	read := func(v int) (graph.Graph, error) {
		var raw []byte
		if err := tx.QueryRow(ctx, `SELECT graph FROM automation.versions WHERE tenant_id = $1 AND automation_id = $2 AND version = $3`, tenant, id, v).Scan(&raw); err != nil {
			return graph.Graph{}, err
		}
		var g graph.Graph
		return g, json.Unmarshal(raw, &g)
	}
	planned, err := read(1)
	if err != nil {
		return "", err
	}
	now, err := read(version)
	if err != nil {
		return "", err
	}
	for _, t := range planned.Triggers {
		if !slices.ContainsFunc(now.Triggers, func(n graph.Trigger) bool { return n.Event == t.Event }) {
			return t.Event, nil
		}
	}
	return "", nil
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

// routed reports whether graphs can deliver an event key (Config.Routed; every key without it).
func (s *Service) routed(ctx context.Context, key string) (bool, error) {
	if s.cfg.Routed == nil {
		return true, nil
	}
	return s.cfg.Routed.GraphRouted(ctx, key)
}

// routedKeys are the keys of the definitions graphs deliver now: built from a native event a graph can start on.
func (s *Service) routedKeys(ctx context.Context) ([]string, error) {
	var keys []string
	for _, d := range s.cfg.Definitions.Definitions() {
		if ok, err := s.isNative(ctx, d); err != nil {
			return nil, err
		} else if ok {
			keys = append(keys, d.Key)
		}
	}
	return keys, nil
}
