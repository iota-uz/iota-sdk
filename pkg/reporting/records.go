package reporting

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/iota-uz/iota-sdk/pkg/repo"
	"github.com/shopspring/decimal"
)

// ErrNoRecords reports a figure that has no record level to open.
var ErrNoRecords = errors.New("the figure has no records to open")

// MaxRecordRows bounds the rows of one opened figure. The count and the total
// always cover every record, including the ones that are not listed.
const MaxRecordRows = 500

const (
	recordCountColumn = "_records_count"
	recordTotalColumn = "_records_total"
)

// CompiledRecords is the statement behind one aggregate figure. Rows, count and
// total come from the same statement, so they describe the same moment.
type CompiledRecords struct {
	SQL  string
	Args []any
	// Columns are the visible fields followed by the identifiers of Links.
	Columns []Field
	Links   []RecordLink
	Measure Measure
	Limit   int
}

// CompileRecords selects the records of one group of an aggregate plan: the
// same source, period and filters, narrowed to the group by the very
// expressions the plan groups by. The group must name every dimension of the
// normalized plan; its values are those of the stored result and are bound.
func (c *Catalog) CompileRecords(p Plan, group map[string]any, measure string) (*CompiledRecords, error) {
	if p.Mode != "aggregate" {
		return nil, ErrNoRecords
	}
	compiled, err := c.Compile(p)
	if err != nil {
		return nil, err
	}
	d := compiled.Definition
	if len(d.Records.Columns) == 0 {
		return nil, ErrNoRecords
	}
	out := &CompiledRecords{Args: append([]any(nil), compiled.Args...), Links: d.Records.Links, Limit: MaxRecordRows}
	found := false
	for _, m := range compiled.Measures {
		if m.Name == measure {
			out.Measure, found = m, true
		}
	}
	if !found {
		return nil, fmt.Errorf("%w: measure %q is not in the plan", ErrPlan, measure)
	}
	fields := map[string]Field{}
	for _, f := range d.Dimensions {
		fields[f.Name] = f
	}
	conditions := append([]string(nil), compiled.conditions...)
	for _, dimension := range compiled.Plan.Dimensions {
		value, ok := group[dimension.Name]
		if !ok {
			return nil, fmt.Errorf("%w: the group has no value for %q", ErrPlan, dimension.Name)
		}
		bound, cast, err := groupValue(fields[dimension.Name], value)
		if err != nil {
			return nil, err
		}
		out.Args = append(out.Args, bound)
		expression, given := fmt.Sprintf("(%s)::%s", compiled.groups[dimension.Name], cast), fmt.Sprintf("$%d::%s", len(out.Args), cast)
		if fields[dimension.Name].Type == "date" && dimension.Bucket == "" {
			// The stored result has no fractions of a second.
			expression, given = "date_trunc('second', "+expression+")", "date_trunc('second', "+given+")"
		}
		conditions = append(conditions, expression+" IS NOT DISTINCT FROM "+given)
	}

	selects, orders := []string{}, []string{}
	selected := map[string]bool{}
	add := func(f Field) {
		if selected[f.Name] {
			return
		}
		selected[f.Name] = true
		out.Columns = append(out.Columns, f)
		selects = append(selects, quote(f.Name))
	}
	// The amount the reader came for stands next to the record's name: on a
	// phone only the first columns are in sight.
	add(fields[d.Records.Columns[0]])
	for _, m := range compiled.Measures {
		// A number of records has no amount of its own: show the plan's amounts.
		if m.Aggregation != "sum" || (out.Measure.Aggregation == "sum" && m.Name != measure) {
			continue
		}
		add(m.Field)
		if m.CurrencyDimension != "" {
			add(fields[m.CurrencyDimension])
		}
	}
	for _, name := range d.Records.Columns[1:] {
		add(fields[name])
	}
	for _, link := range d.Records.Links {
		add(fields[link.IDColumn])
	}
	// Text keeps the control figures exact whatever the executor does to numbers.
	total := "COUNT(*) OVER ()"
	if out.Measure.Aggregation == "sum" {
		total = "COALESCE(SUM(" + quote(measure) + ") OVER (), 0)"
		orders = append(orders, "ABS("+quote(measure)+") DESC NULLS LAST")
	}
	selects = append(selects,
		"(COUNT(*) OVER ())::text AS "+quote(recordCountColumn),
		"("+total+")::text AS "+quote(recordTotalColumn))
	for _, f := range out.Columns {
		orders = append(orders, quote(f.Name)+" ASC NULLS LAST")
	}
	parts := []string{"WITH report_source AS (", d.SourceSQL, ") SELECT", strings.Join(selects, ", "), "FROM report_source"}
	if len(conditions) > 0 {
		parts = append(parts, repo.JoinWhere(conditions...))
	}
	parts = append(parts, "ORDER BY", strings.Join(orders, ", "), repo.FormatLimitOffset(out.Limit, 0))
	out.SQL = repo.Join(parts...)
	return out, nil
}

// Read splits the rows of an executed statement from its control figures.
func (r *CompiledRecords) Read(columns []string, rows [][]any) ([][]any, int, decimal.Decimal, error) {
	width := len(r.Columns)
	if len(columns) != width+2 || columns[width] != recordCountColumn || columns[width+1] != recordTotalColumn {
		return nil, 0, decimal.Zero, ErrPlan
	}
	if len(rows) == 0 {
		return [][]any{}, 0, decimal.Zero, nil
	}
	out := make([][]any, len(rows))
	for i, row := range rows {
		if len(row) != width+2 {
			return nil, 0, decimal.Zero, ErrPlan
		}
		out[i] = row[:width]
	}
	count, err := decimal.NewFromString(fmt.Sprint(rows[0][width]))
	if err != nil {
		return nil, 0, decimal.Zero, fmt.Errorf("%w: record count", ErrPlan)
	}
	total, err := decimal.NewFromString(fmt.Sprint(rows[0][width+1]))
	if err != nil {
		return nil, 0, decimal.Zero, fmt.Errorf("%w: record total", ErrPlan)
	}
	return out, int(count.IntPart()), total, nil
}

// groupValue binds a value of the stored result. A missing value is a group of
// its own, so it stays NULL and is compared with IS NOT DISTINCT FROM.
func groupValue(f Field, value any) (any, string, error) {
	cast := map[string]string{"string": "text", "number": "numeric", "date": "timestamp"}[f.Type]
	if value == nil {
		return nil, cast, nil
	}
	switch f.Type {
	case "string":
		if s, ok := value.(string); ok {
			return s, cast, nil
		}
	case "number":
		if d, err := decimal.NewFromString(fmt.Sprint(value)); err == nil {
			return d.String(), cast, nil
		}
	case "date":
		s, ok := value.(string)
		if at, isTime := value.(time.Time); isTime {
			s, ok = at.Format(time.RFC3339Nano), true
		}
		if !ok {
			break
		}
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02"} {
			if at, err := time.Parse(layout, s); err == nil {
				return at.Format("2006-01-02T15:04:05.999999999"), cast, nil
			}
		}
	}
	return nil, "", fmt.Errorf("%w: the group value of %q is not a %s", ErrPlan, f.Name, f.Type)
}
