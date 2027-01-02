package history

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/fielddiff"
	"github.com/iota-uz/iota-sdk/pkg/intl"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/language"
)

func TestDisplayValue_FollowsTheReadersLocale(t *testing.T) {
	t.Parallel()
	zone := time.FixedZone("+05", 5*3600)
	in := func(tag language.Tag) context.Context {
		return composables.WithLocation(intl.WithLocale(context.Background(), tag), zone)
	}
	for _, tc := range []struct {
		name      string
		valueType ValueType
		raw       string
		ru, en    string
	}{
		{"date", ValueDate, `"2026-12-05"`, "05.12.2026", "2026-12-05"},
		{"time in the application zone", ValueDateTime, `"2026-12-05T20:30:00Z"`, "06.12.2026 01:30", "2026-12-06 01:30"},
		{"money", ValueMoney, `{"amount":"24376070.50","currency":"UZS"}`, "24\u00a0376\u00a0070,50\u00a0UZS", "24,376,070.50\u00a0UZS"},
		{"decimal beyond a float", ValueDecimal, `"-12345678901234567890.01"`, "−12\u00a0345\u00a0678\u00a0901\u00a0234\u00a0567\u00a0890,01", "−12,345,678,901,234,567,890.01"},
		{"small decimal", ValueDecimal, `"100"`, "100", "100"},
		{"integer is left alone", ValueInteger, `2026`, "2026", "2026"},
		{"no value", ValueDate, `null`, "—", "—"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			value := fielddiff.Present(json.RawMessage(tc.raw))
			require.Equal(t, tc.ru, displayValue(in(language.Russian), Field{Type: tc.valueType}, value).Text)
			require.Equal(t, tc.en, displayValue(in(language.English), Field{Type: tc.valueType}, value).Text)
		})
	}
}

func TestFormatDecimal_BrazilianPortuguese(t *testing.T) {
	t.Parallel()
	ctx := intl.WithLocale(context.Background(), language.BrazilianPortuguese)
	require.Equal(t, "1.234.567,50", formatDecimal(ctx, "1234567.50"))
}
