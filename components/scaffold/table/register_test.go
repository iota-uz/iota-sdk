package table

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/composables"
)

func registerProps(page int, hasMore bool) RegisterProps {
	cfg := NewTableConfig("Policies", "/policies", WithID("policies"), WithInfiniteScroll(hasMore, page, 25), WithSearchValue(`a'b"c`))
	cfg.AddCols(Column("number", "Number", WithSortable()))
	cfg.AddRows(Row(Cell(templ.Raw("N-1"), "N-1")))
	return RegisterProps{
		Table:  cfg,
		Export: templ.Raw(`<button>EXPORT</button>`),
		Add:    AddButton(AddButtonProps{Label: "New policy", Href: "/policies/new"}),
		More:   []MenuItem{{Label: "Import", Href: "/policies/import"}},
	}
}

func renderRegister(t *testing.T, component templ.Component, target string) string {
	t.Helper()
	ctx := testPageCtx(t, "/policies")
	r := httptest.NewRequest(http.MethodGet, "/policies", nil)
	if target != "" {
		r.Header.Set("Hx-Target", target)
	}
	ctx = composables.WithParams(ctx, &composables.Params{Request: r})
	var out bytes.Buffer
	require.NoError(t, component.Render(ctx, &out))
	return out.String()
}

func TestRegister(t *testing.T) {
	t.Parallel()
	html := renderRegister(t, Register(registerProps(1, true)), "")

	for _, want := range []string{`id="policies-form"`, `id="policies-content"`, "data-register", "EXPORT", "/policies/new", "/policies/import", "N-1", `id="infinite-scroll-spinner"`, "data-infinite-retry"} {
		assert.Contains(t, html, want)
	}
	assert.NotContains(t, html, `a'b"c`, "the search value is escaped")
}

func TestRegisterHTMX(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, target      string
		body, table, rows bool
	}{
		{name: "search or filter", target: "policies-content", body: true, table: true, rows: true},
		{name: "sort", target: "sortable-table-container", table: true, rows: true},
		{name: "next page", target: "", rows: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			html := renderRegister(t, RegisterHTMX(registerProps(1, false)), tt.target)
			assert.Equal(t, tt.body, strings.Contains(html, "data-register-body"))
			assert.Equal(t, tt.table, strings.Contains(html, "<table"))
			assert.Equal(t, tt.rows, strings.Contains(html, "N-1"))
			assert.NotContains(t, html, "EXPORT", "the toolbar keeps its state")
		})
	}
}

func TestRegisterRefusesSideFilter(t *testing.T) {
	t.Parallel()
	props := registerProps(1, false)
	props.Table.SideFilter = templ.Raw("side")
	require.ErrorIs(t, Register(props).Render(testPageCtx(t, "/policies"), &bytes.Buffer{}), ErrRegisterSideFilter)
}

func TestAddButtonRendersMenu(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	require.NoError(t, AddButton(AddButtonProps{Items: []MenuItem{{Label: "OSAGO", Href: "/osago"}}}).Render(context.Background(), &out))
	assert.Contains(t, out.String(), `role="menu"`)
	assert.Contains(t, out.String(), `href="/osago"`)
	assert.Contains(t, out.String(), "Add")
}
