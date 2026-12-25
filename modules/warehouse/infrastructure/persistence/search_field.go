package persistence

// Columns the warehouse search box may filter on, per list. They mirror the
// SearchField keys in the list templates; Field arrives raw from the query
// string and must never be interpolated into SQL unless it is listed here.
var (
	positionSearchColumns  = map[string]bool{"title": true, "barcode": true}
	productSearchColumns   = map[string]bool{"position": true}
	inventorySearchColumns = map[string]bool{"name": true}
)

func allowedSearchField(allowed map[string]bool, field string) bool {
	return allowed[field]
}
