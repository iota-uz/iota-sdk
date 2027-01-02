package export

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/iota-uz/iota-sdk/pkg/bichat/records"
	bichatsql "github.com/iota-uz/iota-sdk/pkg/bichat/sql"
	"github.com/iota-uz/iota-sdk/pkg/bichat/types"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
)

type policyResolver struct{}

func (policyResolver) Kinds() []records.Kind {
	return []records.Kind{{Name: "policy", Description: "an insurance policy"}}
}

func (policyResolver) Resolve(_ context.Context, refs []records.Ref) (map[records.Ref]string, error) {
	return map[records.Ref]string{{Kind: "policy", ID: "id-1"}: "/portfolio/policies/id-1"}, nil
}

// False green if only the artifact were read: the identifier must stay out of
// the workbook, and the stored table must not carry anybody's links.
func TestRenderTableRecordLinks(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	executor := &mockRenderTableExecutor{result: &bichatsql.QueryResult{
		Columns: []string{"number", "id", "premium"}, ColumnTypes: []string{"string", "string", "number"}, RowCount: 2,
		Rows: [][]any{{"P-1", "id-1", 10.0}, {"P-2", "id-2", 20.0}},
	}}
	tool := NewRenderTableTool(executor, WithRenderTableOutputDir(dir), WithRenderTableBaseURL("/exports"), WithRenderTableRecords(policyResolver{})).(*RenderTableTool)

	out, err := tool.CallStructured(context.Background(), `{"sql":"SELECT number, id, premium FROM t","record_links":[{"column":"number","id_column":"id","kind":"policy"}]}`)
	require.NoError(t, err)
	metadata := out.Artifacts[0].Metadata
	require.Equal(t, []records.Column{{Column: "number", IDColumn: "id", Kind: "policy"}}, metadata[records.MetadataLinks])
	require.NotContains(t, metadata, records.MetadataURLs)
	output := out.Payload.(types.JSONPayload).Output.(renderTableOutput)
	require.Equal(t, []recordLinkCheck{{Column: "number", Kind: "policy", Linked: 1, Rows: 2}}, output.RecordLinkCheck)

	file, err := excelize.OpenFile(filepath.Join(dir, output.Export.Filename))
	require.NoError(t, err)
	rows, err := file.GetRows(file.GetSheetName(0))
	require.NoError(t, err)
	require.NoError(t, file.Close())
	require.Equal(t, []string{"number", "premium"}, rows[0])
	require.Equal(t, "P-2", rows[2][0])

	refused, err := tool.CallStructured(context.Background(), `{"sql":"SELECT number, id, premium FROM t","record_links":[{"column":"number","id_column":"policy_id","kind":"policy"}]}`)
	require.NoError(t, err)
	require.Equal(t, types.CodecToolError, refused.CodecID)
	require.Empty(t, refused.Artifacts)
}

// False green if the parameter existed without a resolver: a host without
// records must not make the model promise links.
func TestRenderTableOffersRecordLinksOnlyWithAResolver(t *testing.T) {
	t.Parallel()
	plain := NewRenderTableTool(&mockRenderTableExecutor{}).Parameters()["properties"].(map[string]any)
	require.NotContains(t, plain, records.MetadataLinks)
	linked := NewRenderTableTool(&mockRenderTableExecutor{}, WithRenderTableRecords(policyResolver{})).Parameters()["properties"].(map[string]any)
	require.Contains(t, linked, records.MetadataLinks)
}
