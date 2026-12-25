package composition

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/a-h/templ"
	"github.com/benbjohnson/hashfs"
	"github.com/gorilla/mux"
	"github.com/iota-uz/applets"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/health"
	"github.com/iota-uz/iota-sdk/pkg/helpdocs"
	"github.com/iota-uz/iota-sdk/pkg/runtimesettings"
	"github.com/iota-uz/iota-sdk/pkg/spotlight"
	"github.com/iota-uz/iota-sdk/pkg/types"
)

var (
	ErrNotProvided   = errors.New("composition: not provided")
	ErrCycleDetected = errors.New("composition: cycle detected")
)

func IsNotProvided(err error) bool {
	return errors.Is(err, ErrNotProvided)
}

type ResolutionError struct {
	cause error
	path  []string
}

func (e *ResolutionError) Error() string {
	switch {
	case errors.Is(e.cause, ErrNotProvided):
		return fmt.Sprintf("%s (NOT PROVIDED)", formatPath(e.path))
	case errors.Is(e.cause, ErrCycleDetected):
		return fmt.Sprintf("%s (CYCLE)", formatPath(e.path))
	default:
		return fmt.Sprintf("%s: %v", formatPath(e.path), e.cause)
	}
}

func (e *ResolutionError) Unwrap() error {
	return e.cause
}

type Engine struct {
	components []registeredComponent
}

type registeredComponent struct {
	component  Component
	descriptor Descriptor
}

func NewEngine() *Engine {
	return &Engine{}
}

func (e *Engine) Register(components ...Component) error {
	seen := make(map[string]struct{}, len(e.components)+len(components))
	for _, existing := range e.components {
		seen[existing.descriptor.Name] = struct{}{}
	}

	for _, component := range components {
		if component == nil {
			continue
		}
		descriptor := normalizeDescriptor(component)
		if descriptor.Feature != "" && !descriptor.Feature.Valid() {
			return fmt.Errorf("composition: component %q has invalid feature key %q", descriptor.Name, descriptor.Feature)
		}
		if _, ok := seen[descriptor.Name]; ok {
			return fmt.Errorf("composition: duplicate component %q", descriptor.Name)
		}
		seen[descriptor.Name] = struct{}{}
		e.components = append(e.components, registeredComponent{
			component:  component,
			descriptor: descriptor,
		})
	}
	return nil
}

func (e *Engine) Compile(ctx BuildContext, capabilities ...Capability) (*Container, error) {
	if err := ctx.entitlements.Validate(); err != nil {
		return nil, err
	}
	activeCapabilities := normalizeCapabilities(capabilities)
	ctx = ctx.withCapabilities(activeCapabilities)
	ctx.CapabilityRegistry()
	ctx.features = make(map[FeatureKey]struct{})
	surfaceAllowed := make(map[string]bool, len(e.components))
	for _, component := range e.components {
		key := component.descriptor.Feature
		allowed := key == "" || ctx.entitlements.status(key) == health.StatusPermittedByPolicy
		if key != "" {
			ctx.features[key] = struct{}{}
		}
		surfaceAllowed[component.descriptor.Name] = allowed
	}
	ordered, err := e.orderComponents(surfaceAllowed, activeCapabilities)
	if err != nil {
		return nil, err
	}

	builders := make([]*Builder, 0, len(ordered))
	for _, component := range ordered {
		builder := newBuilder(ctx, component.descriptor)
		if core, ok := component.component.(CoreProviders); ok {
			providers := newBuilder(ctx, component.descriptor)
			if err := core.CoreProviders(providers); err != nil {
				return nil, fmt.Errorf("build core providers for %q: %w", component.descriptor.Name, err)
			}
			builder.context = providers.context
			builder.providers = providers.providers
			builder.providerRemovals = providers.providerRemovals
		}
		if surfaceAllowed[component.descriptor.Name] {
			if err := component.component.Build(builder); err != nil {
				return nil, fmt.Errorf("build component %q: %w", component.descriptor.Name, err)
			}
			if fss := component.component.LocaleFS(); len(fss) > 0 {
				captured := append([]*embed.FS(nil), fss...)
				builder.localeFactories = append(builder.localeFactories, namedFactory[[]*embed.FS]{
					component: builder.descriptor.Name,
					label:     "auto-locales",
					factory:   func(*Container) ([]*embed.FS, error) { return captured, nil },
				})
			}
		}
		builders = append(builders, builder)
	}

	container := newContainer(ctx, activeCapabilities)
	// Register auto-providers for the core services already attached to the
	// build context. These are registered first so user providers can still
	// override any of them by declaring their own provider for the same key.
	if err := installAutoProviders(container, ctx); err != nil {
		return nil, fmt.Errorf("install auto providers: %w", err)
	}
	for _, builder := range builders {
		if !componentActive(builder.descriptor, activeCapabilities) {
			continue
		}
		if err := container.addBuilder(builder); err != nil {
			return nil, err
		}
	}
	if err := container.registerRuntimeSettings(); err != nil {
		return nil, err
	}
	if err := container.instantiateAll(); err != nil {
		return nil, err
	}
	if err := container.materialize(); err != nil {
		return nil, err
	}
	// Materialize is done; controllers + nav items + locales + applets are
	// all attached. Publish the container to the application as the runtime
	// source so app.Controllers()/app.NavItems()/etc. read from it.
	if ctx.app != nil {
		if binder, ok := ctx.app.(application.RuntimeBinder); ok {
			if err := binder.AttachRuntimeSource(container); err != nil {
				return nil, err
			}
		}
	}
	ctx.publishEntitlements()
	return container, nil
}

// Start runs every registered hook's Start in registration order. Each Start
// returns an optional Stop closure that the engine records and invokes during
// Stop, in reverse order. If any Start fails, previously-recorded Stop closures
// run immediately and the original error is returned.
//
// Start and Stop are NOT safe for concurrent use: they mutate container state
// (started, runningStops) without synchronization. Callers must serialize
// lifecycle calls — typically one goroutine owns the container, calls Start
// once at boot, and calls Stop once at shutdown.
func Start(ctx context.Context, container *Container) error {
	if container == nil || container.started {
		return nil
	}

	for _, hook := range container.hooks {
		if hook.Start == nil {
			continue
		}
		stop, err := hook.Start(ctx)
		if err != nil {
			rollbackErr := unwindStops(ctx, container.runningStops)
			container.runningStops = nil
			wrapped := fmt.Errorf("start hook %q: %w", hook.Name, err)
			if rollbackErr != nil {
				// Join so that callers using errors.Is / errors.As can
				// observe both the original start failure and every
				// rollback error, not just the outer message.
				return errors.Join(wrapped, rollbackErr)
			}
			return wrapped
		}
		container.runningStops = append(container.runningStops, namedStop{name: hook.Name, stop: stop})
	}

	container.started = true
	return nil
}

// Stop invokes recorded stop closures in reverse order. Errors from
// individual stops are joined and returned together.
func Stop(ctx context.Context, container *Container) error {
	if container == nil || !container.started {
		return nil
	}

	stopErr := unwindStops(ctx, container.runningStops)
	container.runningStops = nil
	container.started = false
	return stopErr
}

func unwindStops(ctx context.Context, stops []namedStop) error {
	var stopErr error
	for i := len(stops) - 1; i >= 0; i-- {
		entry := stops[i]
		if entry.stop == nil {
			continue
		}
		if err := entry.stop(ctx); err != nil {
			stopErr = errors.Join(stopErr, fmt.Errorf("stop hook %q: %w", entry.name, err))
		}
	}
	return stopErr
}

type namedStop struct {
	name string
	stop StopFn
}

func (e *Engine) orderComponents(surfaceAllowed map[string]bool, active []Capability) ([]registeredComponent, error) {
	components := make(map[string]registeredComponent, len(e.components))
	for _, component := range e.components {
		_, hasCore := component.component.(CoreProviders)
		if surfaceAllowed[component.descriptor.Name] || hasCore {
			components[component.descriptor.Name] = component
		}
	}

	state := make(map[string]providerState, len(e.components))
	stack := make([]string, 0, len(e.components))
	ordered := make([]registeredComponent, 0, len(e.components))

	var visit func(name string) error
	visit = func(name string) error {
		component, ok := components[name]
		if !ok {
			return fmt.Errorf("composition: component %q not registered", name)
		}
		switch state[name] {
		case providerPending:
			// Continue into dependency resolution below.
		case providerResolved:
			return nil
		case providerResolving:
			return fmt.Errorf("composition: component cycle: %s", strings.Join(append(append([]string(nil), stack...), name), " -> "))
		}

		state[name] = providerResolving
		stack = append(stack, name)
		for _, dependency := range component.descriptor.Requires {
			if _, ok := components[dependency]; !ok {
				return fmt.Errorf("composition: component %q requires %q", name, dependency)
			}
			if err := visit(dependency); err != nil {
				return err
			}
		}
		if surfaceAllowed[name] && componentActive(component.descriptor, active) {
			for _, dependency := range component.descriptor.RequiresSurfaces {
				target, ok := components[dependency]
				if !ok || !surfaceAllowed[dependency] || !componentActive(target.descriptor, active) {
					return fmt.Errorf("composition: component %q requires unavailable surface %q", name, dependency)
				}
				if err := visit(dependency); err != nil {
					return err
				}
			}
		}
		stack = stack[:len(stack)-1]
		state[name] = providerResolved
		ordered = append(ordered, component)
		return nil
	}

	for _, component := range e.components {
		if _, ok := components[component.descriptor.Name]; !ok {
			continue
		}
		if err := visit(component.descriptor.Name); err != nil {
			return nil, err
		}
	}
	return ordered, nil
}

type Container struct {
	context            BuildContext
	activeCapabilities []Capability
	providers          map[Key]*providerEntry
	providerOrder      []*providerEntry
	resolutionPath     []string

	controllerFactories      []namedFactory[[]application.Controller]
	navNodeFactories         []namedFactory[[]application.NavNode]
	navProviderFactories     []namedFactory[[]application.NavProvider]
	navItemFactories         []namedFactory[[]types.NavigationItem]
	navWorkspaceFactories    []namedFactory[[]types.NavWorkspace]
	localeFactories          []namedFactory[[]*embed.FS]
	schemaFactories          []namedFactory[[]application.GraphSchema]
	appletFactories          []namedFactory[[]applets.Applet]
	assetFactories           []namedFactory[[]*embed.FS]
	hashFSFactories          []namedFactory[[]*hashfs.FS]
	quickLinkFactories       []namedFactory[[]*spotlight.QuickLink]
	spotlightFactories       []namedFactory[[]spotlight.SearchProvider]
	helpSourceFactories      []namedFactory[[]helpdocs.Source]
	spotlightAgentFactory    *namedFactory[spotlight.Agent]
	middlewareFactories      []namedFactory[[]mux.MiddlewareFunc]
	hookFactories            []namedFactory[[]Hook]
	settingsFactories        []namedFactory[[]types.SettingsSection]
	staticRuntimeSettings    []runtimesettings.Definition
	runtimeSettingsFactories []namedFactory[[]runtimesettings.Definition]
	contributionFactories    []typedContribution

	// Hook removal intents are collected from builders during addBuilder and
	// applied as post-collect filters inside materialize.
	// Provider removals are processed inline at the top of addBuilder
	// (per-builder ordering) and are not cached on the container.
	pendingHookRemovals          []string
	pendingNavItemRemovals       []string
	pendingNavItemOverrides      []types.NavigationItem
	pendingSettingsRemovals      []string
	pendingSettingsIllustrations map[string]templ.Component

	controllers             []application.Controller
	navCatalogNodes         []navNodeContribution
	navProviders            []application.NavProvider
	routeAuthRoutes         []controllerRoute
	navItems                []types.NavigationItem
	navWorkspaces           []types.NavWorkspace
	locales                 []*embed.FS
	graphSchemas            []application.GraphSchema
	applets                 []applets.Applet
	assets                  []*embed.FS
	hashFSAssets            []*hashfs.FS
	quickLinks              []*spotlight.QuickLink
	spotlightProviders      []spotlight.SearchProvider
	helpSources             []helpdocs.Source
	spotlightAgent          spotlight.Agent
	middleware              []mux.MiddlewareFunc
	hooks                   []Hook
	settingsSections        []types.SettingsSection
	runtimeSettingsRegistry *runtimesettings.Registry
	runtimeSettingsStore    *runtimesettings.PostgresStore
	runningStops            []namedStop
	// contributions are the Contribute[T] values by T, collected in
	// materialize.
	contributions          map[reflect.Type][]any
	contributionsCollected bool
	started                bool
}

type controllerContribution struct {
	component  string
	controller application.Controller
}

type controllerRoute struct {
	component string
	id        string
	route     application.RouteSpec
}

type navNodeContribution struct {
	component string
	node      application.NavNode
}

func newContainer(context BuildContext, activeCapabilities []Capability) *Container {
	reg := runtimesettings.NewRegistry()
	var storeOpts []runtimesettings.StoreOption
	if context.logger != nil {
		storeOpts = append(storeOpts, runtimesettings.WithLogger(context.logger))
	}
	return &Container{
		context:                 context,
		activeCapabilities:      append([]Capability(nil), activeCapabilities...),
		providers:               make(map[Key]*providerEntry),
		runtimeSettingsRegistry: reg,
		runtimeSettingsStore:    runtimesettings.NewStore(reg, context.db, storeOpts...),
	}
}

func (c *Container) HasCapability(capability Capability) bool {
	return c.context.HasCapability(capability)
}

func (c *Container) Controllers() []application.Controller {
	return append([]application.Controller(nil), c.controllers...)
}

func (c *Container) NavItems() []types.NavigationItem {
	return append([]types.NavigationItem(nil), c.navItems...)
}

func (c *Container) NavProviders() []application.NavProvider {
	return append([]application.NavProvider(nil), c.navProviders...)
}

func (c *Container) NavWorkspaces() []types.NavWorkspace {
	return append([]types.NavWorkspace(nil), c.navWorkspaces...)
}

func (c *Container) LocaleFiles() []*embed.FS {
	return append([]*embed.FS(nil), c.locales...)
}

func (c *Container) GraphSchemas() []application.GraphSchema {
	return append([]application.GraphSchema(nil), c.graphSchemas...)
}

func (c *Container) Applets() []applets.Applet {
	return append([]applets.Applet(nil), c.applets...)
}

func (c *Container) Assets() []*embed.FS {
	return append([]*embed.FS(nil), c.assets...)
}

func (c *Container) HashFSAssets() []*hashfs.FS {
	return append([]*hashfs.FS(nil), c.hashFSAssets...)
}

func (c *Container) QuickLinks() []*spotlight.QuickLink {
	return append([]*spotlight.QuickLink(nil), c.quickLinks...)
}

func (c *Container) SpotlightProviders() []spotlight.SearchProvider {
	return append([]spotlight.SearchProvider(nil), c.spotlightProviders...)
}

// HelpSources lists the documentation sources contributed by components.
func (c *Container) HelpSources() []helpdocs.Source {
	return append([]helpdocs.Source(nil), c.helpSources...)
}

func (c *Container) SpotlightAgent() spotlight.Agent {
	return c.spotlightAgent
}

func (c *Container) Middleware() []mux.MiddlewareFunc {
	return append([]mux.MiddlewareFunc(nil), c.middleware...)
}

// SettingsSections returns the merged settings registry: contributions with
// the same section key combined, removed pages dropped, empty sections
// omitted, sections ordered by Priority then Key and pages by Order then Key.
// Names and descriptions are untranslated i18n message IDs and no permission
// filtering is applied; use pkg/settings.Resolve for a user-facing view.
func (c *Container) SettingsSections() []types.SettingsSection {
	if c == nil {
		return nil
	}
	return cloneSettingsSections(c.settingsSections)
}

// RuntimeSettingsRegistry returns the container's runtime settings schema registry.
func (c *Container) RuntimeSettingsRegistry() *runtimesettings.Registry {
	if c == nil {
		return nil
	}
	return c.runtimeSettingsRegistry
}

// RuntimeSettingsDefinitions returns all registered runtime setting definitions.
func (c *Container) RuntimeSettingsDefinitions() []runtimesettings.Definition {
	if c == nil || c.runtimeSettingsRegistry == nil {
		return nil
	}
	return c.runtimeSettingsRegistry.Definitions()
}

// RuntimeSettingsStore returns the container's default PostgreSQL runtime settings store.
func (c *Container) RuntimeSettingsStore() *runtimesettings.PostgresStore {
	if c == nil {
		return nil
	}
	return c.runtimeSettingsStore
}

func (c *Container) Hooks() []Hook {
	return append([]Hook(nil), c.hooks...)
}

func (c *Container) AppendHooks(hooks ...Hook) {
	if c == nil {
		return
	}
	for _, hook := range hooks {
		if hook.Name == "" {
			continue
		}
		c.hooks = append(c.hooks, hook)
	}
}

func (c *Container) AppendControllers(controllers ...application.Controller) {
	if c == nil || len(controllers) == 0 {
		return
	}
	filtered := make([]application.Controller, 0, len(controllers))
	for _, controller := range controllers {
		if controller == nil {
			continue
		}
		filtered = append(filtered, controller)
	}
	if len(filtered) == 0 {
		return
	}
	c.controllers = append(c.controllers, filtered...)
}

func (c *Container) AppendHashFSAssets(fs ...*hashfs.FS) {
	if c == nil || len(fs) == 0 {
		return
	}
	filtered := make([]*hashfs.FS, 0, len(fs))
	for _, asset := range fs {
		if asset == nil {
			continue
		}
		filtered = append(filtered, asset)
	}
	if len(filtered) == 0 {
		return
	}
	c.hashFSAssets = append(c.hashFSAssets, filtered...)
}

func (c *Container) AppendMiddleware(middleware ...mux.MiddlewareFunc) {
	if c == nil || len(middleware) == 0 {
		return
	}
	c.middleware = append(c.middleware, middleware...)
}

func Resolve[T any](container *Container) (T, error) {
	return ResolveKey[T](container, KeyFor[T]())
}

// Has reports whether a provider for T is registered, without resolving it. An optional dependency
// is looked up with Has and then Resolve, so that a registered provider whose own dependency is
// missing fails the build instead of reading as "not provided" (IsNotProvided matches either).
func Has[T any](container *Container) bool {
	if container == nil {
		return false
	}
	_, ok := container.providers[KeyFor[T]()]
	return ok
}

func ResolveKey[T any](container *Container, key Key) (T, error) {
	if container == nil {
		var zero T
		return zero, fmt.Errorf("composition: container is nil")
	}
	value, err := container.resolveAny(key)
	if err != nil {
		var zero T
		return zero, err
	}
	typed, ok := value.(T)
	if ok {
		return typed, nil
	}
	var zero T
	return zero, fmt.Errorf("composition: resolved %s as %T", key, value)
}

func (c *Container) resolveAny(key Key) (any, error) {
	return c.resolveKeyWithPath(key, append([]string(nil), c.resolutionPath...))
}

func (c *Container) resolveKeyWithPath(key Key, path []string) (any, error) {
	entry, ok := c.providers[key]
	if !ok {
		missingPath := append([]string(nil), path...)
		if len(missingPath) == 0 {
			missingPath = []string{key.DisplayName()}
		} else {
			missingPath = append(missingPath, key.DisplayName())
		}
		return nil, &ResolutionError{
			cause: ErrNotProvided,
			path:  missingPath,
		}
	}
	return c.resolveEntry(entry, path)
}

func (c *Container) resolveEntry(entry *providerEntry, path []string) (any, error) {
	switch entry.state {
	case providerPending:
		// Resolve the provider below.
	case providerResolved:
		return entry.value, nil
	case providerResolving:
		cyclePath := append([]string(nil), path...)
		cyclePath = append(cyclePath, entry.displayName)
		return nil, &ResolutionError{
			cause: ErrCycleDetected,
			path:  cyclePath,
		}
	}

	currentPath := append([]string(nil), path...)
	if len(currentPath) == 0 {
		currentPath = []string{entry.componentName, entry.displayName}
	} else {
		currentPath = append(currentPath, entry.displayName)
	}

	entry.state = providerResolving
	previousPath := c.resolutionPath
	c.resolutionPath = currentPath
	value, err := entry.factory(c)
	c.resolutionPath = previousPath
	if err != nil {
		entry.state = providerPending
		if _, ok := err.(*ResolutionError); ok {
			return nil, err
		}
		return nil, &ResolutionError{
			cause: err,
			path:  currentPath,
		}
	}

	entry.value = value
	entry.state = providerResolved
	return value, nil
}

// removeProviderEntry deletes the provider from the map and the providerOrder
// slice. Used when a user provider overrides an auto-installed entry.
func (c *Container) removeProviderEntry(entry *providerEntry) {
	if entry == nil {
		return
	}
	delete(c.providers, entry.key)
	for i, p := range c.providerOrder {
		if p == entry {
			c.providerOrder = append(c.providerOrder[:i], c.providerOrder[i+1:]...)
			return
		}
	}
}

func (c *Container) addBuilder(builder *Builder) error {
	// Process provider removals BEFORE our own providers. Removals only
	// affect entries that were already in the container when this builder
	// ran — i.e., contributions from earlier (topologically upstream)
	// builders. Any provider the current builder goes on to register in
	// the loop below survives its own removal list by construction.
	//
	// A removal targeting a key that was never provided is a no-op so
	// defensive removals don't need to probe the container first.
	for _, key := range builder.providerRemovals {
		if existing, exists := c.providers[key]; exists {
			c.removeProviderEntry(existing)
		}
	}

	for _, provider := range builder.providers {
		if existing, exists := c.providers[provider.key]; exists {
			// Provider collision. Five cases decide the outcome:
			//
			//  1. existing is an engine auto-provider     → user wins, drop existing
			//  2. existing is overridable, new is too     → two defaults = error
			//  3. existing is overridable, new is concrete → new wins, drop existing
			//  4. existing is concrete,  new is overridable → existing wins, drop new
			//  5. both concrete                            → error (as before)
			switch {
			case isAutoProvider(existing):
				c.removeProviderEntry(existing)
			case existing.overridable && provider.overridable:
				return fmt.Errorf(
					"composition: duplicate default provider %s "+
						"(both %q and %q declared ProvideDefault for the same key)",
					provider.key, existing.componentName, provider.componentName,
				)
			case existing.overridable:
				c.removeProviderEntry(existing)
			case provider.overridable:
				// Existing concrete entry wins — silently drop the new default.
				continue
			default:
				return fmt.Errorf(
					"composition: duplicate provider %s "+
						"(already declared by %q, %q also declaring); "+
						"use composition.RemoveProvider[T] or composition.ProvideDefault[T] to resolve",
					provider.key, existing.componentName, provider.componentName,
				)
			}
		}
		c.providers[provider.key] = provider
		c.providerOrder = append(c.providerOrder, provider)
	}

	c.controllerFactories = append(c.controllerFactories, builder.controllerFactories...)
	c.navNodeFactories = append(c.navNodeFactories, builder.navNodeFactories...)
	c.navProviderFactories = append(c.navProviderFactories, builder.navProviderFactories...)
	c.navItemFactories = append(c.navItemFactories, builder.navItemFactories...)
	c.navWorkspaceFactories = append(c.navWorkspaceFactories, builder.navWorkspaceFactories...)
	c.localeFactories = append(c.localeFactories, builder.localeFactories...)
	c.schemaFactories = append(c.schemaFactories, builder.schemaFactories...)
	c.appletFactories = append(c.appletFactories, builder.appletFactories...)
	c.assetFactories = append(c.assetFactories, builder.assetFactories...)
	c.hashFSFactories = append(c.hashFSFactories, builder.hashFSFactories...)
	c.quickLinkFactories = append(c.quickLinkFactories, builder.quickLinkFactories...)
	c.spotlightFactories = append(c.spotlightFactories, builder.spotlightFactories...)
	c.helpSourceFactories = append(c.helpSourceFactories, builder.helpSourceFactories...)
	if builder.spotlightAgent != nil {
		if c.spotlightAgentFactory != nil {
			return fmt.Errorf("composition: duplicate spotlight agent contribution from %q", builder.descriptor.Name)
		}
		c.spotlightAgentFactory = builder.spotlightAgent
	}
	c.middlewareFactories = append(c.middlewareFactories, builder.middlewareFactories...)
	c.hookFactories = append(c.hookFactories, builder.hookFactories...)
	c.settingsFactories = append(c.settingsFactories, builder.settingsFactories...)
	c.staticRuntimeSettings = append(c.staticRuntimeSettings, builder.staticRuntimeSettings...)
	c.runtimeSettingsFactories = append(c.runtimeSettingsFactories, builder.runtimeSettingsFactories...)
	c.contributionFactories = append(c.contributionFactories, builder.contributions...)

	// Hook removals cannot be applied here because materialize hasn't run yet
	// — the contributions they target are still factory closures. Stash them on
	// the container and let materialize filter the collected slices after each
	// collectInto call.
	c.pendingHookRemovals = append(c.pendingHookRemovals, builder.hookRemovals...)
	c.pendingNavItemRemovals = append(c.pendingNavItemRemovals, builder.navItemRemovals...)
	c.pendingNavItemOverrides = append(c.pendingNavItemOverrides, builder.navItemOverrides...)
	c.pendingSettingsRemovals = append(c.pendingSettingsRemovals, builder.settingsPageRemovals...)
	if len(builder.settingsPageIllustrations) > 0 {
		if c.pendingSettingsIllustrations == nil {
			c.pendingSettingsIllustrations = make(map[string]templ.Component, len(builder.settingsPageIllustrations))
		}
		maps.Copy(c.pendingSettingsIllustrations, builder.settingsPageIllustrations)
	}
	return nil
}

func (c *Container) registerRuntimeSettings() error {
	if len(c.staticRuntimeSettings) > 0 {
		if err := c.runtimeSettingsRegistry.Register(c.staticRuntimeSettings...); err != nil {
			return fmt.Errorf("composition: register runtime settings: %w", err)
		}
	}
	if len(c.runtimeSettingsFactories) > 0 {
		var dynamicDefs []runtimesettings.Definition
		if err := collectInto(c, c.runtimeSettingsFactories, &dynamicDefs); err != nil {
			return err
		}
		if len(dynamicDefs) > 0 {
			if err := c.runtimeSettingsRegistry.Register(dynamicDefs...); err != nil {
				return fmt.Errorf("composition: register runtime settings: %w", err)
			}
		}
	}
	return nil
}

func (c *Container) instantiateAll() error {
	for _, provider := range c.providerOrder {
		if _, err := c.resolveEntry(provider, nil); err != nil {
			return err
		}
	}
	return nil
}

func (c *Container) materialize() error {
	// Open-ended contributions come first: controller, hook and other
	// factories below may read them.
	if err := c.collectContributions(); err != nil {
		return err
	}
	// Help sources are collected before controllers so the Help Center's
	// controller factory sees them in Container.HelpSources.
	if err := collectInto(c, c.helpSourceFactories, &c.helpSources); err != nil {
		return err
	}
	controllerContributions, err := collectControllerContributions(c, c.controllerFactories)
	if err != nil {
		return err
	}
	activeControllerContributions := make([]controllerContribution, 0, len(controllerContributions))
	if len(controllerContributions) > 0 {
		filtered, active, err := resolveControllerDescriptors(controllerContributions)
		if err != nil {
			return err
		}
		c.controllers = filtered
		activeControllerContributions = active
		c.routeAuthRoutes = collectControllerRoutes(active)
	}
	if err := collectNavNodeContributions(c, c.navNodeFactories, &c.navCatalogNodes); err != nil {
		return err
	}
	navNodeContributions := append([]navNodeContribution(nil), c.navCatalogNodes...)
	navNodeContributions = append(navNodeContributions, collectControllerNavNodes(activeControllerContributions)...)
	if err := collectInto(c, c.navItemFactories, &c.navItems); err != nil {
		return err
	}
	navModel, err := buildNavModel(c.routeAuthRoutes, navNodeContributions, true)
	if err != nil {
		return err
	}
	c.navItems = append(c.navItems, navModel.items...)
	c.navItems = applyNavItemOverrides(c.navItems, c.pendingNavItemRemovals, c.pendingNavItemOverrides)
	if err := collectInto(c, c.navProviderFactories, &c.navProviders); err != nil {
		return err
	}
	if err := collectInto(c, c.navWorkspaceFactories, &c.navWorkspaces); err != nil {
		return err
	}
	if err := collectInto(c, c.localeFactories, &c.locales); err != nil {
		return err
	}
	if err := collectInto(c, c.schemaFactories, &c.graphSchemas); err != nil {
		return err
	}
	if err := collectInto(c, c.appletFactories, &c.applets); err != nil {
		return err
	}
	if err := collectInto(c, c.assetFactories, &c.assets); err != nil {
		return err
	}
	if err := collectInto(c, c.hashFSFactories, &c.hashFSAssets); err != nil {
		return err
	}
	if err := collectInto(c, c.quickLinkFactories, &c.quickLinks); err != nil {
		return err
	}
	c.quickLinks = append(c.quickLinks, navModel.quickLinks...)
	if err := collectInto(c, c.spotlightFactories, &c.spotlightProviders); err != nil {
		return err
	}
	if err := collectOneInto(c, c.spotlightAgentFactory, &c.spotlightAgent); err != nil {
		return err
	}
	if err := collectInto(c, c.middlewareFactories, &c.middleware); err != nil {
		return err
	}
	if err := collectInto(c, c.hookFactories, &c.hooks); err != nil {
		return err
	}
	var settingsContributions []types.SettingsSection
	if err := collectInto(c, c.settingsFactories, &settingsContributions); err != nil {
		return err
	}
	sections, err := mergeSettingsSections(settingsContributions, c.pendingSettingsRemovals, c.pendingSettingsIllustrations)
	if err != nil {
		return err
	}
	c.settingsSections = sections
	// Filter hooks by Name against any pending RemoveHook intents. Done
	// after materialization so the removal catches hooks contributed by
	// ContributeHooks and the higher-level Contribute* wrappers
	// (ContributeEventHandler[Func], etc.) alike.
	if len(c.hooks) > 0 && len(c.pendingHookRemovals) > 0 {
		removalSet := stringSet(c.pendingHookRemovals)
		filtered := c.hooks[:0]
		for _, hook := range c.hooks {
			if _, removed := removalSet[hook.Name]; removed {
				continue
			}
			filtered = append(filtered, hook)
		}
		c.hooks = filtered
	}
	return nil
}

// stringSet builds a lookup set from a slice. Returns nil for empty input
// so callers can use it in a `_, ok := set[key]` check without allocating
// when there's nothing to filter.
func stringSet(keys []string) map[string]struct{} {
	if len(keys) == 0 {
		return nil
	}
	set := make(map[string]struct{}, len(keys))
	for _, k := range keys {
		set[k] = struct{}{}
	}
	return set
}

func collectOneInto[T any](container *Container, factory *namedFactory[T], target *T) error {
	if factory == nil {
		return nil
	}
	previousPath := container.resolutionPath
	container.resolutionPath = []string{factory.component, factory.label}
	value, err := factory.factory(container)
	container.resolutionPath = previousPath
	if err != nil {
		return fmt.Errorf("composition: %s contribution for %q: %w", factory.label, factory.component, err)
	}
	*target = value
	return nil
}

func collectInto[T any](container *Container, factories []namedFactory[[]T], target *[]T) error {
	for _, entry := range factories {
		previousPath := container.resolutionPath
		container.resolutionPath = []string{entry.component, entry.label}
		values, err := entry.factory(container)
		container.resolutionPath = previousPath
		if err != nil {
			return fmt.Errorf("composition: %s contribution for %q: %w", entry.label, entry.component, err)
		}
		*target = append(*target, values...)
	}
	return nil
}

func applyNavItemOverrides(
	items []types.NavigationItem,
	removals []string,
	overrides []types.NavigationItem,
) []types.NavigationItem {
	if len(items) == 0 || (len(removals) == 0 && len(overrides) == 0) {
		return items
	}

	removed := make(map[string]struct{}, len(removals))
	for _, key := range removals {
		if key != "" {
			removed[key] = struct{}{}
		}
	}
	replacements := make(map[string]types.NavigationItem, len(overrides))
	for _, item := range overrides {
		if item.Key != "" {
			replacements[item.Key] = item
		}
	}

	out := make([]types.NavigationItem, 0, len(items))
	for _, item := range items {
		if _, ok := removed[item.Key]; ok && item.Key != "" {
			continue
		}
		if replacement, ok := replacements[item.Key]; ok && item.Key != "" {
			// Apply removals/overrides recursively into the replacement's
			// subtree too, so a removal nested inside a replacement is honored
			// rather than the replacement being appended verbatim.
			replacement.Children = applyNavItemOverrides(replacement.Children, removals, overrides)
			out = append(out, replacement)
			continue
		}
		item.Children = applyNavItemOverrides(item.Children, removals, overrides)
		out = append(out, item)
	}
	return out
}

func collectControllerContributions(container *Container, factories []namedFactory[[]application.Controller]) ([]controllerContribution, error) {
	contributions := make([]controllerContribution, 0)
	for _, entry := range factories {
		previousPath := container.resolutionPath
		container.resolutionPath = []string{entry.component, entry.label}
		values, err := entry.factory(container)
		container.resolutionPath = previousPath
		if err != nil {
			return nil, fmt.Errorf("composition: %s contribution for %q: %w", entry.label, entry.component, err)
		}
		for _, controller := range values {
			contributions = append(contributions, controllerContribution{
				component:  entry.component,
				controller: controller,
			})
		}
	}
	return contributions, nil
}

func collectNavNodeContributions(container *Container, factories []namedFactory[[]application.NavNode], target *[]navNodeContribution) error {
	for _, entry := range factories {
		previousPath := container.resolutionPath
		container.resolutionPath = []string{entry.component, entry.label}
		values, err := entry.factory(container)
		container.resolutionPath = previousPath
		if err != nil {
			return fmt.Errorf("composition: %s contribution for %q: %w", entry.label, entry.component, err)
		}
		for _, node := range values {
			*target = append(*target, navNodeContribution{
				component: entry.component,
				node:      node,
			})
		}
	}
	return nil
}

func resolveControllerDescriptors(contributions []controllerContribution) ([]application.Controller, []controllerContribution, error) {
	active := make([]controllerContribution, 0, len(contributions))
	owners := make(map[string]string, len(contributions))

	for _, contribution := range contributions {
		if contribution.controller == nil {
			continue
		}
		descriptor := contribution.controller.Descriptor()
		if strings.TrimSpace(descriptor.ID) == "" {
			return nil, nil, fmt.Errorf("composition: controller contributed by %q has empty descriptor ID", contribution.component)
		}

		for _, replacedID := range descriptor.Replaces {
			replacedID = strings.TrimSpace(replacedID)
			if replacedID == "" {
				continue
			}
			found := false
			filtered := active[:0]
			for _, existing := range active {
				if existing.controller.Descriptor().ID == replacedID {
					delete(owners, replacedID)
					found = true
					continue
				}
				filtered = append(filtered, existing)
			}
			active = filtered
			if !found {
				return nil, nil, fmt.Errorf(
					"composition: controller %q contributed by %q replaces missing controller %q",
					descriptor.ID,
					contribution.component,
					replacedID,
				)
			}
		}

		if existing, exists := owners[descriptor.ID]; exists {
			return nil, nil, fmt.Errorf(
				"composition: duplicate controller ID %q contributed by %q and %q; declare Descriptor().Replaces to override a controller",
				descriptor.ID,
				existing,
				contribution.component,
			)
		}
		owners[descriptor.ID] = contribution.component
		active = append(active, contribution)
	}

	if err := validateControllerRoutes(active); err != nil {
		return nil, nil, err
	}

	sort.SliceStable(active, func(i, j int) bool {
		return active[i].controller.Descriptor().Order < active[j].controller.Descriptor().Order
	})

	controllers := make([]application.Controller, 0, len(active))
	for _, contribution := range active {
		controllers = append(controllers, contribution.controller)
	}
	return controllers, active, nil
}

func collectControllerRoutes(contributions []controllerContribution) []controllerRoute {
	routes := make([]controllerRoute, 0)
	for _, contribution := range contributions {
		descriptor := contribution.controller.Descriptor()
		for _, route := range descriptor.Routes {
			route = normalizeRoute(route)
			if route.Path == "" {
				continue
			}
			routes = append(routes, controllerRoute{
				component: contribution.component,
				id:        descriptor.ID,
				route:     route,
			})
		}
	}
	return routes
}

func collectControllerNavNodes(contributions []controllerContribution) []navNodeContribution {
	nodes := make([]navNodeContribution, 0)
	for _, contribution := range contributions {
		descriptor := contribution.controller.Descriptor()
		for _, node := range descriptor.Nav {
			nodes = append(nodes, navNodeContribution{
				component: contribution.component,
				node:      node,
			})
		}
	}
	return nodes
}

func validateControllerRoutes(contributions []controllerContribution) error {
	routes := make([]controllerRoute, 0)
	for _, contribution := range contributions {
		descriptor := contribution.controller.Descriptor()
		for _, route := range descriptor.Routes {
			route = normalizeRoute(route)
			if route.Path == "" {
				continue
			}
			for _, existing := range routes {
				if existing.id == descriptor.ID {
					continue
				}
				if route.AllowCollision || existing.route.AllowCollision {
					continue
				}
				if routesConflict(existing.route, route) {
					return fmt.Errorf(
						"composition: controller route collision between %q from %q and %q from %q on %s %s",
						existing.id,
						existing.component,
						descriptor.ID,
						contribution.component,
						routeMethodLabel(route),
						route.Path,
					)
				}
			}
			routes = append(routes, controllerRoute{
				component: contribution.component,
				id:        descriptor.ID,
				route:     route,
			})
		}
	}
	return nil
}

func normalizeRoute(route application.RouteSpec) application.RouteSpec {
	route.Method = strings.ToUpper(strings.TrimSpace(route.Method))
	route.Host = strings.ToLower(strings.TrimSpace(route.Host))
	route.Path = application.NormalizeRoutePath(route.Path)
	return route
}

func routesConflict(a, b application.RouteSpec) bool {
	return methodsOverlap(a.Method, b.Method) &&
		hostsOverlap(a.Host, b.Host) &&
		pathsOverlap(a, b)
}

func methodsOverlap(a, b string) bool {
	return a == "" || b == "" || a == b
}

func hostsOverlap(a, b string) bool {
	return a == "" || b == "" || a == b
}

func pathsOverlap(a, b application.RouteSpec) bool {
	switch {
	case a.Prefix && b.Prefix:
		return strings.HasPrefix(a.Path, b.Path) || strings.HasPrefix(b.Path, a.Path)
	case a.Prefix:
		return strings.HasPrefix(b.Path, a.Path)
	case b.Prefix:
		return strings.HasPrefix(a.Path, b.Path)
	default:
		return a.Path == b.Path
	}
}

func routeMethodLabel(route application.RouteSpec) string {
	if route.Method == "" {
		return "*"
	}
	return route.Method
}

func componentActive(descriptor Descriptor, active []Capability) bool {
	if len(active) == 0 || len(descriptor.Capabilities) == 0 {
		return true
	}
	for _, candidate := range descriptor.Capabilities {
		if slices.Contains(active, candidate) {
			return true
		}
	}
	return false
}

func normalizeDescriptor(component Component) Descriptor {
	descriptor := component.Descriptor()
	descriptor.Name = strings.TrimSpace(descriptor.Name)
	if descriptor.Name == "" {
		descriptor.Name = shortTypeName(typeOfComponent(component))
	}
	descriptor.Capabilities = normalizeCapabilities(descriptor.Capabilities)
	descriptor.Requires = normalizeStrings(descriptor.Requires)
	descriptor.RequiresSurfaces = normalizeStrings(descriptor.RequiresSurfaces)
	return descriptor
}

func normalizeStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(values))
	normalized := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		normalized = append(normalized, value)
	}
	return normalized
}

func typeOfComponent(component Component) reflect.Type {
	return reflect.TypeOf(component)
}

func formatPath(path []string) string {
	return strings.Join(path, " -> ")
}
