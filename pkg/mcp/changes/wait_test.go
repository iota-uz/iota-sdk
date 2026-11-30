package changes_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/mcp/changes"
)

func TestWaitPlan_InstantWakeupOnApproveAndApply(t *testing.T) {
	t.Parallel()
	h := newMemHarness(t, true)

	// High amount escalates to pending_approval.
	esc, f := call[changes.ApplyDirectResult](t, h.engine, h.ctx, changes.ToolApply, map[string]any{
		"changes": []any{
			map[string]any{"op": "create", "entity": "payment", "fields": map[string]any{
				"body": "wire", "amount": changes.DefaultAutoGuardedMaxUZSMinor + 500, "currency": "UZS",
			}},
		},
		"idempotency_key": "wait-approve-1",
	})
	require.Nil(t, f)
	require.Equal(t, changes.DirectStatusApprovalRequired, esc.Status)
	require.NotEmpty(t, esc.PlanID)

	type waitOut struct {
		raw mcp.Result
	}
	ch := make(chan waitOut, 1)
	started := time.Now()
	go func() {
		body, err := json.Marshal(map[string]any{
			"plan_id": esc.PlanID,
			"wait_ms": 5000,
		})
		if err != nil {
			ch <- waitOut{raw: mcp.Failed(mcp.FailureFrom(err))}
			return
		}
		ch <- waitOut{raw: h.engine.Call(h.ctx, changes.ToolPlansWait, body)}
	}()

	time.Sleep(30 * time.Millisecond)
	approverCtx := mcp.WithPrincipal(h.ctx, mcp.Principal{
		TenantID: h.tenant, UserID: 99, ClientID: "web-ui", Scopes: mcp.AllScopes(),
	})
	op, err := h.svc.ApproveAndApply(approverCtx, esc.PlanID, esc.PlanHash, changes.ApproveOptions{})
	require.NoError(t, err)
	require.Equal(t, changes.OperationSucceeded, op.Status)

	gotRaw := <-ch
	elapsed := time.Since(started)
	require.True(t, gotRaw.raw.OK, "expected OK wait result, got %+v", gotRaw.raw.Error)
	var gotRes changes.PlanWaitResult
	require.NoError(t, json.Unmarshal(gotRaw.raw.Data, &gotRes))
	assert.Less(t, elapsed, time.Second, "PlanNotifier must wake WaitPlan immediately without waiting for timeout")
	assert.Equal(t, changes.PlanStatusApplied, gotRes.Status)
	assert.Equal(t, op.ID, gotRes.AppliedOperationID)
	require.NotNil(t, gotRes.Receipt)
	require.Len(t, gotRes.Receipt.Items, 1)
	assert.Equal(t, 1, h.domain.count())
}

func TestWaitPlan_InstantWakeupOnReject(t *testing.T) {
	t.Parallel()
	h := newMemHarness(t, true)

	esc, f := call[changes.ApplyDirectResult](t, h.engine, h.ctx, changes.ToolApply, map[string]any{
		"changes": []any{
			map[string]any{"op": "create", "entity": "payment", "fields": map[string]any{
				"body": "wire", "amount": changes.DefaultAutoGuardedMaxUZSMinor + 1000, "currency": "UZS",
			}},
		},
		"idempotency_key": "wait-reject-1",
	})
	require.Nil(t, f)
	require.Equal(t, changes.DirectStatusApprovalRequired, esc.Status)

	type rejectWaitOut struct {
		res changes.PlanWaitResult
		err error
	}
	ch := make(chan rejectWaitOut, 1)
	started := time.Now()
	go func() {
		res, err := h.svc.WaitPlan(h.ctx, esc.PlanID, 5000)
		ch <- rejectWaitOut{res: res, err: err}
	}()

	time.Sleep(30 * time.Millisecond)
	reviewerCtx := mcp.WithPrincipal(h.ctx, mcp.Principal{
		TenantID: h.tenant, UserID: 77, ClientID: "web-ui", Scopes: mcp.AllScopes(),
	})
	_, err := h.svc.Reject(reviewerCtx, esc.PlanID, "wrong beneficiary account")
	require.NoError(t, err)

	got := <-ch
	require.NoError(t, got.err)
	assert.Less(t, time.Since(started), time.Second)
	assert.Equal(t, changes.PlanStatusRejected, got.res.Status)
	assert.Equal(t, "user:77", got.res.RejectedBy)
	assert.Equal(t, "wrong beneficiary account", got.res.RejectionNote)
}

func TestWaitPlan_TimeoutAndFallbackPolling(t *testing.T) {
	t.Parallel()
	h := newMemHarness(t, true)

	esc, f := call[changes.ApplyDirectResult](t, h.engine, h.ctx, changes.ToolApply, map[string]any{
		"changes": []any{
			map[string]any{"op": "create", "entity": "payment", "fields": map[string]any{
				"body": "wire", "amount": changes.DefaultAutoGuardedMaxUZSMinor + 1, "currency": "UZS",
			}},
		},
		"idempotency_key": "wait-timeout-1",
	})
	require.Nil(t, f)

	// Timeout returns pending_approval with approval URL and next hint.
	res, err := h.svc.WaitPlan(h.ctx, esc.PlanID, 40)
	require.NoError(t, err)
	assert.Equal(t, changes.PlanStatusPendingApproval, res.Status)
	assert.Equal(t, esc.ApprovalURL, res.ApprovalURL)
	assert.NotEmpty(t, res.Next)

	// Simulate another instance updating the DB directly without notifying in-process PlanNotifier.
	go func() {
		time.Sleep(60 * time.Millisecond)
		plan, err := h.store.Plan(h.ctx, h.tenant.String(), esc.PlanID)
		if err != nil {
			return
		}
		plan.Status = changes.PlanStatusRejected
		plan.RejectedBy = "user:55"
		plan.RejectionNote = "rejected on replica"
		_ = h.store.UpdatePlan(h.ctx, plan)
	}()

	polled, err := h.svc.WaitPlan(h.ctx, esc.PlanID, 1500)
	require.NoError(t, err)
	assert.Equal(t, changes.PlanStatusRejected, polled.Status)
	assert.Equal(t, "rejected on replica", polled.RejectionNote)

	// Verify ToolPlansWait is read-only so lookup can expose it.
	spec, ok := h.engine.Registry().Spec(changes.ToolPlansWait)
	require.True(t, ok)
	assert.True(t, spec.Annotations.ReadOnly)
}
