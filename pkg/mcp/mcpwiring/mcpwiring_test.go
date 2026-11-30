package mcpwiring_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/mcp/changes"
	"github.com/iota-uz/iota-sdk/pkg/mcp/execute"
	"github.com/iota-uz/iota-sdk/pkg/mcp/glossary"
	"github.com/iota-uz/iota-sdk/pkg/mcp/lookup"
	"github.com/iota-uz/iota-sdk/pkg/mcp/mcpwiring"
	"github.com/iota-uz/iota-sdk/pkg/mcp/problems"
	"github.com/iota-uz/iota-sdk/pkg/mcp/reports"
	"github.com/iota-uz/iota-sdk/pkg/mcp/spec"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

type allow struct{}

func (allow) Authorize(ctx context.Context, _ mcp.Principal, _ mcp.Policy) (context.Context, error) {
	return ctx, nil
}

type auditor struct{}

func (auditor) Record(context.Context, mcp.AuditEntry) {}

func (auditor) RecordConfirmed(context.Context, mcp.AuditEntry) error { return nil }

type noopChangesStore struct{}

func (noopChangesStore) InTx(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}
func (noopChangesStore) SavePlan(context.Context, changes.Plan) error   { return nil }
func (noopChangesStore) UpdatePlan(context.Context, changes.Plan) error { return nil }
func (noopChangesStore) Plan(context.Context, string, string) (changes.Plan, error) {
	return changes.Plan{}, serrors.New(serrors.NotFound, "not found")
}
func (noopChangesStore) ListPlans(context.Context, string, changes.PlanFilter) ([]changes.Plan, error) {
	return nil, nil
}
func (noopChangesStore) SaveApproval(context.Context, changes.Approval) error { return nil }
func (noopChangesStore) Approval(context.Context, string, string) (changes.Approval, error) {
	return changes.Approval{}, serrors.New(serrors.NotFound, "not found")
}
func (noopChangesStore) PlanApproval(context.Context, string, string, string, string, time.Time) (changes.Approval, error) {
	return changes.Approval{}, serrors.New(serrors.NotFound, "not found")
}
func (noopChangesStore) ClaimOperation(context.Context, changes.Operation) (changes.Operation, error) {
	return changes.Operation{}, nil
}
func (noopChangesStore) Operation(context.Context, string, string, string) (changes.Operation, error) {
	return changes.Operation{}, serrors.New(serrors.NotFound, "not found")
}
func (noopChangesStore) OperationByID(context.Context, string, string) (changes.Operation, error) {
	return changes.Operation{}, serrors.New(serrors.NotFound, "not found")
}
func (noopChangesStore) OperationByKey(context.Context, string, string, string) (changes.Operation, error) {
	return changes.Operation{}, serrors.New(serrors.NotFound, "not found")
}
func (noopChangesStore) ListOperations(context.Context, string, changes.OperationFilter) ([]changes.Operation, error) {
	return nil, nil
}
func (noopChangesStore) LockOperation(context.Context, string) (changes.Operation, error) {
	return changes.Operation{}, serrors.New(serrors.NotFound, "not found")
}
func (noopChangesStore) CompleteOperation(context.Context, string, changes.Receipt, []changes.Effect) error {
	return nil
}
func (noopChangesStore) SaveOperationUndo(context.Context, string, json.RawMessage, bool) error {
	return nil
}
func (noopChangesStore) MarkOperationUndone(context.Context, string, string, string, time.Time) error {
	return nil
}
func (noopChangesStore) FailOperation(context.Context, string, *changes.Receipt, string, *mcp.Failure) error {
	return nil
}
func (noopChangesStore) PendingEffects(context.Context, int) ([]changes.PendingEffect, error) {
	return nil, nil
}
func (noopChangesStore) FinishEffect(context.Context, string, bool, int, string, bool) error {
	return nil
}
func (noopChangesStore) SettleEffects(context.Context, string) error            { return nil }
func (noopChangesStore) SaveAudit(context.Context, []changes.AuditRecord) error { return nil }
func (noopChangesStore) UndeliveredAudit(context.Context, string, int) ([]changes.AuditRecord, error) {
	return nil, nil
}
func (noopChangesStore) MarkAudited(context.Context, string, int) error { return nil }
func (noopChangesStore) DeferAudit(context.Context, string, int) error  { return nil }
func (noopChangesStore) ListPolicyRules(context.Context, string) ([]changes.PolicyRule, error) {
	return nil, nil
}
func (noopChangesStore) UpsertPolicyRule(context.Context, changes.PolicyRule) error { return nil }
func (noopChangesStore) DeletePolicyRule(context.Context, string, string) error     { return nil }
func (noopChangesStore) ListPolicyGrants(context.Context, string, bool, time.Time) ([]changes.PolicyGrant, error) {
	return nil, nil
}
func (noopChangesStore) CreatePolicyGrant(context.Context, changes.PolicyGrant) error { return nil }
func (noopChangesStore) RevokePolicyGrant(context.Context, string, string, time.Time) error {
	return nil
}

type dummyReport struct{}

func (dummyReport) ID() string                       { return "dummy" }
func (dummyReport) TitleKey() string                 { return "Dummy" }
func (dummyReport) NavKey() string                   { return "Reports.Dummy" }
func (dummyReport) Aliases() []string                { return nil }
func (dummyReport) Policy() mcp.Policy               { return mcp.Policy{} }
func (dummyReport) ParamsSchema() *jsonschema.Schema { return &jsonschema.Schema{Type: "object"} }
func (dummyReport) ScreenURL(json.RawMessage) string { return "/reports/dummy" }
func (dummyReport) Compute(context.Context, json.RawMessage) (*reports.ReportDocument, error) {
	return &reports.ReportDocument{ReportID: "dummy"}, nil
}
func (dummyReport) Drill(context.Context, string) (*reports.DrillResult, error) {
	return &reports.DrillResult{ReportID: "dummy"}, nil
}

// The component is on when the application gives it a registry, and a registry without the rest of the
// required configuration is an error that names what is missing.
func TestOptionsEnablement(t *testing.T) {
	t.Parallel()
	off := mcpwiring.Options{}
	assert.False(t, off.Enabled())
	require.NoError(t, off.Validate(), "without a registry nothing is required")

	partial := mcpwiring.Options{Registry: mcp.NewRegistry(), Authorizer: allow{}}
	assert.True(t, partial.Enabled())
	err := partial.Validate()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Auditor")
	assert.Contains(t, err.Error(), "ApprovalURL")
	assert.NotContains(t, err.Error(), "Authorizer")

	full := mcpwiring.Options{Registry: mcp.NewRegistry(), Authorizer: allow{}, Auditor: auditor{},
		ApprovalURL: func(id string) string { return "/approvals/" + id }}
	require.NoError(t, full.Validate())
}

func TestComponent_WiresOptionalV2Capabilities(t *testing.T) {
	t.Parallel()
	reg := mcp.NewRegistry()
	journal := problems.NewJournal(problems.NewMemoryStore())
	t.Cleanup(func() { _ = journal.Close(context.Background()) })

	repReg := reports.NewRegistry()
	require.NoError(t, repReg.Register(dummyReport{}))

	gloss := glossary.NewRegistry()
	require.NoError(t, gloss.Register(glossary.Term{ID: "invoice", Kind: glossary.KindEntity, DefaultLabel: "Invoice"}))

	cat := spec.NewCatalog()
	notifier := changes.NewPlanNotifier()
	policyEngine := changes.DefaultAutoGuardedPolicy()

	engine := composition.NewEngine()
	require.NoError(t, engine.Register(mcpwiring.NewComponent(mcpwiring.Options{
		Registry:          reg,
		Authorizer:        allow{},
		Auditor:           auditor{},
		ApprovalURL:       func(id string) string { return "/mcp-ui/plans/" + id },
		Store:             noopChangesStore{},
		PolicyEngine:      policyEngine,
		Notifier:          notifier,
		Problems:          journal,
		Reports:           repReg,
		Glossary:          gloss,
		SpecCatalog:       cat,
		HelpConfig:        &lookup.HelpConfig{},
		Kafig:             true,
		DisableBackground: true,
	})))

	container, err := engine.Compile(composition.NewBuildContext(nil, nil))
	require.NoError(t, err)

	ctx := context.Background()
	require.NoError(t, composition.Start(ctx, container))
	defer func() { require.NoError(t, composition.Stop(ctx, container)) }()

	// Verify changes service and v2 providers are resolved in container.
	holder, err := composition.Resolve[*mcpwiring.Changes](container)
	require.NoError(t, err)
	svc, ok := holder.Service()
	require.True(t, ok)
	assert.Equal(t, notifier, svc.Notifier())

	resolvedSpec, err := composition.Resolve[*spec.Catalog](container)
	require.NoError(t, err)
	assert.Equal(t, cat, resolvedSpec)

	// Verify v2 tools are registered.
	for _, toolName := range []string{
		problems.ToolName,
		reports.ToolList,
		reports.ToolRun,
		reports.ToolDrill,
		lookup.HelpName,
		execute.ToolName,
	} {
		_, exists := reg.Spec(toolName)
		assert.True(t, exists, "expected tool %q to be registered", toolName)
	}
}
