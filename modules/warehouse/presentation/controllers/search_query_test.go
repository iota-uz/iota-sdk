package controllers_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/warehouse/domain/aggregates/position"
	"github.com/iota-uz/iota-sdk/modules/warehouse/domain/aggregates/product"
	"github.com/iota-uz/iota-sdk/modules/warehouse/domain/entities/inventory"
	"github.com/iota-uz/iota-sdk/pkg/composables"
)

// The shared search box submits its text as "Search" and the column as "Field".
func TestFindParams_SearchBoxQueryIsDecoded(t *testing.T) {
	t.Parallel()
	r := httptest.NewRequest(http.MethodGet, "/?Search=bolt&Field=title", nil)

	pos, err := composables.UseQuery(&position.FindParams{}, r)
	require.NoError(t, err)
	require.Equal(t, "bolt", pos.Query)
	require.Equal(t, "title", pos.Field)

	prod, err := composables.UseQuery(&product.FindParams{}, r)
	require.NoError(t, err)
	require.Equal(t, "bolt", prod.Query)
	require.Equal(t, "title", prod.Field)

	inv, err := composables.UseQuery(&inventory.FindParams{}, r)
	require.NoError(t, err)
	require.Equal(t, "bolt", inv.Query)
	require.Equal(t, "title", inv.Field)
}
