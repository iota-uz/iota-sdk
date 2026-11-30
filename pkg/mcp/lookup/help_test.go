package lookup_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/mcp/glossary"
	"github.com/iota-uz/iota-sdk/pkg/mcp/lookup"
)

type helpQueryIn struct {
	Report string `json:"report"`
	From   string `json:"from,omitempty"`
}

type helpQueryOut struct {
	Report string   `json:"report"`
	Rows   []string `json:"rows"`
}

type nestedDeepIn struct {
	Filter struct {
		Period struct {
			Range struct {
				Bounds struct {
					Start string `json:"start"`
					End   string `json:"end"`
				} `json:"bounds"`
			} `json:"range"`
		} `json:"period"`
		Extra string `json:"extra"`
	} `json:"filter"`
	Title string `json:"title"`
}

func setupHelpEngine(t *testing.T) (*mcp.Engine, context.Context) {
	t.Helper()
	reg := mcp.NewRegistry()

	glossReg := glossary.NewRegistry()
	require.NoError(t, glossReg.Register(glossary.Term{
		ID:           "income_statement",
		Kind:         glossary.KindReport,
		Module:       "finance",
		LabelKey:     "Reports.IncomeStatement.Title",
		DefaultLabel: "Income Statement",
		NavKey:       "Reports.IncomeStatement.Nav",
		DefaultNav:   "Finance -> Reports -> P&L",
		Aliases:      []string{"ОПиУ", "P&L"},
	}))
	termLookup := glossary.NewTermLookup(glossReg, func(locale, key string) string {
		if locale == "ru" && key == "Reports.IncomeStatement.Title" {
			return "Отчет о прибылях и убытках"
		}
		if locale == "ru" && key == "Reports.IncomeStatement.Nav" {
			return "Финансы -> Отчеты -> ОПиУ"
		}
		return ""
	})

	require.NoError(t, reg.Register(
		mcp.MustNew(mcp.Spec{
			Name:        "finance_payments_list",
			Description: "List recorded payments. Supports date and account filters.",
			Annotations: mcp.Annotations{Title: "Payments", ReadOnly: true, Idempotent: true},
			Policy:      mcp.Policy{Scopes: []string{"app:read"}},
			Meta:        map[string]any{"module": "finance"},
		}, func(context.Context, helpQueryIn) (helpQueryOut, error) { return helpQueryOut{}, nil }),
		mcp.MustNew(mcp.Spec{
			Name:        "deep_query",
			Description: strings.Repeat("Very verbose description about deep analytics. ", 60),
			Annotations: mcp.Annotations{Title: "Deep Query", ReadOnly: true},
			Policy:      mcp.Policy{Scopes: []string{"app:read"}},
			Meta:        map[string]any{"module": "analytics"},
		}, func(context.Context, nestedDeepIn) (helpQueryOut, error) { return helpQueryOut{}, nil }),
		mcp.MustNew(mcp.Spec{
			Name:        "hidden_admin",
			Description: "Admin only tool.",
			Annotations: mcp.Annotations{ReadOnly: true},
			Policy:      mcp.Policy{Scopes: []string{"admin:only"}},
		}, func(context.Context, struct{}) (struct{}, error) { return struct{}{}, nil }),
	))

	engine, err := mcp.NewEngine(reg, mcp.AuthorizerFunc(func(ctx context.Context, p mcp.Principal, policy mcp.Policy) (context.Context, error) {
		if missing := p.Scopes.Missing(policy.Scopes); len(missing) > 0 {
			return nil, mcp.Fail(mcp.CodeForbidden, mcp.RecoveryReauthenticate, "missing scope")
		}
		return ctx, nil
	}))
	require.NoError(t, err)

	helpTool, err := lookup.Help(engine, lookup.HelpConfig{
		Policy:   mcp.Policy{Scopes: []string{"app:read"}},
		Glossary: termLookup,
		Guides: map[string]lookup.Guide{
			"writes": {
				ID:      "writes",
				Title:   "Guarded Writes Workflow",
				Summary: "Prepare, review, approve, and apply changes safely.",
				Body:    "Always call prepare_changes before apply_changes.",
			},
		},
		Entries: func(ctx context.Context) []lookup.HelpEntry {
			return []lookup.HelpEntry{
				{
					Name:        "income_statement",
					Module:      "finance",
					Kind:        "report",
					Description: "Profit and loss report matching the dashboard.",
					InputSchema: &jsonschema.Schema{
						Type:     "object",
						Required: []string{"from", "to"},
						Properties: map[string]*jsonschema.Schema{
							"from": {Type: "string"},
							"to":   {Type: "string"},
						},
					},
					Examples: []lookup.Example{
						{Title: "Q1 P&L", Input: json.RawMessage(`{"from":"2026-01-01","to":"2026-03-31"}`)},
					},
				},
				{
					Name:        "payment.create",
					Module:      "finance",
					Kind:        "entity_op",
					Description: "Create a new finance payment.",
					SideEffects: true,
					RiskSummary: "Creates a posted ledger entry.",
					InputSchema: &jsonschema.Schema{
						Type:     "object",
						Required: []string{"amount", "account_id"},
						Properties: map[string]*jsonschema.Schema{
							"amount":     {Type: "string"},
							"account_id": {Type: "string"},
							"comment":    {Type: "string"},
						},
					},
					Examples: []lookup.Example{
						{Title: "Office rent", Input: json.RawMessage(`{"amount":"1500.00","account_id":"acc-1"}`)},
					},
				},
				{
					Name:        "deep_query",
					RiskSummary: strings.Repeat("Extra warning context. ", 25),
					Examples: []lookup.Example{
						{Title: "Huge example", Input: json.RawMessage(`{"title":"` + strings.Repeat("x", 1800) + `"}`)},
					},
				},
			}
		},
	})
	require.NoError(t, err)

	describeTool, err := lookup.Describe(engine, lookup.DescribeConfig{Policy: mcp.Policy{Scopes: []string{"app:read"}}})
	require.NoError(t, err)
	lookupEntry, err := lookup.New(engine, lookup.Config{Policy: mcp.Policy{Scopes: []string{"app:read"}}})
	require.NoError(t, err)
	require.NoError(t, reg.Register(helpTool, describeTool, lookupEntry))

	ctx := mcp.WithPrincipal(context.Background(), mcp.Principal{
		TenantID: uuid.New(),
		UserID:   11,
		Locale:   "ru",
		Scopes:   mcp.GrantedScopes("app:read"),
	})
	return engine, ctx
}

func callHelp(t *testing.T, engine *mcp.Engine, ctx context.Context, input any) mcp.Result {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"method": lookup.HelpName, "input": input})
	require.NoError(t, err)
	return engine.Call(ctx, lookup.ToolName, raw)
}

func TestHelp_CatalogAndModules(t *testing.T) {
	engine, ctx := setupHelpEngine(t)

	res := callHelp(t, engine, ctx, map[string]any{})
	require.True(t, res.OK, "%+v", res.Error)

	var cat lookup.HelpCatalog
	require.NoError(t, json.Unmarshal(res.Data, &cat))
	assert.Equal(t, lookup.DetailSummary, cat.Detail)
	assert.Contains(t, cat.Modules, "finance")
	assert.Len(t, cat.Guides, 1)
	assert.Equal(t, "writes", cat.Guides[0].ID)

	// Hidden admin tool must never appear in catalog.
	for _, items := range cat.Modules {
		for _, it := range items {
			assert.NotEqual(t, "hidden_admin", it.Name)
		}
	}

	// Module topic returns grouped items.
	modRes := callHelp(t, engine, ctx, map[string]any{"topic": "finance"})
	require.True(t, modRes.OK)
	var mod lookup.HelpModuleResult
	require.NoError(t, json.Unmarshal(modRes.Data, &mod))
	assert.Equal(t, "finance", mod.Module)
	assert.GreaterOrEqual(t, len(mod.Items), 3)
}

func TestHelp_ProgressiveTiersAndBriefCap(t *testing.T) {
	engine, ctx := setupHelpEngine(t)

	// Default single-item detail is "brief" and strictly <= 2000 chars.
	briefRes := callHelp(t, engine, ctx, map[string]any{"topic": "income_statement"})
	require.True(t, briefRes.OK, "%+v", briefRes.Error)
	assert.LessOrEqual(t, utf8.RuneCount(briefRes.Data), lookup.BriefMaxChars)
	var brief lookup.HelpBrief
	require.NoError(t, json.Unmarshal(briefRes.Data, &brief))
	assert.Equal(t, "income_statement", brief.Name)
	assert.Equal(t, "Отчет о прибылях и убытках", brief.UILabel)
	assert.Equal(t, "Финансы -> Отчеты -> ОПиУ", brief.UINav)
	assert.Equal(t, []string{"from", "to"}, brief.RequiredInput)
	require.NotNil(t, brief.Example)
	assert.Contains(t, brief.NextDetail, "signature")

	// Oversized brief is strictly capped <= 2000 chars.
	deepBriefRes := callHelp(t, engine, ctx, map[string]any{"topic": "deep_query"})
	require.True(t, deepBriefRes.OK)
	assert.LessOrEqual(t, len(deepBriefRes.Data), lookup.BriefMaxChars)
	assert.LessOrEqual(t, utf8.RuneCount(deepBriefRes.Data), lookup.BriefMaxChars)

	// Tier 3: signature.
	sigRes := callHelp(t, engine, ctx, map[string]any{"topic": "payment.create", "detail": "signature"})
	require.True(t, sigRes.OK)
	var sig lookup.HelpSignature
	require.NoError(t, json.Unmarshal(sigRes.Data, &sig))
	assert.Equal(t, "payment.create", sig.Name)
	assert.Contains(t, sig.InputType, "amount: string")
	assert.Contains(t, sig.InputType, "comment?: string")
	assert.Len(t, sig.Examples, 1)

	// Tier 4: full schema.
	schemaRes := callHelp(t, engine, ctx, map[string]any{"topic": "payment.create", "detail": "schema"})
	require.True(t, schemaRes.OK)
	var sch lookup.HelpSchema
	require.NoError(t, json.Unmarshal(schemaRes.Data, &sch))
	require.NotNil(t, sch.InputSchema)
	assert.Contains(t, sch.InputSchema.Properties, "amount")
}

func TestHelp_LocalizedFreeTextSearchGuidesAndFuzzySuggestions(t *testing.T) {
	engine, ctx := setupHelpEngine(t)

	// Searching Cyrillic alias "ОПиУ" finds income_statement!
	searchRes := callHelp(t, engine, ctx, map[string]any{"topic": "ОПиУ"})
	require.True(t, searchRes.OK, "%+v", searchRes.Error)
	assert.Contains(t, string(searchRes.Data), "income_statement")

	// Guides listing and guide:<id>.
	guidesRes := callHelp(t, engine, ctx, map[string]any{"topic": "guides"})
	require.True(t, guidesRes.OK)
	assert.Contains(t, string(guidesRes.Data), "writes")

	guideRes := callHelp(t, engine, ctx, map[string]any{"topic": "guide:writes"})
	require.True(t, guideRes.OK)
	var g lookup.Guide
	require.NoError(t, json.Unmarshal(guideRes.Data, &g))
	assert.Equal(t, "Always call prepare_changes before apply_changes.", g.Body)

	// Unknown topic returns Levenshtein did_you_mean suggestions.
	missRes := callHelp(t, engine, ctx, map[string]any{"topic": "incom_statment"})
	require.True(t, missRes.OK)
	var miss lookup.HelpNotFound
	require.NoError(t, json.Unmarshal(missRes.Data, &miss))
	assert.False(t, miss.Found)
	assert.Contains(t, miss.DidYouMean, "income_statement")

	// Describe still works identically for backwards compatibility.
	descRes := engine.Call(ctx, lookup.ToolName, json.RawMessage(`{"method":"describe","input":{}}`))
	require.True(t, descRes.OK)
	assert.Contains(t, string(descRes.Data), "help")
}
