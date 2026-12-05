package services

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/notification"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/notifications"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/filterq"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

type NotificationDelivery interface {
	Deliver(context.Context, notification.Notification) (notification.Notification, error)
}
type NotificationRecipients interface {
	GetByIDs(context.Context, []uint) ([]user.User, error)
}

// RecipientPage is one page of the recipient picker.
type RecipientPage struct {
	Items   []notifications.Recipient
	HasMore bool
}

const recipientPageSize = 20

type NotificationRoutingService struct {
	catalog   *notifications.Catalog
	rules     notifications.RuleRepository
	users     NotificationRecipients
	delivery  NotificationDelivery
	audience  notifications.AudienceRepository
	directory notifications.RecipientDirectory
	channels  *NotificationChannelService
	platform  *NotificationPlatform
}

// WithChannels enables external channels; without it every rule is in-app only.
func (s *NotificationRoutingService) WithChannels(channels *NotificationChannelService) *NotificationRoutingService {
	s.channels = channels
	return s
}

// UserChannels returns the channels each user opted out of.
func (s *NotificationRoutingService) UserChannels(ctx context.Context, ids []uint) (map[uint][]notifications.Channel, error) {
	if s.channels == nil {
		return map[uint][]notifications.Channel{}, nil
	}
	return s.channels.Disabled(ctx, ids)
}

// SetUserChannels stores which channels a user wants. The user must be someone
// who can receive notifications in the current tenant.
func (s *NotificationRoutingService) SetUserChannels(ctx context.Context, userID uint, enabled []notifications.Channel) error {
	const op = "NotificationRoutingService.SetUserChannels"
	available, err := s.directory.GetByIDs(ctx, []uint{userID})
	if err != nil {
		return serrors.Wrap(op, err)
	}
	if len(available) != 1 || s.channels == nil {
		return serrors.New(serrors.Invalid, "invalid recipient").WithOp(op)
	}
	return s.channels.SetEnabled(ctx, userID, enabled)
}

// Channels lists the channels a rule of the tenant in ctx can select.
func (s *NotificationRoutingService) Channels(ctx context.Context) ([]notifications.Channel, error) {
	if s.channels == nil {
		return []notifications.Channel{notifications.ChannelInApp}, nil
	}
	return s.channels.Available(ctx)
}

// ChannelSpecs lists the specs of the channels of Channels.
func (s *NotificationRoutingService) ChannelSpecs(ctx context.Context) ([]notifications.ChannelSpec, error) {
	if s.channels == nil {
		return notifications.BuiltinChannelSpecs()[:1], nil
	}
	return s.channels.AvailableSpecs(ctx)
}

// ChannelRegistry is the registry of the channel service (nil without one).
func (s *NotificationRoutingService) ChannelRegistry() notifications.ChannelRegistry {
	if s.channels == nil {
		return nil
	}
	return s.channels.Registry()
}

func NewNotificationRoutingService(catalog *notifications.Catalog, rules notifications.RuleRepository, users user.Repository, delivery NotificationDelivery, audience notifications.AudienceRepository, directory notifications.RecipientDirectory) *NotificationRoutingService {
	return &NotificationRoutingService{catalog: catalog, rules: rules, users: users, delivery: delivery, audience: audience, directory: directory}
}
func (s *NotificationRoutingService) Catalog() *notifications.Catalog { return s.catalog }
func (s *NotificationRoutingService) Rule(ctx context.Context, key string) (notifications.Rule, error) {
	rule, err := s.rules.Get(ctx, key)
	if err != nil {
		return rule, err
	}
	if definition, ok := s.catalog.Get(key); ok && !rule.Configured && !rule.Enabled && len(definition.DefaultRecipientKeys) > 0 {
		rule.Enabled = true
		rule.RecipientKeys = append([]string{}, definition.DefaultRecipientKeys...)
	}
	return rule, nil
}

// SearchRecipients returns one page of the people a rule can name individually.
func (s *NotificationRoutingService) SearchRecipients(ctx context.Context, search string, offset int) (RecipientPage, error) {
	return s.FilterRecipients(ctx, search, nil, offset)
}

// FilterRecipients is SearchRecipients narrowed by filters on the
// notifications.RecipientFilter* fields (role, group, turned-off channel).
func (s *NotificationRoutingService) FilterRecipients(ctx context.Context, search string, filters filterq.FilterSet, offset int) (RecipientPage, error) {
	items, err := s.directory.Search(ctx, notifications.RecipientQuery{Search: search, Limit: recipientPageSize + 1, Offset: offset, Filters: filters})
	if err != nil {
		return RecipientPage{}, err
	}
	if len(items) > recipientPageSize {
		return RecipientPage{Items: items[:recipientPageSize], HasMore: true}, nil
	}
	return RecipientPage{Items: items}, nil
}

// RecipientsByIDs returns the available people among ids.
func (s *NotificationRoutingService) RecipientsByIDs(ctx context.Context, ids []uint) ([]notifications.Recipient, error) {
	return s.directory.GetByIDs(ctx, ids)
}
func (s *NotificationRoutingService) SaveRule(ctx context.Context, rule notifications.Rule) error {
	const op = "NotificationRoutingService.SaveRule"
	definition, ok := s.catalog.Get(rule.EventKey)
	if !ok {
		return serrors.New(serrors.Invalid, "unknown notification event").WithOp(op)
	}
	tenant, err := composables.UseTenantID(ctx)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	if len(rule.UserIDs)+len(rule.GroupIDs)+len(rule.RoleIDs)+len(rule.RecipientKeys) > 1000 {
		return serrors.New(serrors.Invalid, "too many recipients").WithOp(op)
	}
	seen := map[uint]bool{}
	for _, id := range rule.UserIDs {
		if id == 0 || seen[id] {
			return serrors.New(serrors.Invalid, "invalid or duplicate recipient").WithOp(op)
		}
		seen[id] = true
	}
	if rule.Enabled && len(rule.UserIDs)+len(rule.GroupIDs)+len(rule.RoleIDs)+len(rule.RecipientKeys) == 0 {
		return serrors.New(serrors.Invalid, "enabled event requires recipients").WithOp(op)
	}
	if rule.Level != "" && !rule.Level.Valid() {
		return serrors.New(serrors.Invalid, "invalid notification level").WithOp(op)
	}
	if err := s.validateChannels(ctx, rule.Channels); err != nil {
		return err
	}
	keys := map[string]bool{}
	for _, key := range definition.RecipientKeys {
		keys[key.Key] = true
	}
	for _, key := range rule.RecipientKeys {
		if !keys[key] {
			return serrors.New(serrors.Invalid, "invalid or duplicate event recipient").WithOp(op)
		}
		delete(keys, key)
	}
	users, err := s.users.GetByIDs(ctx, rule.UserIDs)

	if err != nil {
		return serrors.Wrap(op, err)
	}
	if len(users) != len(rule.UserIDs) {
		return serrors.New(serrors.Invalid, "invalid recipient").WithOp(op)
	}
	for _, u := range users {
		if u.TenantID() != tenant || u.IsBlocked() || u.Type() != user.TypeUser || u.Status() != user.StatusActive {
			return serrors.New(serrors.Invalid, "invalid recipient").WithOp(op)
		}
	}
	available, err := s.directory.GetByIDs(ctx, rule.UserIDs)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	if len(available) != len(rule.UserIDs) {
		return serrors.New(serrors.Invalid, "invalid recipient").WithOp(op)
	}
	if err := s.validateAudience(ctx, rule); err != nil {
		return serrors.Wrap(op, err)
	}
	return s.rules.Save(ctx, rule)
}
func (s *NotificationRoutingService) Publish(ctx context.Context, event notifications.Event) (int, error) {
	event, err := s.catalog.Normalize(event)
	if err != nil {
		return 0, serrors.New(serrors.Invalid, err.Error()).WithOp("NotificationRoutingService.Publish")
	}
	if err := checkRuleIdentity(event); err != nil {
		return 0, err
	}
	rule, ids, err := s.ResolveRecipients(ctx, event)
	if err != nil {
		return 0, err
	}
	return s.DeliverRecipients(ctx, event, rule, ids)
}
func (s *NotificationRoutingService) ResolveRecipients(ctx context.Context, event notifications.Event) (notifications.Rule, []uint, error) {
	const op = "NotificationRoutingService.ResolveRecipients"
	rule := notifications.Rule{}
	tenant, err := composables.UseTenantID(ctx)
	if err != nil {
		return rule, nil, serrors.Wrap(op, err)
	}
	event, err = s.catalog.Normalize(event)
	if err != nil || tenant != event.TenantID {
		return rule, nil, serrors.New(serrors.Invalid, "invalid notification event envelope").WithOp(op)
	}
	definition, _ := s.catalog.For(event)
	if definition.Event != nil {
		// The initiator of a committed business event is historical
		// attribution: the event happened even if that user has since been
		// deleted or is not a member of the tenant. Such an actor is left out
		// of the semantic recipients, and the other recipients still resolve.
		available, err := s.actorAvailable(ctx, event)
		if err != nil {
			return rule, nil, serrors.Wrap(op, err)
		}
		if !available {
			event.ActorUserID = 0
		}
	} else if err := s.validateActor(ctx, event); err != nil {
		return rule, nil, err
	}
	rule, err = s.rules.Get(ctx, event.Key)
	if err != nil {
		return rule, nil, serrors.Wrap(op, err)
	}
	if !rule.Configured && !rule.Enabled && len(definition.DefaultRecipientKeys) > 0 {
		rule.Enabled = true
		rule.RecipientKeys = append([]string{}, definition.DefaultRecipientKeys...)
	}
	if !rule.Enabled {
		return rule, nil, nil
	}
	ids, err := s.ruleAudience(ctx, event, rule)
	return rule, ids, err
}

// ResolveRule resolves the audience of a rule a producer names (a graph's
// notifications.deliver_rule node) for an event, as ResolveRecipients does for
// the tenant's stored rule.
func (s *NotificationRoutingService) ResolveRule(ctx context.Context, event notifications.Event, rule notifications.Rule) ([]uint, error) {
	const op = "NotificationRoutingService.ResolveRule"
	tenant, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	event, err = s.catalog.Normalize(event)
	if err != nil || tenant != event.TenantID {
		return nil, serrors.New(serrors.Invalid, "invalid notification event envelope").WithOp(op)
	}
	// As for a committed business event of the outbox: an actor who has left
	// the tenant is left out of the participants.
	available, err := s.actorAvailable(ctx, event)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	if !available {
		event.ActorUserID = 0
	}
	if !rule.Enabled {
		return nil, nil
	}
	return s.ruleAudience(ctx, event, rule)
}

// ruleAudience expands the recipients of an enabled rule for an event.
func (s *NotificationRoutingService) ruleAudience(ctx context.Context, event notifications.Event, rule notifications.Rule) ([]uint, error) {
	const op = "NotificationRoutingService.ruleAudience"
	// Named people are filtered through the rule's directory; the shared
	// resolver expands groups, roles and the event's own participants.
	var userIDs []uint
	if len(rule.UserIDs) > 0 {
		named, err := s.directory.GetByIDs(ctx, rule.UserIDs)
		if err != nil {
			return nil, serrors.Wrap(op, err)
		}
		userIDs = make([]uint, 0, len(named))
		for _, recipient := range named {
			userIDs = append(userIDs, recipient.ID)
		}
	}
	audience := notifications.Audience{Users: userIDs, Groups: rule.GroupIDs, Roles: rule.RoleIDs, Participants: rule.RecipientKeys}
	resolved, err := s.audienceResolver(false).Resolve(ctx, audience, &event)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	for _, skipped := range resolved.Skipped {
		if skipped.Reason == notifications.SkipUnknownParticipant {
			return nil, serrors.New(serrors.Invalid, "unknown event recipient").WithOp(op)
		}
	}
	return resolved.UserIDs, nil
}

// userStates adapts NotificationRecipients for an AudienceRepository that
// cannot report user states in one query.
type userStates struct{ users NotificationRecipients }

func (u userStates) UserStates(ctx context.Context, ids []uint) ([]notifications.UserState, error) {
	tenant, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, err
	}
	list, err := u.users.GetByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	states := make([]notifications.UserState, 0, len(list))
	for _, usr := range list {
		if usr.TenantID() != tenant {
			continue
		}
		states = append(states, notifications.UserState{ID: usr.ID(), Active: !usr.IsBlocked() && usr.Type() == user.TypeUser && usr.Status() == user.StatusActive})
	}
	return states, nil
}

// audienceResolver builds the shared resolver over the service's sources.
// checkUsers drops unavailable named users; rule mode leaves that to its
// directory.
func (s *NotificationRoutingService) audienceResolver(checkUsers bool) *notifications.AudienceResolver {
	var users notifications.AudienceUsers
	if checkUsers {
		if batch, ok := s.audience.(notifications.AudienceUsers); ok {
			users = batch
		} else {
			users = userStates{s.users}
		}
	}
	var contacts *notifications.ContactResolvers
	if s.platform != nil {
		contacts = s.platform.Contacts
	}
	return notifications.NewAudienceResolver(s.catalog, s.audience, users, contacts)
}

// DeliverRecipients delivers a rule-mode event to user recipients.
func (s *NotificationRoutingService) DeliverRecipients(ctx context.Context, event notifications.Event, rule notifications.Rule, ids []uint) (int, error) {
	return s.deliverUsers(ctx, event, rule, ids, notifications.NoticeRule, false)
}

// WithPlatform installs the notice store, renderers, contact resolvers and
// access hooks. It is required for delivery.
func (s *NotificationRoutingService) WithPlatform(platform *NotificationPlatform) *NotificationRoutingService {
	s.platform = platform
	return s
}

// eventIdentity is the dedupe identity of an event within its key.
func eventIdentity(event notifications.Event) string {
	if event.DedupeKey != "" {
		return event.DedupeKey
	}
	return event.ID
}

// addressedPrefix starts the identity of every explicit and audience send.
const addressedPrefix = "addressed:"

// checkRuleIdentity refuses a new rule-mode event in the addressed identity
// namespace: notices and jobs are unique per event key and identity, not per
// mode, so such an event could take the place of an audience send. Only new
// rule events are checked; jobs accepted earlier keep being delivered.
func checkRuleIdentity(event notifications.Event) error {
	if strings.HasPrefix(eventIdentity(event), addressedPrefix) {
		return serrors.New(serrors.Invalid, "the addressed: identity prefix is reserved for explicit sends").WithOp("NotificationRoutingService.checkRuleIdentity")
	}
	return nil
}

// ensureNotice stores the notice instance in the current transaction.
func (s *NotificationRoutingService) ensureNotice(ctx context.Context, event notifications.Event, mode notifications.NoticeMode) (notifications.Notice, error) {
	const op serrors.Op = "NotificationRoutingService.ensureNotice"
	if s.platform == nil || s.platform.Notices == nil || s.platform.Renderers == nil {
		return notifications.Notice{}, serrors.New(serrors.FailedPrecondition, "notification platform is not configured").WithOp(op)
	}
	return s.platform.Notices.Ensure(ctx, notifications.Notice{
		TenantID: event.TenantID, EventKey: event.Key, Version: event.Version, SnapshotRef: event.SnapshotRef, EventID: eventIdentity(event),
		Mode: mode, Subject: event.Subject.Ref(), Producer: event.Producer, Event: event,
	})
}

func (s *NotificationRoutingService) levelFor(rule notifications.Rule, definition notifications.Definition) notification.Level {
	switch {
	case rule.Level != "":
		return rule.Level
	case definition.DefaultLevel != "":
		return definition.DefaultLevel
	}
	return notification.LevelInfo
}

// deliverUsers delivers to user recipients. stored is set for the event of a
// persisted dispatch job, which may be a legacy event (Catalog.NormalizeStored).
func (s *NotificationRoutingService) deliverUsers(ctx context.Context, event notifications.Event, rule notifications.Rule, ids []uint, mode notifications.NoticeMode, stored bool) (int, error) {
	const op = "NotificationRoutingService.DeliverRecipients"
	tenant, err := composables.UseTenantID(ctx)
	if err != nil {
		return 0, serrors.Wrap(op, err)
	}
	if stored {
		event, err = s.catalog.NormalizeStored(event)
	} else {
		event, err = s.catalog.Normalize(event)
	}
	if err != nil || tenant != event.TenantID {
		return 0, serrors.New(serrors.Invalid, "invalid notification event envelope").WithOp(op)
	}
	if !rule.Enabled {
		return 0, nil
	}
	definition, _ := s.catalog.For(event)
	users, err := s.users.GetByIDs(ctx, ids)
	if err != nil {
		return 0, serrors.Wrap(op, err)
	}
	level := s.levelFor(rule, definition)
	dedupe := eventIdentity(event)
	dedupe = event.Key + ":" + dedupe
	if len(dedupe) > 300 {
		dedupe = fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(dedupe)))
	}
	delivered := 0
	seen := map[uint]bool{}
	channels := rule.EffectiveChannels()
	var disabled map[uint][]notifications.Channel
	if s.channels != nil {
		disabled, err = s.channels.Disabled(ctx, ids)
		if err != nil {
			return 0, serrors.Wrap(op, err)
		}
	}
	// A missing adapter must not block the other channels: its deliveries are
	// recorded and retried by the channel service.
	for _, c := range channels {
		if !c.Valid() {
			return 0, serrors.New(serrors.Invalid, "invalid notification channel").WithOp(op)
		}
	}
	notice, err := s.ensureNotice(ctx, event, mode)
	if err != nil {
		return 0, serrors.Wrap(op, err)
	}
	for _, u := range users {
		if seen[u.ID()] || u.TenantID() != tenant || u.IsBlocked() || u.Type() != user.TypeUser || u.Status() != user.StatusActive || (definition.RequiredPermission != nil && !u.Can(definition.RequiredPermission)) {
			continue
		}
		seen[u.ID()] = true
		if definition.RecipientGuard != nil {
			allowed, err := definition.RecipientGuard(ctx, event, u)
			if err != nil {
				return delivered, serrors.Wrap(op, err)
			}
			if !allowed {
				continue
			}
		}
		userChannels := channels
		if len(disabled[u.ID()]) > 0 {
			userChannels = slices.DeleteFunc(slices.Clone(channels), func(c notifications.Channel) bool { return slices.Contains(disabled[u.ID()], c) })
			if len(userChannels) == 0 {
				continue
			}
		}
		language := string(u.UILanguage())
		if language == "" {
			language = "en"
		}
		recipient := notifications.UserAddressee(u.ID())
		base := notifications.Delivery{TenantID: tenant, NoticeID: notice.ID, EventKey: event.Key, EventID: notice.EventID, ContentVersion: event.Version, RecipientKind: notifications.RecipientUser, UserID: u.ID(), RecipientKey: recipient.Key(), Language: language, Level: level}
		if !event.Subject.IsZero() && s.platform.SubjectAccess != nil {
			allowed, err := s.platform.SubjectAccess.CanAccess(ctx, tenant, u, event.Subject.Ref())
			if err != nil {
				return delivered, serrors.Wrap(op, err)
			}
			if !allowed {
				// Visible per channel, never an inbox row or a provider call.
				denied := make([]notifications.Delivery, 0, len(userChannels))
				for _, channel := range userChannels {
					d := base
					d.Channel, d.Status, d.ErrorCode = channel, notifications.DeliverySkipped, notifications.ErrorCodeSubjectAccessDenied
					denied = append(denied, d)
				}
				if err := s.recordDeliveries(ctx, denied); err != nil {
					return delivered, serrors.Wrap(op, err)
				}
				continue
			}
		}
		userDeliveries := make([]notifications.Delivery, 0, len(userChannels))
		for _, channel := range userChannels {
			d := base
			d.Channel = channel
			if channel != notifications.ChannelInApp {
				// Targets, policy and content are resolved by the channel
				// worker after this transaction commits.
				d.Status = notifications.DeliveryUnresolved
				userDeliveries = append(userDeliveries, d)
				continue
			}
			content, err := s.platform.Renderers.Render(ctx, notifications.RenderRequest{Event: event, Channel: channel, Language: language})
			if err != nil {
				return delivered, serrors.Wrap(op, err)
			}
			// Every channel, not only in-app, must carry a safe internal link.
			n, err := notification.New(u.ID(), content.Title, content.Body, notification.WithTenantID(tenant), notification.WithEventKey(event.Key), notification.WithActionURL(content.ActionURL), notification.WithLevel(level), notification.WithDedupeKey(dedupe))
			if err != nil {
				return delivered, serrors.Wrap(op, err)
			}
			saved, err := s.delivery.Deliver(ctx, n)
			if err != nil {
				return delivered, serrors.Wrap(op, err)
			}
			d.Status, d.Content, d.InboxNotificationID = notifications.DeliverySent, content, saved.ID()
			d.Title, d.Body, d.ActionURL = truncateRunes(content.Title, 300), content.Body, content.ActionURL
			userDeliveries = append(userDeliveries, d)
		}
		// Recorded with the recipient's inbox write so a later failure cannot
		// leave a saved message without its delivery rows.
		if err := s.recordDeliveries(ctx, userDeliveries); err != nil {
			return delivered, serrors.Wrap(op, err)
		}
		delivered++
	}
	return delivered, nil
}

func (s *NotificationRoutingService) recordDeliveries(ctx context.Context, deliveries []notifications.Delivery) error {
	if len(deliveries) == 0 || s.channels == nil {
		return nil
	}
	return s.channels.Record(ctx, deliveries)
}

// deliverAddressees plans an explicit send to record and address recipients.
// It only stores intents: contacts, policy, content and providers are handled
// by the channel worker after commit. Missing addresses are recorded as visible
// no_address outcomes. Non-user recipients have no inbox, so in-app is skipped.
func (s *NotificationRoutingService) deliverAddressees(ctx context.Context, event notifications.Event, rule notifications.Rule, list []notifications.Addressee) (int, error) {
	const op = "NotificationRoutingService.deliverAddressees"
	tenant, err := composables.UseTenantID(ctx)
	if err != nil {
		return 0, serrors.Wrap(op, err)
	}
	event, err = s.catalog.NormalizeStored(event)
	if err != nil || tenant != event.TenantID {
		return 0, serrors.New(serrors.Invalid, "invalid notification event envelope").WithOp(op)
	}
	if !rule.Enabled || s.channels == nil {
		return 0, nil
	}
	definition, _ := s.catalog.For(event)
	level := s.levelFor(rule, definition)
	var external []notifications.Channel
	for _, c := range rule.EffectiveChannels() {
		if c.External() {
			external = append(external, c)
		}
	}
	notice, err := s.ensureNotice(ctx, event, notifications.NoticeExplicit)
	if err != nil {
		return 0, serrors.Wrap(op, err)
	}
	var deliveries []notifications.Delivery
	for _, a := range list {
		if err := a.Validate(); err != nil || a.Kind == notifications.RecipientUser {
			return 0, serrors.New(serrors.Invalid, "invalid notification recipient").WithOp(op)
		}
		base := notifications.Delivery{TenantID: tenant, NoticeID: notice.ID, EventKey: event.Key, EventID: notice.EventID, ContentVersion: event.Version, RecipientKind: a.Kind, Record: a.Record, RecipientKey: a.Key(), Language: a.Language, Level: level}
		for _, channel := range external {
			d := base
			d.Channel = channel
			if a.Kind == notifications.RecipientRecord {
				d.Status = notifications.DeliveryUnresolved
				deliveries = append(deliveries, d)
				continue
			}
			address, ok := a.Addresses[channel]
			if !ok {
				d.Status, d.ErrorCode = notifications.DeliveryNoAddress, notifications.ErrorCodeNoAddress
				deliveries = append(deliveries, d)
				continue
			}
			target := notifications.Target{Channel: channel, Address: address}
			d.Status, d.TargetKey, d.TargetAddress = notifications.DeliveryUnresolved, target.Key(), address
			deliveries = append(deliveries, d)
		}
	}
	if err := s.recordDeliveries(ctx, deliveries); err != nil {
		return 0, serrors.Wrap(op, err)
	}
	return len(list), nil
}

func (s *NotificationRoutingService) validateActor(ctx context.Context, event notifications.Event) error {
	const op = "NotificationRoutingService.validateActor"
	available, err := s.actorAvailable(ctx, event)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	if !available {
		return serrors.New(serrors.Invalid, "invalid notification actor").WithOp(op)
	}
	return nil
}

// actorAvailable reports whether the event has no actor or its actor is a
// user of the current tenant.
func (s *NotificationRoutingService) actorAvailable(ctx context.Context, event notifications.Event) (bool, error) {
	if event.ActorUserID == 0 {
		return true, nil
	}
	tenant, err := composables.UseTenantID(ctx)
	if err != nil {
		return false, err
	}
	actors, err := s.users.GetByIDs(ctx, []uint{event.ActorUserID})
	if err != nil {
		return false, err
	}
	return len(actors) == 1 && actors[0].TenantID() == tenant, nil
}

func (s *NotificationRoutingService) validateChannels(ctx context.Context, channels []notifications.Channel) error {
	if s.channels == nil {
		for _, c := range channels {
			if c != notifications.ChannelInApp {
				return serrors.New(serrors.Invalid, "invalid or unavailable notification channel").WithOp("NotificationRoutingService.validateChannels")
			}
		}
		return nil
	}
	return s.channels.Validate(ctx, channels)
}

func (s *NotificationRoutingService) Groups(ctx context.Context) ([]notifications.GroupOption, error) {
	return s.audience.Groups(ctx)
}
func (s *NotificationRoutingService) Roles(ctx context.Context) ([]notifications.RoleOption, error) {
	return s.audience.Roles(ctx)
}
func (s *NotificationRoutingService) validateAudience(ctx context.Context, rule notifications.Rule) error {
	invalid := func() error {
		return serrors.New(serrors.Invalid, "invalid or duplicate audience").WithOp("NotificationRoutingService.validateAudience")
	}
	if len(rule.GroupIDs) > 0 {
		groups, err := s.Groups(ctx)
		if err != nil {
			return err
		}
		available := map[uuid.UUID]bool{}
		for _, g := range groups {
			available[g.ID] = true
		}
		for _, id := range rule.GroupIDs {
			if id == uuid.Nil || !available[id] {
				return invalid()
			}
			delete(available, id)
		}
	}
	if len(rule.RoleIDs) > 0 {
		roles, err := s.Roles(ctx)
		if err != nil {
			return err
		}
		available := map[uint]bool{}
		for _, r := range roles {
			available[r.ID] = true
		}
		for _, id := range rule.RoleIDs {
			if id == 0 || !available[id] {
				return invalid()
			}
			delete(available, id)
		}
	}
	return nil
}

// truncateRunes keeps external delivery rows within the title column so one
// oversized rendered title cannot fail and endlessly retry a whole batch.
func truncateRunes(value string, limit int) string {
	if utf8.RuneCountInString(value) <= limit {
		return value
	}
	return string([]rune(value)[:limit])
}
