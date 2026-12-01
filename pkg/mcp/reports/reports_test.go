package reports_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/mcp/reports"
)

type pnlSpec struct{}

func (pnlSpec) ID() string        { return "income_statement" }
func (pnlSpec) TitleKey() string  { return "Reports.PnL.Title" }
func (pnlSpec) NavKey() string    { return "Reports.PnL.Nav" }
func (pnlSpec) Aliases() []string { return []string{"ОПиУ", "P&L"} }
func (pnlSpec) Policy() mcp.Policy {
	return mcp.Policy{Scopes: []string{"reports:read"}}
}
func (pnlSpec) ParamsSchema() *jsonschema.Schema {
	return &jsonschema.Schema{
		Type:                 "object",
		Required:             []string{"from", "to"},
		AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}},
		Properties: map[string]*jsonschema.Schema{
			"from": {Type: "string"},
			"to":   {Type: "string"},
		},
	}
}
func (pnlSpec) ScreenURL(params json.RawMessage) string {
	var p struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	_ = json.Unmarshal(params, &p)
	return "/finance/reports/income-statement?from=" + p.From + "&to=" + p.To
}

func (pnlSpec) Compute(_ context.Context, params json.RawMessage) (*reports.ReportDocument, error) {
	var p struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	_ = json.Unmarshal(params, &p)
	return &reports.ReportDocument{
		ReportID: "income_statement",
		Title:    "Income Statement",
		From:     p.From,
		To:       p.To,
		Basis: reports.ReportBasis{
			DateField:      "transaction_date",
			Currency:       "UZS",
			FXPolicy:       "cbu_spot",
			Excludes:       []string{"internal_transfers"},
			FormulaSummary: "Revenue - COGS - OpEx",
		},
		Cards: []reports.Card{
			{
				ID:    "revenue",
				Label: "Revenue",
				Value: reports.Cell{Raw: "1500.50", Display: "1 500.50 UZS", Drill: "rev:q1"},
			},
		},
		Matrix: &reports.Matrix{
			Title:   "Monthly P&L",
			Columns: []string{"Jan"},
			Rows: []reports.MatrixRow{
				{
					Label: "Sales",
					Cells: []reports.Cell{{Raw: "1500.50", Display: "1 500.50", Drill: "rev:q1"}},
					Total: reports.Cell{Raw: "1500.50", Display: "1 500.50", Drill: "rev:q1"},
					Count: 2,
				},
			},
		},
	}, nil
}

func (pnlSpec) Drill(_ context.Context, token string) (*reports.DrillResult, error) {
	if token != "rev:q1" {
		return nil, mcp.Fail(mcp.CodeNotFound, mcp.RecoveryFixInput, "unknown drill token")
	}
	return &reports.DrillResult{
		ReportID: "income_statement",
		Title:    "Revenue Q1",
		Total:    reports.Cell{Raw: "1500.50", Display: "1 500.50 UZS"},
		Rows: []reports.DrillRow{
			{ID: "p-1", Entity: "payment", Date: "2026-01-10", Label: "Invoice #1", Amount: reports.Cell{Raw: "1000.25", Display: "1 000.25"}},
			{ID: "p-2", Entity: "payment", Date: "2026-01-15", Label: "Invoice #2", Amount: reports.Cell{Raw: "500.25", Display: "500.25"}},
		},
	}, nil
}

func TestReports_ToolsAndParityHelpers(t *testing.T) {
	reg := reports.NewRegistry()
	require.NoError(t, reg.Register(pnlSpec{}))

	// CI screen coverage verification.
	reports.VerifyReports(t, reg, []string{"income_statement"})

	authz := mcp.AuthorizerFunc(func(ctx context.Context, p mcp.Principal, policy mcp.Policy) (context.Context, error) {
		if missing := p.Scopes.Missing(policy.Scopes); len(missing) > 0 {
			return nil, mcp.Fail(mcp.CodeForbidden, mcp.RecoveryReauthenticate, "missing scope")
		}
		return ctx, nil
	})
	tools, err := reports.Tools(reg, reports.WithAuthorizer(authz), reports.WithLocalizer(func(_ context.Context, key string) string {
		if key == "Reports.PnL.Title" {
			return "Отчет о прибылях и убытках"
		}
		return ""
	}))
	require.NoError(t, err)
	require.Len(t, tools, 3)

	mcpReg := mcp.NewRegistry()
	require.NoError(t, mcpReg.Register(tools...))
	engine, err := mcp.NewEngine(mcpReg, authz)
	require.NoError(t, err)

	ctx := mcp.WithPrincipal(context.Background(), mcp.Principal{
		TenantID: uuid.New(),
		UserID:   1,
		Locale:   "ru",
		Scopes:   mcp.GrantedScopes("reports:read"),
	})

	// reports_list with Cyrillic alias filter.
	listRes := engine.Call(ctx, reports.ToolList, json.RawMessage(`{"query":"ОПиУ"}`))
	require.True(t, listRes.OK, "%+v", listRes.Error)
	assert.Contains(t, string(listRes.Data), "income_statement")
	assert.Contains(t, string(listRes.Data), "Отчет о прибылях и убытках")

	// Unauthorized caller sees no reports.
	noScopeCtx := mcp.WithPrincipal(context.Background(), mcp.Principal{TenantID: uuid.New(), UserID: 2})
	emptyList := engine.Call(noScopeCtx, reports.ToolList, json.RawMessage(`{}`))
	require.True(t, emptyList.OK)
	assert.JSONEq(t, `{"reports":[]}`, string(emptyList.Data))

	// reports_run validates params schema.
	badParams := engine.Call(ctx, reports.ToolRun, json.RawMessage(`{"report_id":"income_statement","params":{"from":"2026-01-01"}}`))
	require.False(t, badParams.OK)
	assert.Equal(t, mcp.CodeInvalidInput, badParams.Error.Code)

	// reports_run returns canonical document + ScreenURL.
	runRes := engine.Call(ctx, reports.ToolRun, json.RawMessage(`{"report_id":"income_statement","params":{"from":"2026-01-01","to":"2026-01-31"}}`))
	require.True(t, runRes.OK, "%+v", runRes.Error)
	var doc reports.ReportDocument
	require.NoError(t, json.Unmarshal(runRes.Data, &doc))
	assert.Equal(t, "/finance/reports/income-statement?from=2026-01-01&to=2026-01-31", doc.ScreenURL)

	// reports_run accepts "report" as a forgiving alias for "report_id".
	aliasRunRes := engine.Call(ctx, reports.ToolRun, json.RawMessage(`{"report":"income_statement","params":{"from":"2026-01-01","to":"2026-01-31"}}`))
	require.True(t, aliasRunRes.OK, "%+v", aliasRunRes.Error)
	var aliasDoc reports.ReportDocument
	require.NoError(t, json.Unmarshal(aliasRunRes.Data, &aliasDoc))
	assert.Equal(t, "income_statement", aliasDoc.ReportID)

	// reports_drill also accepts "report" as a forgiving alias for "report_id".
	aliasDrillRes := engine.Call(ctx, reports.ToolDrill, json.RawMessage(`{"report":"income_statement","token":"rev:q1"}`))
	require.True(t, aliasDrillRes.OK, "%+v", aliasDrillRes.Error)

	// ReconcileDrill parity check through reports_drill tool.
	reports.ReconcileDrill(t, &doc, func(token string) (*reports.DrillResult, error) {
		raw, err := json.Marshal(map[string]string{"report_id": "income_statement", "token": token})
		require.NoError(t, err)
		res := engine.Call(ctx, reports.ToolDrill, raw)
		if !res.OK {
			return nil, res.Error
		}
		var dr reports.DrillResult
		require.NoError(t, json.Unmarshal(res.Data, &dr))
		return &dr, nil
	})
}
