package crud_test

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/crud"
	"github.com/iota-uz/iota-sdk/pkg/shared"
)

func TestFindParams_DecodesOnlyTheRequestFields(t *testing.T) {
	t.Parallel()

	params := &crud.FindParams{}
	require.NoError(t, shared.Decoder.Decode(params, url.Values{
		"Query":                  {"bolt"},
		"Limit":                  {"5"},
		"Offset":                 {"10"},
		"SortBy.Fields[0].Field": {"name"},
		"Filters[0].Column":      {"name"},
		"Joins.Joins[0].Table":   {"items"},
		"Joins.SelectColumns":    {"name"},
		"Joins.SelectColumns[0]": {"name"},
	}))

	require.Equal(t, &crud.FindParams{Query: "bolt", Limit: 5, Offset: 10}, params)
}
