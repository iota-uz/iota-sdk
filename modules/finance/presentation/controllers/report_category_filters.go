package controllers

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	expensecategory "github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/expense_category"
	paymentcategory "github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/payment_category"
	"github.com/iota-uz/iota-sdk/modules/finance/infrastructure/query"
	"github.com/iota-uz/iota-sdk/modules/finance/presentation/mappers"
	"github.com/iota-uz/iota-sdk/modules/finance/presentation/viewmodels"
	"github.com/iota-uz/iota-sdk/pkg/mapping"
)

func reportCategoryContext(r *http.Request) (context.Context, error) {
	ctx := r.Context()
	if err := r.ParseForm(); err != nil {
		return ctx, err
	}
	var filters query.ReportCategoryFilters
	for _, field := range []struct {
		key    string
		filter *query.ReportCategoryFilter
	}{
		{"expense_category_id", &filters.Expense},
		{"payment_category_id", &filters.Payment},
	} {
		if value := r.FormValue(field.key); value != "" {
			id, err := uuid.Parse(value)
			if err != nil {
				return ctx, err
			}
			*field.filter = query.ReportCategoryFilter{CategoryID: id, IncludeDescendants: true}
		}
	}
	return query.WithReportCategoryFilters(ctx, filters), nil
}

type reportCategorySource[T any] interface {
	GetAll(context.Context) ([]T, error)
}

func addReportCategoryOptions(
	ctx context.Context,
	formData map[string]interface{},
	expenses reportCategorySource[expensecategory.ExpenseCategory],
	payments reportCategorySource[paymentcategory.PaymentCategory],
) error {
	expenseCategories, err := expenses.GetAll(ctx)
	if err != nil {
		return err
	}
	paymentCategories, err := payments.GetAll(ctx)
	if err != nil {
		return err
	}
	formData["expenseCategories"] = viewmodels.CategoryOptions(mapping.MapViewModels(expenseCategories, mappers.ExpenseCategoryToViewModel))
	formData["paymentCategories"] = viewmodels.CategoryOptions(mapping.MapViewModels(paymentCategories, mappers.PaymentCategoryToViewModel))
	filters := query.ReportCategoryFiltersFromContext(ctx)
	formData["expenseCategory"] = filters.Expense.CategoryID.String()
	formData["paymentCategory"] = filters.Payment.CategoryID.String()
	return nil
}
