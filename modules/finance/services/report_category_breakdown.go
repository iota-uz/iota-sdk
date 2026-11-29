package services

import (
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/finance/domain/value_objects"
	"github.com/iota-uz/iota-sdk/modules/finance/infrastructure/query"
	"github.com/iota-uz/iota-sdk/pkg/money"
)

type categoryAmount struct {
	id          uuid.UUID
	name        string
	parentID    uuid.NullUUID
	parentName  string
	hasChildren bool
	amount      *money.Money
	count       int
	percentage  float64
}

type categoryBreakdown struct {
	categoryAmount
	direct   bool
	children []categoryBreakdown
}

func summarizeCategoryAmounts(items []categoryAmount) []categoryBreakdown {
	type key struct {
		id       uuid.UUID
		currency string
	}
	groups := make([]categoryBreakdown, 0, len(items))
	index := make(map[key]int, len(items))
	for _, item := range items {
		rootID, rootName := item.id, item.name
		if item.parentID.Valid {
			rootID, rootName = item.parentID.UUID, item.parentName
		}
		groupKey := key{rootID, item.amount.Currency().Code}
		i, exists := index[groupKey]
		if !exists {
			i = len(groups)
			index[groupKey] = i
			groups = append(groups, categoryBreakdown{categoryAmount: categoryAmount{
				id: rootID, name: rootName, amount: money.New(0, groupKey.currency),
			}})
		}

		group := &groups[i]
		group.amount, _ = group.amount.Add(item.amount)
		group.count += item.count
		group.percentage += item.percentage
		if item.parentID.Valid || item.hasChildren {
			childIndex := slices.IndexFunc(group.children, func(child categoryBreakdown) bool { return child.id == item.id })
			if childIndex == -1 {
				group.children = append(group.children, categoryBreakdown{categoryAmount: item, direct: !item.parentID.Valid})
			} else {
				child := &group.children[childIndex]
				child.amount, _ = child.amount.Add(item.amount)
				child.count += item.count
				child.percentage += item.percentage
			}
		}
	}
	for i := range groups {
		slices.SortStableFunc(groups[i].children, func(a, b categoryBreakdown) int {
			switch {
			case a.direct && !b.direct:
				return -1
			case b.direct && !a.direct:
				return 1
			default:
				return strings.Compare(a.name, b.name)
			}
		})
	}
	slices.SortStableFunc(groups, func(a, b categoryBreakdown) int { return strings.Compare(a.name, b.name) })
	return groups
}

func incomeBreakdown(items []query.ReportLineItem) []valueobjects.IncomeStatementLineItem {
	amounts := make([]categoryAmount, 0, len(items))
	for _, item := range items {
		amounts = append(amounts, categoryAmount{
			id: item.CategoryID, name: item.CategoryName, parentID: item.ParentID,
			parentName: item.ParentName, hasChildren: item.HasChildren, amount: item.Amount, percentage: item.Percentage,
		})
	}
	return toIncomeBreakdown(summarizeCategoryAmounts(amounts))
}

func toIncomeBreakdown(groups []categoryBreakdown) []valueobjects.IncomeStatementLineItem {
	if len(groups) == 0 {
		return nil
	}
	items := make([]valueobjects.IncomeStatementLineItem, 0, len(groups))
	for _, group := range groups {
		items = append(items, valueobjects.IncomeStatementLineItem{
			ID: group.id, Name: group.name, Amount: group.amount, Percentage: group.percentage,
			Direct: group.direct, Children: toIncomeBreakdown(group.children),
		})
	}
	return items
}

func cashflowBreakdown(items []query.CashflowLineItem) []valueobjects.CashflowLineItem {
	amounts := make([]categoryAmount, 0, len(items))
	for _, item := range items {
		amounts = append(amounts, categoryAmount{
			id: item.CategoryID, name: item.CategoryName, parentID: item.ParentID,
			parentName: item.ParentName, hasChildren: item.HasChildren, amount: item.Amount, count: item.Count,
		})
	}
	return toCashflowBreakdown(summarizeCategoryAmounts(amounts))
}

func toCashflowBreakdown(groups []categoryBreakdown) []valueobjects.CashflowLineItem {
	if len(groups) == 0 {
		return nil
	}
	items := make([]valueobjects.CashflowLineItem, 0, len(groups))
	for _, group := range groups {
		items = append(items, valueobjects.CashflowLineItem{
			CategoryID: group.id, CategoryName: group.name, Amount: group.amount, Count: group.count,
			Direct: group.direct, Children: toCashflowBreakdown(group.children),
		})
	}
	return items
}
