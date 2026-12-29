package table

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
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

func TestRegisterSettingsGearIsDrawnOnce(t *testing.T) {
	t.Parallel()
	props := registerProps(1, false)
	props.Table.Configurable = true
	props.Table.WithoutSearch = true
	require.True(t, props.Table.hasInlineHeaderSettings(), "a table outside a register keeps its own gear")
	for name, html := range map[string]string{
		"page":   renderRegister(t, Register(props), ""),
		"search": renderRegister(t, RegisterHTMX(props), "policies-content"),
		"sort":   renderRegister(t, RegisterHTMX(props), "sortable-table-container"),
	} {
		assert.NotContains(t, html, "data-header-table-settings", name)
		assert.NotContains(t, html, "data-mobile-table-settings", name)
	}
	assert.Equal(t, 1, strings.Count(renderRegister(t, Register(props), ""), `$dispatch(&#39;open-table-settings&#39;)`))
}

func TestRegisterEmptyState(t *testing.T) {
	t.Parallel()
	render := func(search string, empty EmptyState) string {
		props := registerProps(1, false)
		props.Table.Rows = nil
		props.Table.SearchValue = search
		WithEmptyState(empty)(props.Table)
		return renderRegister(t, Register(props), "")
	}
	text := EmptyState{Title: "No policies yet"}
	assert.Contains(t, render("", text), "No policies yet")
	assert.NotContains(t, render("", text), "NoDataDescription", "the standard text belongs to the standard title")
	assert.NotContains(t, render("lost", text), "No policies yet", "a search has its own text")

	own := EmptyState{Component: templ.Raw("OWN VIEW")}
	assert.Contains(t, render("", own), "OWN VIEW")
	assert.Contains(t, render("lost", own), "OWN VIEW")
}

func TestRegisterBodyReplacesTheTable(t *testing.T) {
	t.Parallel()
	props := registerProps(1, false)
	props.Body = templ.Raw("LOADING")
	html := renderRegister(t, Register(props), "")
	assert.Contains(t, html, "LOADING")
	assert.NotContains(t, html, "<table")
	assert.NotContains(t, html, `role="alert"`)
}

func TestRegisterAttrs(t *testing.T) {
	t.Parallel()
	props := registerProps(1, false)
	WithDeferredPanels(DeferredPanel{ID: "totals", URL: "/totals", Placement: PanelInTable})(props.Table)
	props.Attrs = templ.Attributes{
		"hx-sync":               "this:replace",
		"hx-trigger":            "saved from:body",
		"hx-on::after-request":  "mine()",
		"hx-on::config-request": "params()",
	}
	html := renderRegister(t, Register(props), "")
	form := html[strings.Index(html, "<form"):]
	form = form[:strings.Index(form, ">")]
	assert.Contains(t, form, `hx-sync="this:replace"`)
	assert.Equal(t, 1, strings.Count(form, "hx-trigger="))
	assert.Contains(t, form, `hx-trigger="saved from:body"`)
	assert.Equal(t, 1, strings.Count(form, "hx-on::after-request="))
	assert.Contains(t, html, ";mine()", "the totals still reload")
	assert.Contains(t, html, "tbl:policies:refresh")
	assert.Contains(t, form, "params()")
	assert.Contains(t, form, `hx-target="#policies-content"`)
}

func TestEmptyFilterFormIsNotAFilter(t *testing.T) {
	t.Parallel()
	cfg := NewTableConfig("Policies", "/policies")
	assert.False(t, hasActiveQuery(cfg, url.Values{"fb": {"1"}, "Search": {""}}))
	assert.True(t, hasActiveQuery(cfg, url.Values{"tab": {"mine"}}))
	WithEmptyState(EmptyState{IgnoreParams: []string{"tab"}})(cfg)
	assert.False(t, hasActiveQuery(cfg, url.Values{"tab": {"mine"}}))
	assert.True(t, hasActiveQuery(cfg, url.Values{"fb": {"1"}, "f": {"status:is:active"}}))
}
