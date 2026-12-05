package automations

import (
	"context"
	"log/slog"
	"net/url"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	corePerms "github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/pkg/automation/backtest"
	"github.com/iota-uz/iota-sdk/pkg/automation/builtin/flow"
	"github.com/iota-uz/iota-sdk/pkg/automation/builtin/notify"
	"github.com/iota-uz/iota-sdk/pkg/automation/catalog"
	"github.com/iota-uz/iota-sdk/pkg/automation/connectors"
	"github.com/iota-uz/iota-sdk/pkg/automation/connectors/email"
	"github.com/iota-uz/iota-sdk/pkg/automation/engine"
	"github.com/iota-uz/iota-sdk/pkg/automation/engine/ownernotice"
	"github.com/iota-uz/iota-sdk/pkg/automation/graph"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/data"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/events"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/host"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/native"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/wiring"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/workflow"
)

// WithEngineConfig adjusts the configuration of the automation engine the module builds: limits,
// retention, a subject loader, a task bridge for human nodes, links. DB, Workflows, Users, Catalog and
// Credentials are set by the module before the function runs.
func WithEngineConfig(tune func(*engine.Config)) Option {
	return func(c *component) {
		if tune != nil {
			c.engineTune = append(c.engineTune, tune)
		}
	}
}

// WithSubjectLink gives the page of a subject entity's record (its key → a path or an absolute URL): the
// run view's «Open <subject>» and a run context's subject.url. core.user links to /users/<id> unless
// replaced.
func WithSubjectLink(entity string, resolve engine.SubjectURLResolver) Option {
	return func(c *component) {
		if entity == "" || resolve == nil {
			return
		}
		if c.subjectLinks == nil {
			c.subjectLinks = map[string]engine.SubjectURLResolver{}
		}
		c.subjectLinks[entity] = resolve
	}
}

// newLinks is the link registry of runs and subjects under origin (an empty origin keeps links relative).
func (c *component) newLinks(origin string) (*engine.LinkRegistry, error) {
	// The run pages are the ones pageURLs links to (the same origin and path).
	pages := c.pages(origin)
	links := engine.NewLinks(pages.origin, pages.path+"/%s/runs/%s")
	resolvers := map[string]engine.SubjectURLResolver{
		"core.user": func(_ context.Context, _ uuid.UUID, key string) (string, error) {
			return "/users/" + url.PathEscape(key), nil
		},
	}
	for entity, r := range c.subjectLinks {
		resolvers[entity] = r
	}
	for entity, r := range resolvers {
		if err := links.Register(entity, r); err != nil {
			return nil, err
		}
	}
	return links, nil
}

// WithoutEngine leaves the automation engine out: no runs execute in this process and the automations
// pages are not mounted (the integrations page still is).
func WithoutEngine() Option {
	return func(c *component) { c.noEngine = true }
}

// WithoutBackground keeps the engine's maintenance loop and the inbound poller from running in this
// process (another process runs them).
func WithoutBackground() Option {
	return func(c *component) { c.noBackground = true }
}

// unavailableStarter is the RunStarter of a composition whose module has the engine on but no extension
// core provides what it runs on (the workflow engine, the subject loader, the database): a start from a
// step is the node's runs_unavailable failure, never a failure of the application.
type unavailableStarter struct{}

func (unavailableStarter) StartFromStep(context.Context, pgx.Tx, engine.StepContext, engine.StepStart) (engine.RunRef, error) {
	return engine.RunRef{}, &engine.StepError{Code: flow.CodeUnavailable,
		Message: "the automation engine does not run in this composition: no workflow engine, subject loader or database"}
}

// WithHistorySources are the modules' sources of history a backtest's dataset may import from (records
// of a module as events, #1389).
func WithHistorySources(sources ...backtest.HistorySource) Option {
	return func(c *component) { c.historySources = append(c.historySources, sources...) }
}

// backtestHolder is the composition's backtest service; svc is nil when there is no engine.
type backtestHolder struct{ svc *backtest.Svc }

// Backtests is the composition's backtest service (datasets, history imports and backtests of #1389)
// for the application's own wiring (the MCP tools of mcpops.WithBacktests); nil when the composition
// runs no automation engine.
func Backtests(container *composition.Container) (backtest.Service, error) {
	if !composition.Has[*backtestHolder](container) {
		return nil, nil //nolint:nilnil // no engine: no backtests
	}
	h, err := composition.Resolve[*backtestHolder](container)
	if err != nil || h.svc == nil {
		return nil, err
	}
	return h.svc, nil
}

// backtests is the composition's backtest service, nil without an engine.
func (c *component) backtests(container *composition.Container) (*backtest.Svc, error) {
	if c.noEngine || !composition.Has[*backtestHolder](container) {
		return nil, nil //nolint:nilnil // no engine: no backtests
	}
	h, err := composition.Resolve[*backtestHolder](container)
	if err != nil {
		return nil, err
	}
	return h.svc, nil
}

// engineHolder is the composition's engine; rt is nil when the composition cannot run one (the module's
// engine is turned off, or no extension core provides the workflow engine and the subject loader).
type engineHolder struct {
	rt *engine.Runtime
	// behaviors are the behaviors the engine runs graphs with (Config.Behaviors after the tuning).
	behaviors *graph.Behaviors
	// links are the engine's links (Config.Links after the tuning).
	links engine.Links
}

// SubjectRunsOf is what the module that owns a record does with the automation runs about it: which
// runs are still live, and cancelling them when the record goes away (engine.SubjectRuns). ok is false
// when the composition runs no automation engine.
func SubjectRunsOf(container *composition.Container) (engine.SubjectRuns, bool, error) {
	if !composition.Has[*engineHolder](container) {
		return nil, false, nil
	}
	h, err := composition.Resolve[*engineHolder](container)
	if err != nil {
		return nil, false, err
	}
	if h.rt == nil {
		return nil, false, nil
	}
	return h.rt.SubjectRuns(), true, nil
}

// Engine is the automation engine of a composed application for another module that acts for a person:
// it creates, reads and validates graphs and reads their runs with an engine.Actor the module resolves
// from that person's trusted session (their user, the human origin, their current rights), so every
// check of the service applies to the person.
type Engine struct {
	Service   engine.Service
	Authoring engine.Authoring
}

// EngineOf is the automation engine of a composed application (Engine). ok is false when the composition
// runs no automation engine.
func EngineOf(container *composition.Container) (Engine, bool, error) {
	if !composition.Has[*engineHolder](container) {
		return Engine{}, false, nil
	}
	h, err := composition.Resolve[*engineHolder](container)
	if err != nil {
		return Engine{}, false, err
	}
	if h.rt == nil {
		return Engine{}, false, nil
	}
	return Engine{Service: h.rt.Service(), Authoring: h.rt.Authoring()}, true, nil
}

// runtime is the composition's engine, nil when it cannot run one.
func (c *component) runtime(container *composition.Container) (*engine.Runtime, error) {
	if c.noEngine || !composition.Has[*engineHolder](container) {
		return nil, nil //nolint:nilnil // no engine is an outcome: the pages are not mounted
	}
	h, err := composition.Resolve[*engineHolder](container)
	if err != nil {
		return nil, err
	}
	return h.rt, nil
}

// defaultEngineConfig is the engine's configuration before the application's tuning: it records what
// calls spend (the SMS nodes' units, for one) in automation.connector_usage, matches the triggers of
// the SDK's connectors (the email connector's subject_contains), and knows the connectors' descriptors,
// so only the secret fields of a connection are masked in a call's output and errors (a server URL or an
// auth kind a tool echoes stays as the node checked it).
func defaultEngineConfig(db *pgxpool.Pool, wf *workflow.Engine, users host.SubjectLoader, reg catalog.Registry, creds connectors.CredentialSource, dir connectors.Directory) engine.Config {
	return engine.Config{
		DB: db, Workflows: wf, Users: users, Catalog: reg, Credentials: creds, Connectors: dir, Logger: slog.Default(),
		Usage: connectors.NewUsageRecorder(db), MatchHooks: email.MatchHooks(),
		// Graphs of notifications are the administrators' of notifications as well (#1351).
		Scopes: []engine.AuthorScope{notify.NotificationScope(corePerms.NotificationRulesManage.Name(), corePerms.NotificationRulesRead.Name())},
	}
}

// buildEngine provides the engine over the extension core's workflow engine and registers what it
// contributes to the core: the native contracts automation.run and automation.call, the outbox
// consumer, the schedules, and the maintenance loop and inbound poller as hooks.
func (c *component) buildEngine(b *composition.Builder) {
	if c.noEngine {
		return
	}
	composition.Provide[*engineHolder](b, func(container *composition.Container) (*engineHolder, error) {
		if !composition.Has[*workflow.Engine](container) || !composition.Has[host.SubjectLoader](container) || !composition.Has[*pgxpool.Pool](container) {
			return &engineHolder{}, nil
		}
		db, err := composition.Resolve[*pgxpool.Pool](container)
		if err != nil {
			return nil, err
		}
		wf, err := composition.Resolve[*workflow.Engine](container)
		if err != nil {
			return nil, err
		}
		users, err := composition.Resolve[host.SubjectLoader](container)
		if err != nil {
			return nil, err
		}
		reg, err := composition.Resolve[catalog.Registry](container)
		if err != nil {
			return nil, err
		}
		// The store's usage index is the engine's: the credentials are resolved when a call first opens one.
		cfg := containerEngineConfig(container, db, wf, users, reg)
		// Enabling a graph of a pending notification rule migration completes the migration; enabling a trigger
		// that delivers an event the tenant's cutover has not handed over hands it over (#1351).
		cfg.OnEnable = func(ctx context.Context, tx pgx.Tx, a engine.Actor, id uuid.UUID, version int) (*int64, error) {
			svc, err := c.notificationGraphs(container)
			if err != nil || svc == nil {
				return nil, err
			}
			return svc.EnableHook(ctx, tx, a, id, version)
		}
		cfg.OnDelete = func(ctx context.Context, tx pgx.Tx, a engine.Actor, id uuid.UUID) error {
			svc, err := c.notificationGraphs(container)
			if err != nil || svc == nil {
				return err
			}
			return svc.DeleteHook(ctx, tx, a, id)
		}
		cfg.BeforeRoute = func(ctx context.Context, tx pgx.Tx, ev events.Envelope) error {
			svc, err := c.notificationGraphs(container)
			if err != nil || svc == nil {
				return err
			}
			return svc.RouteHook(ctx, tx, ev)
		}
		if c.links != nil {
			cfg.Links = c.links
		}
		for _, tune := range c.engineTune {
			tune(&cfg)
		}
		// Human nodes open tasks of the workflow engine unless the application gave its own bridge.
		if cfg.Tasks == nil {
			cfg.Tasks = engine.NewHumanBridge(cfg.Limits.WaitMax)
		}
		rt, err := engine.NewRuntime(cfg)
		if err != nil {
			return nil, err
		}
		return &engineHolder{rt: rt, behaviors: cfg.Behaviors, links: cfg.Links}, nil
	})
	// start_automation and run_automation start the runs of other graphs through the engine (builtins.go).
	composition.Provide[engine.RunStarter](b, func(container *composition.Container) (engine.RunStarter, error) {
		rt, err := c.runtime(container)
		if err != nil {
			return nil, err
		}
		if rt == nil {
			return unavailableStarter{}, nil
		}
		return rt, nil
	})
	composition.Provide[*backtestHolder](b, func(container *composition.Container) (*backtestHolder, error) {
		rt, err := c.runtime(container)
		if err != nil || rt == nil {
			return &backtestHolder{}, err
		}
		db, err := composition.Resolve[*pgxpool.Pool](container)
		if err != nil {
			return nil, err
		}
		users, err := composition.Resolve[host.SubjectLoader](container)
		if err != nil {
			return nil, err
		}
		store, err := composition.Resolve[connectors.ConnectionStore](container)
		if err != nil {
			return nil, err
		}
		dir, err := composition.Resolve[connectors.Directory](container)
		if err != nil {
			return nil, err
		}
		svc, err := backtest.New(backtest.Config{
			DB: db, Automations: rt.Service(), Authoring: rt.Authoring(), Catalog: rt.Catalog(), Users: users, Subjects: rt.Subjects(),
			Connections: store, Connectors: dir, Sources: c.historySources, Logger: slog.Default(),
		})
		if err != nil {
			return nil, err
		}
		return &backtestHolder{svc: svc}, nil
	})
	wiring.ContributeNativeWorkflows(b, func(container *composition.Container) (map[string]workflow.NativeContract, error) {
		rt, err := c.runtime(container)
		if err != nil || rt == nil {
			return nil, err
		}
		return rt.Natives(), nil
	})
	wiring.ContributeConsumers(b, func(container *composition.Container) ([]events.Consumer, error) {
		rt, err := c.runtime(container)
		if err != nil || rt == nil {
			return nil, err
		}
		return []events.Consumer{rt.Consumer()}, nil
	})
	wiring.ContributeSchedules(b, func(container *composition.Container) (events.ScheduleSource, error) {
		rt, err := c.runtime(container)
		if err != nil || rt == nil {
			return nil, err
		}
		return rt.Schedules(), nil
	})
	// The owner of a graph hears of its failed runs.
	ownernotice.Contribute(b)

	bc := b.Context()
	if c.noBackground || (!bc.HasCapability(composition.CapabilityAPI) && !bc.HasCapability(composition.CapabilityWorker)) {
		return
	}
	composition.ContributeHooks(b, func(container *composition.Container) ([]composition.Hook, error) {
		rt, err := c.runtime(container)
		if err != nil || rt == nil {
			return nil, err
		}
		store, err := composition.Resolve[connectors.ConnectionStore](container)
		if err != nil {
			return nil, err
		}
		dir, err := composition.Resolve[connectors.Directory](container)
		if err != nil {
			return nil, err
		}
		poller := rt.NewPoller(engine.PollerConfig{Connections: store, Connectors: dir})
		bt, err := c.backtests(container)
		if err != nil {
			return nil, err
		}
		return []composition.Hook{{Name: "automations.engine", Start: func(ctx context.Context) (composition.StopFn, error) {
			ctx, cancel := context.WithCancel(composition.LifecycleContext(ctx))
			done := make(chan struct{}, 3)
			go func() { rt.Serve(ctx); done <- struct{}{} }()
			go func() { poller.Serve(ctx); done <- struct{}{} }()
			// The backtest worker: imports of history and backtests run in the background (#1389).
			go func() {
				if bt != nil {
					bt.Serve(ctx)
				}
				done <- struct{}{}
			}()
			return func(context.Context) error {
				cancel()
				<-done
				<-done
				<-done
				return nil
			}, nil
		}}}, nil
	})
}

// registerEngineCatalog registers what every graph of the engine may use: the engine's own events
// (schedule, manual start, run finished), the application's native events, and the built-in and flow
// node types, whose wait node waits for any of those events. A native event whose payload the catalog
// cannot express is left out with a warning instead of failing the application.
func registerEngineCatalog(reg catalog.Registry, natives *native.Set, logger *slog.Logger) error {
	if err := reg.RegisterTriggers(engine.Triggers()); err != nil {
		return err
	}
	waitEvents := []string{engine.EventRunFinished}
	if natives != nil {
		defs := natives.Events()
		sort.Slice(defs, func(i, j int) bool { return defs[i].ID() < defs[j].ID() })
		for _, def := range defs {
			if err := reg.RegisterTriggers(catalog.FromNativeEvents(oneEvent{set: natives, def: def})); err != nil {
				logger.Warn("automations: a native event is left out of the automation catalog", "event", def.ID(), "error", err)
				continue
			}
			waitEvents = append(waitEvents, def.ID())
		}
	}
	for _, spec := range append(graph.BuiltinNodes(nil, waitEvents), graph.FlowNodes(nil)...) {
		if err := reg.RegisterNode(builtinNode{spec: spec}); err != nil {
			return err
		}
	}
	return nil
}

// oneEvent is one native event of a set (with the set's entities, for the event's read permission).
type oneEvent struct {
	set *native.Set
	def native.EventDefinition
}

func (o oneEvent) Events() []native.EventDefinition { return []native.EventDefinition{o.def} }

func (o oneEvent) Entities() []data.NativeEntity { return o.set.Entities() }

// builtinNode is a built-in node type of package graph.
type builtinNode struct{ spec graph.NodeSpec }

func (n builtinNode) Spec() graph.NodeSpec            { return n.spec }
func (builtinNode) Requires() []catalog.ConnectorKind { return nil }

// containerEngineConfig is the default configuration of the engine the module builds in a container: the
// connection store and the connector directory are resolved when the engine first needs them.
func containerEngineConfig(container *composition.Container, db *pgxpool.Pool, wf *workflow.Engine, users host.SubjectLoader, reg catalog.Registry) engine.Config {
	return defaultEngineConfig(db, wf, users, reg, lazyCredentials{container: container}, lazyDirectory{container: container})
}

// lazyDirectory resolves the connector directory when the engine first asks it (the directory is built
// after the engine). A directory that does not resolve knows no connector: every credential value is
// masked then.
type lazyDirectory struct{ container *composition.Container }

func (l lazyDirectory) Register(c connectors.Connector) error {
	dir, err := composition.Resolve[connectors.Directory](l.container)
	if err != nil {
		return err
	}
	return dir.Register(c)
}

func (l lazyDirectory) List() []connectors.Connector {
	dir, err := composition.Resolve[connectors.Directory](l.container)
	if err != nil {
		return nil
	}
	return dir.List()
}

func (l lazyDirectory) Get(kind catalog.ConnectorKind) (connectors.Connector, bool) {
	dir, err := composition.Resolve[connectors.Directory](l.container)
	if err != nil {
		return nil, false
	}
	return dir.Get(kind)
}

// lazyCredentials resolves the connection store when a call first opens a connection.
type lazyCredentials struct{ container *composition.Container }

func (l lazyCredentials) Open(ctx context.Context, tenantID uuid.UUID, ref string) (catalog.ConnectionInfo, connectors.Credentials, error) {
	src, err := composition.Resolve[connectors.CredentialSource](l.container)
	if err != nil {
		return catalog.ConnectionInfo{}, nil, err
	}
	return src.Open(ctx, tenantID, ref)
}
