# Excel Export Package

A flexible and efficient Excel export package for Go applications that supports various data sources and customizable formatting options.

## Features

- **Generic DataSource interface** - Export data from any source
- **Built-in PostgreSQL support** - Export query results directly to Excel
- **PGX/PGXPool support** - Native support for pgx connection pools
- **Customizable styling** - Headers, data rows, alternating colors
- **Export options** - Control headers, filtering, freezing, and row limits
- **Type-aware formatting** - Automatic formatting for dates, numbers, etc.
- **Memory efficient** - Streaming data processing for large datasets

## Installation

```bash
go get github.com/iota-uz/iota-sdk/pkg/excel
```

## Quick Start

### Basic Usage with PostgreSQL

```go
package main

import (
    "context"
    "database/sql"
    "log"
    "os"
    
    "github.com/iota-uz/iota-sdk/pkg/excel"
    _ "github.com/lib/pq"
)

func main() {
    // Open database connection
    db, err := sql.Open("postgres", "postgresql://...")
    if err != nil {
        log.Fatal(err)
    }
    defer db.Close()
    
    // Create data source with SQL query
    datasource := excel.NewPostgresDataSource(
        db, 
        "SELECT id, name, email, created_at FROM users WHERE active = $1",
        true,
    ).WithSheetName("Active Users")
    
    // Create exporter with default options
    exporter := excel.NewExcelExporter(nil, nil)
    
    // Export to Excel
    ctx := context.Background()
    data, err := exporter.Export(ctx, datasource)
    if err != nil {
        log.Fatal(err)
    }
    
    // Write to file
    err = os.WriteFile("users.xlsx", data, 0644)
    if err != nil {
        log.Fatal(err)
    }
}
```

### Usage with PGX/PGXPool

```go
package main

import (
    "context"
    "log"
    "os"
    
    "github.com/jackc/pgx/v5/pgxpool"
    "github.com/iota-uz/iota-sdk/pkg/excel"
)

func main() {
    // Create pgxpool connection
    pool, err := pgxpool.New(context.Background(), "postgresql://...")
    if err != nil {
        log.Fatal(err)
    }
    defer pool.Close()
    
    // Create data source with SQL query
    datasource := excel.NewPgxDataSource(
        pool, 
        "SELECT id, name, email, created_at FROM users WHERE active = $1",
        true,
    ).WithSheetName("Active Users")
    
    // Create exporter with default options
    exporter := excel.NewExcelExporter(nil, nil)
    
    // Export to Excel
    ctx := context.Background()
    data, err := exporter.Export(ctx, datasource)
    if err != nil {
        log.Fatal(err)
    }
    
    // Write to file
    err = os.WriteFile("users.xlsx", data, 0644)
    if err != nil {
        log.Fatal(err)
    }
}
```

### Custom DataSource Implementation

```go
type CustomDataSource struct {
    data [][]string
}

func (c *CustomDataSource) GetHeaders() []string {
    return []string{"Column1", "Column2", "Column3"}
}

func (c *CustomDataSource) GetSheetName() string {
    return "CustomData"
}

func (c *CustomDataSource) GetRows(ctx context.Context) (func() ([]interface{}, error), error) {
    index := 0
    return func() ([]interface{}, error) {
        if index >= len(c.data) {
            return nil, nil // EOF
        }
        row := make([]interface{}, len(c.data[index]))
        for i, v := range c.data[index] {
            row[i] = v
        }
        index++
        return row, nil
    }, nil
}
```

### Advanced Options

```go
// Configure export options
exportOpts := &excel.ExportOptions{
    IncludeHeaders: true,
    AutoFilter:     true,
    FreezeHeader:   true,
    DateTimeNumberFormat: "yyyy-mm-dd hh:mm:ss", // Excel format, not a Go layout
    FloatNumberFormat: "#,##0.00",
    MaxRows:        10000, // Limit export to 10k rows
}

// Configure styling
styleOpts := &excel.StyleOptions{
    HeaderStyle: &excel.CellStyle{
        Font: &excel.FontStyle{
            Bold: true,
            Size: 12,
        },
        Fill: &excel.FillStyle{
            Type:    "pattern",
            Pattern: 1,
            Color:   "#4CAF50",
        },
    },
    AlternateRow: true,
}

exporter := excel.NewExcelExporter(exportOpts, styleOpts)
```

### Report layout: titles, widths, number formats, borders

Every option below is opt-in; without them the workbook is byte-for-byte what
earlier versions wrote (pinned by `testdata/golden`).

```go
exportOpts := excel.DefaultOptions()
exportOpts.TitleRows = []excel.TitleRow{
    {
        Values:      []any{"Agent acts"},
        Style:       &excel.CellStyle{Font: &excel.FontStyle{Bold: true, Size: 14}},
        MergeAcross: true, // A1 to the table's last column
        Height:      24,
    },
    {Values: []any{"Period", excel.Date(from), excel.Date(to)}},
}
exportOpts.HeaderRow = 4                         // 0 = right after the title rows
exportOpts.ColumnWidths = []float64{12, 40, 18}  // others keep DefaultColumnWidth (15)
exportOpts.KeepDefaultSheet = true               // rename Sheet1 instead of recreating it

styleOpts := excel.DefaultStyleOptions()
styleOpts.HeaderStyle.Border = &excel.BorderStyle{Type: "thin"} // all four sides, black
styleOpts.DataStyle.Border = &excel.BorderStyle{Type: "thin", Color: "#BFBFBF"}
styleOpts.Columns = []*excel.CellStyle{
    nil,                        // column A: DataStyle
    {Font: &excel.FontStyle{Bold: true, Size: 10}},
    {CustomNumFmt: "#,##0.00"}, // column C: money, still numeric
}
```

- `AutoFilter` and `FreezeHeader` follow `HeaderRow`.
- A style's `NumFmt` / `CustomNumFmt` replaces the format picked for the
  value's type (`FloatNumberFormat`, a numeric's scale, the date-time format);
  an `excel.Cell{NumberFormat: ...}` still wins over it.
- A column style replaces only the parts it sets; `AlternateRow` still fills
  the column unless the column sets `Fill`.

### Several sheets

```go
data, err := exporter.ExportSheets(ctx,
    excel.Sheet{DataSource: summary},
    excel.Sheet{DataSource: lines, Options: linesOpts, Styles: linesStyles}, // nil keeps the exporter's
)
// or exporter.ExportSheetsToWriter(ctx, w, ...) for the streaming writer
```

Sheets are named by `GetSheetName()` (unique, case-insensitive) and written in
order; the first is active.

### Typed workbook cells

Both `Export` and streaming `ExportToWriter` preserve numbers, booleans and
dates as native Excel values. Formatting changes their display, not their type:

```go
date := excel.Date(issuedAt.In(businessLocation))
date.NumberFormat = "dd.mm.yyyy"
row := []any{
    "00001234567890123456", // identifiers stay text, including leading zeros
    excel.Cell{Value: 1500.25, NumberFormat: "#,##0.00"},
    excel.Cell{Value: 0.2, NumberFormat: "0.00%"}, // 20%, underlying fraction 0.2
    excel.PercentPoints(20.2), // 20.20%, underlying fraction 0.202
    excel.Cell{Value: 12850.12345678, NumberFormat: "0.00000000"},
    date,
    excel.DateTime(updatedAt.In(businessLocation)),
}
```

`Date` keeps the supplied calendar date and strips its time of day, using UTC
midnight to avoid timezone midnight gaps changing that calendar date; `DateTime`
keeps its wall clock. Neither helper chooses a business timezone. Zero dates,
zero date-times and nil time pointers produce empty cells. Unsupported dates
outside 1900–9999 fail without returning a partial workbook. A bare `time.Time`
also remains a native Excel value, using `DateTimeNumberFormat` (ISO by default).

`Cell.NumberFormat` is an Excel number format code and overrides the exporter
defaults. It never reinterprets a string as a number, date or formula. Use numeric
Go values for numeric columns; use strings for policy numbers, tax identifiers,
phone numbers and other identifiers. Native `pgtype.Numeric` is written as a
number when it fits Excel's 15 significant decimal digits. Integers and floating
values use the same precision check. Floats are checked through their shortest
decimal representation (using float32 precision for float32 inputs), so common
values such as 0.1 and 0.29 are accepted without exposing binary expansion.
Approximate values with more than 15 significant digits, such as float64(1/3),
are rejected instead of silently rounded. Use `PercentPoints` when the source
stores percentage points: it rounds them to two decimal places and scales their
decimal representation by 100. Excel formulas use the rounded value, so values
whose absolute value is smaller than 0.005 percentage points become zero, except
when scaling underflows. Non-finite values, scaling
underflow, and values still exceeding Excel's precision fail. Other numbers retain
the strict precision check. A decimal's scale is kept
unless an explicit number format overrides it. A database driver returning a
decimal as an ordinary string must supply its type through a typed data source;
the exporter does not guess from the string's contents.

`ExportOptions.DecimalComma` is retained for source compatibility but ignored
for XLSX: Excel renders numeric separators according to the opener's locale.
`CSVOptions.DecimalComma` retains its text-formatting behavior. CSV unwraps `Cell`
and renders its underlying value using CSV options, with the same formula-safety
rules as ordinary values.

The former Go-layout `DateTimeFormat` no longer turns dates into text. Empty and
default ISO layouts work as native dates. For a different legacy layout, migrate
to the equivalent Excel `DateTimeNumberFormat` or `Cell.NumberFormat`; otherwise
the exporter returns an error rather than ignoring the requested display.

## CSV Export and Formula Safety

`CSVExporter` (for a `DataSource`) and `CSVWriter` (for hand-built streaming
exports) write spreadsheet-safe CSV:

- every plain value is data: text that Excel, LibreOffice or Google Sheets
  would evaluate (`=`, `@`, tab, CR, LF, their full-width forms, or a `+`/`-` not
  followed by one number) gets a leading apostrophe via `NeutralizeFormula`;
  amounts such as `-1 234,56`, a lone `-` and phones without hyphens such as
  `+998 90 123 45 67` stay as they are, while `-1-1`, `+1-1` and a hyphenated
  phone (`+998 (90) 123-45-67`, which Excel would compute) are prefixed;
- a cell becomes a formula only when its value is `excel.Formula`. The same
  type writes a real formula in XLSX (`ExcelExporter.Export` and
  `ExportToWriter`), where plain strings are always stored as text.

```go
exporter := excel.NewCSVExporter(excel.DefaultCSVOptions()) // BOM + headers
err := exporter.ExportToWriter(ctx, w, datasource)

// Streaming without a DataSource:
cw, err := excel.NewCSVWriter(w, excel.DefaultCSVOptions())
_ = cw.WriteHeader([]string{"Name", "Total"})
_ = cw.WriteRow([]interface{}{userName, excel.Formula{Expression: "SUM(B2:B9)"}})
err = cw.Flush()
```

Build `Formula.Expression` only from trusted parts; never concatenate user
text into it.

## API Reference

### DataSource Interface

```go
type DataSource interface {
    GetHeaders() []string
    GetRows(ctx context.Context) (func() ([]interface{}, error), error)
    GetSheetName() string
}
```

### PostgresDataSource

```go
// Create new PostgreSQL data source (standard database/sql)
func NewPostgresDataSource(db *sql.DB, query string, args ...interface{}) *PostgresDataSource

// Set custom sheet name
func (p *PostgresDataSource) WithSheetName(name string) *PostgresDataSource
```

### PgxDataSource

```go
// Create new pgx data source (pgx/pgxpool)
func NewPgxDataSource(db *pgxpool.Pool, query string, args ...interface{}) *PgxDataSource

// Set custom sheet name
func (p *PgxDataSource) WithSheetName(name string) *PgxDataSource
```

### ExcelExporter

```go
// Create new Excel exporter
func NewExcelExporter(opts *ExportOptions, styleOpts *StyleOptions) *ExcelExporter

// Export data to Excel format
func (e *ExcelExporter) Export(ctx context.Context, datasource DataSource) ([]byte, error)

// Stream to w with flat memory
func (e *ExcelExporter) ExportToWriter(ctx context.Context, w io.Writer, datasource DataSource) error

// Several data sources as the sheets of one workbook
func (e *ExcelExporter) ExportSheets(ctx context.Context, sheets ...Sheet) ([]byte, error)
func (e *ExcelExporter) ExportSheetsToWriter(ctx context.Context, w io.Writer, sheets ...Sheet) error
```

### Export Options

```go
type ExportOptions struct {
    IncludeHeaders bool   // Include header row
    AutoFilter     bool   // Add auto-filter to headers
    FreezeHeader   bool   // Freeze header row
    DateTimeNumberFormat string // Excel display format for native time.Time values
    FloatNumberFormat string // Excel display format for floating-point values
    MaxRows        int    // Maximum rows to export (0 = unlimited)
    ColumnWidths   []float64        // Width per column (0 = DefaultColumnWidth)
    TitleRows      []excel.TitleRow // Lines above the table
    HeaderRow      int              // 1-based header row (0 = after TitleRows)
    KeepDefaultSheet bool           // Rename Sheet1 instead of recreating it
}
```

## Testing

The package includes comprehensive tests for all components:

```bash
go test ./pkg/excel/...
```

## Performance Considerations

- The package uses streaming for data processing to handle large datasets efficiently
- PostgresDataSource fetches rows on-demand rather than loading all data into memory
- For very large exports, consider setting `MaxRows` to limit the output size
- Use context cancellation for long-running exports

## Error Handling

The package returns descriptive errors for common issues:

- Database connection errors
- Query execution errors
- Excel generation errors
- Context cancellation

Always check returned errors and handle them appropriately in your application.

## License

This package is part of the IOTA SDK and follows the same license terms.
