package reporting

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func recordsFixture() Dataset {
	d := fixtureDataset("fixture")
	d.Dimensions = append(d.Dimensions, Field{Name: "number", Type: "string"}, Field{Name: "record_id", Type: "string"})
	d.Records = RecordView{Columns: []string{"number", "product"}, Links: []RecordLink{{Column: "number", IDColumn: "record_id", Kind: "policy"}}}
	return d
}

// False green if only the presence of a WHERE were asserted: the group must be
// narrowed by the expression the plan groups by, a missing value must stay NULL
// and no value may reach the text of the statement.
func TestCompileRecordsNarrowsThePlanToItsGroup(t *testing.T) {
	t.Parallel()
	c, err := NewCatalog(recordsFixture())
	require.NoError(t, err)
	p := fixturePlan()
	p.Measures = []string{"premium", "records"}
	p.Dimensions = append(p.Dimensions, Dimension{Name: "product"})
	p.Filters = []Filter{{Field: "number", Operator: "ne", Values: []any{"X-1"}}}
	aggregate, err := c.Compile(p)
	require.NoError(t, err)
	injection := `UZS'; DROP TABLE policies;--`
	got, err := c.CompileRecords(aggregate.Plan, map[string]any{"issued": "2026-02-01T00:00:00Z", "product": nil, "currency": injection}, "premium")
	require.NoError(t, err)
	require.Equal(t, append(append([]any{}, aggregate.Args...), "2026-02-01T00:00:00", nil, injection), got.Args, "period and filters are the ones of the plan")
	require.Contains(t, got.SQL, `(date_trunc('month', "issued"::timestamp)::date)::timestamp IS NOT DISTINCT FROM $4::timestamp`)
	require.Contains(t, got.SQL, `("product")::text IS NOT DISTINCT FROM $5::text`)
	require.Contains(t, got.SQL, `"number"::text <> $3::text`)
	require.NotContains(t, got.SQL, "DROP TABLE")
	require.Contains(t, got.SQL, "LIMIT 500")
	names := []string{}
	for _, f := range got.Columns {
		names = append(names, f.Name)
	}
	require.Equal(t, []string{"number", "premium", "currency", "product", "record_id"}, names, "the amount stands next to the record's name")

	count, err := c.CompileRecords(aggregate.Plan, map[string]any{"issued": nil, "product": "a", "currency": "UZS"}, "records")
	require.NoError(t, err)
	require.Contains(t, count.SQL, `(COUNT(*) OVER ())::text AS "_records_total"`)
	require.NotContains(t, strings.Split(count.SQL, "report_source")[0], "SUM(")
}

// False green if one refusal stood for all: a figure without a complete group
// would silently open more records than it was made of.
func TestCompileRecordsRefusesWhatItCannotNarrow(t *testing.T) {
	t.Parallel()
	c, err := NewCatalog(recordsFixture(), fixtureDataset("plain"))
	require.NoError(t, err)
	group := map[string]any{"issued": "2026-02-01", "currency": "UZS"}
	for name, tc := range map[string]struct {
		change  func(*Plan)
		group   map[string]any
		measure string
		want    error
	}{
		"incomplete group": {func(*Plan) {}, map[string]any{"issued": "2026-02-01"}, "premium", ErrPlan},
		"wrong value type": {func(*Plan) {}, map[string]any{"issued": 5, "currency": "UZS"}, "premium", ErrPlan},
		"other measure":    {func(*Plan) {}, group, "records", ErrPlan},
		"detail plan":      {func(p *Plan) { p.Mode = "detail"; p.Dimensions = nil }, group, "premium", ErrNoRecords},
		"no record view":   {func(p *Plan) { p.Dataset = "plain" }, group, "premium", ErrNoRecords},
		"other definition": {func(p *Plan) { p.Version = "v0" }, group, "premium", ErrVersion},
	} {
		p := fixturePlan()
		tc.change(&p)
		_, err := c.CompileRecords(p, tc.group, tc.measure)
		require.ErrorIs(t, err, tc.want, name)
	}
}

// False green if the view were checked at the first click: an unregistered
// column must stop the application from starting.
func TestCatalogRefusesInvalidRecordViews(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*RecordView){
		"unknown column":  func(v *RecordView) { v.Columns = []string{"nope"} },
		"repeated column": func(v *RecordView) { v.Columns = []string{"number", "number"} },
		"visible id":      func(v *RecordView) { v.Columns = append(v.Columns, "record_id") },
		"hidden label":    func(v *RecordView) { v.Columns = []string{"product"} },
	} {
		d := recordsFixture()
		change(&d.Records)
		_, err := NewCatalog(d)
		require.ErrorIs(t, err, ErrDefinition, name)
	}
}

// False green with a bucket: only a date taken as it is loses its fractions of a
// second on the way to the stored result.
func TestCompileRecordsMatchesATimestampByItsSecond(t *testing.T) {
	t.Parallel()
	c, err := NewCatalog(recordsFixture())
	require.NoError(t, err)
	p := fixturePlan()
	p.Mode, p.Measures, p.Dimensions = "aggregate", []string{"premium"}, []Dimension{{Name: "issued"}}
	aggregate, err := c.Compile(p)
	require.NoError(t, err)
	got, err := c.CompileRecords(aggregate.Plan, map[string]any{"issued": "2026-02-01T10:00:00Z", "currency": "UZS"}, "premium")
	require.NoError(t, err)
	require.Contains(t, got.SQL, `date_trunc('second', ("issued")::timestamp) IS NOT DISTINCT FROM date_trunc('second', $`)
}
