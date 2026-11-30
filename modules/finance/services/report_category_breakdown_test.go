package services

import (
	"testing"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/finance/infrastructure/query"
	"github.com/iota-uz/iota-sdk/pkg/money"
	"github.com/stretchr/testify/require"
)

func TestIncomeBreakdownIncludesDirectAndChildAmounts(t *testing.T) {
	officeID, rentID := uuid.New(), uuid.New()
	items := incomeBreakdown([]query.ReportLineItem{
		{CategoryID: rentID, CategoryName: "Rent", ParentID: uuid.NullUUID{UUID: officeID, Valid: true}, ParentName: "Office", Amount: money.New(-400, "USD")},
		{CategoryID: officeID, CategoryName: "Office", HasChildren: true, Amount: money.New(-100, "USD")},
		{CategoryID: rentID, CategoryName: "Rent", ParentID: uuid.NullUUID{UUID: officeID, Valid: true}, ParentName: "Office", Amount: money.New(-200, "USD")},
	})
	require.Len(t, items, 1)
	require.Equal(t, officeID, items[0].ID)
	require.EqualValues(t, -700, items[0].Amount.Amount())
	require.Len(t, items[0].Children, 2)
	require.True(t, items[0].Children[0].Direct)
	require.EqualValues(t, -100, items[0].Children[0].Amount.Amount())
	require.Equal(t, rentID, items[0].Children[1].ID)
	require.EqualValues(t, -600, items[0].Children[1].Amount.Amount())
}
