// The register fixture serves one register screen built from the public
// components, with fake rows, exports and failures, for the browser tests of
// e2e/tests/components/register.spec.ts. It prints its address and stops when
// its standard input closes.
//
//	/?lang=ru&mode=background
//	wide=1      a table wider than the panel, scrolled by the bar under its header
//	bare=1      no search and no filters
//	empty=1     an empty list with its own view
//	deferred=1  a placeholder that loads the table
//	locked=1    the "Add" action needs access, which can be requested
//	/empty      an empty list with its own text
package main

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/a-h/templ"
	"github.com/iota-uz/go-i18n/v2/i18n"
	icons "github.com/iota-uz/icons/phosphor"
	"golang.org/x/text/language"

	"github.com/iota-uz/iota-sdk/components/accessrequest"
	"github.com/iota-uz/iota-sdk/components/base/metrics"
	"github.com/iota-uz/iota-sdk/components/export"
	"github.com/iota-uz/iota-sdk/components/scaffold/filterbuilder"
	sfui "github.com/iota-uz/iota-sdk/components/scaffold/table"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	pkgaccess "github.com/iota-uz/iota-sdk/pkg/accessrequest"
	"github.com/iota-uz/iota-sdk/pkg/accessrequest/accessrequesttest"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/filterq"
	"github.com/iota-uz/iota-sdk/pkg/intl"
	"github.com/iota-uz/iota-sdk/pkg/types"
)

const (
	total   = 65
	perPage = 25
)

var exportColumns = []export.Column{
	{Key: "number", Label: "Номер полиса"},
	{Key: "client", Label: "Страхователь"},
	{Key: "status", Label: "Статус"},
	{Key: "premium", Label: "Премия"},
	{Key: "note", Label: "Примечание", Unselected: true},
}

type policy struct {
	number, client, status string
	premium                int
}

func policies(query url.Values) []policy {
	if query.Has("empty") {
		return nil
	}
	search := strings.ToLower(query.Get("Search"))
	active := strings.Contains(strings.Join(query[filterq.ParamName], " "), "active")
	out := make([]policy, 0, total)
	for i := range total {
		p := policy{number: fmt.Sprintf("EEIU %05d", i+1), client: fmt.Sprintf("Клиент %02d", i+1), status: "Действует", premium: (i + 1) * 150_000}
		if i%3 == 0 {
			p.status = "Проект"
		}
		if search != "" && !strings.Contains(strings.ToLower(p.number+" "+p.client), search) || active && p.status != "Действует" {
			continue
		}
		out = append(out, p)
	}
	if query.Get(sfui.QueryParamOrder) == "desc" {
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	}
	return out
}

var (
	policyCreate = pkgaccess.Target{Action: "Policy.Create"}
	requests     = accessrequesttest.New().Allow(policyCreate)
)

type fixture struct {
	mu sync.Mutex
	// failures counts the page requests still to fail.
	failures int
	polls    map[string]int
}

func (f *fixture) props(r *http.Request) sfui.RegisterProps {
	query := r.URL.Query()
	background := query.Get("mode") == "background"
	registry := filterbuilder.NewRegistry(
		filterbuilder.FieldDef{Key: "status", Type: filterq.FieldTypeReference, Label: "Статус", Options: []filterbuilder.Option{
			{Value: "active", Label: "Действует", Count: -1}, {Value: "draft", Label: "Проект", Count: -1},
		}},
		filterbuilder.FieldDef{Key: "created", Type: filterq.FieldTypeDate, Label: "Дата создания"},
	)
	filters := filterbuilder.Props{Registry: registry, Filters: registry.Decode(query), ShowResetAlways: true}
	page := sfui.UsePageQuery(r)
	found := policies(query)
	if r.URL.Path == "/empty" {
		found = nil
	}
	from := min((page-1)*perPage, len(found))
	to := min(from+perPage, len(found))

	cfg := sfui.NewTableConfig("Полисы", r.URL.Path,
		sfui.WithID("fixture-policies"),
		sfui.WithSearchPlaceholder("Поиск по номеру, страхователю"),
		sfui.WithSearchValue(sfui.UseSearchQuery(r)),
		sfui.WithHead(sfui.TableHeadConfig{Sticky: true, ScrollbarUnderHeader: query.Has("wide")}),
		sfui.WithInfiniteScroll(to < len(found), page, perPage),
		sfui.WithFilterBar(filterbuilder.Builder(filters), filterbuilder.BuilderOOB(filters)),
		sfui.WithDeferredPanels(sfui.DeferredPanel{
			ID: "fixture-totals", URL: "/totals", Placement: sfui.PanelInTable,
			Skeleton: metrics.Skeleton(metrics.SkeletonProps{Items: 2, Currencies: 1, Attach: metrics.AttachTable}),
		}),
	)
	cfg.AddCols(
		sfui.Column("number", "Номер полиса", sfui.WithSortable()),
		sfui.Column("client", "Страхователь"),
		sfui.Column("status", "Статус", sfui.WithPriority(2)),
		sfui.Column("premium", "Премия", sfui.WithMobileRole(sfui.MobileRoleAmount)),
	)
	extra := 0
	if query.Has("wide") {
		extra = 8
	}
	for i := range extra {
		cfg.AddCols(sfui.Column(fmt.Sprintf("risk%d", i), fmt.Sprintf("Страховая сумма по риску %d", i+1), sfui.WithClass("min-w-60")))
	}
	for _, p := range found[from:to] {
		cells := []sfui.TableCell{
			sfui.Cell(templ.Raw(p.number), p.number),
			sfui.Cell(templ.Raw(p.client), p.client),
			sfui.Cell(templ.Raw(p.status), p.status),
			sfui.Cell(templ.Raw(strconv.Itoa(p.premium)+" UZS"), p.premium),
		}
		for i := range extra {
			cells = append(cells, sfui.Cell(templ.Raw(strconv.Itoa(p.premium*(i+2))+" UZS"), nil))
		}
		cfg.AddRows(sfui.Row(cells...))
	}
	switch {
	case r.URL.Path == "/empty":
		cfg.DeferredPanels = nil
		sfui.WithEmptyState(sfui.EmptyState{Title: "Полисов пока нет", Description: "Оформите первый полис кнопкой «Добавить»", IgnoreParams: []string{"lang"}})(cfg)
	case query.Has("empty"):
		sfui.WithEmptyState(sfui.EmptyState{Component: templ.Raw(`<p data-own-empty class="p-6 text-center">Все полисы сверены</p>`)})(cfg)
	}
	if query.Has("bare") {
		cfg.WithoutSearch, cfg.FilterBar, cfg.FiltersOOB = true, nil, nil
	}
	cfg.UpdateColumnsWithSorting(r)

	dialog := export.DialogProps{
		ID:       "fixture-policies",
		UserKey:  "7",
		Formats:  []export.ExportFormat{export.ExportFormatExcel, export.ExportFormatCSV},
		Columns:  exportColumns,
		URL:      "/export",
		CountURL: "/export/count",
	}
	if background {
		dialog.Background, dialog.URL, dialog.JobsURL = true, "/exports", "/exports"
	}
	register := sfui.RegisterProps{
		Attrs: templ.Attributes{
			"hx-sync":    "this:replace",
			"hx-trigger": cfg.ResolvedHxTrigger() + ", dateRangeChange, policies-changed from:body",
		},
		Hidden: templ.ComponentFunc(func(_ context.Context, w io.Writer) error {
			for _, name := range []string{"wide", "bare", "empty"} {
				if query.Has(name) {
					if _, err := fmt.Fprintf(w, `<input type="hidden" name="%s" value="%s">`, name, templ.EscapeString(query.Get(name))); err != nil {
						return err
					}
				}
			}
			return nil
		}),
		Table:  cfg,
		Export: export.Dialog(dialog),
		Add: sfui.AddButton(sfui.AddButtonProps{Items: []sfui.MenuItem{
			{Label: "Полис ОСАГО", Href: "#osago", Icon: icons.Files(icons.Props{Size: "16"})},
			{Label: "Полис каско", Href: "#kasko", Icon: icons.Files(icons.Props{Size: "16"})},
		}}),
		More: []sfui.MenuItem{{Label: "Импорт из файла", Icon: icons.UploadSimple(icons.Props{Size: "16"}), Attrs: templ.Attributes{"onclick": "document.title = 'import'"}}},
	}
	if query.Has("locked") {
		register.Add = accessrequest.Locked(accessrequest.ActionProps{Label: "Новый полис"}, policyCreate)
	}
	if query.Has("deferred") {
		register.Body = templ.Raw(`<div class="p-6 text-center" data-deferred hx-get="/" hx-trigger="load delay:300ms" hx-push-url="false">Считаем отчёт…</div>`)
	}
	return register
}

func (f *fixture) index(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" && r.URL.Path != "/empty" {
		http.NotFound(w, r)
		return
	}
	if r.Header.Get("Hx-Request") == "" {
		// Each visit starts without an access request.
		requests.Decide(policyCreate, pkgaccess.StatusNone, "")
		http.SetCookie(w, &http.Cookie{Name: "lang", Value: r.URL.Query().Get("lang"), Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		render(w, r, page(sfui.Register(f.props(r))))
		return
	}
	if sfui.UsePageQuery(r) > 1 {
		f.mu.Lock()
		fail := f.failures > 0
		if fail {
			f.failures--
		}
		f.mu.Unlock()
		time.Sleep(150 * time.Millisecond)
		if fail {
			http.Error(w, "fixture failure", http.StatusInternalServerError)
			return
		}
	}
	render(w, r, sfui.RegisterHTMX(f.props(r)))
}

func (f *fixture) file(w http.ResponseWriter, r *http.Request) {
	columns, err := export.SelectedColumns(r, exportColumns)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	if r.URL.Query().Get("Search") == "broken" {
		http.Error(w, "Слишком много строк", http.StatusUnprocessableEntity)
		return
	}
	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape("Полисы.csv"))
	_, _ = fmt.Fprintf(w, "%s\n%d\n", strings.Join(columns, ","), len(policies(r.URL.Query())))
}

func (f *fixture) job(id string) export.Job {
	f.mu.Lock()
	f.polls[id]++
	polls := f.polls[id]
	f.mu.Unlock()
	job := export.Job{
		ID: id, FileName: "Полисы-" + id + ".xlsx", Status: export.JobPending,
		CreatedAt: "29.12.2026 10:15", StatusURL: "/exports/" + id,
	}
	if polls > 1 {
		rows := int64(12345)
		job.Status, job.Rows, job.DownloadURL = export.JobReady, &rows, "/exports/"+id+"/download"
	}
	return job
}

func (f *fixture) jobs(w http.ResponseWriter, r *http.Request) {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/exports"), "/")
	id, download, _ := strings.Cut(rest, "/")
	var err error
	switch {
	case download != "":
		w.Header().Set("Content-Disposition", `attachment; filename="jobs.xlsx"`)
		_, err = io.WriteString(w, "file")
	case id != "":
		err = export.RenderJob(w, withPage(r), f.job(id))
	case r.Method == http.MethodPost:
		err = export.RenderJob(w, withPage(r), f.job(strconv.FormatInt(time.Now().UnixMilli(), 10)))
	default:
		failed := export.Job{ID: "old", FileName: "Полисы-за-год.xlsx", Status: export.JobFailed, CreatedAt: "28.12.2026 09:00", Error: "Слишком много строк"}
		f.job("done")
		err = export.RenderJobs(w, withPage(r), []export.Job{f.job("done"), failed})
	}
	if err != nil {
		log.Print(err)
	}
}

func withPage(r *http.Request) *http.Request {
	lang := r.URL.Query().Get("lang")
	if lang == "" {
		if cookie, err := r.Cookie("lang"); err == nil {
			lang = cookie.Value
		}
	}
	tag, err := language.Parse(lang)
	if err != nil {
		tag = language.Russian
	}
	localizer := i18n.NewLocalizer(bundle, tag.String())
	ctx := composables.WithPageCtx(r.Context(), types.NewPageContext(tag, r.URL, localizer))
	ctx = intl.WithLocale(intl.WithLocalizer(ctx, localizer), tag)
	ctx = composables.WithParams(ctx, &composables.Params{Request: r})
	viewer := user.New("Test", "Viewer", internet.MustParseEmail("viewer@example.com"), user.UILanguageRU)
	ctx = pkgaccess.WithHandler(composables.WithUser(ctx, viewer), requests)
	return r.WithContext(ctx)
}

func render(w http.ResponseWriter, r *http.Request, component templ.Component) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := component.Render(withPage(r).Context(), w); err != nil {
		log.Print(err)
	}
}

func totals(count, sum int) templ.Component {
	return metrics.Metrics(metrics.Props{
		ID:    "fixture-metrics",
		Scope: metrics.Scope{Total: int64(count)},
		Items: []metrics.Metric{
			{Label: "Премия", Kind: metrics.KindPlain, Values: map[string]metrics.Amount{"UZS": metrics.Money(int64(sum) * 100)}},
			{Label: "Оплачено", Kind: metrics.KindIn, Values: map[string]metrics.Amount{"UZS": metrics.Money(int64(sum) * 60)}},
		},
		Currencies: []string{"UZS"},
		State:      metrics.StateReady,
		Attach:     metrics.AttachTable,
	})
}

func page(content templ.Component) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		lang := composables.UsePageCtx(ctx).GetLocale().String()
		_, err := fmt.Fprintf(w, `<!doctype html><html lang="%s" class="bg-surface-100 text-100"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Полисы</title>
<link rel="stylesheet" href="/assets/css/main.min.css"><link rel="stylesheet" href="/assets/css/flatpickr.css"><script src="/assets/js/lib/alpine-tooltip.min.js" defer></script><script src="/assets/js/lib/htmx.min.js"></script><script type="module" src="/assets/js/alpine.js"></script></head><body class="antialiased overflow-y-hidden" x-data><main style="height:100dvh">`, lang)
		if err != nil {
			return err
		}
		if err := content.Render(ctx, w); err != nil {
			return err
		}
		_, err = io.WriteString(w, `</main></body></html>`)
		return err
	})
}

var bundle = i18n.NewBundle(language.Russian)

func main() {
	locales := os.DirFS("modules/core/presentation/locales")
	entries, err := fs.ReadDir(locales, ".")
	if err != nil {
		log.Fatal(err)
	}
	for _, entry := range entries {
		data, err := fs.ReadFile(locales, entry.Name())
		if err != nil {
			log.Fatal(err)
		}
		bundle.MustParseMessageFileBytes(data, entry.Name())
	}

	f := &fixture{polls: map[string]int{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/", f.index)
	mux.HandleFunc("/totals", func(w http.ResponseWriter, r *http.Request) {
		found := policies(r.URL.Query())
		sum := 0
		for _, p := range found {
			sum += p.premium
		}
		render(w, r, totals(len(found), sum))
	})
	mux.HandleFunc("/export", f.file)
	mux.HandleFunc("/export/count", func(w http.ResponseWriter, r *http.Request) {
		if err := export.WriteRowCount(w, int64(len(policies(r.URL.Query())))); err != nil {
			log.Print(err)
		}
	})
	mux.HandleFunc(pkgaccess.BasePath, func(w http.ResponseWriter, r *http.Request) {
		state, err := requests.Request(r.Context(), policyCreate)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		render(w, r, accessrequest.Control(accessrequest.ControlProps{Target: policyCreate, State: state, Variant: accessrequest.VariantInline}))
	})
	mux.HandleFunc("/exports", f.jobs)
	mux.HandleFunc("/exports/", f.jobs)
	mux.HandleFunc("/fail", func(_ http.ResponseWriter, r *http.Request) {
		count, _ := strconv.Atoi(r.URL.Query().Get("count"))
		f.mu.Lock()
		f.failures = count
		f.mu.Unlock()
	})
	mux.Handle("/assets/", http.StripPrefix("/assets/", http.FileServer(http.Dir("modules/core/presentation/assets"))))

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	go func() {
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}()
	_, _ = fmt.Fprintf(os.Stdout, "http://%s\n", listener.Addr())
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(server.Serve(listener))
}
