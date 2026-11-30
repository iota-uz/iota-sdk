package reports

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

// VerifyReports is a CI parity gate ensuring every required UI report screen is
// registered in reg with valid metadata and compilable parameter schemas.
func VerifyReports(tb testing.TB, reg *Registry, requiredScreenIDs []string) {
	tb.Helper()
	if reg == nil {
		tb.Fatal("reports.VerifyReports: registry is nil")
	}
	for _, id := range requiredScreenIDs {
		if _, ok := reg.Get(id); !ok {
			tb.Errorf("reports.VerifyReports: required screen report %q is not registered", id)
		}
	}
	for _, spec := range reg.List() {
		if strings.TrimSpace(spec.ID()) == "" {
			tb.Errorf("reports.VerifyReports: registered spec has empty ID")
		}
		if strings.TrimSpace(spec.TitleKey()) == "" {
			tb.Errorf("reports.VerifyReports: report %q has empty TitleKey", spec.ID())
		}
		if schema := spec.ParamsSchema(); schema != nil {
			if _, err := compileParamsSchema(schema); err != nil {
				tb.Errorf("reports.VerifyReports: report %q has invalid ParamsSchema: %v", spec.ID(), err)
			}
		}
		// Ensure ScreenURL is safe to invoke with empty params.
		_ = spec.ScreenURL(json.RawMessage("{}"))
	}
}

// ReconcileDrill is a CI parity helper verifying that every drillable cell in doc
// resolves cleanly via drillFn and that non-truncated drill rows reconcile exactly
// to the cell's Raw total.
func ReconcileDrill(tb testing.TB, doc *ReportDocument, drillFn func(token string) (*DrillResult, error)) {
	tb.Helper()
	if doc == nil {
		tb.Fatal("reports.ReconcileDrill: document is nil")
	}
	if drillFn == nil {
		tb.Fatal("reports.ReconcileDrill: drillFn is nil")
	}

	checkCell := func(location string, c Cell) {
		if strings.TrimSpace(c.Drill) == "" {
			return
		}
		res, err := drillFn(c.Drill)
		if err != nil {
			tb.Errorf("reports.ReconcileDrill: %s (token=%q) drill failed: %v", location, c.Drill, err)
			return
		}
		if res == nil {
			tb.Errorf("reports.ReconcileDrill: %s (token=%q) returned nil DrillResult", location, c.Drill)
			return
		}
		if doc.ReportID != "" && res.ReportID != "" && res.ReportID != doc.ReportID {
			tb.Errorf("reports.ReconcileDrill: %s report_id mismatch: got %q want %q", location, res.ReportID, doc.ReportID)
		}
		if !rawValuesEqual(c.Raw, res.Total.Raw) {
			tb.Errorf("reports.ReconcileDrill: %s cell raw %q != drill total raw %q", location, c.Raw, res.Total.Raw)
		}
		if !res.Truncated {
			sum, ok := sumRawDecimals(res.Rows)
			if ok {
				want, err := decimal.NewFromString(strings.TrimSpace(res.Total.Raw))
				if err == nil && !sum.Equal(want) {
					tb.Errorf("reports.ReconcileDrill: %s sum of %d drill rows (%s) != drill total (%s)",
						location, len(res.Rows), sum.String(), want.String())
				}
			}
		}
	}

	for i, card := range doc.Cards {
		checkCell(fmt.Sprintf("card[%d](%s)", i, card.ID), card.Value)
	}
	if doc.Matrix != nil {
		for r, row := range doc.Matrix.Rows {
			for c, cell := range row.Cells {
				checkCell(fmt.Sprintf("matrix.row[%d](%s).cell[%d]", r, row.Label, c), cell)
			}
			checkCell(fmt.Sprintf("matrix.row[%d](%s).total", r, row.Label), row.Total)
		}
	}
}

func rawValuesEqual(a, b string) bool {
	as, bs := strings.TrimSpace(a), strings.TrimSpace(b)
	if as == bs {
		return true
	}
	da, errA := decimal.NewFromString(as)
	db, errB := decimal.NewFromString(bs)
	if errA == nil && errB == nil {
		return da.Equal(db)
	}
	return false
}

func sumRawDecimals(rows []DrillRow) (decimal.Decimal, bool) {
	sum := decimal.Zero
	for _, row := range rows {
		raw := strings.TrimSpace(row.Amount.Raw)
		if raw == "" {
			return decimal.Zero, false
		}
		d, err := decimal.NewFromString(raw)
		if err != nil {
			return decimal.Zero, false
		}
		sum = sum.Add(d)
	}
	return sum, true
}
