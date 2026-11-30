package automations

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/iota-uz/iota-sdk/modules/automations/notifygraphs"
	"github.com/iota-uz/iota-sdk/modules/automations/presentation/graphs"
	"github.com/iota-uz/iota-sdk/modules/core/notifications"
	corePerms "github.com/iota-uz/iota-sdk/modules/core/permissions"
	coreservices "github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/composition"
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

// notificationGraphs is the service of the section «Notifications» and of the rule migration, nil when the
// composition has no engine or no core notification stack.
func (c *component) notificationGraphs(container *composition.Container) (*notifygraphs.Service, error) {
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
	return notifygraphs.New(notifygraphs.Config{
		DB: db, Engine: rt.Service(), Migrations: rt.Migrations(), Definitions: definitions, Rules: router, Names: router,
		Cutovers: cutovers, Subjects: subjects, Sender: sender, Logger: slog.Default(),
		ManagePermission: corePerms.NotificationRulesManage.Name(), ReadPermission: corePerms.NotificationRulesRead.Name(),
	})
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

