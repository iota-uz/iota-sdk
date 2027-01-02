package table

import (
	"context"
	"errors"
	"maps"
	"strings"

	"github.com/a-h/templ"

	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/intl"
)

// RegisterProps configure Register and RegisterHTMX. Pass the same value to
// both: the full page renders Register, an htmx request RegisterHTMX.
type RegisterProps struct {
	// Table holds the data URL, search, columns, rows, sort, infinite scroll,
	// filter chips (WithFilterBar), totals (WithDeferredPanels with
	// PanelInTable) and Actions, the extra buttons before the settings gear.
	// Set WithID: it scopes the saved column settings and the element ids.
	// A register has no side panel: SideFilter fails with ErrRegisterSideFilter.
	Table *TableConfig
	// Export is the export control, usually export.Dialog. Wrap it in
	// accessrequest.Action when it needs a permission.
	Export templ.Component
	// Add is the primary action, usually AddButton.
	Add templ.Component
	// More are the remaining actions, folded into the "More actions" menu.
	More []MenuItem
	// Hidden renders hidden inputs of the filter form, sent with the search and
	// the filters. The next rows repeat the query of the page before them, so
	// render the first page with the same values.
	Hidden templ.Component
	// Alert is shown above the table, for example a load error. It is announced
	// to screen readers; use Body for a placeholder and WithEmptyState for the
	// text of an empty list.
	Alert templ.Component
	// Body replaces the table, for example with a placeholder that loads a slow
	// report: a hx-trigger="load" request for the content of the register,
	// answered by RegisterHTMX without a Body.
	Body templ.Component
	// Attrs are added to the filter form and replace its attributes of the same
	// name; hx-on handlers run after those of the register. For example,
	// "hx-sync": "this:replace" lets a new search abort the one still running.
	// The buttons and the totals of the register do not inherit hx-sync.
	Attrs templ.Attributes
	// FormID is the id of the filter form; by default "<table id>-form".
	FormID string
	Class  string
}

// ErrRegisterSideFilter reports a TableConfig.SideFilter passed to a register;
// use WithFilterBar or WithFilters.
var ErrRegisterSideFilter = errors.New("scaffold table: a register does not support SideFilter")

func (p RegisterProps) validate() error {
	if p.Table.SideFilter != nil {
		return ErrRegisterSideFilter
	}
	return nil
}

func (p RegisterProps) idPrefix() string {
	if p.Table.ID == "" {
		return "register"
	}
	return p.Table.ID
}

func (p RegisterProps) formID() string {
	if p.FormID != "" {
		return p.FormID
	}
	return p.idPrefix() + "-form"
}

// table is the table without a settings gear of its own: the toolbar has one.
func (p RegisterProps) table() *TableConfig {
	cfg := *p.Table
	cfg.settingsInToolbar = true
	return &cfg
}

func (p RegisterProps) formAttrs() templ.Attributes {
	content := "#" + p.contentID()
	attrs := templ.Attributes{
		"hx-get":       p.Table.DataURL,
		"hx-push-url":  p.Table.ResolvedPushURL(),
		"hx-trigger":   p.Table.ResolvedHxTrigger(),
		"hx-target":    content,
		"hx-swap":      "innerHTML",
		"hx-indicator": content,
	}
	maps.Copy(attrs, p.Table.FormHxAttrs())
	for name, value := range p.Attrs {
		own, ownOK := attrs[name].(string)
		added, addedOK := value.(string)
		if ownOK && addedOK && strings.HasPrefix(name, "hx-on") {
			value = own + ";" + added
		}
		attrs[name] = value
	}
	return attrs
}

func (p RegisterProps) contentID() string {
	if p.Table.ContentID != "" {
		return p.Table.ContentID
	}
	return p.idPrefix() + "-content"
}

func registerTarget(ctx context.Context) string {
	params, ok := composables.UseParams(ctx)
	if !ok || params == nil || params.Request == nil {
		return ""
	}
	return params.Request.Header.Get("Hx-Target")
}

// MenuItem is one action of an ActionMenu.
type MenuItem struct {
	Label string
	Icon  templ.Component
	// Href makes the item a link; otherwise it is a button driven by Attrs.
	Href  string
	Attrs templ.Attributes
	// Component replaces the item, for example with a locked action.
	Component templ.Component
}

// ActionMenuProps configure ActionMenu.
type ActionMenuProps struct {
	// Label is the button text; empty renders the "More actions" icon button.
	Label string
	Icon  templ.Component
	Items []MenuItem
	// Primary renders the button as the primary action.
	Primary bool
	// Attrs are added to the button.
	Attrs templ.Attributes
}

func (p ActionMenuProps) menuLabel(fallback string) string {
	if p.Label != "" {
		return p.Label
	}
	return fallback
}

func (p ActionMenuProps) triggerAttrs(extra templ.Attributes) templ.Attributes {
	attrs := templ.Attributes{
		"type":           "button",
		"x-ref":          "trigger",
		"@click":         "toggle()",
		":aria-expanded": "open",
		"aria-haspopup":  "menu",
	}
	maps.Copy(attrs, extra)
	maps.Copy(attrs, p.Attrs)
	return attrs
}

const actionMenuItemClass = "flex min-h-9 w-full cursor-pointer items-center gap-2 rounded-md p-2 text-left duration-200 hover:bg-surface-400 focus-visible:bg-surface-400"

// AddButtonProps configure AddButton.
type AddButtonProps struct {
	// Label is "Add" in the user's language when empty.
	Label string
	Href  string
	Attrs templ.Attributes
	// Items turn the button into a menu.
	Items []MenuItem
}

func (p AddButtonProps) label(ctx context.Context) string {
	if p.Label != "" {
		return p.Label
	}
	return intl.TWithDefault(ctx, "Scaffold.Table.Add", "Add")
}

func (p AddButtonProps) attrs() templ.Attributes {
	if p.Href != "" {
		return p.Attrs
	}
	attrs := templ.Attributes{"type": "button"}
	maps.Copy(attrs, p.Attrs)
	return attrs
}

// activeSort returns the sort the table shows, so a register can repeat it in
// the next search, filter or export request.
func (c *TableConfig) activeSort() (string, string) {
	if c.CurrentSort != "" && c.CurrentSortOrder != "" {
		return c.CurrentSort, c.CurrentSortOrder
	}
	for _, col := range c.Columns {
		if dir := col.SortDir(); dir.IsAsc() || dir.IsDesc() {
			return col.Key(), dir.String()
		}
	}
	return "", ""
}
