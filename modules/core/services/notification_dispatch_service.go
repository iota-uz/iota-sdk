package services

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/notification"
	"github.com/iota-uz/iota-sdk/modules/core/notifications"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	"github.com/jackc/pgx/v5"
)

const NotificationDispatchBatchSize = 100

type NotificationDispatchService struct {
	router *NotificationRoutingService
	repo   notifications.DispatchRepository
	inbox  *NotificationService
}

func NewNotificationDispatchService(router *NotificationRoutingService, repo notifications.DispatchRepository, inbox *NotificationService) *NotificationDispatchService {
	return &NotificationDispatchService{router: router, repo: repo, inbox: inbox}
}
func (s *NotificationDispatchService) Enqueue(ctx context.Context, event notifications.Event) (int, error) {
	const op serrors.Op = "NotificationDispatchService.Enqueue"
	normalized, err := s.router.Catalog().Normalize(event)
	if err != nil {
		return 0, serrors.New(serrors.Invalid, err.Error()).WithOp(op)
	}
	if err := checkRuleIdentity(normalized); err != nil {
		return 0, serrors.Wrap(op, err)
	}
	rule, ids, err := s.router.ResolveRecipients(ctx, normalized)
	if err != nil {
		return 0, serrors.Wrap(op, err)
	}
	if !rule.Enabled {
		return 0, nil
	}
	if _, err := s.router.ensureNotice(ctx, normalized, notifications.NoticeRule); err != nil {
		return 0, serrors.Wrap(op, err)
	}
	job, err := s.repo.Enqueue(ctx, notifications.DispatchRequest{Event: normalized, Rule: rule, Mode: notifications.NoticeRule, RecipientIDs: ids})
	if err != nil {
		return 0, serrors.Wrap(op, err)
	}
	return job.Total(), nil
}

var _ notifications.RuleSender = (*NotificationDispatchService)(nil)

// ruleDelivery prepares a rule-mode delivery: the normalized event and the
// enabled rule of its audience.
func (s *NotificationDispatchService) ruleDelivery(ctx context.Context, d notifications.RuleDelivery) (notifications.Event, notifications.Rule, error) {
	normalized, err := s.router.Catalog().Normalize(d.Event)
	if err != nil {
		return notifications.Event{}, notifications.Rule{}, serrors.New(serrors.Invalid, err.Error())
	}
	if err := checkRuleIdentity(normalized); err != nil {
		return notifications.Event{}, notifications.Rule{}, err
	}
	if strings.TrimSpace(d.Source) == "" || len(d.Source) > 200 {
		return notifications.Event{}, notifications.Rule{}, serrors.New(serrors.Invalid, "a rule-mode delivery needs a source of at most 200 bytes")
	}
	rule := d.Rule
	rule.EventKey, rule.Enabled, rule.Configured = normalized.Key, true, true
	if rule.Level != "" && !rule.Level.Valid() {
		return notifications.Event{}, notifications.Rule{}, serrors.New(serrors.Invalid, "invalid notification level")
	}
	if err := s.router.validateChannels(ctx, rule.Channels); err != nil {
		return notifications.Event{}, notifications.Rule{}, err
	}
	return normalized, rule, nil
}

// ResolveRule expands the audience of a rule-mode delivery without writing.
func (s *NotificationDispatchService) ResolveRule(ctx context.Context, d notifications.RuleDelivery) ([]uint, error) {
	const op serrors.Op = "NotificationDispatchService.ResolveRule"
	event, rule, err := s.ruleDelivery(ctx, d)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	ids, err := s.router.ResolveRule(ctx, event, rule)
	return ids, serrors.Wrap(op, err)
}

// EnqueueRule queues a rule-mode delivery in the transaction in ctx: the
// event definition's notice to the audience of d.Rule, as the outbox bridge
// queues the tenant's rule, in a dispatch job of d.Source. A repeat with the
// same source queues nothing new; another source of the same event shares its
// notice, and a recipient both name gets one delivery per channel. An audience
// that resolves to nobody queues nothing and reports zero recipients.
func (s *NotificationDispatchService) EnqueueRule(ctx context.Context, d notifications.RuleDelivery) (notifications.RuleReceipt, error) {
	const op serrors.Op = "NotificationDispatchService.EnqueueRule"
	event, rule, err := s.ruleDelivery(ctx, d)
	if err != nil {
		return notifications.RuleReceipt{}, serrors.Wrap(op, err)
	}
	ids, err := s.router.ResolveRule(ctx, event, rule)
	if err != nil {
		return notifications.RuleReceipt{}, serrors.Wrap(op, err)
	}
	if len(ids) == 0 {
		return notifications.RuleReceipt{}, nil
	}
	notice, err := s.router.ensureNotice(ctx, event, notifications.NoticeRule)
	if err != nil {
		return notifications.RuleReceipt{}, serrors.Wrap(op, err)
	}
	if notice.Mode != notifications.NoticeRule {
		return notifications.RuleReceipt{}, serrors.New(serrors.Conflict, "notification identity belongs to an explicit send").WithOp(op)
	}
	job, err := s.repo.Enqueue(ctx, notifications.DispatchRequest{Event: event, Rule: rule, Mode: notifications.NoticeRule, RecipientIDs: ids, Source: d.Source})
	if err != nil {
		return notifications.RuleReceipt{}, serrors.Wrap(op, err)
	}
	return notifications.RuleReceipt{NoticeID: notice.ID, Recipients: job.Total()}, nil
}

// MaxExplicitRecipients bounds the recipients of one explicit or audience
// send, counted after resolution and deduplication.
const MaxExplicitRecipients = 5000

var _ notifications.AudienceSender = (*NotificationDispatchService)(nil)

// AddressedRequest is an explicit send: the producer names who receives the
// notice, so the administrator's event rule is neither read nor changed. It is
// an audience send whose audience holds only users, records and addresses.
type AddressedRequest struct {
	Event notifications.Event
	// RecipientIDs is shorthand for user recipients.
	RecipientIDs []uint
	// Recipients may be users, business records resolved through a registered
	// ContactResolver, or direct channel addresses.
	Recipients []notifications.Addressee
	// Channels defaults to in-app only. In-app applies to user recipients;
	// record and address recipients are reached on the external channels.
	Channels []notifications.Channel
	// Level overrides the event's default level when set.
	Level notification.Level
	// Producer identifies the invocation, event or workflow occurrence behind
	// the send. It is stored with the notice and, when the event has no
	// DedupeKey, derives one so a replayed producer step is not sent twice.
	Producer notifications.Producer
}

// AddressedReceipt reports what an explicit send accepted.
type AddressedReceipt = notifications.AudienceReceipt

// EnqueueAddressedTx queues an explicit send in the caller's Go-owned
// transaction: the notice, its recipients and the dispatch job commit with the
// business data and a rollback removes them all. The context must carry the
// tenant. Resolution of contacts, rendering and providers run in workers after
// commit, never inside tx.
func (s *NotificationDispatchService) EnqueueAddressedTx(ctx context.Context, tx pgx.Tx, req AddressedRequest) (AddressedReceipt, error) {
	return s.EnqueueExplicit(composables.WithTx(ctx, tx), req)
}

// EnqueueAddressed queues delivery to explicit recipients and returns how many
// the job holds. See EnqueueExplicit.
func (s *NotificationDispatchService) EnqueueAddressed(ctx context.Context, req AddressedRequest) (int, error) {
	receipt, err := s.EnqueueExplicit(ctx, req)
	return receipt.Recipients, err
}

// EnqueueExplicit queues an explicit send in the transaction in ctx. See Send.
func (s *NotificationDispatchService) EnqueueExplicit(ctx context.Context, req AddressedRequest) (AddressedReceipt, error) {
	return s.send(ctx, notifications.AudienceRequest{
		Event: req.Event, Audience: notifications.Audience{Users: req.RecipientIDs, Addressees: req.Recipients},
		Channels: req.Channels, Level: req.Level, Producer: req.Producer,
	}, false)
}

// SendTx queues an audience send in the caller's transaction. See Send.
func (s *NotificationDispatchService) SendTx(ctx context.Context, tx pgx.Tx, req notifications.AudienceRequest) (notifications.AudienceReceipt, error) {
	return s.Send(composables.WithTx(ctx, tx), req)
}

// Resolve expands the audience of req exactly as Send would, without writing.
func (s *NotificationDispatchService) Resolve(ctx context.Context, req notifications.AudienceRequest) (notifications.ResolvedAudience, error) {
	const op serrors.Op = "NotificationDispatchService.Resolve"
	prepared, err := s.envelope(ctx, req)
	if err != nil {
		return notifications.ResolvedAudience{}, serrors.Wrap(op, err)
	}
	resolved, err := s.resolve(ctx, req)
	if err != nil {
		return notifications.ResolvedAudience{}, serrors.Wrap(op, err)
	}
	if req.CheckContacts {
		if resolved, err = s.reachable(ctx, prepared.channels, resolved); err != nil {
			return notifications.ResolvedAudience{}, serrors.Wrap(op, err)
		}
	}
	return resolved, nil
}

// Send queues a send to an audience in the transaction in ctx, so rollback
// removes the notice and job. The administrator's rules are neither read nor
// changed. Groups and roles are expanded in the context's tenant and their
// membership is fixed now; eligibility, subject access and permissions are
// rechecked per user recipient, and policy per external target, when the
// worker processes the job. Errors a caller can act on are returned before
// anything is written: Invalid for an unknown notice, a malformed recipient,
// a record or address without an external channel, an unknown participant,
// participants without a source, a source of another tenant, a record entity
// without a contact resolver or more than MaxExplicitRecipients recipients;
// FailedPrecondition when the platform is not configured or a channel is
// unavailable; Conflict when the identity is held by an event rule's job.
//
// Send needs a repository that implements notifications.DispatchFinder, so a
// replay always returns the first receipt; without one it returns
// FailedPrecondition.
func (s *NotificationDispatchService) Send(ctx context.Context, req notifications.AudienceRequest) (notifications.AudienceReceipt, error) {
	return s.send(ctx, req, true)
}

// send queues an audience send. requireFinder is false only for explicit
// sends of users, records and addresses (EnqueueExplicit), which keep working
// on a repository without DispatchFinder and then dedupe through Enqueue.
func (s *NotificationDispatchService) send(ctx context.Context, req notifications.AudienceRequest, requireFinder bool) (notifications.AudienceReceipt, error) {
	const op serrors.Op = "NotificationDispatchService.Send"
	finder, hasFinder := s.repo.(notifications.DispatchFinder)
	if requireFinder && !hasFinder {
		return notifications.AudienceReceipt{}, serrors.New(serrors.FailedPrecondition, "audience sends need a dispatch repository that implements notifications.DispatchFinder").WithOp(op)
	}
	prepared, err := s.envelope(ctx, req)
	if err != nil {
		return notifications.AudienceReceipt{}, serrors.Wrap(op, err)
	}
	invalid := func(message string) (notifications.AudienceReceipt, error) {
		return notifications.AudienceReceipt{}, serrors.New(serrors.Invalid, message).WithOp(op)
	}
	conflict := func() (notifications.AudienceReceipt, error) {
		return notifications.AudienceReceipt{}, serrors.New(serrors.Conflict, "notification identity belongs to an event rule").WithOp(op)
	}
	event := prepared.event
	// Explicit sends have their own identity namespace, which rule mode may
	// not use (see ensureNotice), so a rule job for the same event cannot
	// swallow the requested audience.
	identity := eventIdentity(event)
	event.DedupeKey = addressedPrefix + identity
	if len(event.DedupeKey) > 200 {
		event.DedupeKey = fmt.Sprintf(addressedPrefix+"sha256:%x", sha256.Sum256([]byte(identity)))
	}
	// A replay returns what the first send accepted before the audience is
	// resolved again, so a participant that no longer resolves, or a group
	// that emptied or grew past the limit, does not change the receipt.
	// Concurrent first sends are still deduplicated by the upserts below.
	if hasFinder {
		existing, found, err := finder.Find(ctx, event.Key, event.DedupeKey)
		if err != nil {
			return notifications.AudienceReceipt{}, serrors.Wrap(op, err)
		}
		if found {
			if existing.Mode != notifications.NoticeExplicit {
				return conflict()
			}
			notice, err := s.router.ensureNotice(ctx, event, notifications.NoticeExplicit)
			if err != nil {
				return notifications.AudienceReceipt{}, serrors.Wrap(op, err)
			}
			if notice.Mode != notifications.NoticeExplicit {
				return conflict()
			}
			return notifications.AudienceReceipt{NoticeID: notice.ID, Recipients: existing.Total()}, nil
		}
	}
	resolved, err := s.resolve(ctx, req)
	if err != nil {
		return notifications.AudienceReceipt{}, serrors.Wrap(op, err)
	}
	for _, skipped := range resolved.Skipped {
		switch skipped.Reason {
		case notifications.SkipUnknownParticipant:
			return invalid("unknown notification participant: " + skipped.Ref)
		case notifications.SkipNoContactResolver:
			return invalid("no contact resolver is registered for the recipient entity")
		}
	}
	if len(resolved.Addressees) > 0 && !slices.ContainsFunc(prepared.channels, notifications.Channel.External) {
		return invalid("record and address recipients need an external channel")
	}
	if req.CheckContacts {
		if resolved, err = s.reachable(ctx, prepared.channels, resolved); err != nil {
			return notifications.AudienceReceipt{}, serrors.Wrap(op, err)
		}
	}
	if resolved.Total() > MaxExplicitRecipients {
		return invalid("too many notification recipients")
	}
	if resolved.Total() == 0 {
		return notifications.AudienceReceipt{Skipped: resolved.Skipped}, nil
	}
	rule := notifications.Rule{EventKey: event.Key, Configured: true, Enabled: true, Level: req.Level, Channels: prepared.channels, UserIDs: resolved.UserIDs}
	notice, err := s.router.ensureNotice(ctx, event, notifications.NoticeExplicit)
	if err != nil {
		return notifications.AudienceReceipt{}, serrors.Wrap(op, err)
	}
	// Identities stored before rule mode reserved the namespace may still
	// collide. A rule notice is detected before any job is queued; the notice
	// upsert leaves an existing row unchanged, so nothing is written then.
	if notice.Mode != notifications.NoticeExplicit {
		return conflict()
	}
	job, err := s.repo.Enqueue(ctx, notifications.DispatchRequest{Event: event, Rule: rule, Mode: notifications.NoticeExplicit, RecipientIDs: resolved.UserIDs, Addressees: resolved.Addressees})
	if err != nil {
		return notifications.AudienceReceipt{}, serrors.Wrap(op, err)
	}
	// The job upsert returns an existing rule job unchanged: never report it
	// as this send's receipt.
	if job.Mode != notifications.NoticeExplicit {
		return conflict()
	}
	return notifications.AudienceReceipt{NoticeID: notice.ID, Recipients: job.Total(), Skipped: resolved.Skipped}, nil
}

// contactCheckTimeout bounds the contact check of one record (a ContactChecker may take its own connection).
const contactCheckTimeout = 10 * time.Second

// reachable drops the record recipients whose contact has no address on the channels (CheckContacts),
// recording why in Skipped. Only a TxSafeContactResolver is asked, with ctx, so a send reads in its own
// transaction and a preview writes nothing; the record of any other is kept for the worker. A resolver
// that fails is Unavailable: the caller may repeat.
func (s *NotificationDispatchService) reachable(ctx context.Context, channels []notifications.Channel, resolved notifications.ResolvedAudience) (notifications.ResolvedAudience, error) {
	tenant, err := composables.UseTenantID(ctx)
	if err != nil {
		return notifications.ResolvedAudience{}, err
	}
	kept := make([]notifications.Addressee, 0, len(resolved.Addressees))
	for _, a := range resolved.Addressees {
		if a.Kind != notifications.RecipientRecord || a.Record == nil {
			kept = append(kept, a)
			continue
		}
		ref := a.Record.Entity + "/" + a.Record.Key
		resolver, ok := s.router.platform.Contacts.Lookup(a.Record.Entity)
		if !ok {
			resolved.Skipped = append(resolved.Skipped, notifications.SkippedRecipient{Kind: notifications.RecipientRecord, Ref: ref, Reason: notifications.SkipNoContactResolver})
			continue
		}
		var contact notifications.Contact
		var err error
		switch r := resolver.(type) {
		case notifications.ContactChecker:
			// Read-only, but it may take its own connection: bound it, so a pool that cannot spare one fails
			// the send as unavailable instead of waiting for ever.
			checkCtx, cancel := context.WithTimeout(ctx, contactCheckTimeout)
			contact, err = r.CheckContact(checkCtx, tenant, *a.Record)
			cancel()
		case notifications.TxSafeContactResolver:
			contact, err = r.ResolveContact(ctx, tenant, *a.Record)
		default:
			kept = append(kept, a) // asked at delivery: it may take its own connection or record its calls
			continue
		}
		if errors.Is(err, notifications.ErrContactUnverifiable) {
			kept = append(kept, a)
			continue
		}
		switch {
		case errors.Is(err, notifications.ErrContactNotFound):
			resolved.Skipped = append(resolved.Skipped, notifications.SkippedRecipient{Kind: notifications.RecipientRecord, Ref: ref, Reason: notifications.SkipNoAddress})
			continue
		case err != nil:
			return notifications.ResolvedAudience{}, serrors.New(serrors.Unavailable, "the contact of "+a.Record.Entity+" could not be read").WithCause(err)
		}
		if !slices.ContainsFunc(contact.Targets, func(t notifications.Target) bool {
			return slices.Contains(channels, t.Channel) && strings.TrimSpace(t.Address) != ""
		}) {
			resolved.Skipped = append(resolved.Skipped, notifications.SkippedRecipient{Kind: notifications.RecipientRecord, Ref: ref, Reason: notifications.SkipNoAddress})
			continue
		}
		kept = append(kept, a)
	}
	resolved.Addressees = kept
	return resolved, nil
}

type preparedAudience struct {
	event    notifications.Event
	channels []notifications.Channel
}

// envelope validates the notice, tenant, channels and source and derives the
// dedupe key, without resolving the audience.
func (s *NotificationDispatchService) envelope(ctx context.Context, req notifications.AudienceRequest) (preparedAudience, error) {
	invalid := func(message string) (preparedAudience, error) {
		return preparedAudience{}, serrors.New(serrors.Invalid, message)
	}
	if s.router.platform == nil || s.router.platform.Notices == nil || s.router.platform.Renderers == nil {
		return preparedAudience{}, serrors.New(serrors.FailedPrecondition, "notification platform is not configured")
	}
	if err := req.Producer.Validate(); err != nil {
		return invalid(err.Error())
	}
	event := req.Event
	if strings.TrimSpace(event.ID) == "" {
		event.ID = uuid.NewString()
	}
	if !req.Producer.IsZero() {
		event.Producer = req.Producer
	}
	channels := notifications.NormalizeChannels(req.Channels)
	available, err := s.router.Channels(ctx)
	if err != nil {
		return preparedAudience{}, err
	}
	registry := s.router.ChannelRegistry()
	for _, c := range channels {
		if !c.Valid() {
			return invalid("invalid notification channel")
		}
		// A channel no component registered is a wrong request; a registered one the tenant cannot use now
		// (no adapter, no connection) is a precondition.
		if registry != nil {
			if _, _, ok := registry.Lookup(c); !ok {
				return invalid("unknown notification channel")
			}
		}
		if !slices.Contains(available, c) {
			return preparedAudience{}, serrors.New(serrors.FailedPrecondition, "notification channel is not available: "+string(c))
		}
	}
	if event.DedupeKey == "" {
		event.DedupeKey = notifications.DeriveAudienceDedupeKey(event.Producer, event, req.Audience, req.Source, channels)
	}
	event, err = s.router.Catalog().Normalize(event)
	if err != nil {
		return invalid(err.Error())
	}
	tenant, err := composables.UseTenantID(ctx)
	if err != nil {
		return preparedAudience{}, err
	}
	if tenant != event.TenantID || (req.Level != "" && !req.Level.Valid()) {
		return invalid("invalid notification event envelope")
	}
	if err := s.router.validateActor(ctx, event); err != nil {
		return preparedAudience{}, err
	}
	if _, err := s.router.audienceResolver(true).CheckSource(ctx, req.Audience, req.Source); err != nil {
		if errors.Is(err, notifications.ErrInvalidAudience) {
			return invalid(err.Error())
		}
		return preparedAudience{}, err
	}
	return preparedAudience{event: event, channels: channels}, nil
}

// resolve expands the audience of a request whose envelope was validated.
func (s *NotificationDispatchService) resolve(ctx context.Context, req notifications.AudienceRequest) (notifications.ResolvedAudience, error) {
	resolved, err := s.router.audienceResolver(true).Resolve(ctx, req.Audience, req.Source)
	if errors.Is(err, notifications.ErrInvalidAudience) {
		return notifications.ResolvedAudience{}, serrors.New(serrors.Invalid, err.Error())
	}
	return resolved, err
}

func (s *NotificationDispatchService) Progress(ctx context.Context) (notifications.DispatchStats, error) {
	return s.repo.Stats(ctx)
}
func (s *NotificationDispatchService) Jobs(ctx context.Context) ([]notifications.DispatchSummary, error) {
	return s.repo.List(ctx)
}
func (s *NotificationDispatchService) Retry(ctx context.Context, id uuid.UUID) error {
	return s.repo.Retry(ctx, id)
}

// Process commits notification writes and their checkpoint together. A stopped
// process leaves the last committed checkpoint available to any replica.
func (s *NotificationDispatchService) Process(ctx context.Context) (bool, error) {
	const op serrors.Op = "NotificationDispatchService.Process"
	if ctx.Value(constants.TxKey) != nil {
		return false, serrors.New(serrors.FailedPrecondition, "Dispatch processing requires its own transaction").WithOp(op)
	}
	var jobID uuid.UUID
	committed := []notification.Notification{}
	err := composables.InTx(ctx, func(txCtx context.Context) error {
		job, err := s.repo.Next(txCtx)
		if err != nil {
			return err
		}
		if job == nil {
			return nil
		}
		jobID = job.ID
		end := min(job.Cursor+NotificationDispatchBatchSize, job.Total())
		txCtx = context.WithValue(txCtx, notificationDeliveryBufferKey{}, &committed)
		users := len(job.RecipientIDs)
		delivered := 0
		if from, to := min(job.Cursor, users), min(end, users); from < to {
			n, err := s.router.deliverUsers(txCtx, job.Event, job.Rule, job.RecipientIDs[from:to], job.Mode, true)
			if err != nil {
				return err
			}
			delivered += n
		}
		if end > users {
			n, err := s.router.deliverAddressees(txCtx, job.Event, job.Rule, job.Addressees[max(job.Cursor-users, 0):end-users])
			if err != nil {
				return err
			}
			delivered += n
		}
		return s.repo.Advance(txCtx, job.ID, end-job.Cursor, delivered)
	})
	if err != nil {
		if jobID != uuid.Nil {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			if retryErr := s.repo.Fail(cleanup, jobID); retryErr != nil {
				return true, serrors.WrapContext(op, retryErr, "failed to record dispatch retry after delivery failure")
			}
		}
		return jobID != uuid.Nil, serrors.Wrap(op, err)
	}
	for _, n := range committed {
		if ctx.Err() != nil {
			break
		}
		s.inbox.NotifyCommitted(ctx, n)
	}
	return jobID != uuid.Nil, nil
}
