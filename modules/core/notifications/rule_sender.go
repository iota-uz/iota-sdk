package notifications

import (
	"context"

	"github.com/google/uuid"
)

// RuleDelivery is the rule-mode delivery of an event to an audience that a
// producer names instead of the tenant's stored rule: a notifications.
// deliver_rule node of an automation graph (#1351). The notice is the event
// definition's own (its Render per recipient language, RecipientGuard,
// RequiredPermission and DefaultLevel), under the event's key and identity, so
// every producer of one event shares it and a recipient gets one delivery per
// channel whoever names them.
type RuleDelivery struct {
	Event Event
	// Rule is the audience, channels and level; EventKey and Enabled are set
	// by the sender. Empty Channels: in-app.
	Rule Rule
	// Source identifies the producer ("automation:<id>:<node>"): one dispatch
	// job per source, so a repeated step queues nothing new. A step run
	// outside an automation (a test of the node) has a "test:" source.
	Source string
	// Seq is Event's outbox position, kept with the run that delivers it
	// (0: unknown). It decides which path delivers the event when the outbox
	// row is pruned.
	Seq int64
}

// RuleReceipt reports what a rule-mode delivery queued.
type RuleReceipt struct {
	NoticeID   uuid.UUID
	Recipients int
}

// RuleSender queues rule-mode deliveries for producers other than the outbox
// bridge. EnqueueRule joins the transaction in ctx; ResolveRule only reads.
type RuleSender interface {
	EnqueueRule(ctx context.Context, d RuleDelivery) (RuleReceipt, error)
	ResolveRule(ctx context.Context, d RuleDelivery) ([]uint, error)
}
