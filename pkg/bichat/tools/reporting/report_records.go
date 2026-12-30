package reporting

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/iota-uz/iota-sdk/pkg/bichat/domain"
	"github.com/iota-uz/iota-sdk/pkg/bichat/records"
	bichatsql "github.com/iota-uz/iota-sdk/pkg/bichat/sql"
	"github.com/iota-uz/iota-sdk/pkg/bichat/types"
	"github.com/iota-uz/iota-sdk/pkg/intl"
	"github.com/iota-uz/iota-sdk/pkg/reporting"
	"github.com/shopspring/decimal"
)

const (
	// MetadataPlan holds the plan of a report table. The rows behind a figure
	// are found from it and from the stored row; a client never sends a plan.
	MetadataPlan = "report_plan"
	// MetadataFigures lists the columns whose figures the reader may open. It is
	// added when the artifact is read and never stored.
	MetadataFigures = "record_figures"
	// MetadataMoney lists the columns that hold amounts of money, so the client
	// writes them alike wherever the figure stands.
	MetadataMoney = "money_columns"
)

// ErrRecordsForbidden reports that the reader may not see the records.
var ErrRecordsForbidden = errors.New("the user may not open the records of this report")

// RecordAccess reports whether the user of ctx may see the records of a
// dataset. It must require what the host's own page with these records requires:
// the chat reads through its own database role and proves nothing about access.
type RecordAccess func(ctx context.Context, datasetID string) error

// ReportRecords opens the records behind the figures of stored report tables.
type ReportRecords struct {
	catalog  *reporting.Catalog
	executor *ReportExecutor
	access   RecordAccess
	resolver records.Resolver
}

// NewReportRecords requires an access check; the resolver may be nil, then the
// records are listed without links.
func NewReportRecords(catalog *reporting.Catalog, executor bichatsql.QueryExecutor, access RecordAccess, resolver records.Resolver) *ReportRecords {
	if access == nil {
		access = func(context.Context, string) error { return ErrRecordsForbidden }
	}
	return &ReportRecords{catalog: catalog, executor: NewReportExecutor(executor), access: access, resolver: resolver}
}

// RecordSet is what one figure consists of.
type RecordSet struct {
	Columns     []string
	Headers     []string
	ColumnTypes []string
	Rows        [][]any
	Links       []records.Column
	URLs        records.URLs
	Money       []string // columns with amounts of money
	// Count and Total cover every record, listed or not.
	Count int
	Total decimal.Decimal
	// Figure is the value the answer shows. Matches is false when the data has
	// changed since then.
	Figure  decimal.Decimal
	Matches bool
	Unit    string // currency code, or empty for a number of records
	Limit   int
}

// Open returns the records of one figure: the measure in the given row of a
// stored report table.
func (s *ReportRecords) Open(ctx context.Context, metadata map[string]any, row int, measure string) (*RecordSet, error) {
	const op = "ReportRecords.Open"
	table, plan, err := readReportTable(metadata)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	if err := s.access(ctx, plan.Dataset); err != nil {
		return nil, fmt.Errorf("%s: %w: %w", op, ErrRecordsForbidden, err)
	}
	if row < 0 || row >= len(table.Rows) || len(table.Rows[row]) != len(table.Columns) {
		return nil, fmt.Errorf("%s: %w", op, reporting.ErrNoRecords)
	}
	group := make(map[string]any, len(table.Columns))
	for i, column := range table.Columns {
		group[column] = table.Rows[row][i]
	}
	figure, err := decimal.NewFromString(fmt.Sprint(group[measure]))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, reporting.ErrNoRecords)
	}
	compiled, err := s.catalog.CompileRecords(plan, group, measure)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	dataset, err := s.catalog.Dataset(plan.Dataset)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	ids := make(map[string]bool, len(compiled.Links))
	for _, link := range compiled.Links {
		ids[link.IDColumn] = true
	}
	result, err := s.executor.executeWithIDs(ctx, compiled.SQL, compiled.Args, 60*time.Second, ids)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	rows, count, total, err := compiled.Read(result.Columns, result.Rows)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	out := &RecordSet{Rows: rows, Count: count, Total: total, Figure: figure, Matches: total.Equal(figure), Limit: compiled.Limit}
	if compiled.Measure.CurrencyDimension != "" {
		out.Unit, _ = group[compiled.Measure.CurrencyDimension].(string)
	}
	for _, field := range compiled.Columns {
		out.Columns = append(out.Columns, field.Name)
		out.Headers = append(out.Headers, fieldLabel(ctx, field))
		out.ColumnTypes = append(out.ColumnTypes, field.Type)
	}
	out.Money = moneyColumns(dataset, out.Columns)
	for _, link := range compiled.Links {
		out.Links = append(out.Links, records.Column(link)) // Also says which columns stay hidden.
	}
	if s.resolver == nil {
		return out, nil
	}
	resolved, err := records.Resolve(ctx, s.resolver, records.Table{Columns: out.Columns, Rows: out.Rows, Links: out.Links})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	out.URLs = resolved[0]
	return out, nil
}

// WithFigures tells the client which figures of the stored tables the reader
// may open. The given maps are not changed.
func (s *ReportRecords) WithFigures(ctx context.Context, metadata []map[string]any) []map[string]any {
	out := append([]map[string]any(nil), metadata...)
	allowed := map[string]bool{}
	for i, item := range metadata {
		if item[MetadataPlan] == nil {
			continue
		}
		_, plan, err := readReportTable(item)
		if err != nil || plan.Mode != "aggregate" {
			continue
		}
		dataset, err := s.catalog.Dataset(plan.Dataset)
		if err != nil || len(dataset.Records.Columns) == 0 {
			continue
		}
		if _, checked := allowed[plan.Dataset]; !checked {
			allowed[plan.Dataset] = s.access(ctx, plan.Dataset) == nil
		}
		if !allowed[plan.Dataset] {
			continue
		}
		enriched := maps.Clone(item)
		enriched[MetadataFigures] = plan.Measures
		out[i] = enriched
	}
	return out
}

type storedReportTable struct {
	Columns []string        `json:"columns"`
	Rows    [][]any         `json:"rows"`
	Plan    json.RawMessage `json:"report_plan"`
}

func readReportTable(metadata map[string]any) (storedReportTable, reporting.Plan, error) {
	var table storedReportTable
	encoded, err := json.Marshal(map[string]any{"columns": metadata["columns"], "rows": metadata["rows"], MetadataPlan: metadata[MetadataPlan]})
	if err != nil {
		return table, reporting.Plan{}, fmt.Errorf("%w: %w", reporting.ErrNoRecords, err)
	}
	decoder := json.NewDecoder(strings.NewReader(string(encoded)))
	decoder.UseNumber()
	if err := decoder.Decode(&table); err != nil || metadata[MetadataPlan] == nil {
		return table, reporting.Plan{}, reporting.ErrNoRecords
	}
	plan, err := reporting.ParsePlan(string(table.Plan))
	if err != nil {
		return table, reporting.Plan{}, fmt.Errorf("%w: %w", reporting.ErrNoRecords, err)
	}
	return table, plan, nil
}

// reportTable shows a report in the answer. It keeps the plan, so its figures
// can be opened later by a reader who may see the records.
func reportTable(ctx context.Context, compiled *reporting.Compiled, r *bichatsql.QueryResult, title string, headers map[string]string, limit int) types.ToolArtifact {
	if title == "" {
		title = compiled.Definition.Description
	}
	labels := make([]string, len(compiled.Columns))
	columnTypes := make([]string, len(compiled.Columns))
	for i, field := range compiled.Columns {
		columnTypes[i] = field.Type
		if labels[i] = strings.TrimSpace(headers[field.Name]); labels[i] == "" {
			labels[i] = fieldLabel(ctx, field)
		}
	}
	metadata := map[string]any{
		"columns":      r.Columns,
		"headers":      labels,
		"column_types": columnTypes,
		"rows":         r.Rows[:limit],
		"row_count":    len(r.Rows),
		"total_rows":   len(r.Rows),
		"truncated":    limit < len(r.Rows),
		"title":        title,
		MetadataPlan:   compiled.Plan,
		MetadataMoney:  moneyColumns(compiled.Definition, r.Columns),
	}
	links := []reporting.RecordLink{}
	for _, link := range compiled.Definition.Records.Links {
		if slices.Contains(r.Columns, link.Column) && slices.Contains(r.Columns, link.IDColumn) {
			links = append(links, link)
		}
	}
	if len(links) > 0 {
		metadata[records.MetadataLinks] = links
	}
	return types.ToolArtifact{
		Type:        string(domain.ArtifactTypeTable),
		Name:        title,
		Description: fmt.Sprintf("Table: %d rows", len(r.Rows)),
		MimeType:    "application/json",
		Metadata:    metadata,
	}
}

// moneyColumns picks the columns whose values are amounts in some currency.
func moneyColumns(dataset reporting.Dataset, columns []string) []string {
	money := map[string]bool{}
	for _, dimension := range dataset.Dimensions {
		money[dimension.Name] = dimension.CurrencyDimension != ""
	}
	for _, measure := range dataset.Measures {
		money[measure.Name] = measure.CurrencyDimension != ""
	}
	out := []string{}
	for _, column := range columns {
		if money[column] {
			out = append(out, column)
		}
	}
	return out
}

// withRecordIDs selects the identifiers that turn the record numbers of a
// detail report into links. The added ones are hidden everywhere else.
func (t *SemanticReportTool) withRecordIDs(p reporting.Plan) (reporting.Plan, map[string]bool) {
	dataset, err := t.catalog.Dataset(p.Dataset)
	if err != nil || p.Mode != "detail" {
		return p, nil
	}
	selected := map[string]bool{}
	for _, dimension := range p.Dimensions {
		selected[dimension.Name] = true
	}
	hidden := map[string]bool{}
	dimensions := slices.Clone(p.Dimensions)
	for _, link := range dataset.Records.Links {
		if selected[link.Column] && !selected[link.IDColumn] {
			selected[link.IDColumn], hidden[link.IDColumn] = true, true
			dimensions = append(dimensions, reporting.Dimension{Name: link.IDColumn})
		}
	}
	p.Dimensions = dimensions
	return p, hidden
}

func withoutHidden(r *bichatsql.QueryResult, hidden map[string]bool) *bichatsql.QueryResult {
	if len(hidden) == 0 {
		return r
	}
	out := *r
	out.Columns, out.ColumnTypes, out.Rows = nil, nil, make([][]any, len(r.Rows))
	for i, column := range r.Columns {
		if hidden[column] {
			continue
		}
		out.Columns = append(out.Columns, column)
		out.ColumnTypes = append(out.ColumnTypes, r.ColumnTypes[i])
		for j, row := range r.Rows {
			out.Rows[j] = append(out.Rows[j], row[i])
		}
	}
	return &out
}

// splitPresentation takes the titles out of the tool input. What is left is the
// plan, which is parsed strictly.
func splitPresentation(input string) (string, string, map[string]string) {
	var raw map[string]json.RawMessage
	if json.Unmarshal([]byte(input), &raw) != nil {
		return input, "", nil
	}
	var title string
	var headers map[string]string
	if value, ok := raw["title"]; ok && json.Unmarshal(value, &title) == nil {
		delete(raw, "title")
	}
	if value, ok := raw["headers"]; ok && json.Unmarshal(value, &headers) == nil {
		delete(raw, "headers")
	}
	plan, err := json.Marshal(raw)
	if err != nil {
		return input, "", nil
	}
	return string(plan), strings.TrimSpace(title), headers
}

func fieldLabel(ctx context.Context, field reporting.Field) string {
	if locale, ok := intl.UseLocale(ctx); ok {
		if label := field.Labels[locale.String()]; label != "" {
			return label
		}
		base, script, _ := locale.Raw()
		for _, name := range []string{base.String() + "-" + script.String(), base.String()} {
			if label := field.Labels[name]; label != "" {
				return label
			}
		}
	}
	return field.Name
}
