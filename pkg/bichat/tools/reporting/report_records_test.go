package reporting

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/iota-uz/iota-sdk/pkg/bichat/records"
	bichatsql "github.com/iota-uz/iota-sdk/pkg/bichat/sql"
	"github.com/iota-uz/iota-sdk/pkg/bichat/types"
	"github.com/iota-uz/iota-sdk/pkg/intl"
	"github.com/iota-uz/iota-sdk/pkg/reporting"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
	"golang.org/x/text/language"
)

type recordingExecutor struct {
	result *bichatsql.QueryResult
	args   []any
	calls  int
}

func (e *recordingExecutor) ExecuteQuery(_ context.Context, _ string, args []any, _ time.Duration) (*bichatsql.QueryResult, error) {
	e.calls++
	e.args = args
	return e.result, nil
}

type staticResolver map[records.Ref]string

func (staticResolver) Kinds() []records.Kind { return []records.Kind{{Name: "policy"}} }
func (r staticResolver) Resolve(context.Context, []records.Ref) (map[records.Ref]string, error) {
	return r, nil
}

func recordCatalog(t *testing.T, version string) *reporting.Catalog {
	t.Helper()
	c, err := reporting.NewCatalog(reporting.Dataset{ID: "fixture", Version: version, SourceSQL: "SELECT fixture", Grain: "one fixture", Population: "all fixture records", DateBasis: "issued", Timezone: "Asia/Tashkent", PeriodParameterType: "date",
		Dimensions: []reporting.Field{{Name: "issued", Type: "date"}, {Name: "premium_currency", Type: "string"}, {Name: "number", Type: "string", Labels: map[string]string{"ru": "Номер", "uz-Cyrl": "Рақам", "uz": "Raqam"}}, {Name: "record_id", Type: "string"}},
		Measures:   []reporting.Measure{{Field: reporting.Field{Name: "written_premium", Type: "number"}, Aggregation: "sum", Unit: "major currency units", CurrencyDimension: "premium_currency"}},
		Records:    reporting.RecordView{Columns: []string{"number"}, Links: []reporting.RecordLink{{Column: "number", IDColumn: "record_id", Kind: "policy"}}},
	})
	require.NoError(t, err)
	return c
}

// storedFigure runs the report tool and returns its table as the database would.
func storedFigure(t *testing.T) map[string]any {
	t.Helper()
	aggregate := &bichatsql.QueryResult{Columns: []string{"premium_currency", "written_premium", "_report_population_count", "_report_null_written_premium"}, ColumnTypes: []string{"string", "number", "number", "number"}, RowCount: 1, Rows: [][]any{{"UZS", "30.5", "2", "0"}}}
	out, err := NewSemanticReportTool(recordCatalog(t, "v1"), &reportResultExecutor{aggregate}, t.TempDir(), "/exports").CallStructured(context.Background(), `{"title":"Премия","headers":{"written_premium":"Премия, сум"},"dataset":"fixture","version":"v1","mode":"aggregate","measures":["written_premium"],"dimensions":[],"period":{"start":"2026-01-01","end_exclusive":"2026-07-01"}}`)
	require.NoError(t, err)
	require.Len(t, out.Artifacts, 2)
	table := out.Artifacts[1]
	require.Equal(t, "table", table.Type)
	encoded, err := json.Marshal(table.Metadata)
	require.NoError(t, err)
	var stored map[string]any
	require.NoError(t, json.Unmarshal(encoded, &stored))
	require.Equal(t, []any{"premium_currency", "Премия, сум"}, stored["headers"])
	require.Equal(t, "Премия", stored["title"])
	require.Equal(t, []any{"written_premium"}, stored[MetadataMoney])
	return stored
}

func recordRows(total string) *bichatsql.QueryResult {
	return &bichatsql.QueryResult{
		Columns:     []string{"number", "written_premium", "premium_currency", "record_id", "_records_count", "_records_total"},
		ColumnTypes: []string{"string", "number", "string", "string", "string", "string"}, RowCount: 2,
		Rows: [][]any{{"P-1", "20.5", "UZS", "id-1", "2", total}, {"P-2", "10", "UZS", "id-2", "2", total}},
	}
}

func allowRecords(context.Context, string) error { return nil }

// False green if the service were given a plan by the test: the figure is
// opened from the metadata the report tool itself stored.
func TestReportRecordsOpenTheStoredFigure(t *testing.T) {
	t.Parallel()
	stored := storedFigure(t)
	for total, matches := range map[string]bool{"30.5": true, "30.50": true, "31": false} {
		executor := &recordingExecutor{result: recordRows(total)}
		service := NewReportRecords(recordCatalog(t, "v1"), executor, allowRecords, staticResolver{{Kind: "policy", ID: "id-1"}: "/p/1"})
		set, err := service.Open(intl.WithLocale(context.Background(), language.MustParse("uz-Cyrl")), stored, 0, "written_premium")
		require.NoError(t, err)
		require.Equal(t, matches, set.Matches, "a changed total must be reported")
		require.Equal(t, 2, set.Count)
		require.Equal(t, "UZS", set.Unit)
		require.Equal(t, []string{"written_premium"}, set.Money)
		require.Equal(t, "Рақам", set.Headers[0], "titles follow the reader")
		require.Equal(t, records.URLs{"number": {"/p/1", ""}}, set.URLs, "a record without access stays plain text")
		require.Equal(t, "UZS", executor.args[len(executor.args)-1], "the group comes from the stored row")
	}
}

// False green if the refusal came after the query: a reader without access must
// not reach the database, and the client must not be told a figure opens.
func TestReportRecordsRequireAccess(t *testing.T) {
	t.Parallel()
	stored := storedFigure(t)
	executor := &recordingExecutor{result: recordRows("30.5")}
	for _, access := range []RecordAccess{nil, func(context.Context, string) error { return errors.New("no permission") }} {
		service := NewReportRecords(recordCatalog(t, "v1"), executor, access, nil)
		_, err := service.Open(context.Background(), stored, 0, "written_premium")
		require.ErrorIs(t, err, ErrRecordsForbidden)
		require.NotContains(t, service.WithFigures(context.Background(), []map[string]any{stored})[0], MetadataFigures)
	}
	require.Zero(t, executor.calls)

	service := NewReportRecords(recordCatalog(t, "v1"), executor, allowRecords, nil)
	enriched := service.WithFigures(context.Background(), []map[string]any{stored, {"query": "SELECT 1"}, nil})
	require.Equal(t, []string{"written_premium"}, enriched[0][MetadataFigures])
	require.NotContains(t, stored, MetadataFigures, "the mark belongs to one reader")
	require.NotContains(t, enriched[1], MetadataFigures)
}

// False green if every bad reference failed the same way: a changed definition
// has its own explanation for the reader.
func TestReportRecordsRefuseWhatTheyCannotOpen(t *testing.T) {
	t.Parallel()
	stored := storedFigure(t)
	executor := &recordingExecutor{result: recordRows("30.5")}
	current := NewReportRecords(recordCatalog(t, "v1"), executor, allowRecords, nil)
	for name, tc := range map[string]struct {
		service  *ReportRecords
		metadata map[string]any
		row      int
		measure  string
		want     error
	}{
		"changed definition": {NewReportRecords(recordCatalog(t, "v2"), executor, allowRecords, nil), stored, 0, "written_premium", reporting.ErrVersion},
		"row out of range":   {current, stored, 1, "written_premium", reporting.ErrNoRecords},
		"negative row":       {current, stored, -1, "written_premium", reporting.ErrNoRecords},
		"not a figure":       {current, stored, 0, "premium_currency", reporting.ErrNoRecords},
		"ordinary table":     {current, map[string]any{"query": "SELECT 1", "columns": []any{"a"}, "rows": []any{[]any{1}}}, 0, "a", reporting.ErrNoRecords},
	} {
		_, err := tc.service.Open(context.Background(), tc.metadata, tc.row, tc.measure)
		require.ErrorIs(t, err, tc.want, name)
	}
	require.Zero(t, executor.calls)
}

// False green if the id were requested by the plan: the tool adds it for the
// links, and neither the workbook nor the model gets a column nobody asked for.
func TestDetailReportLinksRecordsWithoutShowingIDs(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	r := &bichatsql.QueryResult{Columns: []string{"number", "record_id", "premium_currency", "written_premium"}, ColumnTypes: []string{"string", "string", "string", "number"}, RowCount: 1, Rows: [][]any{{"P-1", "id-1", "UZS", "20.5"}}}
	out, err := NewSemanticReportTool(recordCatalog(t, "v1"), &reportResultExecutor{r}, dir, "/exports").CallStructured(context.Background(), `{"dataset":"fixture","version":"v1","mode":"detail","measures":["written_premium"],"dimensions":[{"name":"number"}],"period":{"start":"2026-01-01","end_exclusive":"2026-07-01"}}`)
	require.NoError(t, err)
	require.Equal(t, []reporting.RecordLink{{Column: "number", IDColumn: "record_id", Kind: "policy"}}, out.Artifacts[1].Metadata[records.MetadataLinks])
	require.Equal(t, [][]any{{"P-1", "id-1", "UZS", 20.5}}, out.Artifacts[1].Metadata["rows"])
	require.Equal(t, []string{"number", "premium_currency", "written_premium"}, out.Payload.(types.JSONPayload).Output.(map[string]any)["columns"])
	file, err := excelize.OpenFile(filepath.Join(dir, out.Artifacts[0].Name))
	require.NoError(t, err)
	rows, err := file.GetRows("Sheet1")
	require.NoError(t, err)
	require.NoError(t, file.Close())
	require.NotContains(t, rows[0], "record_id")
	require.NotContains(t, rows[1], "id-1")
}

// False green with a short number: the workbook refuses only what it would
// round, and the identifier is in no workbook. The last case keeps that refusal.
func TestALongHiddenIdentifierDoesNotRefuseTheReport(t *testing.T) {
	t.Parallel()
	const long = "9007199254740993"
	definition, err := recordCatalog(t, "v1").Dataset("fixture")
	require.NoError(t, err)
	definition.Dimensions[3].Type = "number"
	catalog, err := reporting.NewCatalog(definition)
	require.NoError(t, err)
	link := staticResolver{{Kind: "policy", ID: long}: "/policies/" + long}

	detail := &bichatsql.QueryResult{Columns: []string{"number", "record_id", "premium_currency", "written_premium"}, ColumnTypes: []string{"string", "number", "string", "number"}, RowCount: 1, Rows: [][]any{{"P-1", long, "UZS", "20.5"}}}
	plan := func(dimensions string) string {
		return `{"dataset":"fixture","version":"v1","mode":"detail","measures":["written_premium"],"dimensions":[` + dimensions + `],"period":{"start":"2026-01-01","end_exclusive":"2026-07-01"}}`
	}
	tool := NewSemanticReportTool(catalog, &reportResultExecutor{detail}, t.TempDir(), "/exports")
	out, err := tool.CallStructured(context.Background(), plan(`{"name":"number"}`))
	require.NoError(t, err)
	require.Equal(t, [][]any{{"P-1", long, "UZS", 20.5}}, out.Artifacts[1].Metadata["rows"])

	rows := recordRows("30.5")
	rows.ColumnTypes[3] = "number"
	rows.Rows[0][3], rows.Rows[1][3] = long, "7"
	set, err := NewReportRecords(catalog, &recordingExecutor{result: rows}, allowRecords, link).Open(context.Background(), storedFigure(t), 0, "written_premium")
	require.NoError(t, err)
	require.Equal(t, "/policies/"+long, set.URLs["number"][0])

	_, err = tool.CallStructured(context.Background(), plan(`{"name":"number"},{"name":"record_id"}`))
	require.ErrorIs(t, err, ErrExcelPrecision)
}

// False green if the drawer hid the column by its name: it only knows the links.
func TestRecordsNameTheirHiddenColumnsWithoutAResolver(t *testing.T) {
	set, err := NewReportRecords(recordCatalog(t, "v1"), &recordingExecutor{result: recordRows("30.5")}, allowRecords, nil).Open(context.Background(), storedFigure(t), 0, "written_premium")
	require.NoError(t, err)
	require.Equal(t, []records.Column{{Column: "number", IDColumn: "record_id", Kind: "policy"}}, set.Links)
	require.Nil(t, set.URLs)
}

// False green with a narrow report: only at the column limit does the hidden
// identifier make a valid plan too wide, and the report matters more than links.
func TestReportAtTheColumnLimitGoesWithoutLinks(t *testing.T) {
	t.Parallel()
	definition, err := recordCatalog(t, "v1").Dataset("fixture")
	require.NoError(t, err)
	plan := reporting.Plan{Dataset: "fixture", Version: "v1", Mode: "detail", Period: reporting.Period{Start: "2026-01-01", End: "2026-07-01"}, Measures: []string{"written_premium"}, Dimensions: []reporting.Dimension{{Name: "number"}}}
	result := &bichatsql.QueryResult{RowCount: 1, Columns: []string{"number"}, ColumnTypes: []string{"string"}}
	row := []any{"P-1"}
	for i := len(plan.Dimensions); i < reporting.MaxReportColumns-2; i++ { // Currency and measure take the last two.
		name := fmt.Sprintf("field_%02d", i)
		definition.Dimensions = append(definition.Dimensions, reporting.Field{Name: name, Type: "string"})
		plan.Dimensions = append(plan.Dimensions, reporting.Dimension{Name: name})
		result.Columns, result.ColumnTypes, row = append(result.Columns, name), append(result.ColumnTypes, "string"), append(row, "x")
	}
	result.Columns, result.ColumnTypes = append(result.Columns, "premium_currency", "written_premium"), append(result.ColumnTypes, "string", "number")
	result.Rows = [][]any{append(row, "UZS", "20.5")}
	catalog, err := reporting.NewCatalog(definition)
	require.NoError(t, err)
	encoded, err := json.Marshal(plan)
	require.NoError(t, err)
	out, err := NewSemanticReportTool(catalog, &reportResultExecutor{result}, t.TempDir(), "/exports").CallStructured(context.Background(), string(encoded))
	require.NoError(t, err)
	require.Len(t, out.Artifacts, 2)
	require.Empty(t, out.Artifacts[1].Metadata[records.MetadataLinks])
}
