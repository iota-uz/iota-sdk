// Package controllers provides this package.
package controllers

import (
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/iota-uz/iota-sdk/pkg/accessrequest"

	"github.com/a-h/templ"
	"github.com/gorilla/mux"
	icons "github.com/iota-uz/icons/phosphor"
	"github.com/iota-uz/iota-sdk/components/scaffold/filterbuilder"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/templates/pages/error_pages"
	"github.com/iota-uz/iota-sdk/modules/logging/domain/aggregates/businessevent"
	"github.com/iota-uz/iota-sdk/modules/logging/history"
	"github.com/iota-uz/iota-sdk/modules/logging/permissions"
	historypage "github.com/iota-uz/iota-sdk/modules/logging/presentation/templates/pages/history"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/filterq"
	"github.com/iota-uz/iota-sdk/pkg/intl"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

const DefaultHistoryBasePath = "/admin/history"

type HistoryController struct {
	basePath string
	service  *history.Service
	registry *history.Registry
}

func NewHistoryController(basePath string, service *history.Service, registry *history.Registry) application.Controller {
	if basePath == "" {
		basePath = DefaultHistoryBasePath
	}
	return &HistoryController{basePath: basePath, service: service, registry: registry}
}

func (c *HistoryController) Descriptor() application.ControllerDescriptor {
	return application.Descriptor("logging.history", 0, application.Route("", c.basePath)).
		WithNav(application.NavNode{
			ID:         "logging.history",
			Parent:     "core.administration",
			TitleKey:   "NavigationLinks.BusinessHistory",
			Path:       c.basePath,
			Icon:       icons.ClockCounterClockwise(icons.Props{Size: "20"}),
			Order:      65,
			Visibility: &application.AuthPolicy{Permissions: []permission.Permission{permissions.ViewLogs}},
		})
}

func (c *HistoryController) Register(r *mux.Router) {
	router := r.PathPrefix(c.basePath).Subrouter()
	router.Use(
		middleware.Authorize(),
		middleware.RedirectNotAuthenticated(),
		middleware.ProvideUser(),
		middleware.NavItems(),
		middleware.WithPageContext(),
		middleware.ProvideDynamicLogo(),
	)
	router.HandleFunc("", c.Index).Methods(http.MethodGet)
	router.HandleFunc("/events", c.Events).Methods(http.MethodGet)
}

func (c *HistoryController) Index(w http.ResponseWriter, r *http.Request) {
	if err := composables.CanUser(r.Context(), permissions.ViewLogs); err != nil {
		if err := error_pages.WriteForbidden(w, r, accessrequest.ForPermission(permissions.ViewLogs)); err != nil {
			_, _ = w.Write([]byte("<h1>403 Forbidden</h1>"))
		}
		return
	}
	r = withHistoryZone(r)
	registry := c.filterRegistry(r, c.actorOptions(r))
	filters := historypage.ParseFilters(r.URL.Query(), registry.Schema())
	props := &historypage.PageProps{
		BasePath:  c.basePath,
		EventsURL: c.basePath + "/events?" + r.URL.RawQuery,
		Filters:   filters,
		Scope:     c.scopeTitle(r, filters),
		Builder:   filterbuilder.Props{Registry: registry, Filters: filters.Conditions, ID: "history-filters", Class: nil, ShowResetAlways: false, Now: composables.Now(r.Context())},
	}
	templ.Handler(historypage.Index(props), templ.WithStreaming()).ServeHTTP(w, r)
}

// Events renders the timeline. It only reads, so the error state may retry it freely.
func (c *HistoryController) Events(w http.ResponseWriter, r *http.Request) {
	r = withHistoryZone(r)
	filters := historypage.ParseFilters(r.URL.Query(), c.filterRegistry(r, nil).Schema())
	now := composables.Now(r.Context())
	props := &historypage.EventsProps{BasePath: c.basePath, RetryURL: r.URL.RequestURI(), Filters: filters, Location: now.Location()}
	result, err := c.service.History(r.Context(), filters.Query(now.Location(), now))
	props.Days = historypage.Days(result.Items, now.Location())
	if result.NextCursor != nil {
		next := r.URL.Query()
		next.Set("cursor", *result.NextCursor)
		if len(props.Days) > 0 {
			next.Set("day", props.Days[len(props.Days)-1].Key)
		}
		props.NextURL = c.basePath + "/events?" + next.Encode()
	}
	switch {
	case errors.Is(err, history.ErrForbidden):
		props.State = historypage.StateDenied
	case errors.Is(err, history.ErrInvalidInput):
		props.State = historypage.StateInvalid
	case err != nil:
		composables.UseLogger(r.Context()).WithError(err).Error("failed to read business history")
		props.State = historypage.StateError
	case len(props.Days) == 0:
		props.State = historypage.StateEmpty
	}
	templ.Handler(historypage.Events(props)).ServeHTTP(w, r)
}

// withHistoryZone gives the whole page one time zone: the chips, the periods, the days, the times and
// the field values are in the application's zone, or in UTC when the application has none.
func withHistoryZone(r *http.Request) *http.Request {
	if _, ok := composables.UseLocation(r.Context()); ok {
		return r
	}
	return r.WithContext(composables.WithLocation(r.Context(), time.UTC))
}

// filterRegistry lists the chip builder's fields. A page pinned to one object has no resource field.
func (c *HistoryController) filterRegistry(r *http.Request, actors []filterbuilder.Option) *filterbuilder.Registry {
	t := func(key string) string { return intl.MustT(r.Context(), key) }
	is := []filterq.Operator{filterq.OpIs}
	fields := []filterbuilder.FieldDef{{
		Key:       historypage.FieldPeriod,
		Type:      filterq.FieldTypeDate,
		Label:     t("BusinessHistory.Filters.Period"),
		Operators: []filterq.Operator{filterq.OpBetween, filterq.OpOn, filterq.OpAfter, filterq.OpBefore},
		Presets:   []filterq.DatePreset{filterq.PresetThisMonth, filterq.PresetLastMonth, filterq.PresetLast30D, filterq.PresetThisYear, filterq.PresetLastYear},
	}}
	if r.URL.Query().Get("id") == "" {
		fields = append(fields, filterbuilder.FieldDef{
			Key: historypage.FieldResource, Type: filterq.FieldTypeReference, Label: t("BusinessHistory.Filters.Resource"),
			Operators: is, Options: c.resourceOptions(r),
		})
	}
	return filterbuilder.NewRegistry(append(fields,
		filterbuilder.FieldDef{
			Key: historypage.FieldActor, Type: filterq.FieldTypeReference, Label: t("BusinessHistory.Filters.Actor"),
			Operators: is, Options: actors,
		},
		filterbuilder.FieldDef{
			Key: historypage.FieldEventType, Type: filterq.FieldTypeReference, Label: t("BusinessHistory.Filters.Action"),
			Operators: is, Options: c.actionOptions(r),
		},
		filterbuilder.FieldDef{
			Key: historypage.FieldChannel, Type: filterq.FieldTypeReference, Label: t("BusinessHistory.Filters.Channel"),
			Operators: is, Options: c.channelOptions(r),
		},
		filterbuilder.FieldDef{
			Key: historypage.FieldOutcome, Type: filterq.FieldTypeReference, Label: t("BusinessHistory.Filters.Outcome"),
			Operators: is, Options: c.outcomeOptions(r),
		},
	)...)
}

// actorOptions lists the people with events in the journal. The page works without them, so a failure
// only empties the list.
func (c *HistoryController) actorOptions(r *http.Request) []filterbuilder.Option {
	actors, err := c.service.Actors(r.Context(), historypage.PeopleChannels...)
	if err != nil {
		composables.UseLogger(r.Context()).WithError(err).Error("failed to list the people of business history")
		return nil
	}
	options := make([]filterbuilder.Option, len(actors))
	for i, actor := range actors {
		options[i] = filterbuilder.Opt(actor.Identity(), historypage.ActorName(&actor))
	}
	c.sortOptions(r, options)
	return options
}

func (c *HistoryController) scopeTitle(r *http.Request, f historypage.Filters) string {
	ctx := r.Context()
	if f.ID == "" {
		return intl.MustT(ctx, "BusinessHistory.Meta.Title")
	}
	if subject, ok := c.service.Subject(ctx, f.Resource, f.ID); ok {
		return subject.Label
	}
	return c.resourceLabel(r, f.Resource) + " #" + f.ID
}

func (c *HistoryController) resourceLabel(r *http.Request, name string) string {
	for _, res := range c.registry.Resources() {
		if res.Name == name && res.LabelKey != "" {
			return intl.TWithDefault(r.Context(), res.LabelKey, name)
		}
	}
	return name
}

func (c *HistoryController) resourceOptions(r *http.Request) []filterbuilder.Option {
	resources := c.registry.Resources()
	options := make([]filterbuilder.Option, 0, len(resources))
	for _, res := range resources {
		if c.service.Visible(r.Context(), res.Name) {
			options = append(options, filterbuilder.Opt(res.Name, c.resourceLabel(r, res.Name)))
		}
	}
	c.sortOptions(r, options)
	return options
}

// actionOptions lists the event types, grouped under the resource they are about.
func (c *HistoryController) actionOptions(r *http.Request) []filterbuilder.Option {
	ctx := r.Context()
	other := intl.MustT(ctx, "BusinessHistory.Filters.OtherActions")
	seen := map[string]bool{}
	definitions := c.registry.Definitions()
	options := make([]filterbuilder.Option, 0, len(definitions))
	for _, d := range definitions {
		if seen[d.Type] || d.Category == businessevent.CategoryLegacy {
			continue
		}
		seen[d.Type] = true
		group := other
		if len(d.Resources) > 0 {
			i := slices.IndexFunc(d.Resources, func(res history.Resource) bool { return c.service.Visible(ctx, res.Name) })
			if i < 0 {
				continue
			}
			group = c.resourceLabel(r, d.Resources[i].Name)
		}
		option := filterbuilder.Opt(d.Type, intl.TWithDefault(ctx, d.TitleKey, d.Type))
		option.Group = group
		options = append(options, option)
	}
	collator := c.collator(r)
	slices.SortStableFunc(options, func(a, b filterbuilder.Option) int {
		if a.Group != b.Group {
			return collator.CompareString(a.Group, b.Group)
		}
		return collator.CompareString(a.Label, b.Label)
	})
	return options
}

func (c *HistoryController) channelOptions(r *http.Request) []filterbuilder.Option {
	options := make([]filterbuilder.Option, len(historypage.Channels))
	for i, channel := range historypage.Channels {
		options[i] = filterbuilder.Opt(channel, intl.MustT(r.Context(), "BusinessHistory.Channels."+channel))
	}
	return options
}

func (c *HistoryController) outcomeOptions(r *http.Request) []filterbuilder.Option {
	options := make([]filterbuilder.Option, len(historypage.Outcomes))
	for i, outcome := range historypage.Outcomes {
		options[i] = filterbuilder.Opt(string(outcome), intl.MustT(r.Context(), "BusinessHistory.Outcomes."+string(outcome)))
	}
	return options
}

func (c *HistoryController) sortOptions(r *http.Request, options []filterbuilder.Option) {
	collator := c.collator(r)
	slices.SortStableFunc(options, func(a, b filterbuilder.Option) int { return collator.CompareString(a.Label, b.Label) })
}

func (c *HistoryController) collator(r *http.Request) *collate.Collator {
	tag := language.Russian
	if locale, ok := intl.UseLocale(r.Context()); ok {
		tag = locale
	}
	return collate.New(tag)
}
