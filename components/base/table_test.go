package base

import (
	"context"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func renderBaseTable(t *testing.T, props TableProps) string {
	t.Helper()
	var buf strings.Builder
	require.NoError(t, Table(props).Render(context.Background(), &buf))
	return buf.String()
}

func TestTable_DragHandlesHiddenByDefaultAndGuarded(t *testing.T) {
	t.Run("hover-only handles on configurable 3+ column table, never on Actions", func(t *testing.T) {
		html := renderBaseTable(t, TableProps{
			Configurable:         true,
			ScrollbarUnderHeader: true,
			Columns: []*TableColumn{
				{Key: "number", Label: "Номер", Sortable: true, SortURL: "/?sort=number", Configurable: true},
				{Key: "amount", Label: "Сумма", Class: "text-right", Configurable: true},
				{Key: "actions", Label: "Действия", Sticky: false, Configurable: true},
			},
		})
		assert.Equal(t, 2, strings.Count(html, "x-sort:handle"), "only the 2 non-action columns get handles")
		assert.Contains(t, html, "opacity-0 pointer-events-none group-hover/th:opacity-100")
		assert.Contains(t, html, "absolute right-full")
		assert.Contains(t, html, `overflow-x-auto`)
		assert.NotContains(t, html, `overflow-x-hidden`)
		assert.Contains(t, html, `data-scroll-affordance="left"`)
		assert.Contains(t, html, `x-cloak`)
	})

	t.Run("no handles on tables with 2 or fewer columns", func(t *testing.T) {
		html := renderBaseTable(t, TableProps{
			Configurable: true,
			Columns: []*TableColumn{
				{Key: "name", Label: "Name", Configurable: true},
				{Key: "value", Label: "Value", Configurable: true},
			},
		})
		assert.NotContains(t, html, "x-sort:handle")
		assert.NotContains(t, html, "x-sort.ghost")
	})

	t.Run("no handles when fewer than 2 columns are reorderable", func(t *testing.T) {
		html := renderBaseTable(t, TableProps{
			Configurable: true,
			Columns: []*TableColumn{
				{Key: "id", Label: "ID", Sticky: true, Configurable: false},
				{Key: "name", Label: "Name", Configurable: true},
				{Key: "actions", Label: "Actions", Sticky: true, Configurable: false},
			},
		})
		assert.NotContains(t, html, "x-sort:handle")
		assert.NotContains(t, html, "x-sort.ghost")
	})

	t.Run("no handles when table is not configurable", func(t *testing.T) {
		html := renderBaseTable(t, TableProps{
			Configurable: false,
			Columns: []*TableColumn{
				{Key: "a", Label: "A", Configurable: true},
				{Key: "b", Label: "B", Configurable: true},
				{Key: "c", Label: "C", Configurable: true},
			},
			Foot: templ.NopComponent,
		})
		assert.NotContains(t, html, "x-sort:handle")
	})
}

func TestTable_HeadersNameTheirColumn(t *testing.T) {
	html := renderBaseTable(t, TableProps{Columns: []*TableColumn{{Key: "number", Label: "Номер"}, {Key: "amount", Label: "Сумма"}}})
	assert.Equal(t, 2, strings.Count(html, `scope="col"`))
}
