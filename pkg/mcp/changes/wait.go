package changes

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

const (
	defaultPlanWaitMS = 25000
	maxPlanWaitMS     = 30000
	waitPollInitial   = 250 * time.Millisecond
	waitPollMax       = 2 * time.Second
)

// PlanNotifier is an in-process pub-sub fan-out that wakes WaitPlan callers
// immediately when a plan is approved, applied, rejected, or expired.
type PlanNotifier struct {
	mu   sync.Mutex
	subs map[string]map[chan struct{}]struct{}
}

func NewPlanNotifier() *PlanNotifier {
	return &PlanNotifier{subs: make(map[string]map[chan struct{}]struct{})}
}

// Subscribe registers a listener channel for planID and returns a cancel func.
func (n *PlanNotifier) Subscribe(planID string) (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	n.mu.Lock()
	if n.subs[planID] == nil {
		n.subs[planID] = make(map[chan struct{}]struct{})
	}
	n.subs[planID][ch] = struct{}{}
	n.mu.Unlock()
	return ch, func() {
		n.mu.Lock()
		if m := n.subs[planID]; m != nil {
			delete(m, ch)
			if len(m) == 0 {
				delete(n.subs, planID)
			}
		}
		n.mu.Unlock()
	}
}

// Notify wakes all subscribers waiting on planID.
func (n *PlanNotifier) Notify(planID string) {
	if n == nil || planID == "" {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	for ch := range n.subs[planID] {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func isTerminalPlanStatus(status string) bool {
	switch status {
	case PlanStatusApplied, PlanStatusRejected, PlanStatusFailed, PlanStatusExpired:
		return true
	default:
		return false
	}
}

// WaitPlan waits up to waitMS milliseconds (capped at 30000) for planID to
// reach a terminal status (applied, rejected, failed, expired), waking
// immediately via PlanNotifier or falling back to exponential DB polling.
func (s *Service) WaitPlan(ctx context.Context, planID string, waitMS int) (PlanWaitResult, error) {
	const op serrors.Op = "changes.Service.WaitPlan"
	p, err := principal(ctx)
	if err != nil {
		return PlanWaitResult{}, err
	}
	planID = strings.TrimSpace(planID)
	if planID == "" {
		return PlanWaitResult{}, mcp.Fail(mcp.CodeInvalidInput, mcp.RecoveryFixInput, "plan_id is required")
	}
	if waitMS < 0 {
		waitMS = 0
	}
	if waitMS > maxPlanWaitMS {
		waitMS = maxPlanWaitMS
	}

	// Subscribe before the first read so an approval or rejection cannot race
	// between the initial check and entering the wait loop.
	notifyCh, unsub := s.notifier.Subscribe(planID)
	defer unsub()

	read := func() (PlanWaitResult, error) {
		plan, err := s.cfg.Store.Plan(ctx, p.TenantID.String(), planID)
		if serrors.CodeOf(err) == serrors.NotFound || (err == nil && plan.Subject != p.Subject()) {
			return PlanWaitResult{}, mcp.Fail(mcp.CodeNotFound, mcp.RecoveryReadThenPrepare, "unknown plan "+planID)
		}
		if err != nil {
			return PlanWaitResult{}, serrors.Wrap(op, err)
		}
		return s.planWaitResult(ctx, p, plan), nil
	}

	res, err := read()
	if err != nil || isTerminalPlanStatus(res.Status) || waitMS == 0 {
		return res, err
	}

	deadline := time.NewTimer(time.Duration(waitMS) * time.Millisecond)
	defer deadline.Stop()

	pollInterval := waitPollInitial
	pollTimer := time.NewTimer(pollInterval)
	defer pollTimer.Stop()

	for {
		select {
		case <-ctx.Done():
			return PlanWaitResult{}, ctx.Err()
		case <-deadline.C:
			return read()
		case <-notifyCh:
			res, err = read()
			if err != nil || isTerminalPlanStatus(res.Status) {
				return res, err
			}
		case <-pollTimer.C:
			res, err = read()
			if err != nil || isTerminalPlanStatus(res.Status) {
				return res, err
			}
			pollInterval *= 2
			if pollInterval > waitPollMax {
				pollInterval = waitPollMax
			}
			pollTimer.Reset(pollInterval)
		}
	}
}

func (s *Service) planWaitResult(ctx context.Context, p mcp.Principal, plan Plan) PlanWaitResult {
	status := plan.Status
	if status == "" {
		if plan.ApprovalRequired {
			status = PlanStatusPendingApproval
		} else {
			status = PlanStatusApproved
		}
	}
	if !isTerminalPlanStatus(status) && !s.cfg.Now().Before(plan.ExpiresAt) {
		status = PlanStatusExpired
	}

	res := PlanWaitResult{
		PlanID:             plan.ID,
		PlanHash:           plan.Hash,
		Status:             status,
		AppliedOperationID: plan.AppliedOperationID,
		RejectedBy:         plan.RejectedBy,
		RejectionNote:      plan.RejectionNote,
		ExpiresAt:          plan.ExpiresAt.UTC().Format(time.RFC3339),
	}

	switch status {
	case PlanStatusPendingApproval:
		res.ApprovalURL = s.cfg.ApprovalURL(plan.ID)
		res.Next = fmt.Sprintf("Still waiting for approval at %s; call plans_wait again to continue waiting.", res.ApprovalURL)
	case PlanStatusApplied:
		if plan.AppliedOperationID != "" {
			if op, err := s.cfg.Store.OperationByID(ctx, plan.TenantID, plan.AppliedOperationID); err == nil {
				s.deliverAudit(ctx, op.ID)
				vis := s.visible(ctx, p, op)
				res.Receipt = vis.Receipt
			}
		}
	case PlanStatusFailed:
		if plan.AppliedOperationID != "" {
			if op, err := s.cfg.Store.OperationByID(ctx, plan.TenantID, plan.AppliedOperationID); err == nil {
				res.Error = op.Error
			}
		}
	case PlanStatusRejected:
		res.Next = "Plan was rejected by a reviewer; inspect rejection_note before preparing a new change."
	case PlanStatusExpired:
		res.Next = "Plan expired; re-read current data and submit a new change."
	}
	return res
}
