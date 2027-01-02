package document

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/iota-uz/iota-sdk/pkg/lens/action"
	lensbuild "github.com/iota-uz/iota-sdk/pkg/lens/build"
	"github.com/iota-uz/iota-sdk/pkg/lens/format"
	"github.com/iota-uz/iota-sdk/pkg/lens/formula"
	"github.com/iota-uz/iota-sdk/pkg/lens/frame"
	"github.com/iota-uz/iota-sdk/pkg/lens/panel"
	"github.com/iota-uz/iota-sdk/pkg/lens/runtime"
	"github.com/stretchr/testify/require"
)

func lossRatioFrames(t *testing.T) *frame.FrameSet {
	t.Helper()
	primary, err := frame.New("products",
		frame.Field{Name: "id", Type: frame.FieldTypeString, Values: []any{"osago", "kasko", "total"}},
		frame.Field{Name: "product", Type: frame.FieldTypeString, Values: []any{"OSAGO", "KASKO", "Total"}},
		frame.Field{Name: "loss_ratio", Type: frame.FieldTypeNumber, Values: []any{62.5, 40.0, 55.0}},
		frame.Field{Name: "claims_paid", Type: frame.FieldTypeNumber, Values: []any{625.0, 200.0, 825.0}},
		frame.Field{Name: "earned_premium", Type: frame.FieldTypeNumber, Values: []any{1000.0, 500.0, 1500.0}},
		frame.Field{Name: "premium_state", Type: frame.FieldTypeString, Values: []any{"", "", ""}},
		frame.Field{Name: "analytics_url", Type: frame.FieldTypeString, Values: []any{"/analytics/products/osago", "/analytics/products/kasko", ""}},
		frame.Field{Name: "policies_url", Type: frame.FieldTypeString, Values: []any{"/policies?product=osago", "/policies?product=kasko", ""}},
		frame.Field{Name: "renderer_internal", Type: frame.FieldTypeString, Values: []any{"x", "y", "z"}},
	)
	require.NoError(t, err)
	frames, err := frame.NewFrameSet(primary)
	require.NoError(t, err)
	return frames
}

func lossRatioFormula() formula.Spec {
	return formula.Spec{
		Latex: `\mathrm{LR} = \frac{\htmlData{var=C}{C}}{\htmlData{var=EP}{EP}} \cdot 100\%`,
		Variables: []formula.Variable{
			{Key: "C", Label: "Claims paid", Ref: &formula.Ref{Kind: formula.RefMeasure, Name: "claims_paid"}, Source: "Claims ledger"},
			{Key: "EP", Label: "Earned premium", Ref: &formula.Ref{Kind: formula.RefField, Name: "earned_premium", Availability: "premium_state"}},
		},
	}
}

func buildLossRatioDocument(t *testing.T, table panel.Spec) *DashboardDocument {
	t.Helper()
	spec := lensbuild.Dashboard("loss", "Loss", lensbuild.Row(table)).
		Datasets(lensbuild.StaticDataset("products", lossRatioFrames(t))).Build()
	executed, err := runtime.New(runtime.Options{}).Execute(context.Background(), spec, runtime.Request{Locale: "en", DataScope: "tenant:1"}, runtime.DashboardScope())
	require.NoError(t, err)
	doc, err := Build(spec, executed, BuildOptions{SnapshotID: "loss", GeneratedAt: time.Unix(1, 0), Locale: "en"})
	require.NoError(t, err)
	return doc
}

func TestBuild_TableColumnFormulaKeepsHiddenOperands(t *testing.T) {
	t.Parallel()
	percent := format.Percent(1)
	table := panel.Table("loss-table", "Loss", "products").IDField("id").Columns(
		panel.TableColumn{Field: "product", Label: "Product"},
		panel.TableColumn{Field: "loss_ratio", Label: "Loss ratio", Align: "right", Formatter: &percent}.WithFormula(lossRatioFormula()),
	).Terminal().Build()

	doc := buildLossRatioDocument(t, table)
	wirePanel := doc.Panels[0]
	require.Nil(t, wirePanel.Columns[0].Formula)
	columnFormula := wirePanel.Columns[1].Formula
	require.NotNil(t, columnFormula)
	require.False(t, columnFormula.Error)
	require.Contains(t, columnFormula.Markup, "<math")
	require.NotEmpty(t, columnFormula.Alt)
	require.Equal(t, []FormulaVariable{
		{Key: "C", Label: "Claims paid", Ref: &FormulaRef{Kind: FormulaRefMeasure, Name: "claims_paid"}, Source: "Claims ledger"},
		{Key: "EP", Label: "Earned premium", Ref: &FormulaRef{Kind: FormulaRefField, Name: "earned_premium", Availability: "premium_state"}},
	}, columnFormula.Variables)

	wireFrame := doc.Frames[wirePanel.Frame]
	names := columnNames(wireFrame.Columns)
	require.Equal(t, []string{"product", "loss_ratio", "id", "claims_paid", "earned_premium", "premium_state"}, names)
	require.NotContains(t, names, "renderer_internal")
	require.Equal(t, []any{"KASKO", 40.0, "kasko", 200.0, 500.0, ""}, wireFrame.Rows[1])

	encoded, err := json.Marshal(wirePanel.Columns[1])
	require.NoError(t, err)
	var wire map[string]any
	require.NoError(t, json.Unmarshal(encoded, &wire))
	wireFormula, ok := wire["formula"].(map[string]any)
	require.True(t, ok, "column formula is serialized under formula: %s", encoded)
	require.Len(t, wireFormula["variables"], 2)
	require.NotContains(t, wire, "secondaryAction")
}

func TestBuild_TableSecondaryActionProjectsFieldURL(t *testing.T) {
	t.Parallel()
	primary := action.Navigate("").WithFieldURL("analytics_url")
	secondary := action.Navigate("").WithFieldURL("policies_url")
	table := panel.Table("products-table", "Products", "products").IDField("id").Columns(
		panel.TableColumn{Field: "product", Label: "Product", Action: &primary}.
			WithSecondaryAction(secondary, "Open policies", panel.TableActionIconFiles),
		panel.TableColumn{Field: "loss_ratio", Label: "Loss ratio"},
	).Build()

	doc := buildLossRatioDocument(t, table)
	column := doc.Panels[0].Columns[0]
	require.NotNil(t, column.SecondaryAction)
	require.Equal(t, TableColumnSecondaryAction{
		Label: "Open policies", Icon: TableActionIconFiles,
		Action: Action{
			Kind: ActionNavigateToLeaf, Method: "GET", URLSource: &Source{Kind: ValueSourceField, Name: "policies_url"},
			Params: []ActionParam{}, Payload: map[string]Source{},
		},
	}, *column.SecondaryAction)

	names := columnNames(doc.Frames[doc.Panels[0].Frame].Columns)
	require.Contains(t, names, "analytics_url")
	require.Contains(t, names, "policies_url")
	require.NotContains(t, names, "claims_paid")

	encoded, err := json.Marshal(column)
	require.NoError(t, err)
	require.JSONEq(t, `{
		"label": "Open policies",
		"icon": "files",
		"action": {"kind": "navigate_to_leaf", "method": "GET", "urlSource": {"kind": "field", "name": "policies_url"}, "params": [], "payload": {}}
	}`, mustMarshalField(t, encoded, "secondaryAction"))
}

func TestBuild_TableSecondaryActionDefaultsIcon(t *testing.T) {
	t.Parallel()
	secondary := action.Navigate("").WithFieldURL("policies_url")
	table := panel.Table("products-table", "Products", "products").IDField("id").Columns(
		panel.TableColumn{Field: "product", Label: "Product"}.WithSecondaryAction(secondary, "Open policies", ""),
	).Terminal().Build()

	doc := buildLossRatioDocument(t, table)
	require.Equal(t, TableActionIconExternal, doc.Panels[0].Columns[0].SecondaryAction.Icon)
}

func TestBuild_PinnedBottomIDsReachTheWire(t *testing.T) {
	t.Parallel()
	table := panel.Table("loss-table", "Loss", "products").IDField("id").PinnedBottom("total").Columns(
		panel.TableColumn{Field: "product", Label: "Product"},
	).Terminal().Build()

	doc := buildLossRatioDocument(t, table)
	require.NotNil(t, doc.Panels[0].Presentation)
	require.Equal(t, []string{"total"}, doc.Panels[0].Presentation.PinnedBottomIDs)
	encoded, err := json.Marshal(doc.Panels[0].Presentation)
	require.NoError(t, err)
	require.JSONEq(t, `{"pinnedBottomIds": ["total"]}`, string(encoded))
}

func TestValidate_TableColumnFeatures(t *testing.T) {
	t.Parallel()
	frameWith := Frame{Columns: []Column{
		{Name: "product", Type: ColumnString},
		{Name: "loss_ratio", Type: ColumnNumber},
		{Name: "claims_paid", Type: ColumnNumber},
		{Name: "premium_state", Type: ColumnString},
		{Name: "policies_url", Type: ColumnString},
	}}
	navigate := Action{Kind: ActionNavigateToLeaf, URLSource: &Source{Kind: ValueSourceField, Name: "policies_url"}}
	for _, tc := range []struct {
		name    string
		panel   Panel
		wantErr string
	}{
		{
			name: "valid column formula and secondary action",
			panel: Panel{ID: "p", Columns: []TableColumn{{
				Field: "loss_ratio", Cell: TableCell{Kind: TableCellPlain},
				Formula:         &Formula{Latex: "a", Variables: []FormulaVariable{{Key: "C", Ref: &FormulaRef{Kind: FormulaRefField, Name: "claims_paid", Availability: "premium_state"}}}},
				SecondaryAction: &TableColumnSecondaryAction{Label: "Policies", Icon: TableActionIconFolder, Action: navigate},
			}}},
		},
		{
			name: "formula operand missing from frame",
			panel: Panel{ID: "p", Columns: []TableColumn{{
				Field: "loss_ratio", Cell: TableCell{Kind: TableCellPlain},
				Formula: &Formula{Latex: "a", Variables: []FormulaVariable{{Key: "EP", Ref: &FormulaRef{Kind: FormulaRefMeasure, Name: "earned_premium"}}}},
			}}},
			wantErr: `variable "EP" references missing field "earned_premium"`,
		},
		{
			name: "formula stage ref",
			panel: Panel{ID: "p", Columns: []TableColumn{{
				Field: "loss_ratio", Cell: TableCell{Kind: TableCellPlain},
				Formula: &Formula{Latex: "a", Variables: []FormulaVariable{{Key: "S", Ref: &FormulaRef{Kind: FormulaRefStage, Name: "claims_paid"}}}},
			}}},
			wantErr: "cannot bind a stage ref",
		},
		{
			name: "duplicate formula variable",
			panel: Panel{ID: "p", Columns: []TableColumn{{
				Field: "loss_ratio", Cell: TableCell{Kind: TableCellPlain},
				Formula: &Formula{Latex: "a", Variables: []FormulaVariable{{Key: "C"}, {Key: "C"}}},
			}}},
			wantErr: `variable "C" is duplicated`,
		},
		{
			name: "secondary action without label",
			panel: Panel{ID: "p", Columns: []TableColumn{{
				Field: "product", Cell: TableCell{Kind: TableCellPlain},
				SecondaryAction: &TableColumnSecondaryAction{Icon: TableActionIconFiles, Action: navigate},
			}}},
			wantErr: "secondary action requires a label",
		},
		{
			name: "secondary action unknown icon",
			panel: Panel{ID: "p", Columns: []TableColumn{{
				Field: "product", Cell: TableCell{Kind: TableCellPlain},
				SecondaryAction: &TableColumnSecondaryAction{Label: "Policies", Icon: "rocket", Action: navigate},
			}}},
			wantErr: `unsupported icon "rocket"`,
		},
		{
			name: "secondary action missing field",
			panel: Panel{ID: "p", Columns: []TableColumn{{
				Field: "product", Cell: TableCell{Kind: TableCellPlain},
				SecondaryAction: &TableColumnSecondaryAction{Label: "Policies", Icon: TableActionIconFiles, Action: Action{
					Kind: ActionNavigateToLeaf, URLSource: &Source{Kind: ValueSourceField, Name: "registry_url"},
				}},
			}}},
			wantErr: `references missing field "registry_url"`,
		},
		{
			name: "secondary action emit event",
			panel: Panel{ID: "p", Columns: []TableColumn{{
				Field: "product", Cell: TableCell{Kind: TableCellPlain},
				SecondaryAction: &TableColumnSecondaryAction{Label: "Policies", Icon: TableActionIconFiles, Action: Action{Kind: ActionEmitEvent, Event: "x"}},
			}}},
			wantErr: `unsupported kind "emit_event"`,
		},
		{
			name: "pinned rows need an id field",
			panel: Panel{ID: "p", Presentation: &Presentation{PinnedBottomIDs: []string{"total"}}, Columns: []TableColumn{
				{Field: "product", Cell: TableCell{Kind: TableCellPlain}},
			}},
			wantErr: "pinned bottom rows require an id field",
		},
		{
			name: "pinned rows id field must be in the frame",
			panel: Panel{ID: "p", Encoding: Encoding{ID: "id"}, Presentation: &Presentation{PinnedBottomIDs: []string{"total"}}, Columns: []TableColumn{
				{Field: "product", Cell: TableCell{Kind: TableCellPlain}},
			}},
			wantErr: `pinned bottom rows reference missing id field "id"`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := validateTableColumns(tc.panel, frameWith)
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}

func mustMarshalField(t *testing.T, encoded []byte, field string) string {
	t.Helper()
	var decoded map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(encoded, &decoded))
	raw, ok := decoded[field]
	require.True(t, ok, "missing %s in %s", field, encoded)
	return string(raw)
}

func TestBuild_TableColumnSectionsAndInitialVisibility(t *testing.T) {
	t.Parallel()
	table := panel.Table("products-table", "Products", "products").IDField("id").Columns(
		panel.TableColumn{Field: "product", Label: "Product"},
		panel.TableColumn{Field: "loss_ratio", Label: "Loss ratio"}.InGroup("Quality").HiddenByDefault(),
	).Terminal().Build()

	doc := buildLossRatioDocument(t, table)
	wirePanel := doc.Panels[0]
	require.Equal(t, "Quality", wirePanel.Columns[1].Group)
	require.True(t, wirePanel.Columns[1].Hidden)
	require.Contains(t, columnNames(doc.Frames[wirePanel.Frame].Columns), "loss_ratio",
		"a column held back from the first view still ships its data, so switching it on needs no request")

	wirePanel.Columns[0].Hidden = true
	require.ErrorContains(t, doc.Validate(), "names the rows and cannot be hidden")

	wirePanel.Columns[0].Hidden = false
	wirePanel.Columns[1].Label = " "
	require.ErrorContains(t, doc.Validate(), "needs a field and a label to be hidden by default")
}
