// Package excel provides this package.
package excel

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
)

// decimalNumberRe matches a whole-cell plain decimal number (single dot, digits
// only) — e.g. "14773814.00". It deliberately excludes dates ("21.01.2026", two
// dots) and space/letter-formatted money ("14 773 814.00 UZS"), so those are
// left untouched by the comma conversion.
var decimalNumberRe = regexp.MustCompile(`^-?\d+\.\d+$`)

// toDecimalComma renders numeric values with a comma decimal separator so
// locale-neutral Excel (ru/uz) shows "14773814,00". Go floats become 2-dp comma
// strings; plain decimal-number strings (pgx numeric columns arrive as text to
// avoid precision loss) have their dot swapped. Everything else passes through.
func toDecimalComma(v interface{}) interface{} {
	switch f := v.(type) {
	case float64:
		return strings.Replace(strconv.FormatFloat(f, 'f', 2, 64), ".", ",", 1)
	case float32:
		return strings.Replace(strconv.FormatFloat(float64(f), 'f', 2, 32), ".", ",", 1)
	case string:
		if decimalNumberRe.MatchString(f) {
			return strings.Replace(f, ".", ",", 1)
		}
	}
	return v
}

// Exporter exports data to Excel format
type Exporter interface {
	Export(ctx context.Context, datasource DataSource) ([]byte, error)
	// ExportToWriter streams the export to w with flat memory (large exports).
	ExportToWriter(ctx context.Context, w io.Writer, datasource DataSource) error
}

// SheetsExporter exports several data sources as the sheets of one workbook.
type SheetsExporter interface {
	ExportSheets(ctx context.Context, sheets ...Sheet) ([]byte, error)
	// ExportSheetsToWriter streams the workbook to w with flat memory.
	ExportSheetsToWriter(ctx context.Context, w io.Writer, sheets ...Sheet) error
}

// Sheet is one worksheet of a multi-sheet export. Sheets are written in order;
// the first one is active when the workbook opens.
type Sheet struct {
	DataSource DataSource
	// Options overrides the exporter's options for this sheet; nil keeps them.
	// KeepDefaultSheet is read from the exporter's options only.
	Options *ExportOptions
	// Styles overrides the exporter's styles for this sheet; nil keeps them.
	Styles *StyleOptions
}

var (
	_ Exporter       = (*ExcelExporter)(nil)
	_ SheetsExporter = (*ExcelExporter)(nil)
)

// ExcelExporter implements Exporter using excelize
type ExcelExporter struct {
	options      *ExportOptions
	styleOptions *StyleOptions
}

type numberStyleKey struct {
	baseStyleID int
	numFmt      int
	custom      string
}

// NewExcelExporter creates a new Excel exporter
func NewExcelExporter(opts *ExportOptions, styleOpts *StyleOptions) *ExcelExporter {
	if opts == nil {
		opts = DefaultOptions()
	}
	if styleOpts == nil {
		styleOpts = DefaultStyleOptions()
	}
	return &ExcelExporter{
		options:      opts,
		styleOptions: styleOpts,
	}
}

// Export exports data from the datasource to Excel format
func (e *ExcelExporter) Export(ctx context.Context, datasource DataSource) ([]byte, error) {
	return e.ExportSheets(ctx, Sheet{DataSource: datasource})
}

// ExportToWriter streams the datasource to w as an .xlsx using excelize's
// StreamWriter. Unlike Export (which materializes the whole workbook in memory
// and then re-walks every row to apply styles), StreamWriter spools rows to a
// temp file so peak memory stays flat regardless of row count, and styles are
// attached per cell at write time (no O(N) post-pass). Use this for large
// exports; Export remains for small exports that want richer styling.
//
// Data and number styles are composed before each row is flushed, so both
// writers preserve the same cell types and display formats. AutoFilter and
// FreezeHeader apply to Export only.
func (e *ExcelExporter) ExportToWriter(ctx context.Context, w io.Writer, datasource DataSource) error {
	return e.ExportSheetsToWriter(ctx, w, Sheet{DataSource: datasource})
}

// ExportSheets exports each sheet's data source to its own worksheet of one
// workbook, named by DataSource.GetSheetName. Sheet names must be unique.
func (e *ExcelExporter) ExportSheets(ctx context.Context, sheets ...Sheet) ([]byte, error) {
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()

	plans, err := e.prepareSheets(f, sheets)
	if err != nil {
		return nil, err
	}
	for _, plan := range plans {
		if err := plan.writeBuffered(ctx, e, f); err != nil {
			return nil, err
		}
	}

	buffer, err := f.WriteToBuffer()
	if err != nil {
		return nil, fmt.Errorf("failed to write to buffer: %w", err)
	}
	return buffer.Bytes(), nil
}

// ExportSheetsToWriter is ExportSheets through excelize's StreamWriter; see
// ExportToWriter.
func (e *ExcelExporter) ExportSheetsToWriter(ctx context.Context, w io.Writer, sheets ...Sheet) error {
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()

	plans, err := e.prepareSheets(f, sheets)
	if err != nil {
		return err
	}
	for _, plan := range plans {
		if err := plan.writeStreamed(ctx, e, f); err != nil {
			return err
		}
	}

	if err := f.Write(w); err != nil {
		return fmt.Errorf("failed to write workbook: %w", err)
	}
	return nil
}

// sheetPlan is one worksheet ready to be written.
type sheetPlan struct {
	name       string
	datasource DataSource
	opts       *ExportOptions
	styles     *StyleOptions
}

// prepareSheets creates the worksheets in order. The first one replaces the
// default "Sheet1": renamed with KeepDefaultSheet, otherwise created anew while
// "Sheet1" is deleted.
func (e *ExcelExporter) prepareSheets(f *excelize.File, sheets []Sheet) ([]sheetPlan, error) {
	if len(sheets) == 0 {
		return nil, fmt.Errorf("no sheets to export")
	}
	const defaultSheet = "Sheet1"
	plans := make([]sheetPlan, len(sheets))
	seen := make([]string, 0, len(sheets))
	for i, sheet := range sheets {
		if sheet.DataSource == nil {
			return nil, fmt.Errorf("sheet %d has no data source", i+1)
		}
		name := sheet.DataSource.GetSheetName()
		// Excelize matches sheet names with strings.EqualFold.
		for _, existing := range seen {
			if strings.EqualFold(existing, name) {
				return nil, fmt.Errorf("duplicate sheet name %q", name)
			}
		}
		seen = append(seen, name)
		plans[i] = sheetPlan{name: name, datasource: sheet.DataSource, opts: e.options, styles: e.styleOptions}
		if sheet.Options != nil {
			plans[i].opts = sheet.Options
		}
		if sheet.Styles != nil {
			plans[i].styles = sheet.Styles
		}

		switch {
		case i == 0 && e.options.KeepDefaultSheet:
			if name != defaultSheet {
				if err := f.SetSheetName(defaultSheet, name); err != nil {
					return nil, fmt.Errorf("failed to rename sheet: %w", err)
				}
			}
		case i == 0:
			index, err := f.NewSheet(name)
			if err != nil {
				return nil, fmt.Errorf("failed to create sheet: %w", err)
			}
			f.SetActiveSheet(index)
			if !strings.EqualFold(name, defaultSheet) {
				_ = f.DeleteSheet(defaultSheet)
			}
		default:
			if _, err := f.NewSheet(name); err != nil {
				return nil, fmt.Errorf("failed to create sheet %q: %w", name, err)
			}
		}
	}
	if len(plans) > 1 {
		f.SetActiveSheet(0)
	}
	return plans, nil
}

// sheetLayout places a sheet's title rows, header and data.
type sheetLayout struct {
	headers   []string
	titleRows []TitleRow
	// tableRow is the header row, or the first data row without headers.
	tableRow     int
	firstDataRow int
}

func newSheetLayout(opts *ExportOptions, headers []string) (sheetLayout, error) {
	if len(headers) == 0 {
		return sheetLayout{}, fmt.Errorf("no columns found in data source")
	}
	layout := sheetLayout{headers: headers, titleRows: opts.TitleRows, tableRow: len(opts.TitleRows) + 1}
	if opts.HeaderRow < 0 {
		return sheetLayout{}, fmt.Errorf("header row %d is not a worksheet row", opts.HeaderRow)
	}
	if opts.HeaderRow > 0 {
		if opts.HeaderRow <= len(opts.TitleRows) {
			return sheetLayout{}, fmt.Errorf("header row %d overlaps %d title rows", opts.HeaderRow, len(opts.TitleRows))
		}
		layout.tableRow = opts.HeaderRow
	}
	layout.firstDataRow = layout.tableRow
	if opts.IncludeHeaders {
		layout.firstDataRow++
	}
	return layout, nil
}

func (l sheetLayout) lastColumn() string {
	name, _ := excelize.ColumnNumberToName(len(l.headers))
	return name
}

// columnWidths returns the width of each column to set, by 1-based index.
func (l sheetLayout) columnWidths(opts *ExportOptions) []float64 {
	widths := make([]float64, max(len(l.headers), len(opts.ColumnWidths)))
	for i := range widths {
		if i < len(l.headers) {
			widths[i] = DefaultColumnWidth
		}
		if i < len(opts.ColumnWidths) && opts.ColumnWidths[i] > 0 {
			widths[i] = opts.ColumnWidths[i]
		}
	}
	return widths
}

// cellValue is a value as the workbook stores it.
type cellValue struct {
	value          any
	formula        string
	isFormula      bool
	numFmt         int
	customNumFmt   string
	explicitFormat bool
}

func newCellValue(v any, opts *ExportOptions) (cellValue, error) {
	_, explicit := unwrapCell(v)
	value, numFmt, custom, err := workbookValue(v, opts)
	if err != nil {
		return cellValue{}, err
	}
	cell := cellValue{value: value, numFmt: numFmt, customNumFmt: custom, explicitFormat: explicit != ""}
	cell.formula, cell.isFormula = asFormula(value)
	return cell, nil
}

func (c cellValue) hasNumberFormat() bool {
	return c.numFmt != 0 || c.customNumFmt != ""
}

// titleRow types a title row's values and returns its style.
func (e *ExcelExporter) titleRow(f *excelize.File, opts *ExportOptions, row TitleRow) ([]cellValue, int, error) {
	var styleID int
	if row.Style != nil {
		var err error
		if styleID, err = e.createStyle(f, row.Style); err != nil {
			return nil, 0, err
		}
	}
	cells := make([]cellValue, len(row.Values))
	for i, v := range row.Values {
		cell, err := newCellValue(v, opts)
		if err != nil {
			return nil, 0, fmt.Errorf("column %d: %w", i+1, err)
		}
		cells[i] = cell
	}
	return cells, styleID, nil
}

func (p sheetPlan) writeBuffered(ctx context.Context, e *ExcelExporter, f *excelize.File) error {
	sheetName := p.name
	layout, err := newSheetLayout(p.opts, p.datasource.GetHeaders())
	if err != nil {
		return err
	}
	headers := layout.headers
	numberStyles := make(map[numberStyleKey]int)

	if err := e.writeBufferedTitles(f, sheetName, p.opts, layout, numberStyles); err != nil {
		return err
	}

	rowNum := layout.tableRow
	if p.opts.IncludeHeaders {
		for i, header := range headers {
			cell, _ := excelize.CoordinatesToCellName(i+1, layout.tableRow)
			if err := f.SetCellValue(sheetName, cell, header); err != nil {
				return fmt.Errorf("failed to write headers: %w", err)
			}
		}
		rowNum++
	}

	getRow, err := p.datasource.GetRows(ctx)
	if err != nil {
		return fmt.Errorf("failed to get rows: %w", err)
	}
	styles, err := e.newDataStyles(f, p.styles, len(headers))
	if err != nil {
		return fmt.Errorf("failed to create data styles: %w", err)
	}

	lastCol := layout.lastColumn()
	rowCount := 0
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Stop before fetching: the limit also caps what the source is asked for.
		if p.opts.MaxRows > 0 && rowCount >= p.opts.MaxRows {
			break
		}
		row, err := getRow()
		if err != nil {
			return fmt.Errorf("failed to get row: %w", err)
		}
		if row == nil {
			break // No more rows
		}

		rowStyle := styles.rowStyle(rowNum)
		if rowStyle != 0 {
			if err := f.SetCellStyle(sheetName, fmt.Sprintf("A%d", rowNum), fmt.Sprintf("%s%d", lastCol, rowNum), rowStyle); err != nil {
				return fmt.Errorf("failed to style row %d: %w", rowNum, err)
			}
		}
		for i, v := range row {
			cell, _ := excelize.CoordinatesToCellName(i+1, rowNum)
			value, err := newCellValue(v, p.opts)
			if err != nil {
				return fmt.Errorf("failed to write row %d: invalid column %d: %w", rowNum, i+1, err)
			}
			if err := setBufferedCell(f, sheetName, cell, value); err != nil {
				return fmt.Errorf("failed to write row %d: %w", rowNum, err)
			}
			styleID, err := styles.cellStyle(f, i, rowNum, value, numberStyles)
			if err != nil {
				return fmt.Errorf("failed to write row %d: %w", rowNum, err)
			}
			if styleID != rowStyle {
				if err := f.SetCellStyle(sheetName, cell, cell, styleID); err != nil {
					return fmt.Errorf("failed to write row %d: %w", rowNum, err)
				}
			}
		}

		rowNum++
		rowCount++
	}

	if p.opts.IncludeHeaders && p.styles != nil && p.styles.HeaderStyle != nil {
		headerStyle, err := e.createStyle(f, p.styles.HeaderStyle)
		if err != nil {
			return fmt.Errorf("failed to apply styles: %w", err)
		}
		if err := f.SetCellStyle(sheetName, fmt.Sprintf("A%d", layout.tableRow), fmt.Sprintf("%s%d", lastCol, layout.tableRow), headerStyle); err != nil {
			return fmt.Errorf("failed to apply styles: %w", err)
		}
	}

	for i, width := range layout.columnWidths(p.opts) {
		if width <= 0 {
			continue
		}
		col, _ := excelize.ColumnNumberToName(i + 1)
		if err := f.SetColWidth(sheetName, col, col, width); err != nil {
			return fmt.Errorf("failed to set width of column %d: %w", i+1, err)
		}
	}

	if p.opts.IncludeHeaders {
		if p.opts.AutoFilter {
			_ = f.AutoFilter(sheetName, fmt.Sprintf("A%d:%s%d", layout.tableRow, lastCol, layout.tableRow), nil)
		}

		if p.opts.FreezeHeader {
			_ = f.SetPanes(sheetName, &excelize.Panes{
				Freeze:      true,
				Split:       false,
				XSplit:      0,
				YSplit:      layout.tableRow,
				TopLeftCell: fmt.Sprintf("A%d", layout.tableRow+1),
				ActivePane:  "bottomLeft",
			})
		}
	}
	return nil
}

// setBufferedCell writes a value; dates become serials so their number style
// stays shared instead of excelize allocating one per cell.
func setBufferedCell(f *excelize.File, sheet, cell string, value cellValue) error {
	if value.isFormula {
		return f.SetCellFormula(sheet, cell, value.formula)
	}
	v := value.value
	if date, ok := v.(time.Time); ok {
		v = excelDateSerial(date)
	}
	return f.SetCellValue(sheet, cell, v)
}

func (e *ExcelExporter) writeBufferedTitles(
	f *excelize.File,
	sheet string,
	opts *ExportOptions,
	layout sheetLayout,
	numberStyles map[numberStyleKey]int,
) error {
	for r, row := range layout.titleRows {
		rowNum := r + 1
		cells, styleID, err := e.titleRow(f, opts, row)
		if err != nil {
			return fmt.Errorf("title row %d: %w", rowNum, err)
		}
		lastCol := len(cells)
		if row.MergeAcross {
			lastCol = max(lastCol, len(layout.headers))
		}
		if styleID != 0 && lastCol > 0 {
			end, _ := excelize.CoordinatesToCellName(lastCol, rowNum)
			if err := f.SetCellStyle(sheet, fmt.Sprintf("A%d", rowNum), end, styleID); err != nil {
				return fmt.Errorf("title row %d: %w", rowNum, err)
			}
		}
		for i, value := range cells {
			cell, _ := excelize.CoordinatesToCellName(i+1, rowNum)
			if err := setBufferedCell(f, sheet, cell, value); err != nil {
				return fmt.Errorf("title row %d: %w", rowNum, err)
			}
			if !value.hasNumberFormat() {
				continue
			}
			cellStyle, err := numberStyleID(f, styleID, value.numFmt, value.customNumFmt, numberStyles)
			if err != nil {
				return fmt.Errorf("title row %d: %w", rowNum, err)
			}
			if err := f.SetCellStyle(sheet, cell, cell, cellStyle); err != nil {
				return fmt.Errorf("title row %d: %w", rowNum, err)
			}
		}
		if row.MergeAcross && len(layout.headers) > 1 {
			end, _ := excelize.CoordinatesToCellName(len(layout.headers), rowNum)
			if err := f.MergeCell(sheet, fmt.Sprintf("A%d", rowNum), end); err != nil {
				return fmt.Errorf("title row %d: %w", rowNum, err)
			}
		}
		if row.Height > 0 {
			if err := f.SetRowHeight(sheet, rowNum, row.Height); err != nil {
				return fmt.Errorf("title row %d: %w", rowNum, err)
			}
		}
	}
	return nil
}

func (p sheetPlan) writeStreamed(ctx context.Context, e *ExcelExporter, f *excelize.File) error {
	layout, err := newSheetLayout(p.opts, p.datasource.GetHeaders())
	if err != nil {
		return err
	}
	headers := layout.headers

	sw, err := f.NewStreamWriter(p.name)
	if err != nil {
		return fmt.Errorf("failed to create stream writer: %w", err)
	}

	// Column widths must be set before any row is written.
	for i, width := range layout.columnWidths(p.opts) {
		if width <= 0 {
			continue
		}
		if err := sw.SetColWidth(i+1, i+1, width); err != nil {
			return fmt.Errorf("failed to set width of column %d: %w", i+1, err)
		}
	}

	numberStyles := make(map[numberStyleKey]int)
	styles, err := e.newDataStyles(f, p.styles, len(headers))
	if err != nil {
		return fmt.Errorf("failed to create data styles: %w", err)
	}

	if err := e.writeStreamedTitles(f, sw, p.opts, layout, numberStyles); err != nil {
		return err
	}

	rowNum := layout.tableRow
	if p.opts.IncludeHeaders {
		var headerStyle int
		if p.styles != nil && p.styles.HeaderStyle != nil {
			if headerStyle, err = e.createStyle(f, p.styles.HeaderStyle); err != nil {
				return fmt.Errorf("failed to create header style: %w", err)
			}
		}
		cells := make([]interface{}, len(headers))
		for i, h := range headers {
			cells[i] = excelize.Cell{StyleID: headerStyle, Value: h}
		}
		if err := sw.SetRow(fmt.Sprintf("A%d", layout.tableRow), cells); err != nil {
			return fmt.Errorf("failed to write headers: %w", err)
		}
		rowNum++
	}

	getRow, err := p.datasource.GetRows(ctx)
	if err != nil {
		return fmt.Errorf("failed to get rows: %w", err)
	}

	rowCount := 0
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if p.opts.MaxRows > 0 && rowCount >= p.opts.MaxRows {
			break
		}
		row, err := getRow()
		if err != nil {
			return fmt.Errorf("failed to get row: %w", err)
		}
		if row == nil {
			break
		}

		cellRef, _ := excelize.CoordinatesToCellName(1, rowNum)
		cells := make([]interface{}, len(row))
		for i, v := range row {
			value, err := newCellValue(v, p.opts)
			if err != nil {
				return fmt.Errorf("invalid row %d column %d: %w", rowNum, i+1, err)
			}
			styleID, err := styles.cellStyle(f, i, rowNum, value, numberStyles)
			if err != nil {
				return fmt.Errorf("failed to style row %d column %d: %w", rowNum, i+1, err)
			}
			cells[i] = streamedCell(value, styleID)
		}
		if err := sw.SetRow(cellRef, cells); err != nil {
			return fmt.Errorf("failed to write row %d: %w", rowNum, err)
		}

		rowNum++
		rowCount++
	}

	if err := sw.Flush(); err != nil {
		return fmt.Errorf("failed to flush stream writer: %w", err)
	}
	return nil
}

func streamedCell(value cellValue, styleID int) excelize.Cell {
	if value.isFormula {
		return excelize.Cell{Formula: value.formula, StyleID: styleID}
	}
	return excelize.Cell{Value: value.value, StyleID: styleID}
}

func (e *ExcelExporter) writeStreamedTitles(
	f *excelize.File,
	sw *excelize.StreamWriter,
	opts *ExportOptions,
	layout sheetLayout,
	numberStyles map[numberStyleKey]int,
) error {
	for r, row := range layout.titleRows {
		rowNum := r + 1
		values, styleID, err := e.titleRow(f, opts, row)
		if err != nil {
			return fmt.Errorf("title row %d: %w", rowNum, err)
		}
		width := len(values)
		if row.MergeAcross {
			width = max(width, len(layout.headers))
		}
		cells := make([]interface{}, width)
		for i := range cells {
			if i >= len(values) {
				cells[i] = excelize.Cell{StyleID: styleID}
				continue
			}
			cellStyle, err := numberStyleID(f, styleID, values[i].numFmt, values[i].customNumFmt, numberStyles)
			if err != nil {
				return fmt.Errorf("title row %d: %w", rowNum, err)
			}
			cells[i] = streamedCell(values[i], cellStyle)
		}
		var rowOpts []excelize.RowOpts
		if row.Height > 0 {
			rowOpts = append(rowOpts, excelize.RowOpts{Height: row.Height})
		}
		if err := sw.SetRow(fmt.Sprintf("A%d", rowNum), cells, rowOpts...); err != nil {
			return fmt.Errorf("title row %d: %w", rowNum, err)
		}
		if row.MergeAcross && len(layout.headers) > 1 {
			end, _ := excelize.CoordinatesToCellName(len(layout.headers), rowNum)
			if err := sw.MergeCell(fmt.Sprintf("A%d", rowNum), end); err != nil {
				return fmt.Errorf("title row %d: %w", rowNum, err)
			}
		}
	}
	return nil
}

func numberStyleID(f *excelize.File, baseStyleID, numFmt int, customNumFmt string, styles map[numberStyleKey]int) (int, error) {
	if numFmt == 0 && customNumFmt == "" {
		return baseStyleID, nil
	}
	key := numberStyleKey{baseStyleID: baseStyleID, numFmt: numFmt, custom: customNumFmt}
	if formattedStyleID, ok := styles[key]; ok {
		return formattedStyleID, nil
	}
	style, err := f.GetStyle(baseStyleID)
	if err != nil {
		return 0, err
	}
	setNumberFormat(style, numFmt, customNumFmt)
	styleID, err := f.NewStyle(style)
	if err != nil {
		return 0, err
	}
	styles[key] = styleID
	return styleID, nil
}

func setNumberFormat(style *excelize.Style, numFmt int, customNumFmt string) {
	style.NumFmt = numFmt
	style.CustomNumFmt = nil
	if customNumFmt != "" {
		style.NumFmt = 0
		style.CustomNumFmt = &customNumFmt
	}
}
