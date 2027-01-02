package server

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"path"

	csrf "filippo.io/csrf/gorilla"
	"github.com/gorilla/mux"
	"github.com/iota-uz/iota-sdk/internal/assets"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/controllers"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/templates/layouts"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/bootstrap"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/appconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/csp"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/headers"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/ratelimitconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/uploadsconfig"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	"github.com/sirupsen/logrus"
	"github.com/ulule/limiter/v3"
)

type Option func(*options)

type options struct {
	restrictedBrowserSessions RestrictedBrowserSessionGuard
	logger                    *logrus.Logger
	before                    []mux.MiddlewareFunc
	after                     []mux.MiddlewareFunc
	notFoundHandler           http.Handler
	methodNotAllowedHandler   http.Handler
	corsOrigins               []string
	rateLimit                 *RateLimitOptions
	securityHeaders           *middleware.CSPOptions
	securityHeadersOff        bool
	csrf                      []middleware.CSRFOption
	csrfOff                   bool
}

type RateLimitOptions struct {
	Enabled   bool
	GlobalRPS int
	Storage   string
	RedisURL  string
}

// RestrictedBrowserSessionGuard enforces browser-session policy before routing.
type RestrictedBrowserSessionGuard interface {
	Middleware(http.Handler) http.Handler
}

// WithRestrictedBrowserSessions enforces the policies before the SDK router.
func WithRestrictedBrowserSessions(sessions RestrictedBrowserSessionGuard) Option {
	return func(o *options) {
		o.restrictedBrowserSessions = sessions
	}
}

func WithBeforeMiddleware(middlewareFns ...mux.MiddlewareFunc) Option {
	return func(o *options) {
		o.before = append(o.before, middlewareFns...)
	}
}

func WithAfterMiddleware(middlewareFns ...mux.MiddlewareFunc) Option {
	return func(o *options) {
		o.after = append(o.after, middlewareFns...)
	}
}

func WithNotFoundHandler(handler http.Handler) Option {
	return func(o *options) {
		o.notFoundHandler = handler
	}
}

func WithMethodNotAllowedHandler(handler http.Handler) Option {
	return func(o *options) {
		o.methodNotAllowedHandler = handler
	}
}

func WithCORS(origins ...string) Option {
	return func(o *options) {
		o.corsOrigins = append([]string(nil), origins...)
	}
}

func WithRateLimit(cfg RateLimitOptions) Option {
	return func(o *options) {
		rateLimitCfg := cfg
		o.rateLimit = &rateLimitCfg
	}
}

// WithSecurityHeaders sets the options of the default security headers
// middleware (middleware.CSP). An empty Mode keeps the configured
// HTTP_CSP_MODE, nil SkipPrefixes keep the public uploads prefix (pass an
// empty non-nil slice to skip nothing) and a nil Logger uses the runtime
// logger.
func WithSecurityHeaders(opts middleware.CSPOptions) Option {
	return func(o *options) {
		securityOpts := opts
		o.securityHeaders = &securityOpts
		o.securityHeadersOff = false
	}
}

// WithoutSecurityHeaders removes the default security headers middleware, for
// applications that mount middleware.CSP themselves or set these headers at a
// proxy.
func WithoutSecurityHeaders() Option {
	return func(o *options) {
		o.securityHeaders = nil
		o.securityHeadersOff = true
	}
}

// WithCSRF adds options to the default cross-origin protection, such as
// middleware.CSRFExemptPrefixes or middleware.CSRFErrorHandler. An interface on
// another origin goes into HTTP_ALLOWEDORIGINS; middleware.CSRFTrustedOrigins
// here replaces the configured origins.
func WithCSRF(opts ...middleware.CSRFOption) Option {
	return func(o *options) {
		o.csrf = append(o.csrf, opts...)
		o.csrfOff = false
	}
}

// WithoutCSRF removes the default cross-origin protection, for applications
// that mount middleware.CSRF themselves.
func WithoutCSRF() Option {
	return func(o *options) {
		o.csrf = nil
		o.csrfOff = true
	}
}

func New(rt *bootstrap.Runtime, opts ...Option) (*HTTPServer, error) {
	if rt == nil || rt.App == nil {
		return nil, fmt.Errorf("bootstrap runtime with application is required")
	}
	if rt.Container() == nil {
		return nil, fmt.Errorf("bootstrap runtime with composition container is required")
	}

	headersCfg, err := composition.Resolve[*headers.Config](rt.Container())
	if err != nil {
		return nil, fmt.Errorf("server.New: resolve headers config: %w", err)
	}

	cfg := options{
		logger:                  rt.Logger,
		notFoundHandler:         controllers.NotFound(),
		methodNotAllowedHandler: controllers.MethodNotAllowed(),
		corsOrigins:             []string{"http://localhost:3000"},
	}
	if rlCfg, resolveErr := composition.Resolve[*ratelimitconfig.Config](rt.Container()); resolveErr == nil && rlCfg != nil {
		cfg.rateLimit = &RateLimitOptions{
			Enabled:   rlCfg.IsEnabled(),
			GlobalRPS: rlCfg.GlobalRPS,
			Storage:   rlCfg.Storage,
			RedisURL:  rlCfg.RedisURL,
		}
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	stack := make([]mux.MiddlewareFunc, 0, len(cfg.before)+len(cfg.after)+12)
	stack = append(stack, cfg.before...)
	if !cfg.securityHeadersOff {
		defaults, err := defaultSecurityHeaders(rt.Container())
		if err != nil {
			return nil, fmt.Errorf("server.New: %w", err)
		}
		securityOpts := mergeSecurityHeaders(defaults, cfg.securityHeaders)
		if securityOpts.Logger == nil {
			securityOpts.Logger = cfg.logger
		}
		stack = append(stack, middleware.CSP(securityOpts))
	}
	stack = append(stack,
		middleware.WithLogger(cfg.logger, middleware.DefaultLoggerOptions(), headersCfg),
		middleware.HTMXCacheControl(),
		middleware.TracedMiddleware("database"),
		middleware.Provide(constants.AppKey, rt.App),
		middleware.Provide(constants.ContainerKey, rt.Container()),
		middleware.Provide(constants.HeadKey, layouts.DefaultHead()),
		middleware.Provide(constants.LogoKey, assets.DefaultLogo()),
		middleware.Provide(constants.PoolKey, rt.Pool),
		middleware.ProvideLocalizer(rt.App.Bundle(), rt.App.GetSupportedLanguages(), middleware.LocaleOptions{DefaultLanguage: application.DefaultLanguageOf(rt.App)}),
		middleware.ProvideLocation(application.LocationOf(rt.App)),
		middleware.TracedMiddleware("cors"),
		middleware.Cors(cfg.corsOrigins...),
	)
	if !cfg.csrfOff {
		protect, err := defaultCSRF(rt.Container(), cfg)
		if err != nil {
			return nil, fmt.Errorf("server.New: %w", err)
		}
		stack = append(stack, protect)
	}

	var preRouterRateLimit mux.MiddlewareFunc
	if cfg.rateLimit != nil && cfg.rateLimit.Enabled {
		var store limiter.Store
		switch cfg.rateLimit.Storage {
		case "redis":
			redisStore, err := middleware.NewRedisStore(cfg.rateLimit.RedisURL)
			if err != nil {
				return nil, fmt.Errorf("create redis rate limit store: %w", err)
			} else {
				store = redisStore
			}
		default:
			store = middleware.NewMemoryStore()
		}
		rateConfig := middleware.RateLimitConfig{
			RequestsPerPeriod: cfg.rateLimit.GlobalRPS,
			Store:             store,
		}
		traceRateLimit := middleware.TracedMiddleware("rateLimit")
		if cfg.restrictedBrowserSessions == nil {
			stack = append(stack, traceRateLimit, middleware.RateLimit(rateConfig))
		} else {
			rateConfig.KeyFunc = func(r *http.Request) string {
				if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
					return host
				}
				return r.RemoteAddr
			}
			rateLimit := middleware.RateLimit(rateConfig)
			preRouterRateLimit = func(next http.Handler) http.Handler {
				return traceRateLimit(rateLimit(next))
			}
		}
	}

	stack = append(stack,
		middleware.TracedMiddleware("requestParams"),
		middleware.RequestParams(headersCfg),
	)
	stack = append(stack, cfg.after...)
	rt.Container().AppendMiddleware(stack...)

	srv := NewHTTPServer(
		rt.App,
		cfg.notFoundHandler,
		cfg.methodNotAllowedHandler,
	)
	srv.Logger = cfg.logger
	if cfg.restrictedBrowserSessions != nil {
		providePool := middleware.Provide(constants.PoolKey, rt.Pool)
		srv.preRouter = func(next http.Handler) http.Handler {
			guarded := providePool(cfg.restrictedBrowserSessions.Middleware(next))
			if preRouterRateLimit != nil {
				return preRouterRateLimit(guarded)
			}
			return guarded
		}
	}
	srv.runDefaults = append(srv.runDefaults, WithRuntime(rt))
	if httpCfg, resolveErr := composition.Resolve[*httpconfig.Config](rt.Container()); resolveErr == nil && httpCfg != nil {
		srv.Timeouts = Timeouts{
			ReadHeader: httpCfg.Timeouts.ReadHeader,
			Read:       httpCfg.Timeouts.Read,
			Write:      httpCfg.Timeouts.Write,
			Idle:       httpCfg.Timeouts.Idle,
		}
		srv.runDefaults = append(srv.runDefaults,
			WithShutdownTimeout(httpCfg.Shutdown.Timeout),
			WithDrainDelay(httpCfg.Shutdown.DrainDelay),
		)
	}
	return srv, nil
}

// defaultCSRF refuses a state-changing request that carries a cookie and comes
// from an origin other than the server's own, HTTP_ALLOWEDORIGINS and the CORS
// origins. Refusals are logged: a misconfigured origin shows up there.
func defaultCSRF(container *composition.Container, o options) (mux.MiddlewareFunc, error) {
	httpCfg, err := composition.Resolve[*httpconfig.Config](container)
	if err != nil {
		return nil, fmt.Errorf("resolve http config: %w", err)
	}
	appCfg, err := composition.Resolve[*appconfig.Config](container)
	if err != nil {
		return nil, fmt.Errorf("resolve app config: %w", err)
	}
	trusted := append(middleware.ConfiguredOrigins(httpCfg, appCfg), o.corsOrigins...)
	csrfOpts := append([]middleware.CSRFOption{
		middleware.CSRFOnlyWithCookies(),
		middleware.CSRFTrustedOrigins(trusted...),
		middleware.CSRFErrorHandler(refuseCrossOrigin(o.logger)),
	}, o.csrf...)
	return middleware.CSRF(nil, csrfOpts...), nil
}

func refuseCrossOrigin(logger *logrus.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		logger.WithFields(logrus.Fields{
			"method": r.Method,
			"path":   r.URL.Path,
			"origin": r.Header.Get("Origin"),
			"host":   r.Host,
		}).Warn("cross-origin request refused: add its origin to HTTP_ALLOWEDORIGINS if it is yours")
		http.Error(w, http.StatusText(http.StatusForbidden)+" - "+csrf.FailureReason(r).Error(), http.StatusForbidden)
	})
}

// defaultSecurityHeaders resolves the optional csp and uploads configs for
// securityHeaderDefaults.
func defaultSecurityHeaders(container *composition.Container) (middleware.CSPOptions, error) {
	var cspCfg *csp.Config
	if composition.Has[*csp.Config](container) {
		resolved, err := composition.Resolve[*csp.Config](container)
		if err != nil {
			return middleware.CSPOptions{}, fmt.Errorf("resolve csp config: %w", err)
		}
		cspCfg = resolved
	}
	var uploadsCfg *uploadsconfig.Config
	if composition.Has[*uploadsconfig.Config](container) {
		resolved, err := composition.Resolve[*uploadsconfig.Config](container)
		if err != nil {
			return middleware.CSPOptions{}, fmt.Errorf("resolve uploads config: %w", err)
		}
		uploadsCfg = resolved
	}
	return securityHeaderDefaults(cspCfg, uploadsCfg), nil
}

// securityHeaderDefaults takes the mode from cspCfg (report-only when nil)
// and exempts the public uploads prefix, whose raw files must not carry the
// page policy.
func securityHeaderDefaults(cspCfg *csp.Config, uploadsCfg *uploadsconfig.Config) middleware.CSPOptions {
	opts := middleware.CSPOptions{Mode: middleware.CSPModeReportOnly}
	if cspCfg != nil {
		opts.Mode = cspCfg.Mode
	}
	root := ""
	if uploadsCfg != nil {
		root = uploadsCfg.Path
	}
	if root == "" {
		root = "static"
	}
	opts.SkipPrefixes = []string{path.Join("/", root) + "/"}
	return opts
}

func mergeSecurityHeaders(defaults middleware.CSPOptions, override *middleware.CSPOptions) middleware.CSPOptions {
	if override == nil {
		return defaults
	}
	merged := *override
	if merged.Mode == "" {
		merged.Mode = defaults.Mode
	}
	if merged.SkipPrefixes == nil {
		merged.SkipPrefixes = defaults.SkipPrefixes
	}
	return merged
}

// Shutdown gracefully stops a server started with Start: readiness paths
// report 503, the listener closes and in-flight requests finish until ctx
// expires. It does not run stop hooks; Run does that.
func (s *HTTPServer) Shutdown(ctx context.Context) error {
	srv := s.currentHTTPServer()
	if srv == nil {
		return nil
	}
	s.draining.Store(true)
	return srv.Shutdown(ctx)
}

func (s *HTTPServer) Handler() http.Handler {
	return s.handler()
}
