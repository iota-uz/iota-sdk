package query

import (
	"context"

	"github.com/google/uuid"
)

type ReportCategoryFilter struct {
	CategoryID         uuid.UUID
	IncludeDescendants bool
}

type ReportCategoryFilters struct {
	Expense ReportCategoryFilter
	Payment ReportCategoryFilter
}

func (f ReportCategoryFilters) Active() bool {
	return f.Expense.CategoryID != uuid.Nil || f.Payment.CategoryID != uuid.Nil
}

type reportCategoryFiltersKey struct{}

// WithReportCategoryFilters applies independent expense and payment filters to
// the period and monthly report queries. The zero value includes all categories.
func WithReportCategoryFilters(ctx context.Context, filters ReportCategoryFilters) context.Context {
	return context.WithValue(ctx, reportCategoryFiltersKey{}, filters)
}

// ReportCategoryFiltersFromContext returns the filters supplied to a report query.
func ReportCategoryFiltersFromContext(ctx context.Context) ReportCategoryFilters {
	filters, _ := ctx.Value(reportCategoryFiltersKey{}).(ReportCategoryFilters)
	return filters
}

func (f ReportCategoryFilter) nullableID() uuid.NullUUID {
	return uuid.NullUUID{UUID: f.CategoryID, Valid: f.CategoryID != uuid.Nil}
}
