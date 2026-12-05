package services

import (
	"context"
	"errors"
	"strings"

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
// the rest of the run goes on. The row's position is the one kept with the run
// (RuleDelivery.Seq), so a step delayed past the outbox retention still knows
// it; a run without one is looked up in the outbox, and a row that is gone
// then is left to the rules (which path delivered it cannot be told). Without
// a cutover, for an event no graph can start on, and for a step run outside an
// automation (a "test:" source: no outbox row), the delivery goes through.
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
	if s.cutovers == nil || s.routed == nil || strings.HasPrefix(d.Source, "test:") {
		return false, nil
	}
	if routed, err := s.routed.GraphRouted(ctx, d.Event.Key); err != nil || !routed {
		return false, err
	}
	cutover, found, err := s.cutovers.Get(ctx, d.Event.TenantID)
	if err != nil || !found {
		return false, err
	}
	seq := d.Seq
	if seq <= 0 {
		id, err := uuid.Parse(d.Event.ID)
		if err != nil {
			return true, nil //nolint:nilerr // no outbox row and no kept position: the graphs cannot own it
		}
		db, err := composables.UseTx(ctx)
		if err != nil {
			return false, err
		}
		err = db.QueryRow(ctx, `SELECT seq FROM extruntime.outbox_events WHERE tenant_id = $1 AND id = $2`, d.Event.TenantID, id).Scan(&seq)
		if errors.Is(err, pgx.ErrNoRows) {
			return true, nil // pruned, position unknown: the rules may have delivered it
		}
		if err != nil {
			return false, err
		}
	}
	return !cutover.GraphsDeliver(d.Event.Key, seq), nil
}
