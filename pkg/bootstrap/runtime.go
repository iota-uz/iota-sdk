package bootstrap

import (
	"context"
	"crypto/ed25519"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/go-i18n/v2/i18n"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/iota-uz/iota-sdk/pkg/config"
	"github.com/iota-uz/iota-sdk/pkg/entitlements"
	"github.com/iota-uz/iota-sdk/pkg/health"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sirupsen/logrus"
)

type Runtime struct {
	Source             config.Source // optional; set via WithSource
	Logger             *logrus.Logger
	Pool               *pgxpool.Pool
	Bundle             *i18n.Bundle
	App                application.Application
	Engine             *composition.Engine
	CapabilityRegistry health.CapabilityRegistry // optional; set via WithCapabilityRegistry

	container    *composition.Container
	entitlements composition.EntitlementPolicy

	lifecycleCtx    context.Context
	lifecycleCancel context.CancelFunc
	cleanups        []func() error
	shutdownOnce    sync.Once
	shutdownErr     error
}

// Context returns the runtime lifecycle context. It lives for the whole
// process and is cancelled when Shutdown begins, before stop hooks run.
// Periodic tasks and long-lived goroutines should derive from it instead of
// context.Background so they stop accepting new work on SIGTERM.
func (rt *Runtime) Context() context.Context {
	if rt == nil || rt.lifecycleCtx == nil {
		return context.Background()
	}
	return rt.lifecycleCtx
}

// Shutdown tears the runtime down in a fixed order:
//
//  1. cancels the lifecycle context (Context) so background loops stop;
//  2. runs composition stop hooks in reverse registration order;
//  3. closes the realtime hub (websocket connections and the Redis bus) and
//     detaches the runtime source from the application;
//  4. runs factory cleanups (database pool, logger/tracing) in reverse order.
//
// Shutdown is idempotent and safe to call from several places (for example
// from server.Run and from the cleanup func returned by NewRuntime): only the
// first call does the work, later calls return its result.
func (rt *Runtime) Shutdown(ctx context.Context) error {
	if rt == nil {
		return nil
	}
	rt.shutdownOnce.Do(func() {
		if rt.lifecycleCancel != nil {
			rt.lifecycleCancel()
		}
		var err error
		if rt.container != nil {
			err = errors.Join(err, rt.Stop(ctx))
		}
		if rt.App != nil {
			if rt.App.Websocket() != nil {
				err = errors.Join(err, rt.App.Websocket().Close())
			}
			if binder, ok := rt.App.(application.RuntimeBinder); ok {
				binder.DetachRuntimeSource()
			}
		}
		rt.shutdownErr = errors.Join(err, runCleanup(rt.cleanups))
	})
	return rt.shutdownErr
}

type Installer interface {
	Install(ctx context.Context, rt *Runtime) error
}

type InstallerFunc func(ctx context.Context, rt *Runtime) error

func (f InstallerFunc) Install(ctx context.Context, rt *Runtime) error {
	return f(ctx, rt)
}

func (rt *Runtime) Install(ctx context.Context, installers ...Installer) error {
	for _, installer := range installers {
		if installer == nil {
			continue
		}
		if err := installer.Install(ctx, rt); err != nil {
			return err
		}
	}
	return nil
}

func (rt *Runtime) Container() *composition.Container {
	if rt == nil {
		return nil
	}
	return rt.container
}

func (rt *Runtime) BuildContext() composition.BuildContext {
	if rt == nil {
		return composition.BuildContext{}
	}
	opts := []any{composition.WithEntitlementPolicy(rt.entitlements)}
	if rt.Source != nil {
		opts = append(opts, rt.Source)
	}
	if rt.Logger != nil {
		opts = append(opts, composition.WithLogger(rt.Logger))
	}
	if rt.CapabilityRegistry != nil {
		opts = append(opts, composition.WithCapabilityRegistry(rt.CapabilityRegistry))
	}
	return composition.NewBuildContext(rt.App, opts...)
}

// SetComposition stores the compiled engine and container on the runtime.
// Engine.Compile has already called AttachRuntimeSource on the application
// as part of materialization — this method only records the handles for
// Runtime.Start/Stop and for installers that need to resolve services.
func (rt *Runtime) SetComposition(engine *composition.Engine, container *composition.Container) error {
	if rt == nil {
		return nil
	}
	rt.Engine = engine
	rt.container = container
	return nil
}

func (rt *Runtime) Start(ctx context.Context) error {
	if rt == nil || rt.container == nil {
		return nil
	}
	return composition.Start(ctx, rt.container)
}

func (rt *Runtime) Stop(ctx context.Context) error {
	if rt == nil || rt.container == nil {
		return nil
	}
	return composition.Stop(ctx, rt.container)
}

type Option func(*options)

type options struct {
	source             config.Source
	capabilityRegistry health.CapabilityRegistry
	buildProfile       *composition.BuildProfile
	verifyLicense      func(time.Time) (*entitlements.VerifiedLicense, error)
	loggerFactory      func(context.Context, any) (*logrus.Logger, func() error, error)
	poolFactory        func(context.Context, any, *logrus.Logger) (*pgxpool.Pool, func() error, error)
	bundleFactory      func(context.Context, any) (*i18n.Bundle, error)
	appFactory         func(context.Context, *Runtime) (application.Application, error)
	supportedLanguages []string
	defaultLanguage    string
	timezone           string
}

// WithBuildProfile supplies the profile compiled into the deployment.
func WithBuildProfile(profile *composition.BuildProfile) Option {
	return func(o *options) {
		o.buildProfile = profile
	}
}

// WithSignedLicense requires a valid license at startup, before opening resources.
// Supply the vendor key and expected deployment tenant from trusted application wiring.
func WithSignedLicense(data []byte, keyID string, publicKey ed25519.PublicKey, tenant uuid.UUID) Option {
	data = slices.Clone(data)
	publicKey = slices.Clone(publicKey)
	return func(o *options) {
		o.verifyLicense = func(now time.Time) (*entitlements.VerifiedLicense, error) {
			return entitlements.VerifyLicense(data, keyID, publicKey, tenant, now)
		}
	}
}

func WithLoggerFactory(factory func(context.Context, any) (*logrus.Logger, func() error, error)) Option {
	return func(o *options) {
		o.loggerFactory = factory
	}
}

func WithPoolFactory(factory func(context.Context, any, *logrus.Logger) (*pgxpool.Pool, func() error, error)) Option {
	return func(o *options) {
		o.poolFactory = factory
	}
}

func WithBundleFactory(factory func(context.Context, any) (*i18n.Bundle, error)) Option {
	return func(o *options) {
		o.bundleFactory = factory
	}
}

func WithApplicationFactory(factory func(context.Context, *Runtime) (application.Application, error)) Option {
	return func(o *options) {
		o.appFactory = factory
	}
}

// WithSupportedLanguages overrides the SDK defaults for applications created by
// IotaSource. The slice is copied so callers may safely reuse their input.
func WithSupportedLanguages(languages []string) Option {
	configured := append([]string(nil), languages...)
	return func(o *options) {
		o.supportedLanguages = append([]string(nil), configured...)
	}
}

// WithDefaultLanguage sets the UI language used when neither the user's saved
// preference nor the Accept-Language header selects an enabled language. It
// must be one of the languages enabled through WithSupportedLanguages (or of
// the SDK defaults when none are set).
func WithDefaultLanguage(code string) Option {
	return func(o *options) {
		o.defaultLanguage = code
	}
}

// WithTimezone sets the application time zone (IANA name, for example
// "Asia/Tashkent") used to render server-side timestamps such as the session
// list. When unset, timestamps keep rendering in the viewer's browser zone.
func WithTimezone(name string) Option {
	return func(o *options) {
		o.timezone = name
	}
}

func NewRuntime(ctx context.Context, opts ...Option) (*Runtime, func() error, error) {
	const op serrors.Op = "bootstrap.NewRuntime"

	cfg := &options{}
	for _, opt := range opts {
		if opt != nil {
			opt(cfg)
		}
	}

	var license *entitlements.VerifiedLicense
	if cfg.verifyLicense != nil {
		verified, err := cfg.verifyLicense(time.Now())
		if err != nil {
			return nil, nil, serrors.Wrap(op, err)
		}
		license = verified
	}
	policy := composition.NewEntitlementPolicy(cfg.buildProfile, license)
	if err := policy.Validate(); err != nil {
		return nil, nil, serrors.Wrap(op, err)
	}
	if cfg.loggerFactory == nil {
		return nil, nil, errors.New("bootstrap runtime requires a logger factory")
	}
	if cfg.poolFactory == nil {
		return nil, nil, errors.New("bootstrap runtime requires a pool factory")
	}
	if cfg.bundleFactory == nil {
		return nil, nil, errors.New("bootstrap runtime requires a bundle factory")
	}
	if cfg.appFactory == nil {
		return nil, nil, errors.New("bootstrap runtime requires an application factory")
	}

	lifecycleCtx, lifecycleCancel := context.WithCancel(context.WithoutCancel(ctx))
	rt := &Runtime{
		Source:             cfg.source,
		CapabilityRegistry: cfg.capabilityRegistry,
		entitlements:       policy,
		lifecycleCtx:       lifecycleCtx,
		lifecycleCancel:    lifecycleCancel,
	}
	fail := func(err error) (*Runtime, func() error, error) {
		lifecycleCancel()
		return nil, nil, errors.Join(err, runCleanup(rt.cleanups))
	}

	logger, loggerCleanup, err := cfg.loggerFactory(ctx, nil)
	if err != nil {
		return fail(serrors.WrapContext(op, err, "build logger"))
	}
	rt.Logger = logger
	if loggerCleanup != nil {
		rt.cleanups = append(rt.cleanups, loggerCleanup)
	}

	pool, poolCleanup, err := cfg.poolFactory(ctx, nil, logger)
	if err != nil {
		return fail(serrors.WrapContext(op, err, "build pool"))
	}
	rt.Pool = pool
	if poolCleanup != nil {
		rt.cleanups = append(rt.cleanups, poolCleanup)
	}

	bundle, err := cfg.bundleFactory(ctx, nil)
	if err != nil {
		return fail(serrors.WrapContext(op, err, "build bundle"))
	}
	rt.Bundle = bundle

	app, err := cfg.appFactory(ctx, rt)
	if err != nil {
		return fail(serrors.WrapContext(op, err, "build application"))
	}
	rt.App = app

	return rt, func() error {
		stopCtx, cancel := context.WithTimeout(context.Background(), DefaultStopTimeout)
		defer cancel()
		return rt.Shutdown(stopCtx)
	}, nil
}

// DefaultStopTimeout bounds runtime teardown when it runs through the cleanup
// func returned by NewRuntime.
const DefaultStopTimeout = 10 * time.Second

func runCleanup(cleanups []func() error) error {
	var err error
	for i := len(cleanups) - 1; i >= 0; i-- {
		err = errors.Join(err, cleanups[i]())
	}
	return err
}
