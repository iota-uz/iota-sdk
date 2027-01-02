package persistence_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/warehouse/domain/aggregates/order"
	"github.com/iota-uz/iota-sdk/modules/warehouse/domain/aggregates/position"
	"github.com/iota-uz/iota-sdk/modules/warehouse/domain/aggregates/product"
	"github.com/iota-uz/iota-sdk/modules/warehouse/domain/entities/unit"
	"github.com/iota-uz/iota-sdk/modules/warehouse/infrastructure/persistence"
)

func TestWarehouseLists_SearchOnlyKnownColumns(t *testing.T) {
	t.Parallel()
	f := setupTest(t)

	units := persistence.NewUnitRepository()
	positions := persistence.NewPositionRepository()
	products := persistence.NewProductRepository()
	orders := persistence.NewOrderRepository(products)

	piece := &unit.Unit{Title: "Piece", ShortTitle: "pc"}
	require.NoError(t, units.Create(f.Ctx, piece))
	for title, barcode := range map[string]string{"Drill": "B-1", "Hammer": "B-2"} {
		created, err := positions.Create(f.Ctx, position.New(title, barcode, position.WithUnitID(piece.ID)))
		require.NoError(t, err)
		_, err = products.Create(f.Ctx, product.New("RFID-"+title, product.InStock, product.WithPosition(created)))
		require.NoError(t, err)
	}
	_, err := orders.Create(f.Ctx, order.New(order.TypeIn, order.WithStatus(order.Pending)))
	require.NoError(t, err)

	for _, tc := range []struct {
		name   string
		params position.FindParams
		want   []string
	}{
		{"one column", position.FindParams{Query: "dri", Field: "title"}, []string{"Drill"}},
		{"several columns", position.FindParams{Query: "b-2", Fields: []string{"title", "barcode"}}, []string{"Hammer"}},
		{"several columns keep the other filters", position.FindParams{Query: "b-", Field: "title", Fields: []string{"title", "barcode"}}, nil},
		{"unknown column", position.FindParams{Query: "dri", Field: "unit_id"}, []string{"Drill", "Hammer"}},
		{"unknown columns", position.FindParams{Query: "dri", Fields: []string{"unit_id", ""}}, []string{"Drill", "Hammer"}},
		{"columns without a query", position.FindParams{Fields: []string{"title", "no_such_column"}}, []string{"Drill", "Hammer"}},
	} {
		t.Run("positions/"+tc.name, func(t *testing.T) {
			tc.params.Limit = 10
			found, err := positions.GetPaginated(f.Ctx, &tc.params)
			require.NoError(t, err)
			var titles []string
			for _, p := range found {
				titles = append(titles, p.Title())
			}
			require.ElementsMatch(t, tc.want, titles)
		})
	}

	for _, tc := range []struct {
		field, query string
		want         int
	}{{"position", "dri", 1}, {"rfid", "hamm", 1}, {"position", "saw", 0}, {"no_such_column", "dri", 2}} {
		t.Run("products/"+tc.field+"/"+tc.query, func(t *testing.T) {
			found, err := products.GetPaginated(f.Ctx, &product.FindParams{Limit: 10, Field: tc.field, Query: tc.query})
			require.NoError(t, err)
			require.Len(t, found, tc.want)
		})
	}

	for _, tc := range []struct {
		field, query string
		want         int
	}{{"status", "pend", 1}, {"status", "complete", 0}, {"no_such_column", "x", 1}} {
		t.Run("orders/"+tc.field+"/"+tc.query, func(t *testing.T) {
			found, err := orders.GetPaginated(f.Ctx, &order.FindParams{Limit: 10, Field: tc.field, Query: tc.query})
			require.NoError(t, err)
			require.Len(t, found, tc.want)
		})
	}
}
