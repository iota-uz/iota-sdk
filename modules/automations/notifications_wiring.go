package automations

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/iota-uz/iota-sdk/modules/automations/notifygraphs"
	"github.com/iota-uz/iota-sdk/modules/automations/presentation/graphs"
	"github.com/iota-uz/iota-sdk/modules/core/notifications"
	corePerms "github.com/iota-uz/iota-sdk/modules/core/permissions"
	corecontrollers "github.com/iota-uz/iota-sdk/modules/core/presentation/controllers"
	coreservices "github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/automation/catalog"
	"github.com/iota-uz/iota-sdk/pkg/clienthost"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/events"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/host"
)

// WithoutNotificationRuleMigration keeps this process from migrating the tenants' notification rules into
// notification graphs (#1351). By default a process that runs the engine's background work migrates every
// tenant without a cutover when it starts and every few hours after (a tenant created meanwhile); a tenant
// that was rolled back (notifygraphs.Service.Rollback) stays on rule routing.
func WithoutNotificationRuleMigration() Option {
	return func(c *component) { c.noRuleMigration = true }
}

// notificationRuleMigrationInterval is how often the migration looks for tenants without a cutover.
const notificationRuleMigrationInterval = 6 * time.Hour

// NotificationGraphs holds the service of the section «Notifications» and of the rule migration
// (Migrate, MigrateAll, Rollback); Service is nil when the composition has no engine or no core notification
// stack.
type NotificationGraphs struct {
	Service *notifygraphs.Service
}

// routedEvents is notifications.GraphRoutedEvents over the automation catalog: an event a graph can start on
// (in the catalog and not a signal for waiting nodes). The set is read from the system view again when a
// registration changed the catalog (catalog.Revisioned), else at most once a minute: the native events are
// registered when the application starts.
type routedEvents struct {
	reg catalog.Registry
	mu  sync.Mutex
	at  time.Time
	rev uint64
	set map[string]bool
}

const routedEventsTTL = time.Minute

func (r *routedEvents) GraphRouted(ctx context.Context, eventKey string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var rev uint64
	rv, revisioned := r.reg.(catalog.Revisioned)
	if revisioned {
		rev = rv.Revision()
	}
	if r.set == nil || (revisioned && rev != r.rev) || (!revisioned && time.Since(r.at) > routedEventsTTL) {
		view, err := r.reg.ForTenant(ctx, uuid.Nil)
		if err != nil {
			return false, err
		}
		set := make(map[string]bool, len(view.Catalog.Events))
		for key, spec := range view.Catalog.Events {
			if !spec.NoTrigger {
				set[key] = true
			}
		}
		r.set, r.at, r.rev = set, time.Now(), rev
	}
	return r.set[eventKey], nil
}

// provideNotificationGraphs provides NotificationGraphs and the events the graphs deliver after a cutover.
func (c *component) provideNotificationGraphs(b *composition.Builder) {
	composition.Provide[notifications.GraphRoutedEvents](b, func(container *composition.Container) (notifications.GraphRoutedEvents, error) {
		reg, err := composition.Resolve[catalog.Registry](container)
		if err != nil {
			return nil, err
		}
		return &routedEvents{reg: reg}, nil
	})
	composition.Provide[*NotificationGraphs](b, func(container *composition.Container) (*NotificationGraphs, error) {
		svc, err := c.buildNotificationGraphs(container)
		if err != nil {
			return nil, err
		}
		return &NotificationGraphs{Service: svc}, nil
	})
}

// notificationGraphs is the composition's service; nil without one.
func (c *component) notificationGraphs(container *composition.Container) (*notifygraphs.Service, error) {
	if !composition.Has[*NotificationGraphs](container) {
		return nil, nil //nolint:nilnil // not provided: no section
	}
	h, err := composition.Resolve[*NotificationGraphs](container)
	if err != nil {
		return nil, err
	}
	return h.Service, nil
}

func (c *component) buildNotificationGraphs(container *composition.Container) (*notifygraphs.Service, error) {
	rt, err := c.runtime(container)
	if err != nil || rt == nil {
		return nil, err
	}
	if !composition.Has[*coreservices.NotificationRoutingService](container) || !composition.Has[*notifications.Catalog](container) ||
		!composition.Has[notifications.CutoverRepository](container) {
		return nil, nil //nolint:nilnil // no notification stack: no section
	}
	db, err := composition.Resolve[*pgxpool.Pool](container)
	if err != nil {
		return nil, err
	}
	router, err := composition.Resolve[*coreservices.NotificationRoutingService](container)
	if err != nil {
		return nil, err
	}
	definitions, err := composition.Resolve[*notifications.Catalog](container)
	if err != nil {
		return nil, err
	}
	cutovers, err := composition.Resolve[notifications.CutoverRepository](container)
	if err != nil {
		return nil, err
	}
	var sender notifications.AudienceSender
	if composition.Has[notifications.AudienceSender](container) {
		if sender, err = composition.Resolve[notifications.AudienceSender](container); err != nil {
			return nil, err
		}
	}
	var subjects host.SubjectLoader
	if composition.Has[host.SubjectLoader](container) {
		if subjects, err = composition.Resolve[host.SubjectLoader](container); err != nil {
			return nil, err
		}
	}
	routed, err := composition.Resolve[notifications.GraphRoutedEvents](container)
	if err != nil {
		return nil, err
	}
	// A rollback hands the rows the graphs have not routed to the rules: the outbox bridge without the cutover.
	var redeliver func(context.Context, pgx.Tx, events.Envelope) error
	if composition.Has[*coreservices.NotificationDispatchService](container) {
		dispatch, err := composition.Resolve[*coreservices.NotificationDispatchService](container)
		if err != nil {
			return nil, err
		}
		bridge := coreservices.NewNotificationOutboxBridge(definitions, dispatch)
		redeliver = func(ctx context.Context, tx pgx.Tx, ev events.Envelope) error {
			return bridge.Deliver(composables.WithTx(composables.WithTenantID(ctx, ev.TenantID), tx), tx, ev)
		}
	}
	return notifygraphs.New(notifygraphs.Config{
		Routed: routed, Redeliver: redeliver, BridgeConsumerID: coreservices.NotificationOutboxConsumerID,
		DB: db, Engine: rt.Service(), Migrations: rt.Migrations(), Definitions: definitions, Rules: router, Names: router,
		Cutovers: cutovers, Subjects: subjects, Sender: sender, Logger: slog.Default(),
		ManagePermission: corePerms.NotificationRulesManage.Name(), ReadPermission: corePerms.NotificationRulesRead.Name(),
	})
}

// graphsHost is the client host bundle the automations pages are rendered with: the application's
// (WithHostManifest), else the module's embedded one. The pages, and the section «Notifications» with them,
// are mounted only with one.
func (c *component) graphsHost() (*clienthost.Manifest, http.Handler, error) {
	if c.host != nil {
		return c.host, nil, nil
	}
	bundle, err := graphs.DefaultBundle()
	if err != nil {
		return nil, nil, err
	}
	return &bundle.Manifest, bundle.Handler, nil
}

// provideNotificationGraphsPage tells core where /settings/notifications leads: the section, when this
// composition mounts it (the graphs bundle loads and the section's service exists), else nowhere (core then
// leads to the channels page).
func (c *component) provideNotificationGraphsPage(b *composition.Builder) {
	composition.Provide[*corecontrollers.NotificationGraphsPage](b, func(container *composition.Container) (*corecontrollers.NotificationGraphsPage, error) {
		svc, err := c.notificationGraphs(container)
		if err != nil {
			return nil, err
		}
		host, _, hostErr := c.graphsHost()
		return notificationGraphsPage(host != nil && hostErr == nil, svc != nil, c.automationsPath), nil
	})
}

// notificationGraphsPage is the page of the section when both the graphs pages and the section are mounted;
// nil otherwise.
func notificationGraphsPage(pagesMounted, section bool, automationsPath string) *corecontrollers.NotificationGraphsPage {
	if !pagesMounted || !section {
		return nil
	}
	if automationsPath == "" {
		automationsPath = graphs.DefaultPath
	}
	return &corecontrollers.NotificationGraphsPage{Path: automationsPath + graphs.NotificationsPath}
}

// notificationsSection is the section «Notifications» of the automations pages; nil without the service.
func (c *component) notificationsSection(container *composition.Container) (*graphs.Notifications, error) {
	svc, err := c.notificationGraphs(container)
	if err != nil || svc == nil {
		return nil, err
	}
	router, err := composition.Resolve[*coreservices.NotificationRoutingService](container)
	if err != nil {
		return nil, err
	}
	return &graphs.Notifications{
		Catalog: svc, Recipients: recipientDirectory{router}, Manage: corePerms.NotificationRulesManage, Read: corePerms.NotificationRulesRead,
		ChannelsPath: "/settings/notifications/channels",
	}, nil
}

// contributeRuleMigration runs the rule migration in a process that runs the engine's background work.
func (c *component) contributeRuleMigration(b *composition.Builder) {
	if c.noRuleMigration || c.noEngine || c.noBackground {
		return
	}
	bc := b.Context()
	if !bc.HasCapability(composition.CapabilityAPI) && !bc.HasCapability(composition.CapabilityWorker) {
		return
	}
	composition.ContributeHooks(b, func(container *composition.Container) ([]composition.Hook, error) {
		svc, err := c.notificationGraphs(container)
		if err != nil || svc == nil {
			return nil, err
		}
		return []composition.Hook{{Name: "automations.notification-rule-migration", Start: func(ctx context.Context) (composition.StopFn, error) {
			ctx, cancel := context.WithCancel(composition.LifecycleContext(ctx))
			done := make(chan struct{})
			go func() {
				defer close(done)
				ticker := time.NewTicker(notificationRuleMigrationInterval)
				defer ticker.Stop()
				for {
					if _, err := svc.MigrateAll(ctx); err != nil && ctx.Err() == nil {
						slog.Default().Error("automations: the notification rule migration failed for some tenants", "error", err)
					}
					select {
					case <-ctx.Done():
						return
					case <-ticker.C:
					}
				}
			}()
			return func(context.Context) error {
				cancel()
				<-done
				return nil
			}, nil
		}}}, nil
	})
}

// recipientDirectory is graphs.RecipientDirectory over the core notification routing service.
type recipientDirectory struct {
	router *coreservices.NotificationRoutingService
}

var _ graphs.RecipientDirectory = recipientDirectory{}

func recipientOptions(list []notifications.Recipient) []graphs.RecipientOption {
	out := make([]graphs.RecipientOption, 0, len(list))
	for _, r := range list {
		out = append(out, graphs.RecipientOption{ID: strconv.FormatUint(uint64(r.ID), 10), Label: r.Name, Hint: r.Hint})
	}
	return out
}

func (d recipientDirectory) Users(ctx context.Context, query string, offset int) ([]graphs.RecipientOption, bool, error) {
	page, err := d.router.SearchRecipients(ctx, query, offset)
	if err != nil {
		return nil, false, err
	}
	return recipientOptions(page.Items), page.HasMore, nil
}

func (d recipientDirectory) UsersByIDs(ctx context.Context, ids []uint) ([]graphs.RecipientOption, error) {
	list, err := d.router.RecipientsByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	return recipientOptions(list), nil
}

func (d recipientDirectory) Groups(ctx context.Context) ([]graphs.RecipientOption, error) {
	list, err := d.router.Groups(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]graphs.RecipientOption, 0, len(list))
	for _, g := range list {
		out = append(out, graphs.RecipientOption{ID: g.ID.String(), Label: g.Name})
	}
	return out, nil
}

func (d recipientDirectory) Roles(ctx context.Context) ([]graphs.RecipientOption, error) {
	list, err := d.router.Roles(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]graphs.RecipientOption, 0, len(list))
	for _, r := range list {
		out = append(out, graphs.RecipientOption{ID: fmt.Sprint(r.ID), Label: r.Name})
	}
	return out, nil
}

func (d recipientDirectory) Channels(ctx context.Context, language string) ([]graphs.ChannelOption, error) {
	specs, err := d.router.ChannelSpecs(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]graphs.ChannelOption, 0, len(specs))
	for _, s := range specs {
		label := notifications.Localized(s.Label, language)
		if label == "" {
			label = string(s.Channel)
		}
		out = append(out, graphs.ChannelOption{Key: string(s.Channel), Label: label})
	}
	return out, nil
}
