package main

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"os"

	"github.com/a-h/templ"
	"github.com/iota-uz/go-i18n/v2/i18n"
	"github.com/iota-uz/iota-sdk/components/base/dialog"
	"github.com/iota-uz/iota-sdk/components/scaffold/kanban"
	"github.com/iota-uz/iota-sdk/components/scaffold/table"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/types"
	"golang.org/x/text/language"
)

func main() {
	bundle := i18n.NewBundle(language.English)
	bundle.MustAddMessages(language.English,
		&i18n.Message{ID: "Scaffold.Filters.Title", Other: "Filters"},
		&i18n.Message{ID: "Scaffold.Filters.Apply", Other: "Apply"},
		&i18n.Message{ID: "Scaffold.Filters.Reset", Other: "Reset"},
		&i18n.Message{ID: "Scaffold.Filters.Active", Other: "Active filters"},
		&i18n.Message{ID: "Scaffold.Filters.RemoveChip", Other: "Remove filter"},
		&i18n.Message{ID: "Scaffold.Table.NoDataTitle", Other: "No data"},
		&i18n.Message{ID: "Scaffold.Table.NoDataDescription", Other: "No rows"},
	)
	ctx := composables.WithPageCtx(context.Background(), types.NewPageContext(language.English, &url.URL{Path: "/"}, i18n.NewLocalizer(bundle, "en")))
	names := []string{"New", "Triage", "In progress", "Review", "Approved", "Closed"}
	columns := make([]kanban.Column[kanban.Card], 0, len(names))
	for i, name := range names {
		card := kanban.NewCard(fmt.Sprint(i), templ.Raw(fmt.Sprintf(`<article class="rounded-lg border border-subtle bg-surface-600 p-4">Case %02d</article>`, i+1)))
		columns = append(columns, kanban.NewColumn(fmt.Sprint(i), templ.Raw(name), card))
	}
	board := kanban.Content(kanban.NewConfig(kanban.NewBoard("cases", "Cases", columns...), "/column", "/card"))
	cfg := table.NewTableConfig("Case board", "/", table.WithoutSearch(), table.WithConfigurable(false), table.WithContentID("case-board"), table.WithFilterBar(board, nil))
	cfg.SideFilter = templ.Raw(`<aside class="rounded-lg border border-subtle bg-surface-600 p-4">Case filters</aside>`)
	writeHTML(`<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1"><link rel="stylesheet" href="/sdk.css"><style>#sortable-table-container { display: none }</style></head><body class="bg-surface-500 text-100"><main class="p-4"><h1 class="mb-4 text-xl font-semibold">Case board</h1>`)
	if err := table.TableSection(cfg).Render(ctx, os.Stdout); err != nil {
		log.Fatal(err)
	}
	writeHTML(`<dialog id="focus-drawer" class="ml-auto mr-0 h-full max-h-full w-80 max-w-full bg-surface-600 text-100" style="top:0"><div class="w-full">`)
	if err := dialog.DrawerHeader("Case details").Render(ctx, os.Stdout); err != nil {
		log.Fatal(err)
	}
	writeHTML(`<p class="p-4">Review the case details.</p></div></dialog><button class="mt-4" onclick="document.querySelector('#focus-drawer').showModal()">Open case details</button></main></body></html>`)
}

func writeHTML(html string) {
	if _, err := os.Stdout.WriteString(html); err != nil {
		log.Fatal(err)
	}
}
