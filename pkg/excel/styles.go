package excel

import (
	"fmt"

	"github.com/xuri/excelize/v2"
)

// borderLineStyles maps BorderStyle.Type to excelize's border style index.
var borderLineStyles = map[string]int{
	"":                 1,
	"thin":             1,
	"medium":           2,
	"dashed":           3,
	"dotted":           4,
	"thick":            5,
	"double":           6,
	"hair":             7,
	"mediumDashed":     8,
	"dashDot":          9,
	"mediumDashDot":    10,
	"dashDotDot":       11,
	"mediumDashDotDot": 12,
	"slantDashDot":     13,
}

var borderSides = map[string]bool{
	"left": true, "right": true, "top": true, "bottom": true,
	"diagonalUp": true, "diagonalDown": true,
}

var outerBorderSides = []string{"left", "right", "top", "bottom"}

// alternateRowFill is the fill AlternateRow gives even data rows.
func alternateRowFill() *FillStyle {
	return &FillStyle{Type: "pattern", Pattern: 1, Color: "#F5F5F5"}
}

// createStyle creates an excelize style from CellStyle
func (e *ExcelExporter) createStyle(f *excelize.File, cellStyle *CellStyle) (int, error) {
	style := &excelize.Style{}

	if cellStyle.Font != nil {
		style.Font = &excelize.Font{
			Bold:   cellStyle.Font.Bold,
			Italic: cellStyle.Font.Italic,
			Size:   float64(cellStyle.Font.Size),
			Color:  cellStyle.Font.Color,
		}
	}

	if cellStyle.Fill != nil {
		style.Fill = excelize.Fill{
			Type:    cellStyle.Fill.Type,
			Pattern: cellStyle.Fill.Pattern,
			Color:   []string{cellStyle.Fill.Color},
		}
	}

	if cellStyle.Border != nil {
		borders, err := excelBorders(cellStyle.Border)
		if err != nil {
			return 0, err
		}
		style.Border = borders
	}

	if cellStyle.Alignment != nil {
		style.Alignment = &excelize.Alignment{
			Horizontal: cellStyle.Alignment.Horizontal,
			Vertical:   cellStyle.Alignment.Vertical,
			WrapText:   cellStyle.Alignment.WrapText,
		}
	}

	if hasNumberFormat(cellStyle) {
		setNumberFormat(style, cellStyle.NumFmt, cellStyle.CustomNumFmt)
	}

	return f.NewStyle(style)
}

func excelBorders(border *BorderStyle) ([]excelize.Border, error) {
	lineStyle, ok := borderLineStyles[border.Type]
	if !ok {
		return nil, fmt.Errorf("unknown border type %q", border.Type)
	}
	color := border.Color
	if color == "" {
		color = "#000000"
	}
	sides := border.Sides
	if len(sides) == 0 {
		sides = outerBorderSides
	}
	borders := make([]excelize.Border, 0, len(sides))
	for _, side := range sides {
		if !borderSides[side] {
			return nil, fmt.Errorf("unknown border side %q", side)
		}
		borders = append(borders, excelize.Border{Type: side, Color: color, Style: lineStyle})
	}
	return borders, nil
}

func hasNumberFormat(style *CellStyle) bool {
	return style != nil && (style.NumFmt != 0 || style.CustomNumFmt != "")
}

// mergeCellStyle returns base with the parts override sets replaced.
func mergeCellStyle(base, override *CellStyle) *CellStyle {
	merged := &CellStyle{}
	if base != nil {
		*merged = *base
	}
	if override == nil {
		return merged
	}
	if override.Font != nil {
		merged.Font = override.Font
	}
	if override.Fill != nil {
		merged.Fill = override.Fill
	}
	if override.Border != nil {
		merged.Border = override.Border
	}
	if override.Alignment != nil {
		merged.Alignment = override.Alignment
	}
	if hasNumberFormat(override) {
		merged.NumFmt = override.NumFmt
		merged.CustomNumFmt = override.CustomNumFmt
	}
	return merged
}

// dataStyles holds the style IDs of a sheet's data cells: index 0 is an odd
// (plain) row, index 1 an even (alternate) row.
type dataStyles struct {
	alternate bool
	row       [2]int
	columns   [][2]int
	hasColumn []bool
	// ownFormat reports whether a column's style carries a number format that
	// replaces the one picked for the value's type.
	rowOwnsFormat bool
	ownsFormat    []bool
}

func (e *ExcelExporter) newDataStyles(f *excelize.File, styles *StyleOptions, colCount int) (*dataStyles, error) {
	ds := &dataStyles{}
	if styles == nil {
		return ds, nil
	}
	ds.alternate = styles.AlternateRow
	ds.rowOwnsFormat = hasNumberFormat(styles.DataStyle)

	if styles.DataStyle != nil || styles.AlternateRow {
		if styles.DataStyle != nil {
			styleID, err := e.createStyle(f, styles.DataStyle)
			if err != nil {
				return nil, err
			}
			ds.row[0] = styleID
		}
		if styles.AlternateRow {
			alternateStyle := mergeCellStyle(styles.DataStyle, nil)
			alternateStyle.Fill = alternateRowFill()
			styleID, err := e.createStyle(f, alternateStyle)
			if err != nil {
				return nil, err
			}
			ds.row[1] = styleID
		}
	}

	if len(styles.Columns) == 0 {
		return ds, nil
	}
	n := min(len(styles.Columns), colCount)
	ds.columns = make([][2]int, n)
	ds.hasColumn = make([]bool, n)
	ds.ownsFormat = make([]bool, n)
	for i := 0; i < n; i++ {
		column := styles.Columns[i]
		if column == nil {
			continue
		}
		merged := mergeCellStyle(styles.DataStyle, column)
		plainID, err := e.createStyle(f, merged)
		if err != nil {
			return nil, fmt.Errorf("column %d style: %w", i+1, err)
		}
		alternateID := plainID
		if styles.AlternateRow && column.Fill == nil {
			alternate := mergeCellStyle(merged, nil)
			alternate.Fill = alternateRowFill()
			if alternateID, err = e.createStyle(f, alternate); err != nil {
				return nil, fmt.Errorf("column %d style: %w", i+1, err)
			}
		}
		ds.columns[i] = [2]int{plainID, alternateID}
		ds.hasColumn[i] = true
		ds.ownsFormat[i] = hasNumberFormat(merged)
	}
	return ds, nil
}

func (ds *dataStyles) parity(rowNum int) int {
	if ds.alternate && rowNum%2 == 0 {
		return 1
	}
	return 0
}

// rowStyle is the style of a whole data row before column styles.
func (ds *dataStyles) rowStyle(rowNum int) int {
	return ds.row[ds.parity(rowNum)]
}

// cellStyle composes the style of one data cell from the row or column style
// and the number format picked for its value.
func (ds *dataStyles) cellStyle(
	f *excelize.File,
	col, rowNum int,
	value cellValue,
	numberStyles map[numberStyleKey]int,
) (int, error) {
	base := ds.rowStyle(rowNum)
	ownsFormat := ds.rowOwnsFormat
	if col < len(ds.hasColumn) && ds.hasColumn[col] {
		base = ds.columns[col][ds.parity(rowNum)]
		ownsFormat = ds.ownsFormat[col]
	}
	if ownsFormat && !value.explicitFormat {
		return base, nil
	}
	return numberStyleID(f, base, value.numFmt, value.customNumFmt, numberStyles)
}
