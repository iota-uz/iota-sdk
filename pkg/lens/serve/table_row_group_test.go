package serve

import (
	"testing"

	"github.com/iota-uz/iota-sdk/pkg/lens/document"
	"github.com/iota-uz/iota-sdk/pkg/lens/panel"
	"github.com/stretchr/testify/require"
)

func groupedProductsFrame() document.Frame {
	return document.Frame{
		Columns: []document.Column{
			{Name: "product", Type: document.ColumnString},
			{Name: "paid", Type: document.ColumnNumber},
			{Name: "row_group", Type: document.ColumnString},
		},
		Rows: [][]any{
			{"Motor liability", 75.0, ""},
			{"Travel", 900.0, ""},
			{"Discontinued (2)", 30.0, "retired:toggle"},
			{"Motor legacy", 10.0, "retired"},
			{"Cargo", 20.0, "retired"},
		},
	}
}

func TestTableFrameViewSearchKeepsToggleOfMatchedGroupMember(t *testing.T) {
	t.Parallel()

	spec := panel.Table("claims", "Claims", "claims").Searchable().RowGroupField("row_group").Columns(
		panel.TableColumn{Field: "product", Label: "Product"},
		panel.TableColumn{Field: "paid", Label: "Paid"}.WithTotal(),
	).Terminal().Build()

	view, summary := tableFrameView(spec, groupedProductsFrame(), "motor", nil)
	require.Equal(t, [][]any{
		{"Motor liability", 75.0, ""},
		{"Discontinued (2)", 30.0, "retired:toggle"},
		{"Motor legacy", 10.0, "retired"},
	}, view.Rows, "a matched folded member keeps its group's toggle so the runtime can reveal it")
	require.NotNil(t, summary)
	require.Equal(t, 2, summary.FilteredRows, "the synthetic toggle row is not a data row")
	require.Equal(t, 4, summary.TotalRows)
	require.InDelta(t, 85.0, summary.Values["paid"], 1e-9, "the toggle's aggregate is not summed beside its members")
	require.InDelta(t, 1005.0, summary.FullValues["paid"], 1e-9)
}

func TestTableFrameViewSearchDropsToggleOfUnmatchedGroup(t *testing.T) {
	t.Parallel()

	spec := panel.Table("claims", "Claims", "claims").Searchable().RowGroupField("row_group").Columns(
		panel.TableColumn{Field: "product", Label: "Product"},
	).Terminal().Build()

	view, _ := tableFrameView(spec, groupedProductsFrame(), "travel", nil)
	require.Equal(t, [][]any{{"Travel", 900.0, ""}}, view.Rows)
}

func TestTableFrameViewWithoutRowGroupFieldIgnoresGroupTags(t *testing.T) {
	t.Parallel()

	spec := panel.Table("claims", "Claims", "claims").Searchable().Columns(
		panel.TableColumn{Field: "product", Label: "Product"},
		panel.TableColumn{Field: "paid", Label: "Paid"}.WithTotal(),
	).Terminal().Build()

	view, summary := tableFrameView(spec, groupedProductsFrame(), "motor", nil)
	require.Len(t, view.Rows, 2)
	require.Equal(t, 5, summary.TotalRows)
	require.InDelta(t, 85.0, summary.Values["paid"], 1e-9)
}
