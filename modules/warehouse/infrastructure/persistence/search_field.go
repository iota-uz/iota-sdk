package persistence

// Columns a warehouse list may be searched by. Field and Fields arrive raw from
// the query string and must never be interpolated into SQL unless listed here.
var (
	positionSearchColumns  = map[string]bool{"title": true, "barcode": true}
	productSearchColumns   = map[string]bool{"position": true, "rfid": true}
	inventorySearchColumns = map[string]bool{"name": true}
	orderSearchColumns     = map[string]bool{"id": true, "type": true, "status": true}
)

func allowedSearchField(allowed map[string]bool, field string) bool {
	return allowed[field]
}
