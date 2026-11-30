package glossary_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/mcp/glossary"
)

func testLocalizer(locale, key string) string {
	dict := map[string]map[string]string{
		"ru": {
			"Reports.IncomeStatement.Title": "Отчет о прибылях и убытках",
			"Reports.IncomeStatement.Nav":   "Финансы -> Отчеты -> ОПиУ",
			"Payment.Status.Paid":           "Оплачено",
			"Payment.Status.Draft":          "Черновик",
		},
		"en": {
			"Reports.IncomeStatement.Title": "Income Statement",
			"Reports.IncomeStatement.Nav":   "Finance -> Reports -> P&L",
			"Payment.Status.Paid":           "Paid",
			"Payment.Status.Draft":          "Draft",
		},
	}
	return dict[locale][key]
}

func TestGlossary_ForLocaleAndTermLookup(t *testing.T) {
	reg := glossary.NewRegistry()
	require.NoError(t, reg.Register(
		glossary.Term{
			ID:           "income_statement",
			Kind:         glossary.KindReport,
			Module:       "finance",
			LabelKey:     "Reports.IncomeStatement.Title",
			DefaultLabel: "Income Statement",
			NavKey:       "Reports.IncomeStatement.Nav",
			DefaultNav:   "Finance -> Reports",
			Aliases:      []string{"ОПиУ", "P&L", "profit and loss"},
			URLPattern:   "/finance/reports/income-statement",
		},
		glossary.Term{
			ID:           "payment.status",
			Kind:         glossary.KindEnum,
			Module:       "finance",
			DefaultLabel: "Payment Status",
			EnumLabels: map[string]string{
				"paid":  "Payment.Status.Paid",
				"draft": "Payment.Status.Draft",
			},
		},
	))

	ruSnap := reg.ForLocale("ru", testLocalizer)
	assert.Equal(t, "ru", ruSnap.Locale)
	require.Len(t, ruSnap.Terms, 2)
	assert.Equal(t, "income_statement", ruSnap.Terms[0].ID)
	assert.Equal(t, "Отчет о прибылях и убытках", ruSnap.Terms[0].UILabel)
	assert.Equal(t, "Финансы -> Отчеты -> ОПиУ", ruSnap.Terms[0].UINav)
	assert.Equal(t, "Оплачено", ruSnap.Terms[1].Enums["paid"])

	lookup := glossary.NewTermLookup(reg, testLocalizer)
	ctxRU := mcp.WithPrincipal(context.Background(), mcp.Principal{
		TenantID: uuid.New(),
		UserID:   1,
		Locale:   "ru",
	})
	ctxEN := mcp.WithPrincipal(context.Background(), mcp.Principal{
		TenantID: uuid.New(),
		UserID:   1,
		Locale:   "en",
	})

	matches := lookup.Search(ctxRU, "опиу")
	require.Len(t, matches, 1)
	assert.Equal(t, "income_statement", matches[0].ID)

	enumMatches := lookup.Search(ctxRU, "оплачено")
	require.Len(t, enumMatches, 1)
	assert.Equal(t, "payment.status", enumMatches[0].ID)

	enTerm, ok := lookup.Resolve(ctxEN, "income_statement")
	require.True(t, ok)
	assert.Equal(t, "Income Statement", enTerm.UILabel)
	assert.Equal(t, "Finance -> Reports -> P&L", enTerm.UINav)
}

func TestGlossary_RegisterValidation(t *testing.T) {
	reg := glossary.NewRegistry()
	require.Error(t, reg.Register(glossary.Term{ID: "", Kind: glossary.KindEntity}))
	require.Error(t, reg.Register(glossary.Term{ID: "x", Kind: "bogus"}))
	require.NoError(t, reg.Register(glossary.Term{ID: "x", Kind: glossary.KindEntity}))
	require.Error(t, reg.Register(glossary.Term{ID: "x", Kind: glossary.KindEntity}))
}
