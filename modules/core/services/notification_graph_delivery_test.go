package services_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/notifications"
	"github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/events"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/host"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/spi"
	"github.com/iota-uz/iota-sdk/pkg/itf"
)

// graphRecipient creates an active user of the tenant who may read users and roles: the required permissions
// of the core events' notifications.
func graphRecipient(t *testing.T, f *itf.TestEnvironment, ctx context.Context, name string) user.User {
	t.Helper()
	perms := []permission.Permission{permissions.UserRead, permissions.RoleRead}
	for _, p := range perms {
		require.NoError(t, persistence.NewPermissionRepository().Save(ctx, p))
	}
	u, err := persistence.NewUserRepository(persistence.NewUploadRepository()).Create(ctx, user.New("Graph", name,
		internet.MustParseEmail(uuid.NewString()+"@example.com"), user.UILanguageEN, user.WithTenantID(f.TenantID()), user.WithPermissions(perms)))
	require.NoError(t, err)
	return u
}

// graphEvent is the event of an outbox row as a notification graph's delivery node builds it.
func graphEvent(t *testing.T, f *itf.TestEnvironment, key string, payload json.RawMessage, subject notifications.SubjectReference) notifications.Event {
	t.Helper()
	def, ok := itf.GetService[services.NotificationRoutingService](f).Catalog().Get(key)
	require.True(t, ok)
	data, err := def.DataOf(payload)
	require.NoError(t, err)
	id := uuid.NewString()
	ev := notifications.Event{Key: key, ID: id, TenantID: f.TenantID(), Payload: payload, Data: data, Subject: subject, Producer: notifications.Producer{EventID: id}}
	if def.DedupeKey != nil {
		ev.DedupeKey = def.DedupeKey(ev)
	}
	return ev
}

func processAll(t *testing.T, ctx context.Context, dispatch *services.NotificationDispatchService) {
	t.Helper()
	for {
		more, err := dispatch.Process(ctx)
		require.NoError(t, err)
		if !more {
			return
		}
	}
}

func inboxTitles(t *testing.T, f *itf.TestEnvironment, userID uint) []string {
	t.Helper()
	rows, err := f.Pool.Query(context.Background(), `SELECT title FROM core.notifications WHERE tenant_id = $1 AND user_id = $2 ORDER BY title`, f.TenantID(), int(userID)) //nolint:gosec // user IDs are serial integers
	require.NoError(t, err)
	defer rows.Close()
	var out []string
	for rows.Next() {
		var title string
		require.NoError(t, rows.Scan(&title))
		out = append(out, title)
	}
	require.NoError(t, rows.Err())
	return out
}

func enqueueRule(t *testing.T, ctx context.Context, dispatch *services.NotificationDispatchService, d notifications.RuleDelivery) notifications.RuleReceipt {
	t.Helper()
	var receipt notifications.RuleReceipt
	require.NoError(t, composables.InTx(ctx, func(txCtx context.Context) error {
		var err error
		receipt, err = dispatch.EnqueueRule(txCtx, d)
		return err
	}))
	return receipt
}

// One event delivered by two graphs: a person both name gets one notification per channel, the people only
// one names get theirs, and a repeated step queues nothing new (#1351).
func TestNotificationGraphs_OneDeliveryPerRecipientAndChannel(t *testing.T) {
	f, ctx := setupUserCreatedNotification(t)
	dispatch := itf.GetService[services.NotificationDispatchService](f)
	alice := graphRecipient(t, f, ctx, "Alice")
	bob := graphRecipient(t, f, ctx, "Bob")
	ev := graphEvent(t, f, services.RoleCreatedEventID, json.RawMessage(`{"roleId":"9","name":"Underwriters"}`), notifications.SubjectReference{})

	first := enqueueRule(t, ctx, dispatch, notifications.RuleDelivery{Event: ev, Rule: notifications.Rule{UserIDs: []uint{alice.ID()}}, Source: "automation:a:deliver"})
	require.Equal(t, 1, first.Recipients)
	second := enqueueRule(t, ctx, dispatch, notifications.RuleDelivery{Event: ev, Rule: notifications.Rule{UserIDs: []uint{alice.ID(), bob.ID()}}, Source: "automation:b:deliver"})
	require.Equal(t, 2, second.Recipients)
	require.Equal(t, first.NoticeID, second.NoticeID, "the event's notice is shared by every graph")
	again := enqueueRule(t, ctx, dispatch, notifications.RuleDelivery{Event: ev, Rule: notifications.Rule{UserIDs: []uint{alice.ID()}}, Source: "automation:a:deliver"})
	require.Equal(t, first, again, "a repeated step returns its first job")
	processAll(t, ctx, dispatch)

	require.Equal(t, []string{"Role created"}, inboxTitles(t, f, alice.ID()), "named by both graphs: one notification")
	require.Equal(t, []string{"Role created"}, inboxTitles(t, f, bob.ID()))
	var jobs, deliveries int
	require.NoError(t, f.Pool.QueryRow(context.Background(), `SELECT count(*) FROM core.notification_dispatches WHERE tenant_id = $1 AND event_key = $2`, f.TenantID(), ev.Key).Scan(&jobs))
	require.Equal(t, 2, jobs, "one job per graph node")
	require.NoError(t, f.Pool.QueryRow(context.Background(), `SELECT count(*) FROM core.notification_deliveries WHERE tenant_id = $1 AND event_key = $2 AND recipient_user_id = $3`,
		f.TenantID(), ev.Key, int(alice.ID())).Scan(&deliveries)) //nolint:gosec // user IDs are serial integers
	require.Equal(t, 1, deliveries, "one delivery per recipient and channel")
}

// A delivery node fed by two events sends, for each, the event's own notice in the recipient's language.
func TestNotificationGraphs_EachEventDeliversItsOwnText(t *testing.T) {
	f, ctx := setupUserCreatedNotification(t)
	dispatch := itf.GetService[services.NotificationDispatchService](f)
	alice := graphRecipient(t, f, ctx, "Alice")
	created := graphRecipient(t, f, ctx, "Created")
	rule := notifications.Rule{UserIDs: []uint{alice.ID()}}
	role := graphEvent(t, f, services.RoleCreatedEventID, json.RawMessage(`{"roleId":"9","name":"Underwriters"}`), notifications.SubjectReference{})
	usr := graphEvent(t, f, services.UserCreatedEventID, userCreatedPayload(created.ID(), "Created", "User"), notifications.SubjectReference{Type: "user", ID: fmt.Sprint(created.ID())})
	enqueueRule(t, ctx, dispatch, notifications.RuleDelivery{Event: role, Rule: rule, Source: "automation:a:deliver"})
	enqueueRule(t, ctx, dispatch, notifications.RuleDelivery{Event: usr, Rule: rule, Source: "automation:a:deliver"})
	processAll(t, ctx, dispatch)
	require.Equal(t, []string{"Role created", "User created"}, inboxTitles(t, f, alice.ID()))
}

// After a tenant's cutover the outbox bridge delivers by the rules only the rows up to it: the later ones
// are the notification graphs' (#1351). Without a cutover every row is the rules'.
func TestNotificationOutboxBridge_SkipsRowsAfterTheCutover(t *testing.T) {
	f, ctx := setupUserCreatedNotification(t)
	router := itf.GetService[services.NotificationRoutingService](f)
	dispatch := itf.GetService[services.NotificationDispatchService](f)
	require.NoError(t, router.SaveRule(ctx, notifications.Rule{EventKey: services.UserCreatedEventID, Enabled: true, UserIDs: []uint{f.User.ID()}}))
	users := persistence.NewUserRepository(persistence.NewUploadRepository())
	seqs := map[string]int64{}
	for _, name := range []string{"Before", "After"} {
		u, err := users.Create(ctx, user.New("Cutover", name, internet.MustParseEmail(uuid.NewString()+"@example.com"), user.UILanguageEN, user.WithTenantID(f.TenantID())))
		require.NoError(t, err)
		var seq int64
		require.NoError(t, f.Pool.QueryRow(context.Background(), `
			INSERT INTO extruntime.outbox_events (id, tenant_id, event, subject_entity, subject_key, payload, initiator_user_id)
			VALUES (gen_random_uuid(), $1, $2, 'core.user', $3, $4, $5) RETURNING seq`,
			f.TenantID(), services.UserCreatedEventID, fmt.Sprint(u.ID()), userCreatedPayload(u.ID(), u.FirstName(), u.LastName()), int64(f.User.ID())).Scan(&seq))
		seqs[name] = seq
	}
	cutovers := persistence.NewNotificationCutoverRepository()
	require.NoError(t, composables.InTx(ctx, func(txCtx context.Context) error {
		if err := cutovers.Lock(txCtx, f.TenantID()); err != nil {
			return err
		}
		created, err := cutovers.Create(txCtx, notifications.Cutover{TenantID: f.TenantID(), Seq: seqs["Before"], Events: map[string]int64{services.UserCreatedEventID: seqs["Before"]}})
		require.True(t, created)
		return err
	}))
	d, err := events.NewDispatcher(events.Config{
		DB: f.Pool,
		Consumers: events.StaticConsumers(services.NewNotificationOutboxBridge(router.Catalog(), dispatch, services.WithNotificationCutovers(cutovers, notifications.GraphRoutedFunc(func(_ context.Context, key string) (bool, error) {
			return key == services.UserCreatedEventID, nil
		})))),
		Subjects: host.SubjectLoaderFunc(func(context.Context, uuid.UUID, int64, spi.SubjectKind) (spi.Subject, error) {
			return spi.Subject{}, events.ErrNoSubject
		}),
	})
	require.NoError(t, err)
	_, err = d.RunOnce(deliveryCtx(f))
	require.NoError(t, err)
	processAll(t, ctx, dispatch)
	var bodies []string
	rows, err := f.Pool.Query(context.Background(), `SELECT body FROM core.notifications WHERE tenant_id = $1 AND event_key = $2 ORDER BY body`, f.TenantID(), services.UserCreatedEventID)
	require.NoError(t, err)
	for rows.Next() {
		var b string
		require.NoError(t, rows.Scan(&b))
		bodies = append(bodies, b)
	}
	rows.Close()
	require.Equal(t, []string{"Cutover Before"}, bodies, "the row after the cutover is left to the graphs")

	// A second cutover of the tenant is refused; deleting it returns every row to the rules.
	require.NoError(t, composables.InTx(ctx, func(txCtx context.Context) error {
		created, err := cutovers.Create(txCtx, notifications.Cutover{TenantID: f.TenantID(), Seq: seqs["After"]})
		require.False(t, created)
		if err != nil {
			return err
		}
		deleted, err := cutovers.Delete(txCtx, f.TenantID())
		require.True(t, deleted)
		return err
	}))
}

// An event a graph can start on that the tenant's cutover did not hand over (it became one after the
// migration) stays on the rules: every row of it is theirs until a trigger delivering it is enabled, which
// hands it over at the trigger's position (#1351).
func TestNotificationOutboxBridge_KeepsAnEventTheCutoverDidNotHandOver(t *testing.T) {
	f, ctx := setupUserCreatedNotification(t)
	router := itf.GetService[services.NotificationRoutingService](f)
	dispatch := itf.GetService[services.NotificationDispatchService](f)
	require.NoError(t, router.SaveRule(ctx, notifications.Rule{EventKey: services.UserCreatedEventID, Enabled: true, UserIDs: []uint{f.User.ID()}}))
	users := persistence.NewUserRepository(persistence.NewUploadRepository())
	outbox := func(name string) int64 {
		u, err := users.Create(ctx, user.New("Handoff", name, internet.MustParseEmail(uuid.NewString()+"@example.com"), user.UILanguageEN, user.WithTenantID(f.TenantID())))
		require.NoError(t, err)
		var seq int64
		require.NoError(t, f.Pool.QueryRow(context.Background(), `
			INSERT INTO extruntime.outbox_events (id, tenant_id, event, subject_entity, subject_key, payload, initiator_user_id)
			VALUES (gen_random_uuid(), $1, $2, 'core.user', $3, $4, $5) RETURNING seq`,
			f.TenantID(), services.UserCreatedEventID, fmt.Sprint(u.ID()), userCreatedPayload(u.ID(), u.FirstName(), u.LastName()), int64(f.User.ID())).Scan(&seq))
		return seq
	}
	cutovers := persistence.NewNotificationCutoverRepository()
	// The tenant's cutover predates the event: it hands over another one only.
	require.NoError(t, composables.InTx(ctx, func(txCtx context.Context) error {
		if err := cutovers.Lock(txCtx, f.TenantID()); err != nil {
			return err
		}
		created, err := cutovers.Create(txCtx, notifications.Cutover{TenantID: f.TenantID(), Events: map[string]int64{services.RoleCreatedEventID: 0}})
		require.True(t, created)
		return err
	}))
	before := outbox("Before")
	d, err := events.NewDispatcher(events.Config{
		DB: f.Pool,
		Consumers: events.StaticConsumers(services.NewNotificationOutboxBridge(router.Catalog(), dispatch, services.WithNotificationCutovers(cutovers, notifications.GraphRoutedFunc(func(_ context.Context, key string) (bool, error) {
			return true, nil // the second catalog: a graph can start on every event
		})))),
		Subjects: host.SubjectLoaderFunc(func(context.Context, uuid.UUID, int64, spi.SubjectKind) (spi.Subject, error) {
			return spi.Subject{}, events.ErrNoSubject
		}),
	})
	require.NoError(t, err)
	_, err = d.RunOnce(deliveryCtx(f))
	require.NoError(t, err)
	processAll(t, ctx, dispatch)

	// A trigger delivering the event is enabled: the event is handed over at the trigger's position.
	require.NoError(t, composables.InTx(ctx, func(txCtx context.Context) error {
		if err := cutovers.Lock(txCtx, f.TenantID()); err != nil {
			return err
		}
		return cutovers.HandOff(txCtx, f.TenantID(), map[string]int64{services.UserCreatedEventID: before})
	}))
	outbox("After")
	_, err = d.RunOnce(deliveryCtx(f))
	require.NoError(t, err)
	processAll(t, ctx, dispatch)

	var bodies []string
	rows, err := f.Pool.Query(context.Background(), `SELECT body FROM core.notifications WHERE tenant_id = $1 AND event_key = $2 ORDER BY body`, f.TenantID(), services.UserCreatedEventID)
	require.NoError(t, err)
	for rows.Next() {
		var b string
		require.NoError(t, rows.Scan(&b))
		bodies = append(bodies, b)
	}
	rows.Close()
	require.Equal(t, []string{"Handoff Before"}, bodies, "the rules keep the event until it is handed over, the graphs take it after")
	c, found, err := cutovers.Get(composables.WithPool(ctx, f.Pool), f.TenantID())
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, map[string]int64{services.RoleCreatedEventID: 0, services.UserCreatedEventID: before}, c.Events)
}

// A graph's step delivers an outbox row only when the tenant's cutover handed the row's event to the graphs
// before it: a row the bridge delivers by the rules (below the hand-over, or of an event not handed over)
// queues nothing for the graph, so a trigger kept from before the hand-over never repeats it (#1351).
func TestNotificationGraphs_DeliverOnlyRowsHandedToGraphs(t *testing.T) {
	f, ctx := setupUserCreatedNotification(t)
	dispatch := itf.GetService[services.NotificationDispatchService](f)
	alice := graphRecipient(t, f, ctx, "Alice")
	outbox := func(key string) (notifications.Event, int64) {
		ev := graphEvent(t, f, key, json.RawMessage(`{"roleId":"9","name":"Underwriters"}`), notifications.SubjectReference{})
		var seq int64
		require.NoError(t, f.Pool.QueryRow(context.Background(), `
			INSERT INTO extruntime.outbox_events (id, tenant_id, event, subject_entity, subject_key, payload)
			VALUES ($1, $2, $3, 'core.role', '9', $4) RETURNING seq`, ev.ID, f.TenantID(), key, ev.Payload).Scan(&seq))
		return ev, seq
	}
	before, at := outbox(services.RoleCreatedEventID)
	after, _ := outbox(services.RoleCreatedEventID)
	other, _ := outbox(services.RolePermissionGrantedEventID)
	cutovers := persistence.NewNotificationCutoverRepository()
	require.NoError(t, composables.InTx(ctx, func(txCtx context.Context) error {
		if err := cutovers.Lock(txCtx, f.TenantID()); err != nil {
			return err
		}
		_, err := cutovers.Create(txCtx, notifications.Cutover{TenantID: f.TenantID(), Seq: at, Events: map[string]int64{services.RoleCreatedEventID: at}})
		return err
	}))
	sender := services.NewHandedOverRuleSender(dispatch, cutovers, notifications.GraphRoutedFunc(func(context.Context, string) (bool, error) { return true, nil }))
	send := func(ev notifications.Event, source string, seq int64) notifications.RuleReceipt {
		var receipt notifications.RuleReceipt
		require.NoError(t, composables.InTx(ctx, func(txCtx context.Context) error {
			var err error
			receipt, err = sender.EnqueueRule(txCtx, notifications.RuleDelivery{Event: ev, Rule: notifications.Rule{UserIDs: []uint{alice.ID()}}, Source: source, Seq: seq})
			return err
		}))
		return receipt
	}
	require.Zero(t, send(before, "automation:a:deliver", 0).Recipients, "a row at the hand-over is the rules'")
	require.Equal(t, 1, send(after, "automation:a:deliver", 0).Recipients, "a row after it is the graphs'")
	require.Zero(t, send(other, "automation:a:deliver", 0).Recipients, "an event not handed over is the rules'")
	// A step delayed past the outbox retention: the position kept with its run decides.
	pruned := graphEvent(t, f, services.RoleCreatedEventID, json.RawMessage(`{"roleId":"9","name":"Underwriters"}`), notifications.SubjectReference{})
	require.Zero(t, send(pruned, "automation:b:deliver", at).Recipients, "a pruned row the rules delivered stays theirs")
	require.Equal(t, 1, send(pruned, "automation:c:deliver", at+1).Recipients, "a pruned row after the hand-over is the graphs'")
	gone := graphEvent(t, f, services.RoleCreatedEventID, json.RawMessage(`{"roleId":"9","name":"Underwriters"}`), notifications.SubjectReference{})
	require.Zero(t, send(gone, "automation:d:deliver", 0).Recipients, "a pruned row without a kept position is left to the rules")
	test := graphEvent(t, f, services.RoleCreatedEventID, json.RawMessage(`{"roleId":"9","name":"Underwriters"}`), notifications.SubjectReference{})
	require.Equal(t, 1, send(test, "test:deliver:1", 0).Recipients, "a test of the node goes through")
	var jobs int
	require.NoError(t, f.Pool.QueryRow(context.Background(), `SELECT count(*) FROM core.notification_dispatches WHERE tenant_id = $1 AND source <> ''`, f.TenantID()).Scan(&jobs))
	require.Equal(t, 3, jobs, "only the graphs' rows and the test queued")
}
