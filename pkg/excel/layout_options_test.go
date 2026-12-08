package excel_test

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	"github.com/iota-uz/iota-sdk/pkg/excel"
)

func namedSource(name string, headers []string, rows [][]interface{}) *MockDataSource {
	ds := NewMockDataSource(headers, rows)
	ds.sheetName = name
	return ds
}

// exportBoth runs the buffered and the streaming writer over a fresh source
// and hands each workbook to check.
func exportBoth(
	t *testing.T,
	opts *excel.ExportOptions,
	styles *excel.StyleOptions,
	source func() excel.DataSource,
	check func(t *testing.T, f *excelize.File),
) {
	t.Helper()
	exporter := excel.NewExcelExporter(opts, styles)
	t.Run("buffered", func(t *testing.T) {
		data, err := exporter.Export(context.Background(), source())
		require.NoError(t, err)
		f, err := excelize.OpenReader(bytes.NewReader(data))
		require.NoError(t, err)
		check(t, f)
	})
	t.Run("streaming", func(t *testing.T) {
		var buf bytes.Buffer
		require.NoError(t, exporter.ExportToWriter(context.Background(), &buf, source()))
		f, err := excelize.OpenReader(bytes.NewReader(buf.Bytes()))
		require.NoError(t, err)
		check(t, f)
	})
}

func cellStyleOf(t *testing.T, f *excelize.File, sheet, cell string) *excelize.Style {
	t.Helper()
	styleID, err := f.GetCellStyle(sheet, cell)
	require.NoError(t, err)
	style, err := f.GetStyle(styleID)
	require.NoError(t, err)
	return style
}

func cellText(t *testing.T, f *excelize.File, sheet, cell string) string {
	t.Helper()
	value, err := f.GetCellValue(sheet, cell)
	require.NoError(t, err)
	return value
}

func TestExcelExporter_ColumnWidths(t *testing.T) {
	opts := excel.DefaultOptions()
	opts.ColumnWidths = []float64{30, 0, 8.5, 12}
	source := func() excel.DataSource {
		return NewMockDataSource([]string{"A", "B", "C"}, [][]interface{}{{1, 2, 3}})
	}

	exportBoth(t, opts, nil, source, func(t *testing.T, f *excelize.File) {
		t.Helper()
		for col, want := range map[string]float64{"A": 30, "B": excel.DefaultColumnWidth, "C": 8.5, "D": 12} {
			width, err := f.GetColWidth("TestSheet", col)
			require.NoError(t, err)
			assert.InDelta(t, want, width, 0.001, "column %s", col)
		}
	})

	t.Run("a width Excel refuses is an error", func(t *testing.T) {
		tooWide := excel.DefaultOptions()
		tooWide.ColumnWidths = []float64{0, 300}
		exporter := excel.NewExcelExporter(tooWide, nil)
		_, err := exporter.Export(context.Background(), source())
		require.ErrorContains(t, err, "column 2")
		err = exporter.ExportToWriter(context.Background(), &bytes.Buffer{}, source())
		require.ErrorContains(t, err, "column 2")
	})
}

func TestExcelExporter_TitleRowsAndHeaderRow(t *testing.T) {
	period := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	opts := excel.DefaultOptions()
	opts.TitleRows = []excel.TitleRow{
		{
			Values:      []any{"Agent acts"},
			Style:       &excel.CellStyle{Font: &excel.FontStyle{Bold: true, Size: 14}},
			MergeAcross: true,
			Height:      24,
		},
		{Values: []any{"Period", excel.Date(period), 1500.5}},
	}
	opts.HeaderRow = 4
	source := func() excel.DataSource {
		return NewMockDataSource([]string{"ID", "Name", "Amount"}, [][]interface{}{{1, "A", 10.0}, {2, "B", 20.0}})
	}

	exportBoth(t, opts, nil, source, func(t *testing.T, f *excelize.File) {
		t.Helper()
		const sheet = "TestSheet"
		assert.Equal(t, "Agent acts", cellText(t, f, sheet, "A1"))
		merged, err := f.GetMergeCells(sheet)
		require.NoError(t, err)
		require.Len(t, merged, 1)
		assert.Equal(t, "A1", merged[0].GetStartAxis())
		assert.Equal(t, "C1", merged[0].GetEndAxis())
		title := cellStyleOf(t, f, sheet, "A1")
		require.NotNil(t, title.Font)
		assert.True(t, title.Font.Bold)
		assert.Equal(t, title, cellStyleOf(t, f, sheet, "C1"), "the merged range carries the title style")
		height, err := f.GetRowHeight(sheet, 1)
		require.NoError(t, err)
		assert.InDelta(t, 24, height, 0.001)

		assert.Equal(t, "Period", cellText(t, f, sheet, "A2"))
		assert.Equal(t, "2026-01-31", cellText(t, f, sheet, "B2"), "title values keep their number format")
		assert.Equal(t, "1500.50", cellText(t, f, sheet, "C2"))

		for _, cell := range []string{"A3", "B3", "C3"} {
			assert.Empty(t, cellText(t, f, sheet, cell), "row 3 stays blank")
		}
		assert.Equal(t, "ID", cellText(t, f, sheet, "A4"))
		assert.Equal(t, "Amount", cellText(t, f, sheet, "C4"))
		assert.Equal(t, "1", cellText(t, f, sheet, "A5"))
		assert.Equal(t, "20.00", cellText(t, f, sheet, "C6"))
		header := cellStyleOf(t, f, sheet, "B4")
		require.NotNil(t, header.Font)
		assert.True(t, header.Font.Bold)
	})

	t.Run("buffered filter and panes follow the header", func(t *testing.T) {
		data, err := excel.NewExcelExporter(opts, nil).Export(context.Background(), source())
		require.NoError(t, err)
		f, err := excelize.OpenReader(bytes.NewReader(data))
		require.NoError(t, err)
		panes, err := f.GetPanes("TestSheet")
		require.NoError(t, err)
		assert.True(t, panes.Freeze)
		assert.Equal(t, 4, panes.YSplit)
		assert.Equal(t, "A5", panes.TopLeftCell)
		var filter string
		for _, name := range f.GetDefinedName() {
			if name.Name == "_xlnm._FilterDatabase" {
				filter = name.RefersTo
			}
		}
		assert.Equal(t, "'TestSheet'!$A$4:$C$4", filter)
	})

	t.Run("data follows title rows without headers", func(t *testing.T) {
		noHeaders := excel.DefaultOptions()
		noHeaders.IncludeHeaders = false
		noHeaders.TitleRows = []excel.TitleRow{{Values: []any{"Title"}}}
		exportBoth(t, noHeaders, nil, source, func(t *testing.T, f *excelize.File) {
			t.Helper()
			assert.Equal(t, "Title", cellText(t, f, "TestSheet", "A1"))
			assert.Equal(t, "1", cellText(t, f, "TestSheet", "A2"))
			assert.Equal(t, "2", cellText(t, f, "TestSheet", "A3"))
		})
	})

	t.Run("header row inside the title rows is refused", func(t *testing.T) {
		bad := excel.DefaultOptions()
		bad.TitleRows = []excel.TitleRow{{Values: []any{"a"}}, {Values: []any{"b"}}}
		bad.HeaderRow = 2
		_, err := excel.NewExcelExporter(bad, nil).Export(context.Background(), source())
		require.ErrorContains(t, err, "overlaps")
		bad.HeaderRow = -1
		require.Error(t, excel.NewExcelExporter(bad, nil).ExportToWriter(context.Background(), &bytes.Buffer{}, source()))
	})
}

func TestExcelExporter_StyleNumberFormat(t *testing.T) {
	styles := excel.DefaultStyleOptions()
	styles.DataStyle.NumFmt = 3 // #,##0
	styles.Columns = []*excel.CellStyle{nil, {CustomNumFmt: "#,##0.000"}}
	source := func() excel.DataSource {
		return NewMockDataSource([]string{"Int", "Float", "Explicit"}, [][]interface{}{
			{1234567, 1234.5, excel.Cell{Value: 0.5, NumberFormat: "0.0%"}},
		})
	}

	exportBoth(t, nil, styles, source, func(t *testing.T, f *excelize.File) {
		t.Helper()
		const sheet = "TestSheet"
		assert.Equal(t, 3, cellStyleOf(t, f, sheet, "A2").NumFmt)
		assert.Equal(t, "1,234,567", cellText(t, f, sheet, "A2"))

		float := cellStyleOf(t, f, sheet, "B2")
		require.NotNil(t, float.CustomNumFmt)
		assert.Equal(t, "#,##0.000", *float.CustomNumFmt, "the column format replaces the float default")
		assert.Equal(t, "1,234.500", cellText(t, f, sheet, "B2"))

		explicit := cellStyleOf(t, f, sheet, "C2")
		require.NotNil(t, explicit.CustomNumFmt)
		assert.Equal(t, "0.0%", *explicit.CustomNumFmt, "a Cell's own format wins")

		cellType, err := f.GetCellType(sheet, "B2")
		require.NoError(t, err)
		assert.NotEqual(t, excelize.CellTypeSharedString, cellType, "values stay numeric")
	})
}

func TestExcelExporter_StyleBorder(t *testing.T) {
	styles := excel.DefaultStyleOptions()
	styles.HeaderStyle.Border = &excel.BorderStyle{Type: "medium", Color: "#FF0000"}
	styles.DataStyle.Border = &excel.BorderStyle{Sides: []string{"bottom"}}
	source := func() excel.DataSource {
		return NewMockDataSource([]string{"A", "B"}, [][]interface{}{{"x", "y"}, {"z", "w"}})
	}

	exportBoth(t, nil, styles, source, func(t *testing.T, f *excelize.File) {
		t.Helper()
		header := cellStyleOf(t, f, "TestSheet", "A1")
		require.Len(t, header.Border, 4)
		for _, border := range header.Border {
			assert.Equal(t, 2, border.Style)
			assert.Equal(t, "FF0000", border.Color)
		}
		for _, cell := range []string{"B2", "B3"} { // plain and alternate rows
			data := cellStyleOf(t, f, "TestSheet", cell)
			require.Len(t, data.Border, 1, cell)
			assert.Equal(t, "bottom", data.Border[0].Type)
			assert.Equal(t, 1, data.Border[0].Style)
		}
	})

	t.Run("unknown border type is refused", func(t *testing.T) {
		bad := excel.DefaultStyleOptions()
		bad.DataStyle.Border = &excel.BorderStyle{Type: "wavy"}
		_, err := excel.NewExcelExporter(nil, bad).Export(context.Background(), source())
		require.ErrorContains(t, err, "wavy")
	})
}

func TestExcelExporter_ColumnStyles(t *testing.T) {
	styles := excel.DefaultStyleOptions()
	styles.Columns = []*excel.CellStyle{
		nil,
		{Font: &excel.FontStyle{Bold: true, Size: 10}, NumFmt: 4},
		{Fill: &excel.FillStyle{Type: "pattern", Pattern: 1, Color: "#FFF2CC"}},
	}
	source := func() excel.DataSource {
		return NewMockDataSource([]string{"Name", "Amount", "Note"}, [][]interface{}{
			{"a", 1234.5, "n"},
			{"b", 2.0, "m"},
		})
	}

	exportBoth(t, nil, styles, source, func(t *testing.T, f *excelize.File) {
		t.Helper()
		const sheet = "TestSheet"
		plain := cellStyleOf(t, f, sheet, "A3")
		require.NotNil(t, plain.Font)
		assert.False(t, plain.Font.Bold, "column without an entry keeps DataStyle")

		amount := cellStyleOf(t, f, sheet, "B3")
		require.NotNil(t, amount.Font)
		assert.True(t, amount.Font.Bold)
		assert.Equal(t, 4, amount.NumFmt)
		require.NotNil(t, amount.Alignment)
		assert.True(t, amount.Alignment.WrapText, "DataStyle parts the column leaves unset are kept")
		assert.Equal(t, "2.00", cellText(t, f, sheet, "B3"))

		alternate := cellStyleOf(t, f, sheet, "B2")
		assert.True(t, alternate.Font.Bold)
		assert.Contains(t, alternate.Fill.Color, "F5F5F5", "AlternateRow still fills the column")

		for _, cell := range []string{"C2", "C3"} {
			assert.Contains(t, cellStyleOf(t, f, sheet, cell).Fill.Color, "FFF2CC", "a column fill wins on every row")
		}
	})
}

func TestExcelExporter_ExportSheets(t *testing.T) {
	second := excel.DefaultOptions()
	second.ColumnWidths = []float64{40}
	sheets := func() []excel.Sheet {
		return []excel.Sheet{
			{DataSource: namedSource("Summary", []string{"Key", "Value"}, [][]interface{}{{"total", 3}})},
			{
				DataSource: namedSource("Lines", []string{"Line"}, [][]interface{}{{"a"}, {"b"}, {"c"}}),
				Options:    second,
				Styles:     &excel.StyleOptions{},
			},
		}
	}
	check := func(t *testing.T, f *excelize.File) {
		t.Helper()
		assert.Equal(t, []string{"Summary", "Lines"}, f.GetSheetList())
		assert.Equal(t, 0, f.GetActiveSheetIndex())
		assert.Equal(t, "3", cellText(t, f, "Summary", "B2"))
		assert.Equal(t, "c", cellText(t, f, "Lines", "A4"))
		width, err := f.GetColWidth("Lines", "A")
		require.NoError(t, err)
		assert.InDelta(t, 40, width, 0.001, "a sheet's own options apply to it")
		width, err = f.GetColWidth("Summary", "A")
		require.NoError(t, err)
		assert.InDelta(t, excel.DefaultColumnWidth, width, 0.001)
		header, err := f.GetCellStyle("Lines", "A1")
		require.NoError(t, err)
		assert.Zero(t, header, "a sheet's own styles apply to it")
	}
	exporter := excel.NewExcelExporter(nil, nil)

	t.Run("buffered", func(t *testing.T) {
		data, err := exporter.ExportSheets(context.Background(), sheets()...)
		require.NoError(t, err)
		f, err := excelize.OpenReader(bytes.NewReader(data))
		require.NoError(t, err)
		check(t, f)
	})
	t.Run("streaming", func(t *testing.T) {
		var buf bytes.Buffer
		require.NoError(t, exporter.ExportSheetsToWriter(context.Background(), &buf, sheets()...))
		f, err := excelize.OpenReader(bytes.NewReader(buf.Bytes()))
		require.NoError(t, err)
		check(t, f)
	})
	t.Run("refuses duplicate names and no sheets", func(t *testing.T) {
		_, err := exporter.ExportSheets(context.Background(),
			excel.Sheet{DataSource: namedSource("Data", []string{"A"}, nil)},
			excel.Sheet{DataSource: namedSource("data", []string{"A"}, nil)},
		)
		require.ErrorContains(t, err, "duplicate sheet name")
		_, err = exporter.ExportSheets(context.Background(),
			excel.Sheet{DataSource: namedSource("S", []string{"A"}, nil)},
			excel.Sheet{DataSource: namedSource("ſ", []string{"A"}, nil)}, // long s folds to "s"
		)
		require.ErrorContains(t, err, "duplicate sheet name", "names Excelize folds together are refused")
		_, err = exporter.ExportSheets(context.Background())
		require.Error(t, err)
	})
}

func TestExcelExporter_KeepDefaultSheet(t *testing.T) {
	source := func() excel.DataSource {
		return NewMockDataSource([]string{"A"}, [][]interface{}{{1}})
	}

	recreated := excel.DefaultOptions()
	exportBoth(t, recreated, nil, source, func(t *testing.T, f *excelize.File) {
		t.Helper()
		assert.Equal(t, map[int]string{2: "TestSheet"}, f.GetSheetMap(), "default: Sheet1 is deleted, a new sheet is created")
	})

	kept := excel.DefaultOptions()
	kept.KeepDefaultSheet = true
	exportBoth(t, kept, nil, source, func(t *testing.T, f *excelize.File) {
		t.Helper()
		assert.Equal(t, map[int]string{1: "TestSheet"}, f.GetSheetMap(), "Sheet1 is renamed in place")
		assert.Equal(t, "1", cellText(t, f, "TestSheet", "A2"))
	})

	t.Run("with more sheets", func(t *testing.T) {
		data, err := excel.NewExcelExporter(kept, nil).ExportSheets(context.Background(),
			excel.Sheet{DataSource: namedSource("First", []string{"A"}, nil)},
			excel.Sheet{DataSource: namedSource("Second", []string{"A"}, nil)},
		)
		require.NoError(t, err)
		f, err := excelize.OpenReader(bytes.NewReader(data))
		require.NoError(t, err)
		assert.Equal(t, map[int]string{1: "First", 2: "Second"}, f.GetSheetMap())
	})
}
