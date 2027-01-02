package compile

import (
	"testing"

	"github.com/iota-uz/iota-sdk/pkg/lens/action"
	"github.com/iota-uz/iota-sdk/pkg/lens/formula"
	"github.com/iota-uz/iota-sdk/pkg/lens/panel"
	lensspec "github.com/iota-uz/iota-sdk/pkg/lens/spec"
	"github.com/stretchr/testify/require"
)

func TestCompilePanelCarriesTableColumnFormulaAndSecondaryAction(t *testing.T) {
	t.Parallel()

	ratio := formula.Spec{
		Latex: `\frac{C}{EP}`,
		Variables: []formula.Variable{
			{Key: "C", Label: "Claims", Ref: &formula.Ref{Kind: formula.RefField, Name: "claims_paid"}},
			{Key: "EP", Label: "Earned premium", Ref: &formula.Ref{Kind: formula.RefMeasure, Name: "earned_premium"}},
		},
	}
	policies := action.Navigate("/policies/{product}", action.Param{Name: "product", Source: action.FieldValue("{{product_field}}")})
	item := lensspec.Table("products", "Products", "products").IDField("id").
		Columns(
			lensspec.Column("product", "Product").WithSecondaryAction(policies, "Open policies", "briefcase"),
			lensspec.Column("loss_ratio", "Loss ratio").AlignRight().WithFormula(ratio).InGroup("Quality").HiddenByDefault(),
		).
		PinnedBottom("total").
		RowGroupField("row_group").
		Terminal().
		Build()

	compiled, err := compilePanel(item, Options{Locale: "en", Values: map[string]any{"product_field": "product_code"}})
	require.NoError(t, err)
	require.Len(t, compiled.Columns, 2)

	secondary := compiled.Columns[0].SecondaryAction
	require.NotNil(t, secondary)
	require.Equal(t, "Open policies", secondary.Label)
	require.Equal(t, panel.TableActionIconBriefcase, secondary.Icon)
	require.Equal(t, action.KindNavigate, secondary.Action.Kind)
	require.Equal(t, "product_code", secondary.Action.Params[0].Source.Name, "secondary action params resolve placeholders like the primary action")
	require.Nil(t, compiled.Columns[0].Formula)

	require.NotNil(t, compiled.Columns[1].Formula)
	require.Equal(t, ratio, *compiled.Columns[1].Formula)
	require.Nil(t, compiled.Columns[1].SecondaryAction)
	require.Equal(t, "Quality", compiled.Columns[1].Group)
	require.True(t, compiled.Columns[1].Hidden)

	require.Equal(t, []string{"total"}, compiled.Presentation.PinnedBottomIDs)
	require.Equal(t, "row_group", compiled.Presentation.RowGroupField)
}
