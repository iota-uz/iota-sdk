package excel_test

import (
	"bytes"
	"context"
	"flag"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/excel"
)

var updateExcelGolden = flag.Bool("update-excel-golden", false, "regenerate pkg/excel golden workbooks")

// goldenRows covers every value kind the exporter types: integers, floats,
// numerics, decimals, dates, explicit cell formats, formulas, text and blanks.
func goldenRows() [][]interface{} {
	when := time.Date(2026, 3, 14, 9, 26, 53, 0, time.UTC)
	return [][]interface{}{
		{1, "Alpha", 1234.5, pgtype.Numeric{Int: big.NewInt(1477381400), Exp: -2, Valid: true}, when, excel.Date(when), "=1+1"},
		{2, "Бета", -0.25, decimal.RequireFromString("42.125"), nil, excel.PercentPoints(20.2), excel.Formula{Expression: "SUM(A2:A3)"}},
		{3, "", 0.0, pgtype.Numeric{}, when.Add(48 * time.Hour), excel.Cell{Value: 7, NumberFormat: "#,##0"}, "plain"},
		{int64(4), "Gamma", 99999.99, decimal.RequireFromString("-1"), when, excel.DateTime(when), ""},
	}
}

var goldenHeaders = []string{"ID", "Name", "Amount", "Numeric", "When", "Format", "Text"}

func goldenSource() excel.DataSource {
	return NewMockDataSource(goldenHeaders, goldenRows())
}

// goldenCases are the configurations whose output must stay byte-for-byte the
// same: every option this package added later is opt-in.
func goldenCases() []struct {
	name   string
	opts   *excel.ExportOptions
	styles *excel.StyleOptions
} {
	plain := excel.DefaultOptions()
	plain.IncludeHeaders = false
	return []struct {
		name   string
		opts   *excel.ExportOptions
		styles *excel.StyleOptions
	}{
		{name: "defaults"},
		{name: "no_headers_no_styles", opts: plain, styles: &excel.StyleOptions{}},
	}
}

func TestExcelExporter_GoldenDefaultOutput(t *testing.T) {
	for _, tc := range goldenCases() {
		t.Run(tc.name, func(t *testing.T) {
			exporter := excel.NewExcelExporter(tc.opts, tc.styles)

			buffered, err := exporter.Export(context.Background(), goldenSource())
			require.NoError(t, err)
			assertGolden(t, tc.name+"_buffered.xlsx", buffered)

			var streamed bytes.Buffer
			require.NoError(t, exporter.ExportToWriter(context.Background(), &streamed, goldenSource()))
			assertGolden(t, tc.name+"_streamed.xlsx", streamed.Bytes())
		})
	}
}

func assertGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", "golden", name)
	if *updateExcelGolden {
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, got, 0o644))
		return
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err, "missing golden %s; run with -update-excel-golden", path)
	require.True(t, bytes.Equal(want, got), "%s: workbook bytes changed", name)
}
