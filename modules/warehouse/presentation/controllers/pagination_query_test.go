package controllers_test

import (
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/iota-uz/iota-sdk/modules"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	corepersistence "github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/warehouse/domain/aggregates/order"
	"github.com/iota-uz/iota-sdk/modules/warehouse/domain/aggregates/position"
	"github.com/iota-uz/iota-sdk/modules/warehouse/domain/aggregates/product"
	"github.com/iota-uz/iota-sdk/modules/warehouse/domain/entities/unit"
	"github.com/iota-uz/iota-sdk/modules/warehouse/permissions"
	"github.com/iota-uz/iota-sdk/modules/warehouse/presentation/controllers"
	"github.com/iota-uz/iota-sdk/modules/warehouse/services"
	"github.com/iota-uz/iota-sdk/modules/warehouse/services/orderservice"
	"github.com/iota-uz/iota-sdk/modules/warehouse/services/positionservice"
	"github.com/iota-uz/iota-sdk/modules/warehouse/services/productservice"
	"github.com/iota-uz/iota-sdk/pkg/itf"
	"github.com/stretchr/testify/require"
)

// TestWarehouseLists_PaginationPreservesQuery locks the next-page link of every
// filtered warehouse list. Two rows and limit=1 force a second page; the link
// must keep the page size and the filter instead of collapsing to ?page=2.
func TestWarehouseLists_PaginationPreservesQuery(t *testing.T) {
	t.Parallel()

	suite := itf.NewSuiteBuilder(t).
		WithComponents(modules.Components()...).
		WithUser(itf.User(permissions.Permissions...)).
		Build()

	env := suite.Env()
	ctx := itf.TestExecution(env.Ctx)
	units := itf.GetService[services.UnitService](env)
	positions := itf.GetService[positionservice.PositionService](env)
	products := itf.GetService[productservice.ProductService](env)
	orders := itf.GetService[orderservice.OrderService](env)
	checks := itf.GetService[services.InventoryService](env)
	require.NotNil(t, units)
	require.NotNil(t, positions)
	require.NotNil(t, products)
	require.NotNil(t, orders)
	require.NotNil(t, checks)
	// Register only these controllers. MountAll also mounts the dashboard,
	// which panics without a built Lens asset bundle.
	suite.Register(controllers.NewUnitsController(units))
	suite.Register(controllers.NewPositionsController())
	suite.Register(controllers.NewProductsController(products, positions))
	suite.Register(controllers.NewOrdersController(orders, positions, products))
	suite.Register(controllers.NewInventoryController(checks, positions))

	piece, err := units.Create(ctx, &unit.CreateDTO{Title: "Piece", ShortTitle: "pc"})
	require.NoError(t, err)
	_, err = units.Create(ctx, &unit.CreateDTO{Title: "Box", ShortTitle: "bx"})
	require.NoError(t, err)

	for _, barcode := range []string{"B-1", "B-2"} {
		_, err = positions.Create(ctx, &position.CreateDTO{Title: "Drill", Barcode: barcode, UnitID: piece.ID})
		require.NoError(t, err)
	}
	// The inventory repository insert omits the required type column, so a check
	// cannot be stored through InventoryService.Create. Seed the rows directly.
	email, err := internet.NewEmail("auditor@example.com")
	require.NoError(t, err)
	auditor, err := corepersistence.NewUserRepository(corepersistence.NewUploadRepository()).Create(env.Ctx,
		user.New("Inventory", "Auditor", email, user.UILanguageEN, user.WithTenantID(env.TenantID())))
	require.NoError(t, err)
	for _, name := range []string{"Morning", "Evening"} {
		_, err = env.Tx.Exec(env.Ctx, `INSERT INTO inventory_checks (tenant_id, status, name, type, created_by_id)
			VALUES ($1, 'incomplete', $2, 'full', $3)`, env.TenantID(), name, auditor.ID())
		require.NoError(t, err)
	}
	pos, err := positions.GetPaginated(ctx, &position.FindParams{Limit: 1})
	require.NoError(t, err)
	require.NotEmpty(t, pos)

	for _, rfid := range []string{"RFID-1", "RFID-2"} {
		require.NoError(t, products.Create(ctx, &product.CreateDTO{
			PositionID: pos[0].ID(),
			Rfid:       rfid,
			Status:     string(product.InStock),
		}))
	}
	for range 2 {
		require.NoError(t, orders.Create(ctx, order.CreateDTO{Type: string(order.TypeIn), Status: string(order.Pending)}))
	}

	unitID := strconv.FormatUint(uint64(piece.ID), 10)
	cases := []struct {
		name  string
		path  string
		query string
	}{
		{name: "units", path: "/warehouse/units", query: "limit=1"},
		{name: "positions", path: "/warehouse/positions", query: "limit=1&UnitID=" + unitID},
		{name: "products", path: "/warehouse/products", query: "limit=1&Status=in_stock"},
		{name: "orders", path: "/warehouse/orders", query: "limit=1&Status=pending&Type=in"},
		{name: "inventory", path: "/warehouse/inventory", query: "limit=1&Status=incomplete"},
		{name: "inventory positions", path: "/warehouse/inventory/positions/search", query: "limit=1&UnitID=" + unitID},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// The positions picker on a new inventory check paginates with the
			// inventory base path. Every list must still keep this query on
			// the next-page href (page size and filter), not only ?page=2.
			suite.GET(tc.path + "?" + tc.query).
				HTMX().
				Expect(t).
				Status(200).
				Contains(htmlQuery(t, tc.query))
		})
	}
}

// htmlQuery is the next-page query as it appears in the rendered href.
func htmlQuery(t *testing.T, raw string) string {
	t.Helper()
	q, err := url.ParseQuery(raw)
	require.NoError(t, err)
	q.Set("page", "2")
	return strings.ReplaceAll(q.Encode(), "&", "&amp;")
}
