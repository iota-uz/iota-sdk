package main

import (
	"context"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"os"

	"github.com/a-h/templ"
	"github.com/iota-uz/go-i18n/v2/i18n"
	"github.com/iota-uz/iota-sdk/components"
	"github.com/iota-uz/iota-sdk/components/accessrequest"
	"github.com/iota-uz/iota-sdk/components/base/selects"
	"github.com/iota-uz/iota-sdk/components/sidebar"
	internalassets "github.com/iota-uz/iota-sdk/internal/assets"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/assets"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/templates/layouts"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/templates/pages/error_pages"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/templates/pages/twofactorsetup"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/viewmodels"
	"github.com/iota-uz/iota-sdk/modules/finance/presentation/templates/pages/moneyaccounts"
	finance "github.com/iota-uz/iota-sdk/modules/finance/presentation/viewmodels"
	pkgaccess "github.com/iota-uz/iota-sdk/pkg/accessrequest"
	"github.com/iota-uz/iota-sdk/pkg/accessrequest/accessrequesttest"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/crud/models"
	"github.com/iota-uz/iota-sdk/pkg/intl"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	"github.com/iota-uz/iota-sdk/pkg/types"
	"golang.org/x/text/language"
)

func main() {
	bundle := i18n.NewBundle(language.English)
	bundle.RegisterUnmarshalFunc("json", json.Unmarshal)
	for _, file := range []string{"modules/core/presentation/locales/en.json", "modules/finance/presentation/locales/en.json"} {
		data, err := os.ReadFile(file)
		if err != nil {
			log.Fatal(err)
		}
		if _, err := bundle.ParseMessageFileBytes(data, file); err != nil {
			log.Fatal(err)
		}
	}
	localizer := i18n.NewLocalizer(bundle, "en")
	mux := http.NewServeMux()
	mux.Handle("/assets/", http.StripPrefix("/assets/", http.FileServer(http.FS(assets.HashFS))))
	mux.Handle("/assets/"+internalassets.HashFS.HashName("images/logo.webp"),
		http.StripPrefix("/assets/", http.FileServer(http.FS(internalassets.HashFS))))
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		fragmentURL := "/fragment"
		if query.Has("prefilled") {
			fragmentURL += "?prefilled"
		}
		render(w, r, page(!query.Has("without-upload"), fragmentURL))
	})
	mux.HandleFunc("GET /fragment", func(w http.ResponseWriter, r *http.Request) {
		var translations models.MultiLang
		if r.URL.Query().Has("prefilled") {
			translations = models.NewMultiLang("", "Привет", "  Hello  ")
		}
		render(w, r, fragment(translations))
	})
	mux.HandleFunc("GET /chart", func(w http.ResponseWriter, r *http.Request) {
		render(w, r, chartPage())
	})
	mux.HandleFunc("GET /chart-callbacks.js", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "e2e/fixtures/nonce-csp/chart-callbacks.js")
	})
	mux.HandleFunc("GET /chart-fragment", func(w http.ResponseWriter, r *http.Request) {
		render(w, r, chartFragment())
	})
	mux.HandleFunc("GET /search-select", func(w http.ResponseWriter, r *http.Request) {
		render(w, r, searchPage())
	})
	mux.HandleFunc("GET /search-options", func(w http.ResponseWriter, r *http.Request) {
		apple := &selects.Value{Value: "1", Label: "Apple"}
		options := []*selects.Value{apple}
		if r.URL.Query().Get("q") == "ap" {
			options = append(options, &selects.Value{Value: "2", Label: "Apricot"})
		}
		render(w, r, selects.SearchOptions(&selects.SearchOptionsProps{Options: options}))
	})
	mux.HandleFunc("GET /transfer", func(w http.ResponseWriter, r *http.Request) {
		render(w, r, moneyaccounts.TransferDrawer(&moneyaccounts.TransferDrawerProps{
			SourceAccount: &finance.MoneyAccount{ID: "1", Name: "USD account", CurrencyCode: "USD"},
			DestinationAccounts: []*finance.MoneyAccount{
				{ID: "2", Name: "EUR account", CurrencyCode: "EUR"},
				{ID: "3", Name: "Other USD account", CurrencyCode: "USD"},
			},
		}))
	})
	mux.HandleFunc("GET /recovery", func(w http.ResponseWriter, r *http.Request) {
		render(w, r, twofactorsetup.SetupComplete(&twofactorsetup.SetupCompleteProps{
			Method: "totp", RecoveryCodes: []string{"test-one", "test-two"}, NextURL: "/forbidden",
		}))
	})
	mux.HandleFunc("GET /forbidden", func(w http.ResponseWriter, r *http.Request) {
		render(w, r, error_pages.ForbiddenContent())
	})
	// A 403 inside a layout with a sidebar, where access can be requested.
	role := pkgaccess.Target{Action: "Role.Read"}
	requests := accessrequesttest.New().Allow(role)
	mux.HandleFunc("GET /forbidden-request", func(w http.ResponseWriter, r *http.Request) {
		viewer := user.New("Test", "Viewer", internet.MustParseEmail("viewer@example.com"), user.UILanguageEN)
		ctx := context.WithValue(composables.WithUser(r.Context(), viewer), constants.SidebarPropsKey, sidebar.Props{})
		ctx = pkgaccess.WithDenied(pkgaccess.WithHandler(ctx, requests), role)
		render(w, r.WithContext(templ.WithChildren(ctx, error_pages.ForbiddenBody())), layouts.Base(&layouts.BaseProps{Title: "403"}))
	})
	mux.HandleFunc("POST "+pkgaccess.BasePath, func(w http.ResponseWriter, r *http.Request) {
		state, err := requests.Request(r.Context(), role)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		render(w, r, accessrequest.Control(accessrequest.ControlProps{Target: role, State: state, Variant: accessrequest.VariantPage}))
	})
	mux.HandleFunc("GET /not-found", func(w http.ResponseWriter, r *http.Request) {
		render(w, r, error_pages.NotFoundContent())
	})
	mux.HandleFunc("POST /upload", func(w http.ResponseWriter, r *http.Request) {
		file, header, err := r.FormFile("file")
		if err != nil {
			http.Error(w, "No file", http.StatusBadRequest)
			return
		}
		if err := file.Close(); err != nil {
			log.Print(err)
			http.Error(w, "Could not close uploaded file", http.StatusInternalServerError)
			return
		}
		render(w, r, components.UploadTarget(&components.UploadInputProps{
			ID: r.FormValue("_id"), Name: r.FormValue("_name"), Form: r.FormValue("_formName"),
			Uploads: []*viewmodels.Upload{{ID: "42", Name: header.Filename}},
		}))
	})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	if _, err := os.Stdout.WriteString("http://" + listener.Addr().String() + "\n"); err != nil {
		log.Fatal(err)
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), constants.HeadKey, layouts.DefaultHead())
		ctx = composables.WithPageCtx(ctx, types.NewPageContext(language.English, r.URL, localizer))
		ctx = intl.WithLocalizer(ctx, localizer)
		mux.ServeHTTP(w, r.WithContext(ctx))
	})
	log.Fatal(http.Serve(listener, middleware.CSP(middleware.CSPOptions{
		Mode:              middleware.CSPModeEnforce,
		ExtraFrameOrigins: []string{os.Getenv("CSP_FIXTURE_FRAME_ORIGIN")},
	})(handler)))
}

func upload(id string) templ.Component {
	return components.UploadInput(&components.UploadInputProps{
		ID: id, Label: "Browse files", Placeholder: "Drag a file here",
		Name: "attachments", Form: "fixture-form", Accept: ".txt", MaxSize: 32, UploadURL: "/upload",
	})
}

func render(w http.ResponseWriter, r *http.Request, component templ.Component) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := component.Render(r.Context(), w); err != nil {
		log.Print(err)
	}
}
