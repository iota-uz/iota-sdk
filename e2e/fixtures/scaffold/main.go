package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/url"
	"os"

	"github.com/a-h/templ"
	"github.com/iota-uz/go-i18n/v2/i18n"
	"github.com/iota-uz/iota-sdk/components/base/dialog"
	"github.com/iota-uz/iota-sdk/components/base/toast"
	"github.com/iota-uz/iota-sdk/components/scaffold/kanban"
	"github.com/iota-uz/iota-sdk/components/scaffold/table"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/types"
	"golang.org/x/text/language"
)

func main() {
	// -refusals: the board with its scripts and a toast region, for refused moves.
	refusals := flag.Bool("refusals", false, "render the live board")
	flag.Parse()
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
	boardCfg := kanban.NewConfig(kanban.NewBoard("cases", "Cases", columns...), "/column", "/card")
	if *refusals {
		boardCfg.WithBeforeCardChange(`(ctx) => window.check?.(ctx)`)
	}
	board := kanban.Content(boardCfg)
	cfg := table.NewTableConfig("Case board", "/", table.WithoutSearch(), table.WithConfigurable(false), table.WithContentID("case-board"), table.WithFilterBar(board, nil))
	cfg.SideFilter = templ.Raw(`<aside class="rounded-lg border border-subtle bg-surface-600 p-4">Case filters</aside>`)
	page := templ.Join(
		templ.Raw(`<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1"><link rel="stylesheet" href="/sdk.css"><style>#sortable-table-container { display: none }</style></head><body class="bg-surface-500 text-100"><main class="p-4"><h1 class="mb-4 text-xl font-semibold">Case board</h1>`),
		table.TableSection(cfg),
		templ.Raw(`<dialog id="focus-drawer" class="ml-auto mr-0 h-full max-h-full w-80 max-w-full bg-surface-600 text-100" style="top:0"><div class="w-full">`),
		dialog.DrawerHeader("Case details"),
		templ.Raw(`<p class="p-4">Review the case details.</p></div></dialog><button class="mt-4" onclick="document.querySelector('#focus-drawer').showModal()">Open case details</button></main></body></html>`),
	)
	if *refusals {
		page = templ.Join(
			templ.Raw(`<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1"><link rel="stylesheet" href="/css/main.min.css"><script src="/js/lib/htmx.min.js"></script><script type="module" src="/js/alpine.js"></script></head><body class="bg-surface-500 text-100"><main class="p-4">`),
			board,
			templ.Raw(`<dialog id="focus-drawer" class="ml-auto mr-0 h-full max-h-full w-80 max-w-full bg-surface-600 text-100" style="top:0"><h2 class="p-4">Case details</h2></dialog><button class="mt-4" onclick="document.querySelector('#focus-drawer').showModal()">Open case details</button></main>`),
			toast.Container(),
			templ.Raw(`</body></html>`),
		)
	}
	if err := page.Render(ctx, os.Stdout); err != nil {
		log.Fatal(err)
	}
}
