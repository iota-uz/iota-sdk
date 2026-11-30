package spec_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/fielddiff"
	"github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/mcp/spec"
)

func testCatalog(t *testing.T) *spec.Catalog {
	t.Helper()
	cat := spec.NewCatalog()
	require.NoError(t, cat.Register(spec.EntitySpec{
		Name:         "payment",
		Module:       "finance",
		LabelKey:     "Finance.Payment.Singular",
		DefaultLabel: "Payment",
		NavKey:       "Finance.Payment.Nav",
		DefaultNav:   "Finance -> Payments",
		Aliases:      []string{"Платеж"},
		URLPattern:   "/finance/payments/{id}",
		Fields: []spec.FieldMeta{
			{Name: "account", LabelKey: "Finance.Payment.Account", DefaultLabel: "Account", Type: "string"},
			{Name: "currency", LabelKey: "Finance.Payment.Currency", DefaultLabel: "Currency", Type: "string"},
			{Name: "amount", LabelKey: "Finance.Payment.Amount", DefaultLabel: "Amount", Type: "decimal"},
			{
				Name:         "status",
				LabelKey:     "Finance.Payment.Status",
				DefaultLabel: "Status",
				Type:         "enum",
				EnumLabelKeys: map[string]string{
					"paid":  "Finance.Status.Paid",
					"draft": "Finance.Status.Draft",
				},
			},
		},
		Ops: []spec.OpSpec{
			{
				Name:         "create",
				Description:  "Create a payment.",
				LabelKey:     "Common.Create",
				DefaultLabel: "Create",
				InputSchema: &jsonschema.Schema{
					Type:                 "object",
					Required:             []string{"account", "amount"},
					AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}},
					Properties: map[string]*jsonschema.Schema{
						"account":  {Type: "string"},
						"amount":   {Type: "string"},
						"currency": {Type: "string"},
					},
				},
				Examples: []spec.Example{
					{Title: "Simple payment", Input: json.RawMessage(`{"account":"Main","amount":"100.00","currency":"UZS"}`)},
				},
				Handler: func(context.Context, json.RawMessage) (any, error) { return map[string]any{"ok": true}, nil },
			},
			{
				Name:         "update",
				Description:  "Update a payment.",
				LabelKey:     "Common.Update",
				DefaultLabel: "Update",
				InputSchema: &jsonschema.Schema{
					Type:     "object",
					Required: []string{"id"},
					Properties: map[string]*jsonschema.Schema{
						"id":     {Type: "string"},
						"status": {Type: "string"},
					},
				},
				Handler: func(context.Context, json.RawMessage) (any, error) { return map[string]any{"ok": true}, nil },
			},
		},
	}))
	return cat
}

func TestPlanPresenter_TableGroupingAndHoistedSharedFields(t *testing.T) {
	cat := testCatalog(t)
	dict := map[string]map[string]string{
		"ru": {
			"Finance.Payment.Singular": "Платеж",
			"Finance.Payment.Account":  "Счет",
			"Finance.Payment.Currency": "Валюта",
			"Finance.Payment.Amount":   "Сумма",
			"Finance.Payment.Status":   "Статус",
			"Finance.Status.Paid":      "Оплачено",
			"Finance.Status.Draft":     "Черновик",
			"Common.Create":            "Создать",
			"Common.Update":            "Обновить",
		},
	}

	presenter := spec.NewPlanPresenter(spec.PresenterConfig{
		Catalog: cat,
		Localizer: func(locale, key string) string {
			return dict[locale][key]
		},
	})

	items := []spec.PlanItem{
		{
			Index: 0, Entity: "payment", Op: "create",
			Diff: []fielddiff.Diff{
				{Field: "account", After: fielddiff.Present(json.RawMessage(`"Main"`))},
				{Field: "currency", After: fielddiff.Present(json.RawMessage(`"UZS"`))},
				{Field: "amount", After: fielddiff.Present(json.RawMessage(`"100"`))},
				{Field: "status", After: fielddiff.Present(json.RawMessage(`"paid"`))},
			},
		},
		{
			Index: 1, Entity: "payment", Op: "create",
			Diff: []fielddiff.Diff{
				{Field: "account", After: fielddiff.Present(json.RawMessage(`"Main"`))},
				{Field: "currency", After: fielddiff.Present(json.RawMessage(`"UZS"`))},
				{Field: "amount", After: fielddiff.Present(json.RawMessage(`"250"`))},
				{Field: "status", After: fielddiff.Present(json.RawMessage(`"paid"`))},
			},
		},
		{
			Index: 2, Entity: "payment", Op: "create",
			Diff: []fielddiff.Diff{
				{Field: "account", After: fielddiff.Present(json.RawMessage(`"Main"`))},
				{Field: "currency", After: fielddiff.Present(json.RawMessage(`"UZS"`))},
				{Field: "amount", After: fielddiff.Present(json.RawMessage(`"400"`))},
				{Field: "status", After: fielddiff.Present(json.RawMessage(`"paid"`))},
			},
		},
		{
			Index: 3, Entity: "payment", Op: "update", ID: "pay-9", URL: "/finance/payments/pay-9",
			Diff: []fielddiff.Diff{
				{Field: "status", Before: fielddiff.Present(json.RawMessage(`"draft"`)), After: fielddiff.Present(json.RawMessage(`"paid"`))},
			},
		},
	}

	ctx := mcp.WithPrincipal(context.Background(), mcp.Principal{
		TenantID: uuid.New(),
		UserID:   1,
		Locale:   "ru",
	})

	plan := presenter.Present(ctx, items, []string{"FX rate is estimated"}, []string{"High value requires approval"})
	assert.Equal(t, "ru", plan.Locale)
	assert.Contains(t, plan.Summary, "Создать Платеж (3)")
	assert.Contains(t, plan.Summary, "Обновить Платеж (1)")
	require.Len(t, plan.Groups, 2)

	// Group 0: collapsed into a table with shared fields hoisted (account, currency, status).
	tbl := plan.Groups[0]
	assert.Equal(t, "table", tbl.Kind)
	assert.Equal(t, "Платеж", tbl.EntityLabel)
	assert.Equal(t, 3, tbl.Count)
	require.Len(t, tbl.SharedFields, 3)
	assert.Equal(t, "Счет", tbl.SharedFields[0].Label)
	assert.Equal(t, "Main", tbl.SharedFields[0].After)
	assert.Equal(t, "Оплачено", tbl.SharedFields[2].After)

	// Only differing field (amount) stays in per-row columns.
	require.Len(t, tbl.Columns, 1)
	assert.Equal(t, "amount", tbl.Columns[0].Field)
	assert.Equal(t, "Сумма", tbl.Columns[0].Label)
	require.Len(t, tbl.Rows, 3)
	assert.Equal(t, "100", tbl.Rows[0].Values["amount"])
	assert.Equal(t, "250", tbl.Rows[1].Values["amount"])
	assert.Equal(t, "400", tbl.Rows[2].Values["amount"])

	// Group 1: single update item with localized enum diff.
	upd := plan.Groups[1]
	assert.Equal(t, "item", upd.Kind)
	require.Len(t, upd.Rows, 1)
	require.Len(t, upd.Rows[0].Fields, 1)
	assert.Equal(t, "Черновик", upd.Rows[0].Fields[0].Before)
	assert.Equal(t, "Оплачено", upd.Rows[0].Fields[0].After)
}

func TestResolveUnique_RejectsAmbiguous(t *testing.T) {
	id, display, err := spec.ResolveUnique("Main", []spec.RefCandidate{{ID: "acc-1", Display: "Main UZS"}})
	require.NoError(t, err)
	assert.Equal(t, "acc-1", id)
	assert.Equal(t, "Main UZS", display)

	_, _, err = spec.ResolveUnique("Main", []spec.RefCandidate{
		{ID: "acc-1", Display: "Main UZS"},
		{ID: "acc-2", Display: "Main USD"},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "ambiguous")

	_, _, err = spec.ResolveUnique("Missing", nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not_found")
}

func TestVerifyRegistry_PassesValidAndFailsViolations(t *testing.T) {
	cat := testCatalog(t)
	translations := map[string]string{
		"Finance.Payment.Singular": "Payment",
		"Finance.Payment.Nav":      "Finance -> Payments",
		"Finance.Payment.Account":  "Account",
		"Finance.Payment.Currency": "Currency",
		"Finance.Payment.Amount":   "Amount",
		"Finance.Payment.Status":   "Status",
		"Finance.Status.Paid":      "Paid",
		"Finance.Status.Draft":     "Draft",
		"Common.Create":            "Create",
		"Common.Update":            "Update",
	}

	spec.VerifyRegistry(t, spec.VerifyOptions{
		Catalog:            cat,
		Localizer:          func(key string) string { return translations[key] },
		ServerInstructions: "Short valid instructions.",
	})

	// Glossary projection preserves entity + fields + enums.
	terms := cat.ToGlossaryTerms()
	assert.Len(t, terms, 5)

	// Verify failure detection via mock testing.TB.
	mt := &recordingTB{TB: t}
	badCat := spec.NewCatalog()
	require.NoError(t, badCat.Register(spec.EntitySpec{
		Name:     "broken",
		LabelKey: "Missing.Key",
		Ops: []spec.OpSpec{{
			Name: "create",
			InputSchema: &jsonschema.Schema{
				Type:       "object",
				Required:   []string{"name"},
				Properties: map[string]*jsonschema.Schema{"name": {Type: "string"}},
			},
			Examples: []spec.Example{{Title: "Bad", Input: json.RawMessage(`{}`)}},
			// Handler intentionally nil.
		}},
	}))
	spec.VerifyRegistry(mt, spec.VerifyOptions{
		Catalog:            badCat,
		Localizer:          func(string) string { return "" },
		ServerInstructions: strings.Repeat("a", 2050),
	})
	assert.GreaterOrEqual(t, len(mt.errors), 4, "expected instructions, missing translation, missing handler, and invalid example errors")
}

type recordingTB struct {
	testing.TB
	errors []string
}

func (r *recordingTB) Helper() {}
func (r *recordingTB) Errorf(format string, args ...any) {
	r.errors = append(r.errors, format)
}
