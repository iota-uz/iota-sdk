package persistence

import "testing"

func TestAllowedSearchField(t *testing.T) {
	t.Parallel()
	cases := []struct {
		allowed map[string]bool
		field   string
		want    bool
	}{
		{positionSearchColumns, "title", true},
		{positionSearchColumns, "barcode", true},
		{positionSearchColumns, "tenant_id = wp.tenant_id OR 1=1 --", false},
		{productSearchColumns, "position", true},
		{productSearchColumns, "rfid", true},
		{productSearchColumns, "rfid) OR (1=1", false},
		{orderSearchColumns, "status", true},
		{orderSearchColumns, "created_at", false},
		{inventorySearchColumns, "name", true},
		{inventorySearchColumns, "id::text) OR (1=1", false},
		{inventorySearchColumns, "", false},
	}
	for _, c := range cases {
		if got := allowedSearchField(c.allowed, c.field); got != c.want {
			t.Errorf("allowedSearchField(%q) = %v, want %v", c.field, got, c.want)
		}
	}
}
