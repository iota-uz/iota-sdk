package mappers

import (
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/finance/domain/value_objects"
	"github.com/iota-uz/iota-sdk/modules/finance/presentation/controllers/dtos"
	"github.com/iota-uz/iota-sdk/modules/finance/presentation/viewmodels"
	"github.com/iota-uz/iota-sdk/pkg/money"
)

func monthlyCategoryKey(id uuid.UUID, amount *money.Money) string {
	return id.String() + "/" + amount.Currency().Code
}

func sumMonthlyAmounts(total map[string]*money.Money, amounts map[string]*money.Money) {
	for month, amount := range amounts {
		if previous, exists := total[month]; exists {
			total[month], _ = previous.Add(amount)
		} else {
			total[month] = amount
		}
	}
}

func incomeLineItems(items []valueobjects.IncomeStatementLineItem, monthly map[string]map[string]*money.Money, start, end time.Time) []viewmodels.IncomeStatementLineItem {
	if len(items) == 0 {
		return nil
	}
	lines := make([]viewmodels.IncomeStatementLineItem, 0, len(items))
	for _, item := range items {
		line := viewmodels.IncomeStatementLineItem{
			ID: item.ID.String(), Name: item.Name, Amount: fmt.Sprintf("%.2f", item.Amount.AsMajorUnits()),
			AmountWithCurrency: item.Amount.Display(), Percentage: item.Percentage, Direct: item.Direct,
			Children: incomeLineItems(item.Children, monthly, start, end),
		}
		if monthly != nil {
			amounts := monthly[monthlyCategoryKey(item.ID, item.Amount)]
			if len(item.Children) > 0 {
				amounts = make(map[string]*money.Money)
				for _, child := range item.Children {
					sumMonthlyAmounts(amounts, monthly[monthlyCategoryKey(child.ID, child.Amount)])
				}
			}
			line.MonthlyAmounts = generateMonthlyAmountsFromData(amounts, start, end, item.Amount.Currency().Code)
		}
		lines = append(lines, line)
	}
	return lines
}

func incomeLineItemsDTO(items []viewmodels.IncomeStatementLineItem) []dtos.IncomeStatementLineItemDTO {
	if len(items) == 0 {
		return nil
	}
	lines := make([]dtos.IncomeStatementLineItemDTO, 0, len(items))
	for _, item := range items {
		lines = append(lines, dtos.IncomeStatementLineItemDTO{
			ID: item.ID, Name: item.Name, Amount: item.Amount, AmountWithCurrency: item.AmountWithCurrency,
			Percentage: item.Percentage, Direct: item.Direct, Children: incomeLineItemsDTO(item.Children),
		})
	}
	return lines
}

func cashflowLineItems(items []valueobjects.CashflowLineItem, monthly map[string]map[string]*money.Money, counts map[string]map[string]int, start, end time.Time) []viewmodels.CashflowLineItem {
	if len(items) == 0 {
		return nil
	}
	lines := make([]viewmodels.CashflowLineItem, 0, len(items))
	for _, item := range items {
		line := viewmodels.CashflowLineItem{
			ID: item.CategoryID.String(), Name: item.CategoryName, Amount: fmt.Sprintf("%.2f", item.Amount.AsMajorUnits()),
			AmountWithCurrency: item.Amount.Display(), Percentage: item.Percentage, Count: item.Count,
			Direct: item.Direct, Children: cashflowLineItems(item.Children, monthly, counts, start, end),
		}
		if monthly != nil {
			key := monthlyCategoryKey(item.CategoryID, item.Amount)
			amounts, monthCounts := monthly[key], counts[key]
			if len(item.Children) > 0 {
				amounts, monthCounts = make(map[string]*money.Money), make(map[string]int)
				for _, child := range item.Children {
					key := monthlyCategoryKey(child.CategoryID, child.Amount)
					sumMonthlyAmounts(amounts, monthly[key])
					for month, count := range counts[key] {
						monthCounts[month] += count
					}
				}
			}
			line.MonthlyAmounts = generateMonthlyAmountsFromData(amounts, start, end, item.Amount.Currency().Code)
			line.MonthlyCounts = toMonthlyCounts(monthCounts, start, end)
		}
		lines = append(lines, line)
	}
	return lines
}

func cashflowLineItemsDTO(items []valueobjects.CashflowLineItem) []dtos.CashflowLineItemDTO {
	if len(items) == 0 {
		return nil
	}
	lines := make([]dtos.CashflowLineItemDTO, 0, len(items))
	for _, item := range items {
		lines = append(lines, dtos.CashflowLineItemDTO{
			ID: item.CategoryID.String(), Name: item.CategoryName, Amount: fmt.Sprintf("%.2f", item.Amount.AsMajorUnits()),
			AmountWithCurrency: item.Amount.Display(), Percentage: item.Percentage, Count: item.Count,
			Direct: item.Direct, Children: cashflowLineItemsDTO(item.Children),
		})
	}
	return lines
}
