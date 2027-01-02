// Package runtimesettings is the runtime settings page of the core module: a Solid screen at
// /settings/runtime where an operator views, searches, edits, resets and audits the runtime settings
// the application registered (pkg/runtimesettings).
//
// The screen talks to the HTTP JSON API of controllers.RuntimeSettingsAPIController
// (/api/settings/runtime). The API decides what a user sees: only the settings that pass their
// ReadPermission are listed, each with a can_write flag computed from WritePermission, so the page
// itself only requires an authenticated user and shows an empty state to one who may read nothing.
//
// A consumer application deep-links into one group with ?group=<group> (a shortcut card in /settings,
// or a redirect from a legacy route) without a controller or template of its own.
package runtimesettings

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/a-h/templ"
	"github.com/gorilla/mux"
	"golang.org/x/text/language"

	"github.com/iota-uz/iota-sdk/modules/core/presentation/templates/layouts"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/clienthost"
	"github.com/iota-uz/iota-sdk/pkg/clienthost/solid"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/intl"
	"github.com/iota-uz/iota-sdk/pkg/listext"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

// ControllerID is the descriptor ID of the page.
const ControllerID = "core.runtime_settings.page"

// RouteID is the client route identity of the page.
const RouteID = "core.runtime_settings"

// DefaultPath is where the page is mounted.
const DefaultPath = "/settings/runtime"

// DefaultAPIPath is the HTTP JSON API the screen calls (controllers.DefaultRuntimeSettingsAPIBasePath).
const DefaultAPIPath = "/api/settings/runtime"

// GroupParam is the query parameter that opens the page on one group: /settings/runtime?group=<group>.
const GroupParam = "group"

// screen declares the Solid module. The call keeps a string literal so the iota-solid generator can
// discover it.
var screen = solid.Import[Props]("./web/RuntimeSettings.tsx")

// Config configures the controller.
type Config struct {
	// Host is the client host bundle manifest the page is rendered with. Required.
	Host clienthost.Manifest
	// Assets serves the files of the module's own bundle under AssetsPath (nil: the Host bundle is the
	// application's).
	Assets http.Handler
	// Path is the page path (default /settings/runtime).
	Path string
	// APIPath is the runtime settings HTTP JSON API (default /api/settings/runtime).
	APIPath string
	// MessageKeys are the locale keys the screen reads.
	MessageKeys []string
	Logger      *slog.Logger
}

// Controller serves the page and, when it carries its own bundle, the bundle's files.
type Controller struct {
	cfg    Config
	client *clienthost.Controller
}

var _ application.Controller = (*Controller)(nil)

// NewController builds the controller.
func NewController(cfg Config) (*Controller, error) {
	const op = serrors.Op("runtimesettings.NewController")
	if cfg.Path == "" {
		cfg.Path = DefaultPath
	}
	if cfg.APIPath == "" {
		cfg.APIPath = DefaultAPIPath
	}
	cfg.Path = strings.TrimRight(cfg.Path, "/")
	cfg.APIPath = strings.TrimRight(cfg.APIPath, "/")
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	c := &Controller{cfg: cfg}
	client, err := clienthost.NewController(ControllerID, cfg.Host, []clienthost.Route{{
		// Each setting is filtered by the API with its own ReadPermission; the page is open to every
		// signed-in user and shows an empty state to one who may read none.
		Spec:    application.Get(cfg.Path, application.ClientRoute(RouteID), application.Authenticated()),
		Feature: screen,
		Build:   c.build,
	}}, clienthost.WithShell(shell), clienthost.WithSession(c.session))
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	c.client = client
	return c, nil
}

// Path is where the page is mounted.
func (c *Controller) Path() string { return c.cfg.Path }

// Descriptor implements application.Controller.
func (c *Controller) Descriptor() application.ControllerDescriptor {
	d := c.client.Descriptor()
	if c.cfg.Assets != nil {
		d.Routes = append(d.Routes, application.Prefix(AssetsPath, application.Public()))
	}
	return d
}

// Register implements application.Controller.
func (c *Controller) Register(r *mux.Router) {
	page := r.NewRoute().Subrouter()
	page.Use(
		middleware.Authorize(),
		middleware.RedirectNotAuthenticated(),
		middleware.ProvideUser(),
		middleware.ProvideDynamicLogo(),
		middleware.WithPageContext(),
		middleware.NavItems(),
	)
	c.client.Register(page)
	if c.cfg.Assets != nil {
		r.PathPrefix(AssetsPath+"/").Methods(http.MethodGet, http.MethodHead).Handler(c.cfg.Assets)
	}
}

func (c *Controller) build(ctx context.Context, _ *http.Request) (clienthost.RoutePayload, error) {
	return clienthost.RoutePayload{
		Title:  intl.TWithDefault(ctx, "RuntimeSettings.Title", "Runtime settings"),
		Screen: screen.Render(Props{BasePath: c.cfg.Path, APIPath: c.cfg.APIPath, SettingsPath: "/settings"}),
	}, nil
}

func (c *Controller) session(r *http.Request) (clienthost.SessionContext, error) {
	ctx := r.Context()
	messages := make(map[string]string, len(c.cfg.MessageKeys))
	for _, k := range c.cfg.MessageKeys {
		messages[k] = intl.TWithDefault(ctx, k, k)
	}
	sc := clienthost.SessionContext{Theme: "light", Locale: localeTag(ctx), Messages: messages}
	if sub, err := listext.SubjectFromContext(ctx); err == nil {
		sc.Permissions = append([]string(nil), sub.Permissions...)
	}
	if u, err := composables.UseUser(ctx); err == nil {
		sc.User = map[string]any{"id": u.ID(), "name": strings.TrimSpace(u.FirstName() + " " + u.LastName())}
	}
	return sc, nil
}

func shell(_ context.Context, page clienthost.Page, content templ.Component) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		layout := layouts.Authenticated(layouts.AuthenticatedProps{BaseProps: layouts.BaseProps{Title: page.Title}})
		return layout.Render(templ.WithChildren(ctx, content), w)
	})
}

// localeTag is the user's full locale tag ("uz-Cyrl", not "uz"): the screen formats dates and numbers
// with it. Without a locale in ctx it is "en".
func localeTag(ctx context.Context) string {
	if tag, ok := intl.UseLocale(ctx); ok && tag != language.Und {
		return tag.String()
	}
	return "en"
}
