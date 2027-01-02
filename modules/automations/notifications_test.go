package automations_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/automations"
	"github.com/iota-uz/iota-sdk/modules/automations/notifygraphs"
	automationsperms "github.com/iota-uz/iota-sdk/modules/automations/permissions"
	"github.com/iota-uz/iota-sdk/modules/automations/presentation/graphs"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/role"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/notifications"
	corePerms "github.com/iota-uz/iota-sdk/modules/core/permissions"
	coreservices "github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/automation/builtin/notify"
	"github.com/iota-uz/iota-sdk/pkg/automation/catalog"
	"github.com/iota-uz/iota-sdk/pkg/automation/engine"
	"github.com/iota-uz/iota-sdk/pkg/automation/graph"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/events"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/manifest"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/spi"
	"github.com/iota-uz/iota-sdk/pkg/itf"
)

// notificationManager manages notification rules and reads the events of roles, groups and users the tests
// configure (an author sees only the events it may read).
var notificationManager = []permission.Permission{corePerms.NotificationRulesRead, corePerms.NotificationRulesManage, corePerms.RoleRead, corePerms.GroupRead, corePerms.UserRead}

// tenantCtx is a committed context of the suite's tenant and user.
func tenantCtx(s *itf.Suite) context.Context {
	env := s.Env()
	ctx := composables.WithPool(context.Background(), env.Pool)
	ctx = composables.WithTenantID(ctx, env.Tenant.ID)
	return composables.WithUser(ctx, env.User)
}

// notificationGraph is a graph of the role events to the caller.
func notificationGraph(t *testing.T, s *itf.Suite, extra ...map[string]any) map[string]any {
	t.Helper()
	nodes := []any{
		map[string]any{"id": "deliver", "type": notify.NodeDeliverRule, "params": notify.DeliverRuleParams{UserIDs: []uint{s.Env().User.ID()}}.Params()},
		map[string]any{"id": "done", "type": "end", "params": map[string]any{}},
	}
	for _, n := range extra {
		nodes = append(nodes, n)
	}
	return map[string]any{
		"name": "Notifications: roles", "run_as": "owner",
		"triggers": []any{map[string]any{"id": "role_created", "event": coreservices.RoleCreatedEventID}},
		"nodes":    nodes,
		"edges": []any{
			map[string]any{"from": map[string]any{"node": "role_created", "outcome": "fired"}, "to": "deliver"},
			map[string]any{"from": map[string]any{"node": "deliver", "outcome": "sent"}, "to": "done"},
			map[string]any{"from": map[string]any{"node": "deliver", "outcome": "no_recipients"}, "to": "done"},
			map[string]any{"from": map[string]any{"node": "deliver", "outcome": "failed"}, "to": "ignore"},
		},
	}
}

// The validation response carries a split fix with the event it was judged for: the editor applies it
// only while the trigger still has that event.
func TestValidateSendsTheSplitWithItsEvent(t *testing.T) {
	s, _ := app(t, notificationManager...)
	params := notify.DeliverRuleParams{UserIDs: []uint{s.Env().User.ID()}, RecipientKeys: []string{"affected_user"}}.Params()
	g := map[string]any{
		"name": "Notifications: users", "run_as": "owner",
		"triggers": []any{
			map[string]any{"id": "blocked", "event": coreservices.UserBlockedEventID},
			map[string]any{"id": "role_created", "event": coreservices.RoleCreatedEventID},
		},
		"nodes": []any{
			map[string]any{"id": "deliver", "type": notify.NodeDeliverRule, "params": params},
			map[string]any{"id": "done", "type": "end", "params": map[string]any{}},
		},
		"edges": []any{
			map[string]any{"from": map[string]any{"node": "blocked", "outcome": "fired"}, "to": "deliver"},
			map[string]any{"from": map[string]any{"node": "role_created", "outcome": "fired"}, "to": "deliver"},
			map[string]any{"from": map[string]any{"node": "deliver", "outcome": "sent"}, "to": "done"},
			map[string]any{"from": map[string]any{"node": "deliver", "outcome": "no_recipients"}, "to": "done"},
			map[string]any{"from": map[string]any{"node": "deliver", "outcome": "failed"}, "to": "ignore"},
		},
	}
	var validated graphs.ValidateResponse
	require.Nil(t, rpc(t, s, graphs.MethodValidate, map[string]any{"graph": g}, &validated).Error)
	require.False(t, validated.OK)
	require.Len(t, validated.Errors, 1, "the role event declares no affected user")
	fix := validated.Errors[0].Fix
	require.NotNil(t, fix)
	require.NotNil(t, fix.Split)
	assert.Equal(t, "role_created", fix.Split.Trigger)
	assert.Equal(t, coreservices.RoleCreatedEventID, fix.Split.Event, "the editor refuses the split once the trigger's event changed")
	assert.Equal(t, map[string][]string{"recipients.recipient_keys": {"affected_user"}}, fix.Split.Drop)
}

// NP7: a manager of notification rules without Automations.Author creates, saves and enables notification
// graphs; any other node is refused by the server with the reason; a reader has no actions.
func TestNotificationManagerAuthorsOnlyNotificationGraphs(t *testing.T) {
	s, _ := app(t, notificationManager...)

	var catalog graphs.NotificationsResponse
	require.Nil(t, rpc(t, s, graphs.MethodNotifications, map[string]any{}, &catalog).Error)
	assert.True(t, catalog.Can.Manage)
	assert.True(t, catalog.Can.Test)
	var roleCreated *graphs.NotificationEvent
	for i, e := range catalog.Events {
		if e.Key == coreservices.RoleCreatedEventID {
			roleCreated = &catalog.Events[i]
		}
		assert.NotEqual(t, notifications.TestEventKey, e.Key, "the test notice is no event")
	}
	require.NotNil(t, roleCreated)
	assert.True(t, roleCreated.Native)
	assert.Equal(t, "core", roleCreated.Module)
	assert.Empty(t, roleCreated.Graphs, "not configured yet")

	var created graphs.NotificationsSaveResult
	require.Nil(t, rpc(t, s, graphs.MethodNotificationsCreate, map[string]any{"name": "Roles", "event_keys": []string{coreservices.RoleCreatedEventID},
		"params": map[string]any{"users": []int64{int64(s.Env().User.ID())}, "groups": []string{}, "roles": []int64{}, "recipient_keys": []string{}, "channels": []string{}, "level": ""}}, &created).Error)
	require.True(t, created.OK, "%+v", created)
	assert.False(t, created.EnableFailed, "a person who manages notifications enables it")

	var get graphs.GetResponse
	require.Nil(t, rpc(t, s, graphs.MethodGet, map[string]any{"id": created.ID}, &get).Error)
	assert.True(t, get.Automation.Enabled)
	assert.True(t, get.Can.Author, "a notification graph is the manager's to edit")
	assert.Nil(t, get.ReadOnly)

	// A new version of only notification nodes is saved; one with any other node is refused with the reason.
	var saved graphs.SaveResult
	require.Nil(t, rpc(t, s, graphs.MethodSave, map[string]any{"id": created.ID, "base": get.Version, "graph": notificationGraph(t, s), "layout": map[string]any{}}, &saved).Error)
	require.True(t, saved.OK, "%+v", saved)
	r := rpc(t, s, graphs.MethodSave, map[string]any{"id": created.ID, "base": saved.Version,
		"graph": notificationGraph(t, s, map[string]any{"id": "script", "type": "acme.code", "params": map[string]any{"source": "return 1"}}), "layout": map[string]any{}}, nil)
	require.NotNil(t, r.Error, "S5: refused on the server")
	assert.Equal(t, "forbidden", r.Error.Code)
	assert.Contains(t, r.Error.Message, "not allowed in a notification graph")

	var validated graphs.ValidateResponse
	require.Nil(t, rpc(t, s, graphs.MethodValidate, map[string]any{"graph": notificationGraph(t, s, map[string]any{"id": "script", "type": "acme.code", "params": map[string]any{"source": "return 1"}})}, &validated).Error)
	require.False(t, validated.OK)
	assert.Equal(t, "outside_scope", validated.Errors[0].Code, "the editor shows why before saving")

	// Other graphs stay the authors'.
	r = rpc(t, s, graphs.MethodCreate, map[string]any{"graph": codeGraph("Notes", "return 1"), "layout": map[string]any{}}, nil)
	require.NotNil(t, r.Error)
	assert.Equal(t, "forbidden", r.Error.Code)

	// The list shows the manager the notification graphs only.
	var list graphs.ListResponse
	require.Nil(t, rpc(t, s, graphs.MethodList, map[string]any{}, &list).Error)
	require.Len(t, list.Items, 1)
	assert.Equal(t, created.ID, list.Items[0].ID)

	var after graphs.NotificationsResponse
	require.Nil(t, rpc(t, s, graphs.MethodNotifications, map[string]any{}, &after).Error)
	var linked *graphs.NotificationEvent
	for i, e := range after.Events {
		if e.Key == coreservices.RoleCreatedEventID {
			linked = &after.Events[i]
		}
	}
	require.NotNil(t, linked, "the event stays in the catalog")
	require.Len(t, linked.Graphs, 1, "the catalog links the graph that delivers it")
	assert.Equal(t, created.ID, linked.Graphs[0].ID)
	assert.True(t, linked.Graphs[0].Enabled)

	// A graph of no scope stays the authors' whole: the manager neither replaces, disables nor deletes it.
	author := s.AsUser(sameTenant(s, allAutomations...))
	var general graphs.SaveResult
	require.Nil(t, rpc(t, author, graphs.MethodCreate, map[string]any{"graph": codeGraph("Notes", "return 1"), "layout": map[string]any{}}, &general).Error)
	require.True(t, general.OK, "%+v", general)
	var review graphs.ReviewResponse
	require.Nil(t, rpc(t, author, graphs.MethodEnableReview, map[string]any{"id": general.ID, "version": general.Version}, &review).Error)
	var enabled graphs.EnableResponse
	require.Nil(t, rpc(t, author, graphs.MethodEnable, map[string]any{"id": general.ID, "version": general.Version, "code_digest": review.CodeDigest}, &enabled).Error)
	require.True(t, enabled.OK, "%+v", enabled)
	s = s.AsUser(sameTenant(s, notificationManager...))
	r = rpc(t, s, graphs.MethodSave, map[string]any{"id": general.ID, "base": general.Version, "graph": notificationGraph(t, s), "layout": map[string]any{}}, nil)
	require.NotNil(t, r.Error, "a scoped author never turns another graph into one of its scope")
	r = rpc(t, s, graphs.MethodDisable, map[string]any{"id": general.ID}, nil)
	require.NotNil(t, r.Error, "the manager may not disable another graph")
	assert.Equal(t, "forbidden", r.Error.Code)
	r = rpc(t, s, graphs.MethodDelete, map[string]any{"id": general.ID}, nil)
	require.NotNil(t, r.Error)
	assert.Equal(t, "forbidden", r.Error.Code)
	author = s.AsUser(sameTenant(s, allAutomations...))
	var still graphs.GetResponse
	require.Nil(t, rpc(t, author, graphs.MethodGet, map[string]any{"id": general.ID}, &still).Error)
	assert.True(t, still.Automation.Enabled, "the general graph still runs")
	s = s.AsUser(sameTenant(s, notificationManager...))

	// A reader sees the section and cannot act.
	reader := s.AsUser(sameTenant(s, corePerms.NotificationRulesRead))
	require.Nil(t, rpc(t, reader, graphs.MethodNotifications, map[string]any{}, &catalog).Error)
	assert.False(t, catalog.Can.Manage)
	assert.False(t, catalog.Can.Test)
	r = rpc(t, reader, graphs.MethodNotificationsCreate, map[string]any{"name": "Roles", "event_keys": []string{coreservices.RoleCreatedEventID}, "params": map[string]any{}}, nil)
	require.NotNil(t, r.Error)
	assert.Equal(t, "forbidden", r.Error.Code)
}

// notificationGraphsOf is the composition's service of the section and the migration.
func notificationGraphsOf(t *testing.T, container *composition.Container) *notifygraphs.Service {
	t.Helper()
	h, err := composition.Resolve[*automations.NotificationGraphs](container)
	require.NoError(t, err)
	require.NotNil(t, h.Service)
	return h.Service
}

// persistedUser creates an active user of the suite's tenant with perms, in the database: a recipient of the
// rules and, with NotificationRules.Manage, the migration's owner.
func persistedUser(t *testing.T, s *itf.Suite, perms ...permission.Permission) user.User {
	t.Helper()
	ctx := tenantCtx(s)
	for _, p := range perms {
		require.NoError(t, persistence.NewPermissionRepository().Save(ctx, p))
	}
	u, err := persistence.NewUserRepository(persistence.NewUploadRepository()).Create(ctx, user.New("Notification", "Manager",
		internet.MustParseEmail(uuid.NewString()+"@example.com"), user.UILanguageRU, user.WithTenantID(s.Env().Tenant.ID), user.WithPermissions(perms)))
	require.NoError(t, err)
	return u
}

type storedGraph struct {
	id      uuid.UUID
	name    string
	scope   string
	enabled bool
	owner   *int64
	version int
	g       graph.Graph
}

func migratedGraphs(t *testing.T, pool *pgxpool.Pool, tenant uuid.UUID) []storedGraph {
	t.Helper()
	rows, err := pool.Query(context.Background(), `
		SELECT a.id, a.name, a.scope, a.enabled_version IS NOT NULL, a.owner_user_id, a.latest_version, v.graph
		FROM automation.automations a JOIN automation.versions v ON v.tenant_id = a.tenant_id AND v.automation_id = a.id AND v.version = a.latest_version
		WHERE a.tenant_id = $1 AND a.created_origin = 'migration' ORDER BY a.name`, tenant)
	require.NoError(t, err)
	defer rows.Close()
	var out []storedGraph
	for rows.Next() {
		var sg storedGraph
		var raw []byte
		require.NoError(t, rows.Scan(&sg.id, &sg.name, &sg.scope, &sg.enabled, &sg.owner, &sg.version, &raw))
		require.NoError(t, json.Unmarshal(raw, &sg.g))
		out = append(out, sg)
	}
	require.NoError(t, rows.Err())
	return out
}

func graphNamed(t *testing.T, list []storedGraph, name string) storedGraph {
	t.Helper()
	for _, g := range list {
		if g.name == name {
			return g
		}
	}
	t.Fatalf("no graph %q", name)
	return storedGraph{}
}

func edgesFrom(g graph.Graph, node string) []string {
	var out []string
	for _, e := range g.Edges {
		if e.From.Node == node {
			out = append(out, e.To)
		}
	}
	return out
}

// The rules of a tenant become one graph per module; rules with equal recipients, channels and level share
// a delivery node; a disabled rule is a trigger that delivers nothing; the graph is enabled with the owner and
// its triggers start after the cutover; a second run changes nothing; a rollback disables the graphs and
// returns the tenant to rule routing, and it stays there.
func TestRuleMigration(t *testing.T) {
	s, container := app(t, notificationManager...)
	ctx := tenantCtx(s)
	router, err := composition.Resolve[*coreservices.NotificationRoutingService](container)
	require.NoError(t, err)
	// The first manager may not read the module's task events (Automations.Read): the next one, who reads
	// every migrated event, owns the graphs.
	weak := persistedUser(t, s, notificationManager...).ID()
	me := persistedUser(t, s, append([]permission.Permission{automationsperms.AutomationsRead}, notificationManager...)...).ID()
	require.Less(t, weak, me)
	same := notifications.Rule{Enabled: true, UserIDs: []uint{me}}
	for key, rule := range map[string]notifications.Rule{
		coreservices.RoleCreatedEventID:           same,
		coreservices.RolePermissionGrantedEventID: same,
		coreservices.GroupCreatedEventID:          {Enabled: true, UserIDs: []uint{me}, Level: "warning"},
		coreservices.UserBlockedEventID:           {Enabled: false, UserIDs: []uint{me}},
	} {
		rule.EventKey = key
		require.NoError(t, router.SaveRule(ctx, rule))
	}
	svc := notificationGraphsOf(t, container)
	tenant := s.Env().Tenant.ID

	res, err := svc.Migrate(context.Background(), tenant, notifygraphs.MigrateOptions{})
	require.NoError(t, err)
	assert.Equal(t, notifygraphs.StatusMigrated, res.Status)
	assert.EqualValues(t, me, res.Owner)
	stored := migratedGraphs(t, s.Env().Pool, tenant)
	// The core rules above and the automations module's default rule (a task's assignees): one graph per
	// module, not per event.
	require.Len(t, stored, 2)
	core := graphNamed(t, stored, "Уведомления: core")
	assert.Equal(t, notify.ScopeName, core.scope)
	assert.True(t, core.enabled, "a person enabled the rules: the graph runs without a second decision")
	require.NotNil(t, core.owner)
	assert.EqualValues(t, me, *core.owner)
	assert.True(t, notify.IsNotificationGraph(core.g))

	byEvent := map[string]string{}
	for _, tr := range core.g.Triggers {
		to := edgesFrom(core.g, tr.ID)
		require.Len(t, to, 1)
		byEvent[tr.Event] = to[0]
	}
	for _, key := range []string{coreservices.RoleCreatedEventID, coreservices.RolePermissionGrantedEventID, coreservices.GroupCreatedEventID, coreservices.UserBlockedEventID} {
		require.Contains(t, byEvent, key, "every rule is a trigger")
	}
	assert.Equal(t, byEvent[coreservices.RoleCreatedEventID], byEvent[coreservices.RolePermissionGrantedEventID], "equal rules share a delivery node")
	assert.NotEqual(t, byEvent[coreservices.RoleCreatedEventID], byEvent[coreservices.GroupCreatedEventID], "another level, another node")
	assert.Equal(t, "done", byEvent[coreservices.UserBlockedEventID], "a disabled rule is a trigger that delivers nothing")
	deliver := 0
	for _, n := range core.g.Nodes {
		if n.Type == notify.NodeDeliverRule {
			deliver++
		}
	}
	assert.Equal(t, 2, deliver)

	var afterSeq []int64
	rows, err := s.Env().Pool.Query(context.Background(), `SELECT DISTINCT after_seq FROM automation.triggers WHERE tenant_id = $1 AND automation_id = $2`, tenant, core.id)
	require.NoError(t, err)
	for rows.Next() {
		var v int64
		require.NoError(t, rows.Scan(&v))
		afterSeq = append(afterSeq, v)
	}
	rows.Close()
	assert.Equal(t, []int64{res.CutoverSeq}, afterSeq, "the graph takes the outbox rows after the cutover, the bridge the ones up to it")

	again, err := svc.Migrate(context.Background(), tenant, notifygraphs.MigrateOptions{})
	require.NoError(t, err)
	assert.Equal(t, notifygraphs.StatusAlreadyMigrated, again.Status)
	after := migratedGraphs(t, s.Env().Pool, tenant)
	require.Len(t, after, 2, "no second set of graphs")
	assert.Equal(t, core.version, graphNamed(t, after, "Уведомления: core").version, "the version is unchanged")

	rule, err := router.Rule(ctx, coreservices.RoleCreatedEventID)
	require.NoError(t, err)
	assert.True(t, rule.Enabled, "the rules are kept for a rollback")

	// Events after the cutover: one the graphs' router has not taken (no background work runs here), one it
	// failed to deliver and will retry, one it routed to a run that started (queued for its subject: it
	// delivers), and one it routed to a run blocked without an owner (it delivers nothing).
	outbox := func(key string) string {
		var id string
		require.NoError(t, s.Env().Pool.QueryRow(context.Background(), `
			INSERT INTO extruntime.outbox_events (id, tenant_id, event, subject_entity, subject_key, payload)
			VALUES (gen_random_uuid(), $1, $2, 'core.role', $3, $4) RETURNING id::text`,
			tenant, coreservices.RoleCreatedEventID, key, `{"roleId":"`+key+`","name":"Underwriters"}`).Scan(&id))
		return id
	}
	receipt := func(id, status string) {
		_, err := s.Env().Pool.Exec(context.Background(), `INSERT INTO extruntime.subscription_receipts (subscription, event_id, tenant_id, status, attempts) VALUES ($1, $2::uuid, $3, $4, 1)`,
			engine.ConsumerID, id, tenant, status)
		require.NoError(t, err)
	}
	run := func(id, state string) {
		_, err := s.Env().Pool.Exec(context.Background(), `
			INSERT INTO automation.runs (tenant_id, id, automation_id, version, start_state, start_reason, trigger_id, trigger_event_id, trigger_kind)
			VALUES ($1, gen_random_uuid(), $2, 1, $3, 'test', 'core_role_created', $4, 'event')`, tenant, core.id, state, id)
		require.NoError(t, err)
	}
	eventID, failedID, doneID, blockedID := outbox("77"), outbox("78"), outbox("79"), outbox("80")
	receipt(failedID, "failed")
	receipt(doneID, "done")
	run(doneID, "queued")
	receipt(blockedID, "done")
	run(blockedID, "blocked")

	rolled, err := svc.Rollback(context.Background(), tenant)
	require.NoError(t, err)
	assert.True(t, rolled)
	assert.False(t, graphNamed(t, migratedGraphs(t, s.Env().Pool, tenant), "Уведомления: core").enabled, "the migrated graphs are disabled with the cutover")
	var cutovers int
	require.NoError(t, s.Env().Pool.QueryRow(context.Background(), `SELECT count(*) FROM core.notification_cutovers WHERE tenant_id = $1`, tenant).Scan(&cutovers))
	assert.Zero(t, cutovers)
	ruleJobs := func(id string) int {
		var n int
		require.NoError(t, s.Env().Pool.QueryRow(context.Background(), `SELECT count(*) FROM core.notification_dispatches WHERE tenant_id = $1 AND event_key = $2 AND event_id = $3 AND source = ''`,
			tenant, coreservices.RoleCreatedEventID, id).Scan(&n))
		return n
	}
	assert.Equal(t, 1, ruleJobs(eventID), "the rollback hands a row the graphs did not route back to the rules")
	assert.Equal(t, 1, ruleJobs(failedID), "and one whose routing failed and waits for a retry")
	assert.Zero(t, ruleJobs(doneID), "a row a migrated graph's run took is left to that run")
	assert.Equal(t, 1, ruleJobs(blockedID), "a row routed to a run that never started (no owner) goes to the rules")
	var receipts int
	require.NoError(t, s.Env().Pool.QueryRow(context.Background(), `SELECT count(*) FROM extruntime.subscription_receipts WHERE subscription = $1 AND event_id = $2::uuid`,
		engine.ConsumerID, eventID).Scan(&receipts))
	assert.Zero(t, receipts, "the router's receipt is left alone: other graphs and waits still get the row")
	var bridge int
	require.NoError(t, s.Env().Pool.QueryRow(context.Background(), `SELECT count(*) FROM extruntime.subscription_receipts WHERE subscription = $1 AND event_id = $2::uuid AND status = 'done'`,
		coreservices.NotificationOutboxConsumerID, doneID).Scan(&bridge))
	assert.Equal(t, 1, bridge, "a row a graph took is settled for the outbox bridge: it never reaches the rules as well")
	back, err := svc.Migrate(context.Background(), tenant, notifygraphs.MigrateOptions{})
	require.NoError(t, err)
	assert.Equal(t, notifygraphs.StatusRolledBack, back.Status, "a rolled back tenant stays on rule routing")
}

// A rule as large as a rule may be (here 201 existing roles, more than a node held before) migrates into a
// valid delivery node: the node takes each recipient list up to the rule's aggregate cap.
func TestRuleMigrationTakesTheLargestRule(t *testing.T) {
	s, container := app(t, append([]permission.Permission{automationsperms.AutomationsRead}, notificationManager...)...)
	ctx := tenantCtx(s)
	router, err := composition.Resolve[*coreservices.NotificationRoutingService](container)
	require.NoError(t, err)
	persistedUser(t, s, append([]permission.Permission{automationsperms.AutomationsRead}, notificationManager...)...)
	roles := persistence.NewRoleRepository()
	ids := make([]uint, 0, 201)
	for i := range 201 {
		r, err := roles.Create(ctx, role.New(fmt.Sprintf("Migrated %d %s", i, uuid.NewString()[:8]), role.WithTenantID(s.Env().Tenant.ID)))
		require.NoError(t, err)
		ids = append(ids, r.ID())
	}
	require.NoError(t, router.SaveRule(ctx, notifications.Rule{EventKey: coreservices.RoleCreatedEventID, Enabled: true, RoleIDs: ids}))
	res, err := notificationGraphsOf(t, container).Migrate(context.Background(), s.Env().Tenant.ID, notifygraphs.MigrateOptions{})
	require.NoError(t, err)
	require.Equal(t, notifygraphs.StatusMigrated, res.Status)
	core := graphNamed(t, migratedGraphs(t, s.Env().Pool, s.Env().Tenant.ID), "Уведомления: core")
	var deliver map[string]any
	for _, n := range core.g.Nodes {
		if n.Type == notify.NodeDeliverRule {
			deliver = n.Params
		}
	}
	require.NotNil(t, deliver)
	p, err := notify.ParseDeliverRuleParams(deliver)
	require.NoError(t, err)
	assert.Len(t, p.RoleIDs, 201, "every role of the rule is the node's")
}

// A notification graph runs as the manager who set it up: another manager's enable keeps that owner while
// the owner may still run it, is refused once they may not, and only taking the graph over makes the
// other manager its owner.
func TestNotificationGraphKeepsItsOwnerOnAnotherManagersEnable(t *testing.T) {
	s, _ := app(t, notificationManager...)
	managers := append([]permission.Permission{automationsperms.AutomationsRead}, notificationManager...)
	ownerUser := persistedUser(t, s, managers...)
	other := persistedUser(t, s, managers...)
	// AsUser switches the suite's user in place: each call names who acts.
	asOwner := func() *itf.Suite { return s.AsUser(ownerUser) }
	asOther := func() *itf.Suite { return s.AsUser(other) }
	var created graphs.NotificationsSaveResult
	require.Nil(t, rpc(t, asOwner(), graphs.MethodNotificationsCreate, map[string]any{"name": "Roles", "event_keys": []string{coreservices.RoleCreatedEventID},
		"params": map[string]any{"users": []int64{int64(ownerUser.ID())}, "groups": []string{}, "roles": []int64{}, "recipient_keys": []string{}, "channels": []string{}, "level": ""}}, &created).Error)
	require.True(t, created.OK, "%+v", created)
	owner := func() int64 {
		var get graphs.GetResponse
		require.Nil(t, rpc(t, asOther(), graphs.MethodGet, map[string]any{"id": created.ID}, &get).Error)
		require.NotNil(t, get.Automation.Owner)
		return get.Automation.Owner.UserID
	}
	require.EqualValues(t, ownerUser.ID(), owner())

	enable := func(as func() *itf.Suite) graphs.EnableResponse {
		var get graphs.GetResponse
		require.Nil(t, rpc(t, as(), graphs.MethodGet, map[string]any{"id": created.ID}, &get).Error)
		var review graphs.ReviewResponse
		require.Nil(t, rpc(t, as(), graphs.MethodEnableReview, map[string]any{"id": created.ID, "version": get.Version}, &review).Error)
		var enabled graphs.EnableResponse
		require.Nil(t, rpc(t, as(), graphs.MethodEnable, map[string]any{"id": created.ID, "version": get.Version, "code_digest": review.CodeDigest}, &enabled).Error)
		return enabled
	}
	require.Nil(t, rpc(t, asOther(), graphs.MethodDisable, map[string]any{"id": created.ID}, nil).Error)
	require.True(t, enable(asOther).OK)
	assert.EqualValues(t, ownerUser.ID(), owner(), "another manager's enable keeps the owner the graph runs as")

	// The owner no longer manages notification rules: the graph cannot run as them.
	_, err := s.Env().Pool.Exec(context.Background(), `DELETE FROM user_permissions WHERE user_id = $1`, int64(ownerUser.ID()))
	require.NoError(t, err)
	require.Nil(t, rpc(t, asOther(), graphs.MethodDisable, map[string]any{"id": created.ID}, nil).Error)
	refused := enable(asOther)
	assert.False(t, refused.OK, "the owner may no longer run it: the enable is refused, not quietly reassigned")
	var own graphs.EnableResponse
	require.Nil(t, rpc(t, asOther(), graphs.MethodNotificationsOwn, map[string]any{"id": created.ID}, &own).Error)
	require.True(t, own.OK, "%+v", own)
	assert.EqualValues(t, other.ID(), owner(), "taking it over makes the other manager the owner")
}

// bulkTriggers declares a module's events in the automation catalog.
type bulkTriggers struct{ keys []string }

func (b bulkTriggers) Events() []graph.EventSpec {
	out := make([]graph.EventSpec, 0, len(b.keys))
	for _, k := range b.keys {
		out = append(out, graph.EventSpec{Key: k, Title: k, Group: "bulk", Subject: "core.role"})
	}
	return out
}

func (bulkTriggers) Requires() []catalog.ConnectorKind { return nil }

// A module that declares more events than an ordinary graph holds still migrates into one notification
// graph (its scope's limits are the format's); an ordinary graph over the same events stays at the
// ordinary limit.
func TestRuleMigrationKeepsALargeModuleInOneGraph(t *testing.T) {
	s, container := app(t, append([]permission.Permission{automationsperms.AutomationsRead}, notificationManager...)...)
	ctx := tenantCtx(s)
	router, err := composition.Resolve[*coreservices.NotificationRoutingService](container)
	require.NoError(t, err)
	reg, err := composition.Resolve[catalog.Registry](container)
	require.NoError(t, err)
	me := persistedUser(t, s, append([]permission.Permission{automationsperms.AutomationsRead}, notificationManager...)...).ID()
	role, ok := router.Catalog().Get(coreservices.RoleCreatedEventID)
	require.True(t, ok)
	stamp := time.Now().UnixNano()
	keys := make([]string, 0, graph.MaxTriggers+1)
	for i := range graph.MaxTriggers + 1 {
		key := fmt.Sprintf("bulk%d.event%03d.v1", stamp, i)
		def := role
		def.Key, def.Event, def.Module = key, claimEvent{key: key, res: role.Event}, fmt.Sprintf("bulk%d", stamp)
		require.NoError(t, router.Catalog().Register(def))
		keys = append(keys, key)
	}
	require.NoError(t, reg.RegisterTriggers(bulkTriggers{keys: keys}))
	for _, key := range keys {
		require.NoError(t, router.SaveRule(ctx, notifications.Rule{EventKey: key, Enabled: true, UserIDs: []uint{me}}))
	}
	res, err := notificationGraphsOf(t, container).Migrate(context.Background(), s.Env().Tenant.ID, notifygraphs.MigrateOptions{})
	require.NoError(t, err)
	require.Equal(t, notifygraphs.StatusMigrated, res.Status)
	bulk := graphNamed(t, migratedGraphs(t, s.Env().Pool, s.Env().Tenant.ID), fmt.Sprintf("Уведомления: bulk%d", stamp))
	assert.Len(t, bulk.g.Triggers, graph.MaxTriggers+1, "one graph for every event of the module")
	assert.True(t, bulk.enabled)
	deliver := 0
	for _, n := range bulk.g.Nodes {
		if n.Type == notify.NodeDeliverRule {
			deliver++
		}
	}
	assert.Equal(t, 1, deliver, "identical rules share one delivery node")

	// An ordinary graph is held to the ordinary limit.
	triggers := make([]any, 0, len(keys))
	edges := []any{map[string]any{"from": map[string]any{"node": "code", "outcome": "done"}, "to": "fin"}}
	for i, key := range keys {
		id := fmt.Sprintf("t%03d", i)
		triggers = append(triggers, map[string]any{"id": id, "event": key})
		edges = append(edges, map[string]any{"from": map[string]any{"node": id, "outcome": "fired"}, "to": "code"})
	}
	general := map[string]any{"name": "Everything", "run_as": "owner", "triggers": triggers,
		"nodes": []any{map[string]any{"id": "code", "type": "acme.code", "params": map[string]any{"source": "return 1"}}, map[string]any{"id": "fin", "type": "end", "params": map[string]any{}}},
		"edges": edges}
	author := s.AsUser(sameTenant(s, allAutomations...))
	var validated graphs.ValidateResponse
	require.Nil(t, rpc(t, author, graphs.MethodValidate, map[string]any{"graph": general}, &validated).Error)
	require.False(t, validated.OK)
	assert.True(t, slices.ContainsFunc(validated.Errors, func(e graphs.GraphError) bool { return e.Code == graph.CodeLimit && e.Path == "triggers" }), "%+v", validated.Errors)
}

// claimEvent is an event a deployment adds to the automation catalog after the tenant migrated: its
// notification definition (a copy of the role event's) delivered by its rule until then.
type claimEvent struct {
	key string
	res notifications.EventRef
}

func (e claimEvent) ID() string { return e.key }

func (e claimEvent) Resource() manifest.Resource { return e.res.Resource() }

type claimTriggers struct{ key string }

func (c claimTriggers) Events() []graph.EventSpec {
	return []graph.EventSpec{{Key: c.key, Title: "Claim filed", Group: "acme", Subject: "core.role"}}
}

func (claimTriggers) Requires() []catalog.ConnectorKind { return nil }

// An event a graph cannot start on is left to its rule by the migration. When a later catalog makes it one a
// graph can start on, the rule keeps delivering it under the tenant's old cutover (nothing is lost) until a
// trigger delivering it is turned on: the event is handed over in that enable's transaction, at the position
// the trigger starts after, and the rule delivers its rows up to there only (none twice).
func TestRuleMigrationHandsOverAnEventThatBecomesNative(t *testing.T) {
	s, container := app(t, append([]permission.Permission{automationsperms.AutomationsRead}, notificationManager...)...)
	ctx := tenantCtx(s)
	pool, tenant := s.Env().Pool, s.Env().Tenant.ID
	router, err := composition.Resolve[*coreservices.NotificationRoutingService](container)
	require.NoError(t, err)
	dispatch, err := composition.Resolve[*coreservices.NotificationDispatchService](container)
	require.NoError(t, err)
	cutovers, err := composition.Resolve[notifications.CutoverRepository](container)
	require.NoError(t, err)
	routed, err := composition.Resolve[notifications.GraphRoutedEvents](container)
	require.NoError(t, err)
	reg, err := composition.Resolve[catalog.Registry](container)
	require.NoError(t, err)
	me := persistedUser(t, s, append([]permission.Permission{automationsperms.AutomationsRead}, notificationManager...)...).ID()

	// The first catalog: the claim event has a notification definition and a rule, and no graph can start on it.
	key := fmt.Sprintf("acme.claim%d.filed.v1", time.Now().UnixNano())
	role, ok := router.Catalog().Get(coreservices.RoleCreatedEventID)
	require.True(t, ok)
	def := role
	def.Key, def.Event, def.Module = key, claimEvent{key: key, res: role.Event}, "acme"
	require.NoError(t, router.Catalog().Register(def))
	require.NoError(t, router.SaveRule(ctx, notifications.Rule{EventKey: key, Enabled: true, UserIDs: []uint{me}}))
	native, err := routed.GraphRouted(ctx, key)
	require.NoError(t, err)
	require.False(t, native)

	svc := notificationGraphsOf(t, container)
	res, err := svc.Migrate(context.Background(), tenant, notifygraphs.MigrateOptions{})
	require.NoError(t, err)
	require.Equal(t, notifygraphs.StatusMigrated, res.Status)
	cutover := func() notifications.Cutover {
		c, found, err := cutovers.Get(composables.WithPool(context.Background(), pool), tenant)
		require.NoError(t, err)
		require.True(t, found)
		return c
	}
	assert.Contains(t, cutover().Events, coreservices.RoleCreatedEventID, "the migration hands over the events a graph can start on")
	assert.NotContains(t, cutover().Events, key, "and leaves the others to their rules")

	// The second catalog: a graph can start on the claim event now.
	require.NoError(t, reg.RegisterTriggers(claimTriggers{key: key}))
	native, err = routed.GraphRouted(ctx, key)
	require.NoError(t, err)
	require.True(t, native, "the registration is seen at once")
	again, err := svc.Migrate(context.Background(), tenant, notifygraphs.MigrateOptions{})
	require.NoError(t, err)
	assert.Equal(t, notifygraphs.StatusAlreadyMigrated, again.Status)

	bridge := coreservices.NewNotificationOutboxBridge(router.Catalog(), dispatch, coreservices.WithNotificationCutovers(cutovers, routed))
	deliver := func(roleID string) string {
		var id string
		var seq int64
		require.NoError(t, pool.QueryRow(context.Background(), `
			INSERT INTO extruntime.outbox_events (id, tenant_id, event, subject_entity, subject_key, payload)
			VALUES (gen_random_uuid(), $1, $2, 'core.role', $3, $4) RETURNING id::text, seq`,
			tenant, key, roleID, `{"roleId":"`+roleID+`","name":"Claims"}`).Scan(&id, &seq))
		dctx := composables.WithTenantID(composables.WithPool(context.Background(), pool), tenant)
		require.NoError(t, composables.InTx(dctx, func(txCtx context.Context) error {
			tx, err := composables.UseTx(txCtx)
			require.NoError(t, err)
			return bridge.Deliver(txCtx, tx.(pgx.Tx), events.Envelope{ID: id, Seq: seq, TenantID: tenant, Event: key,
				Payload: json.RawMessage(`{"roleId":"` + roleID + `","name":"Claims"}`), OccurredAt: time.Now(), Subject: &spi.ObjectRef{Entity: "core.role", Key: roleID}})
		}))
		return id
	}
	ruleJobs := func(id string) int {
		var n int
		require.NoError(t, pool.QueryRow(context.Background(), `SELECT count(*) FROM core.notification_dispatches WHERE tenant_id = $1 AND event_key = $2 AND event_id = $3 AND source = ''`,
			tenant, key, id).Scan(&n))
		return n
	}
	before := deliver("91")
	assert.Equal(t, 1, ruleJobs(before), "the tenant's old cutover does not take the event from its rule")

	// A person turns on a graph delivering the event: it is handed over at the trigger's position.
	var created graphs.NotificationsSaveResult
	require.Nil(t, rpc(t, s, graphs.MethodNotificationsCreate, map[string]any{"name": "Claims", "event_keys": []string{key},
		"params": map[string]any{"users": []int64{int64(me)}, "groups": []string{}, "roles": []int64{}, "recipient_keys": []string{}, "channels": []string{}, "level": ""}}, &created).Error)
	require.True(t, created.OK, "%+v", created)
	require.False(t, created.EnableFailed)
	var afterSeq int64
	require.NoError(t, pool.QueryRow(context.Background(), `SELECT after_seq FROM automation.triggers WHERE tenant_id = $1 AND automation_id = $2::uuid AND event_kind = $3`,
		tenant, created.ID, key).Scan(&afterSeq))
	handed, ok := cutover().Events[key]
	require.True(t, ok, "enabling the trigger hands the event over")
	assert.Equal(t, afterSeq, handed, "at the position the trigger starts after, in the same transaction")
	assert.Equal(t, res.CutoverSeq, cutover().Events[coreservices.RoleCreatedEventID], "the other events keep theirs")

	later := deliver("92")
	assert.Zero(t, ruleJobs(later), "after the hand-over the graph delivers the event, not the rule as well")
}

// A migration waiting for an owner hands over, when a person completes it, the events it was planned for: an
// event that became one a graph can start on while it waited has no trigger in its graphs, so its rule keeps
// delivering it under the cutover instead of the bridge skipping its rows.
func TestPendingRuleMigrationHandsOverOnlyItsPlannedEvents(t *testing.T) {
	s, container := app(t, append([]permission.Permission{automationsperms.AutomationsRead}, notificationManager...)...)
	ctx := tenantCtx(s)
	pool, tenant := s.Env().Pool, s.Env().Tenant.ID
	router, err := composition.Resolve[*coreservices.NotificationRoutingService](container)
	require.NoError(t, err)
	dispatch, err := composition.Resolve[*coreservices.NotificationDispatchService](container)
	require.NoError(t, err)
	cutovers, err := composition.Resolve[notifications.CutoverRepository](container)
	require.NoError(t, err)
	routed, err := composition.Resolve[notifications.GraphRoutedEvents](container)
	require.NoError(t, err)
	reg, err := composition.Resolve[catalog.Registry](container)
	require.NoError(t, err)
	// Nobody may own the graphs: the migration waits.
	recipient := persistedUser(t, s, corePerms.RoleRead)
	key := fmt.Sprintf("acme.claim%d.filed.v1", time.Now().UnixNano())
	role, ok := router.Catalog().Get(coreservices.RoleCreatedEventID)
	require.True(t, ok)
	def := role
	def.Key, def.Event, def.Module = key, claimEvent{key: key, res: role.Event}, "acme"
	require.NoError(t, router.Catalog().Register(def))
	for _, k := range []string{coreservices.RoleCreatedEventID, key} {
		require.NoError(t, router.SaveRule(ctx, notifications.Rule{EventKey: k, Enabled: true, UserIDs: []uint{recipient.ID()}}))
	}
	svc := notificationGraphsOf(t, container)
	res, err := svc.Migrate(context.Background(), tenant, notifygraphs.MigrateOptions{})
	require.NoError(t, err)
	require.Equal(t, notifygraphs.StatusPending, res.Status)

	// The second catalog while the migration waits, then a person takes the graphs over.
	require.NoError(t, reg.RegisterTriggers(claimTriggers{key: key}))
	native, err := routed.GraphRouted(ctx, key)
	require.NoError(t, err)
	require.True(t, native)
	var core string
	for _, g := range migratedGraphs(t, pool, tenant) {
		if g.name == "Уведомления: core" {
			core = g.id.String()
		}
	}
	require.NotEmpty(t, core)
	var own graphs.EnableResponse
	require.Nil(t, rpc(t, s, graphs.MethodNotificationsOwn, map[string]any{"id": core}, &own).Error)
	require.True(t, own.OK, "%+v", own)
	c, found, err := cutovers.Get(composables.WithPool(context.Background(), pool), tenant)
	require.NoError(t, err)
	require.True(t, found, "the takeover completes the migration")
	assert.Contains(t, c.Events, coreservices.RoleCreatedEventID, "the planned events are handed over")
	assert.NotContains(t, c.Events, key, "the event that became native while it waited is not: no trigger of the graphs delivers it")

	bridge := coreservices.NewNotificationOutboxBridge(router.Catalog(), dispatch, coreservices.WithNotificationCutovers(cutovers, routed))
	var id string
	var seq int64
	require.NoError(t, pool.QueryRow(context.Background(), `
		INSERT INTO extruntime.outbox_events (id, tenant_id, event, subject_entity, subject_key, payload)
		VALUES (gen_random_uuid(), $1, $2, 'core.role', '93', '{"roleId":"93","name":"Claims"}') RETURNING id::text, seq`, tenant, key).Scan(&id, &seq))
	require.NoError(t, composables.InTx(composables.WithTenantID(composables.WithPool(context.Background(), pool), tenant), func(txCtx context.Context) error {
		tx, err := composables.UseTx(txCtx)
		require.NoError(t, err)
		return bridge.Deliver(txCtx, tx.(pgx.Tx), events.Envelope{ID: id, Seq: seq, TenantID: tenant, Event: key,
			Payload: json.RawMessage(`{"roleId":"93","name":"Claims"}`), OccurredAt: time.Now(), Subject: &spi.ObjectRef{Entity: "core.role", Key: "93"}})
	}))
	var jobs int
	require.NoError(t, pool.QueryRow(context.Background(), `SELECT count(*) FROM core.notification_dispatches WHERE tenant_id = $1 AND event_key = $2 AND event_id = $3 AND source = ''`, tenant, key, id).Scan(&jobs))
	assert.Equal(t, 1, jobs, "the rule keeps delivering the event after the cutover")
}

// Without anybody who manages notification rules the graphs are created disabled and wait in «Needs
// attention»; the rules keep delivering (no cutover) until a person takes them over, which enables every graph
// of the migration at once and writes the cutover (NP6).
func TestRuleMigrationWithoutOwnerNeedsAttention(t *testing.T) {
	s, container := app(t, append([]permission.Permission{automationsperms.AutomationsRead}, notificationManager...)...)
	ctx := tenantCtx(s)
	router, err := composition.Resolve[*coreservices.NotificationRoutingService](container)
	require.NoError(t, err)
	// The recipient reads roles and manages nothing: nobody may own the graph.
	recipient := persistedUser(t, s, corePerms.RoleRead)
	require.NoError(t, router.SaveRule(ctx, notifications.Rule{EventKey: coreservices.RoleCreatedEventID, Enabled: true, UserIDs: []uint{recipient.ID()}}))
	svc := notificationGraphsOf(t, container)
	res, err := svc.Migrate(context.Background(), s.Env().Tenant.ID, notifygraphs.MigrateOptions{})
	require.NoError(t, err)
	require.Equal(t, notifygraphs.StatusPending, res.Status)
	assert.Zero(t, res.Owner)
	assert.Zero(t, cutoverCount(t, s), "pending: the rules keep delivering")
	again, err := svc.Migrate(context.Background(), s.Env().Tenant.ID, notifygraphs.MigrateOptions{})
	require.NoError(t, err)
	assert.Equal(t, notifygraphs.StatusPending, again.Status)
	assert.ElementsMatch(t, res.Graphs, again.Graphs, "a later run reuses the pending graphs")

	var catalog graphs.NotificationsResponse
	require.Nil(t, rpc(t, s, graphs.MethodNotifications, map[string]any{}, &catalog).Error)
	var core *graphs.NotificationAttention
	for i, item := range catalog.Attention {
		assert.Equal(t, string(notifygraphs.ReasonNoOwner), item.Reason)
		if item.Name == "Уведомления: core" {
			core = &catalog.Attention[i]
		}
	}
	require.NotNil(t, core, "%+v", catalog.Attention)

	// The graphs of a pending migration are not deleted: their events would lose delivery with the cutover.
	r := rpc(t, s, graphs.MethodDelete, map[string]any{"id": core.ID}, nil)
	require.NotNil(t, r.Error)
	assert.Equal(t, "forbidden", r.Error.Code)

	var own graphs.EnableResponse
	require.Nil(t, rpc(t, s, graphs.MethodNotificationsOwn, map[string]any{"id": core.ID}, &own).Error)
	require.True(t, own.OK, "%+v", own)
	var get graphs.GetResponse
	require.Nil(t, rpc(t, s, graphs.MethodGet, map[string]any{"id": core.ID}, &get).Error)
	assert.True(t, get.Automation.Enabled, "taken over and enabled")
	require.NotNil(t, get.Automation.Owner)
	assert.EqualValues(t, s.Env().User.ID(), get.Automation.Owner.UserID, "the person who took it over owns it")
	assert.Equal(t, 1, cutoverCount(t, s), "the migration completed with the takeover")
	for _, id := range res.Graphs {
		var enabled bool
		require.NoError(t, s.Env().Pool.QueryRow(context.Background(), `SELECT enabled_version IS NOT NULL FROM automation.automations WHERE id = $1`, id).Scan(&enabled))
		assert.True(t, enabled, "every graph of the migration is enabled together")
	}
}

// setUserType stores the type of a user the way a host that keeps employees and
// clients apart does.
func setUserType(t *testing.T, s *itf.Suite, id uint, kind user.Type) {
	t.Helper()
	_, err := s.Env().Pool.Exec(context.Background(), `UPDATE users SET type = $1 WHERE id = $2`, string(kind), int64(id))
	require.NoError(t, err)
}

// An employee (type staff) owns the migrated graphs like an account not
// classified yet, and keeps them; so does a service account (type system). An
// account of any other type does not.
func TestRuleMigrationOwnerMayBeStaff(t *testing.T) {
	s, container := app(t, append([]permission.Permission{automationsperms.AutomationsRead}, notificationManager...)...)
	// Such a host widens the constraint; the suite's database is its own.
	_, err := s.Env().Pool.Exec(context.Background(), `ALTER TABLE users DROP CONSTRAINT IF EXISTS users_type_check`)
	require.NoError(t, err)
	router, err := composition.Resolve[*coreservices.NotificationRoutingService](container)
	require.NoError(t, err)
	owner := persistedUser(t, s, append([]permission.Permission{automationsperms.AutomationsRead}, notificationManager...)...)
	require.NoError(t, router.SaveRule(tenantCtx(s), notifications.Rule{EventKey: coreservices.RoleCreatedEventID, Enabled: true, UserIDs: []uint{owner.ID()}}))
	setUserType(t, s, owner.ID(), user.TypeStaff)

	res, err := notificationGraphsOf(t, container).Migrate(context.Background(), s.Env().Tenant.ID, notifygraphs.MigrateOptions{})
	require.NoError(t, err)
	require.Equal(t, notifygraphs.StatusMigrated, res.Status, "an employee is a candidate")
	assert.EqualValues(t, owner.ID(), res.Owner)

	attention := func() []graphs.NotificationAttention {
		var catalog graphs.NotificationsResponse
		require.Nil(t, rpc(t, s, graphs.MethodNotifications, map[string]any{}, &catalog).Error)
		return catalog.Attention
	}
	for _, kind := range []user.Type{user.TypeUser, user.TypeStaff, user.TypeSystem} {
		setUserType(t, s, owner.ID(), kind)
		assert.Empty(t, attention(), "%s keeps the graphs", kind)
	}
	setUserType(t, s, owner.ID(), "client")
	items := attention()
	require.NotEmpty(t, items)
	assert.Equal(t, string(notifygraphs.ReasonOwnerLostAccess), items[0].Reason)
}

func cutoverCount(t *testing.T, s *itf.Suite) int {
	t.Helper()
	var n int
	require.NoError(t, s.Env().Pool.QueryRow(context.Background(), `SELECT count(*) FROM core.notification_cutovers WHERE tenant_id = $1`, s.Env().Tenant.ID).Scan(&n))
	return n
}
