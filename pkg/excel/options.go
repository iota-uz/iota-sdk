// Package excel provides this package.
package excel

// ExportOptions configures the Excel export behavior
type ExportOptions struct {
	// IncludeHeaders adds header row with column names
	IncludeHeaders bool
	// AutoFilter adds auto-filter to the header row
	AutoFilter bool
	// FreezeHeader freezes the header row
	FreezeHeader bool
	// DateFormat is retained for source compatibility. XLSX values stay typed;
	// use Date or Cell.NumberFormat to choose their Excel display format.
	DateFormat string
	// TimeFormat is retained for source compatibility; use Cell.NumberFormat.
	TimeFormat string
	// DateTimeFormat is a legacy Go layout. The default ISO layout and an empty
	// layout keep native dates; other layouts require DateTimeNumberFormat or an
	// explicit Cell.NumberFormat instead of being silently emitted as text.
	DateTimeFormat string
	// DateTimeNumberFormat is an Excel format code for native time.Time values.
	// Empty uses "yyyy-mm-dd hh:mm:ss". Cell.NumberFormat overrides this option.
	DateTimeNumberFormat string
	// MaxRows limits the number of rows to export (0 = no limit)
	MaxRows int
	// FloatNumberFormat is an optional Excel number format code for floating-point
	// cells. Values remain numeric and can be used in formulas.
	FloatNumberFormat string
	// DecimalComma is deprecated and ignored for XLSX. Numeric cells must remain
	// numbers; Excel chooses decimal separators from the user's locale.
	// CSVOptions.DecimalComma still controls CSV text rendering.
	DecimalComma bool
	// ColumnWidths sets column widths in Excel character units: entry i sizes
	// column i+1. Table columns without an entry, or with a width <= 0, keep
	// DefaultColumnWidth.
	ColumnWidths []float64
	// TitleRows are written above the table, one worksheet row each, starting
	// at row 1.
	TitleRows []TitleRow
	// HeaderRow is the 1-based row of the header (of the first data row when
	// IncludeHeaders is false). 0 places it right after TitleRows, which is row
	// 1 without title rows. A row taken by a title row is an error. AutoFilter
	// and FreezeHeader follow the header row.
	HeaderRow int
	// KeepDefaultSheet renames the workbook's default "Sheet1" to the first
	// sheet's name instead of creating a new sheet and deleting "Sheet1". It is
	// a workbook option: ExportSheets reads it from the exporter's options.
	KeepDefaultSheet bool
}

// DefaultColumnWidth is the width of every table column without an entry in
// ExportOptions.ColumnWidths.
const DefaultColumnWidth = 15.0

// TitleRow is one line above the table, such as a report name or a period.
type TitleRow struct {
	// Values are written from column A and typed like data cells: numbers stay
	// numbers, and Cell and Formula values work as they do in rows.
	Values []any
	// Style styles the row's cells (the whole merged range with MergeAcross).
	Style *CellStyle
	// MergeAcross merges the row from column A to the table's last column.
	MergeAcross bool
	// Height is the row height in points; 0 keeps Excel's default.
	Height float64
}

// DefaultOptions returns default export options
func DefaultOptions() *ExportOptions {
	return &ExportOptions{
		IncludeHeaders: true,
		AutoFilter:     true,
		FreezeHeader:   true,
		DateFormat:     "2006-01-02",
		TimeFormat:     "15:04:05",
		DateTimeFormat: "2006-01-02 15:04:05",
		MaxRows:        0,
	}
}

// StyleOptions defines styling for the Excel file
type StyleOptions struct {
	HeaderStyle *CellStyle
	DataStyle   *CellStyle
	// AlternateRow fills the data cells of even worksheet rows light grey.
	AlternateRow bool
	// Columns styles data cells per column: entry i styles column i+1, and a
	// nil entry keeps DataStyle. The parts an entry sets (Font, Fill, Border,
	// Alignment, number format) replace DataStyle's for that column; the rest
	// are kept. AlternateRow still fills the column unless the entry sets Fill.
	Columns []*CellStyle
}

// CellStyle defines styling for cells
type CellStyle struct {
	Font      *FontStyle
	Fill      *FillStyle
	Border    *BorderStyle
	Alignment *AlignmentStyle
	// NumFmt is a built-in Excel number format ID, such as 3 for "#,##0" or
	// 4 for "#,##0.00"; 0 sets none.
	NumFmt int
	// CustomNumFmt is an Excel format code such as "#,##0.00;[Red]-#,##0.00".
	// It takes precedence over NumFmt.
	//
	// On data cells a style's number format replaces the one the exporter picks
	// for the value's type (FloatNumberFormat, a numeric's scale, the date-time
	// format); a Cell's own NumberFormat still wins over it.
	CustomNumFmt string
}

// FontStyle defines font styling
type FontStyle struct {
	Bold   bool
	Italic bool
	Size   int
	Color  string
}

// FillStyle defines fill styling
type FillStyle struct {
	Type    string
	Pattern int
	Color   string
}

// BorderStyle draws cell borders.
type BorderStyle struct {
	// Type is the line style: "thin" (also when empty), "medium", "thick",
	// "dashed", "dotted", "double", "hair", "mediumDashed", "dashDot",
	// "mediumDashDot", "dashDotDot", "mediumDashDotDot" or "slantDashDot".
	Type string
	// Color is a hex RGB color such as "#000000"; empty is black.
	Color string
	// Sides lists the sides to draw: "left", "right", "top", "bottom",
	// "diagonalUp" or "diagonalDown". Empty draws the four outer sides.
	Sides []string
}

// AlignmentStyle defines alignment
type AlignmentStyle struct {
	Horizontal string
	Vertical   string
	WrapText   bool
}

// DefaultStyleOptions returns default styling options
func DefaultStyleOptions() *StyleOptions {
	return &StyleOptions{
		HeaderStyle: &CellStyle{
			Font: &FontStyle{
				Bold: true,
				Size: 11,
			},
			Fill: &FillStyle{
				Type:    "pattern",
				Pattern: 1,
				Color:   "#E0E0E0",
			},
			Alignment: &AlignmentStyle{
				Horizontal: "center",
				Vertical:   "center",
			},
		},
		DataStyle: &CellStyle{
			Font: &FontStyle{
				Size: 10,
			},
			Alignment: &AlignmentStyle{
				Vertical: "center",
				WrapText: true,
			},
		},
		AlternateRow: true,
	}
}

// ColumnOptions defines column-specific options
type ColumnOptions struct {
	Width    float64
	Format   string
	DataType string
}
