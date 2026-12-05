package services

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/iota-uz/iota-sdk/modules/core/notifications"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

// NewHandedOverRuleSender guards the rule-mode deliveries of notification
// graphs (#1351): a graph's step delivers an outbox row of a graph-routed event
// only when the tenant's cutover handed that event to the graphs before the row.
// The outbox bridge delivers every other row by the rules, so a step that runs
// on one (a trigger kept from before the event was handed over, whose position
// lies below the hand-over) queues nothing: its receipt names no recipient and
// the rest of the run goes on. Without a cutover, for an event no graph can
// start on, and for an event that is not an outbox row (a test send), the
// delivery goes through unchanged.
func NewHandedOverRuleSender(inner notifications.RuleSender, cutovers notifications.CutoverRepository, routed notifications.GraphRoutedEvents) notifications.RuleSender {
	return &handedOverRuleSender{RuleSender: inner, cutovers: cutovers, routed: routed}
}

type handedOverRuleSender struct {
	notifications.RuleSender
	cutovers notifications.CutoverRepository
	routed   notifications.GraphRoutedEvents
}

func (s *handedOverRuleSender) EnqueueRule(ctx context.Context, d notifications.RuleDelivery) (notifications.RuleReceipt, error) {
	const op serrors.Op = "HandedOverRuleSender.EnqueueRule"
	rules, err := s.rulesDeliver(ctx, d)
	if err != nil {
		return notifications.RuleReceipt{}, serrors.Wrap(op, err)
	}
	if rules {
		return notifications.RuleReceipt{}, nil
	}
	return s.RuleSender.EnqueueRule(ctx, d)
}

// rulesDeliver reports whether the outbox bridge delivers the delivery's event row by the rules.
func (s *handedOverRuleSender) rulesDeliver(ctx context.Context, d notifications.RuleDelivery) (bool, error) {
	id, err := uuid.Parse(d.Event.ID)
	if err != nil || s.cutovers == nil || s.routed == nil {
		return false, nil //nolint:nilerr // not an outbox row: nothing the bridge delivers
	}
	if routed, err := s.routed.GraphRouted(ctx, d.Event.Key); err != nil || !routed {
		return false, err
	}
	cutover, found, err := s.cutovers.Get(ctx, d.Event.TenantID)
	if err != nil || !found {
		return false, err
	}
	db, err := composables.UseTx(ctx)
	if err != nil {
		return false, err
	}
	var seq int64
	err = db.QueryRow(ctx, `SELECT seq FROM extruntime.outbox_events WHERE tenant_id = $1 AND id = $2`, d.Event.TenantID, id).Scan(&seq)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return !cutover.GraphsDeliver(d.Event.Key, seq), nil
}
