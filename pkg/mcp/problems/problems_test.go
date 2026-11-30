package problems_test

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/mcp/problems"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

func TestJournal_NormalizesDedupKeyAndMasksSecrets(t *testing.T) {
	tenant := uuid.New()
	k1 := problems.DedupKey(tenant, "user:7", "payment_get", "not_found",
		"payment 550e8400-e29b-41d4-a716-446655440000 at 2026-11-30T10:15:30Z hash deadbeef0123456789 row 42 not found")
	k2 := problems.DedupKey(tenant, "user:7", "payment_get", "not_found",
		"payment 11111111-2222-3333-4444-555555555555 at 2027-01-02T03:04:05Z hash 0123456789abcdef99 row 999 not found")
	assert.Equal(t, k1, k2, "UUIDs, ISO timestamps, long hex hashes, and numbers must normalize identically")

	otherTenant := problems.DedupKey(uuid.New(), "user:7", "payment_get", "not_found", "payment 1 not found")
	assert.NotEqual(t, k1, otherTenant)

	masked := problems.MaskSecrets("Authorization: Bearer eyJhbGciOi.secret.tok token iota_abc123_XYZ key sk-proj-999 password=mysecretpass")
	assert.NotContains(t, masked, "eyJhbGciOi")
	assert.NotContains(t, masked, "iota_abc123_XYZ")
	assert.NotContains(t, masked, "sk-proj-999")
	assert.NotContains(t, masked, "mysecretpass")
	assert.Contains(t, masked, "Bearer ***")
	assert.Contains(t, masked, "iota_***")
	assert.Contains(t, masked, "sk-***")

	maskedJSON := problems.MaskJSON(json.RawMessage(`{"password":"secret1","note":"Bearer tok99","nested":{"api_key":"sk-12345"}}`))
	assert.NotContains(t, string(maskedJSON), "secret1")
	assert.NotContains(t, string(maskedJSON), "tok99")
	assert.NotContains(t, string(maskedJSON), "sk-12345")
}

func TestJournal_AutoObservesErrorsAndSlowCallsWithRingBuffer(t *testing.T) {
	store := problems.NewMemoryStore()
	j := problems.NewJournal(store, problems.WithSlowThreshold(1500*time.Millisecond))
	t.Cleanup(func() { _ = j.Close(context.Background()) })

	tenant := uuid.New()
	// Push 25 calls (first 23 fast OK, 24th slow OK, 25th error) so ring buffer caps at 20.
	for i := 1; i <= 23; i++ {
		j.Observe(context.Background(), mcp.CallEvent{
			TenantID: tenant,
			Subject:  "user:9",
			ClientID: "claude",
			Tool:     fmt.Sprintf("fast_%d", i),
			Duration: 10 * time.Millisecond,
			OK:       true,
		})
	}
	j.Observe(context.Background(), mcp.CallEvent{
		TenantID: tenant,
		Subject:  "user:9",
		ClientID: "claude",
		Tool:     "slow_report",
		Duration: 2500 * time.Millisecond,
		OK:       true,
	})
	j.Observe(context.Background(), mcp.CallEvent{
		TenantID:  tenant,
		Subject:   "user:9",
		ClientID:  "claude",
		Tool:      "failing_tool",
		Nested:    true,
		Duration:  45 * time.Millisecond,
		OK:        false,
		ErrorCode: mcp.CodeInvalidInput,
		ErrorMsg:  "bad field with Bearer secret-token-123",
		Input:     json.RawMessage(`{"password":"hidden","id":1}`),
	})

	require.NoError(t, j.Flush(context.Background()))

	recent := j.RecentCalls(tenant, "user:9", "claude")
	require.Len(t, recent, problems.RecentCallsWindow)
	assert.Equal(t, "fast_6", recent[0].Tool)
	assert.Equal(t, "failing_tool", recent[len(recent)-1].Tool)
	assert.True(t, recent[len(recent)-1].Nested)
	assert.False(t, recent[len(recent)-1].OK)
	assert.Equal(t, string(mcp.CodeInvalidInput), recent[len(recent)-1].Code)

	list, err := j.List(context.Background(), tenant, problems.ListFilter{})
	require.NoError(t, err)
	require.Len(t, list, 2)

	byMethod := map[string]problems.Problem{}
	for _, p := range list {
		byMethod[p.Method] = p
	}
	slowP := byMethod["slow_report"]
	assert.Equal(t, problems.OriginAuto, slowP.Origin)
	assert.Equal(t, problems.KindSlow, slowP.Kind)
	assert.Equal(t, int64(2500), slowP.MaxMS)

	errP := byMethod["failing_tool"]
	assert.Equal(t, problems.OriginAuto, errP.Origin)
	assert.Equal(t, problems.KindError, errP.Kind)
	assert.Equal(t, string(mcp.CodeInvalidInput), errP.ErrorCode)
	assert.NotContains(t, errP.Summary, "secret-token-123")
	assert.NotContains(t, string(errP.Details), "hidden")
	assert.Len(t, errP.RecentCalls, problems.RecentCallsWindow)
}

func TestJournal_ReportToolMergesWithAutoProblemAndResolves(t *testing.T) {
	store := problems.NewMemoryStore()
	j := problems.NewJournal(store)
	t.Cleanup(func() { _ = j.Close(context.Background()) })

	reg := mcp.NewRegistry()
	require.NoError(t, reg.Register(
		mcp.MustNew(mcp.Spec{Name: "broken_op"}, func(_ context.Context, _ struct{}) (struct{}, error) {
			return struct{}{}, mcp.Fail(mcp.CodeConflict, mcp.RecoveryReadThenPrepare, "row 123 version mismatch")
		}),
		problems.ReportTool(j),
	))
	authz := mcp.AuthorizerFunc(func(ctx context.Context, _ mcp.Principal, _ mcp.Policy) (context.Context, error) {
		return ctx, nil
	})
	eng, err := mcp.NewEngine(reg, authz, mcp.WithCallObserver(j))
	require.NoError(t, err)

	// Confirm report_problem is published as an entry point and hidden from nested callers.
	published := reg.Published()
	require.Len(t, published, 1)
	assert.Equal(t, problems.ToolName, published[0].Name)
	assert.True(t, published[0].HostOnly)

	tenant := uuid.New()
	otherTenant := uuid.New()
	ctx := mcp.WithPrincipal(context.Background(), mcp.Principal{
		TenantID: tenant, UserID: 11, ClientID: "cursor", Scopes: mcp.AllScopes(),
	})

	// 1. Trigger an automatic failure via Engine.Call.
	failRes := eng.Call(ctx, "broken_op", json.RawMessage(`{}`))
	require.False(t, failRes.OK)
	require.NoError(t, j.Flush(context.Background()))

	// 2. Agent reports the same issue via report_problem; should merge into origin="merged".
	reportRes := eng.Call(ctx, problems.ToolName, json.RawMessage(`{
		"summary": "row 999 version mismatch",
		"attempted": "update invoice with iota_secret_token_abc",
		"observed": "conflict returned",
		"kind": "error",
		"method": "broken_op",
		"error_code": "conflict",
		"details": {"token": "sk-live-secret"}
	}`))
	require.True(t, reportRes.OK, "report_problem failed: %+v", reportRes.Error)

	var out problems.ReportOutput
	require.NoError(t, json.Unmarshal(reportRes.Data, &out))
	assert.True(t, out.Recorded)
	assert.Equal(t, problems.OriginMerged, out.Origin)
	assert.Equal(t, 2, out.Occurrences)

	// Verify tenant isolation and secret masking.
	otherList, err := j.List(context.Background(), otherTenant, problems.ListFilter{})
	require.NoError(t, err)
	assert.Empty(t, otherList)

	list, err := j.List(context.Background(), tenant, problems.ListFilter{})
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, problems.OriginMerged, list[0].Origin)
	assert.Equal(t, 2, list[0].Occurrences)
	assert.NotContains(t, string(list[0].Details), "iota_secret_token_abc")
	assert.NotContains(t, string(list[0].Details), "sk-live-secret")
	assert.NotEmpty(t, list[0].RecentCalls)

	// 3. Resolve and verify filtering.
	probID, err := uuid.Parse(out.ProblemID)
	require.NoError(t, err)
	err = j.Resolve(context.Background(), otherTenant, probID)
	require.Error(t, err)
	assert.Equal(t, serrors.NotFound, serrors.CodeOf(err))

	require.NoError(t, j.Resolve(context.Background(), tenant, probID))
	unresolved, err := j.List(context.Background(), tenant, problems.ListFilter{})
	require.NoError(t, err)
	assert.Empty(t, unresolved)

	all, err := j.List(context.Background(), tenant, problems.ListFilter{IncludeResolved: true})
	require.NoError(t, err)
	require.Len(t, all, 1)
	assert.NotNil(t, all[0].ResolvedAt)
}

type blockingStore struct {
	block chan struct{}
	once  sync.Once
	mem   *problems.MemoryStore
}

func (b *blockingStore) Upsert(ctx context.Context, in problems.RecordInput) (problems.Problem, error) {
	<-b.block
	return b.mem.Upsert(ctx, in)
}

func (b *blockingStore) List(ctx context.Context, tenantID uuid.UUID, filter problems.ListFilter) ([]problems.Problem, error) {
	return b.mem.List(ctx, tenantID, filter)
}

func (b *blockingStore) Resolve(ctx context.Context, tenantID, id uuid.UUID) error {
	return b.mem.Resolve(ctx, tenantID, id)
}

func TestJournal_BoundedQueueDropsNewestWithoutBlocking(t *testing.T) {
	bs := &blockingStore{block: make(chan struct{}), mem: problems.NewMemoryStore()}
	j := problems.NewJournal(bs, problems.WithQueueSize(2))
	t.Cleanup(func() {
		bs.once.Do(func() { close(bs.block) })
		_ = j.Close(context.Background())
	})

	tenant := uuid.New()
	for i := 0; i < 20; i++ {
		j.Observe(context.Background(), mcp.CallEvent{
			TenantID:  tenant,
			Subject:   "user:1",
			Tool:      fmt.Sprintf("tool_%d", i),
			OK:        false,
			ErrorCode: mcp.CodeDependencyUnavailable,
			ErrorMsg:  "boom",
		})
	}
	assert.Positive(t, j.Dropped(), "overflowing bounded queue must drop newest instead of blocking")

	bs.once.Do(func() { close(bs.block) })
	require.NoError(t, j.Flush(context.Background()))
}
