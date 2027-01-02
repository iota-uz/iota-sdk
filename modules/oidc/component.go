// Package oidc provides this package.
package oidc

import (
	"context"
	"embed"
	"time"

	coreuser "github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	coreservices "github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/modules/oidc/domain/entities/authrequest"
	"github.com/iota-uz/iota-sdk/modules/oidc/domain/entities/client"
	"github.com/iota-uz/iota-sdk/modules/oidc/domain/entities/token"
	oidcinfra "github.com/iota-uz/iota-sdk/modules/oidc/infrastructure/oidc"
	"github.com/iota-uz/iota-sdk/modules/oidc/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/oidc/presentation/controllers"
	"github.com/iota-uz/iota-sdk/modules/oidc/services"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/cookies"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/oidcconfig"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sirupsen/logrus"
)

//go:embed presentation/locales/*.toml
var LocaleFiles embed.FS

type ModuleOptions struct{}

func NewComponent(opts *ModuleOptions) composition.Component {
	if opts == nil {
		opts = &ModuleOptions{}
	}
	return &component{options: opts}
}

type component struct {
	options *ModuleOptions
}

func (c *component) Descriptor() composition.Descriptor {
	return composition.Descriptor{
		Name:     "oidc",
		Requires: []string{"core"},
	}
}

func (c *component) LocaleFS() []*embed.FS {
	return []*embed.FS{&LocaleFiles}
}

func (c *component) Build(builder *composition.Builder) error {
	// Implicit enablement: OIDC is on iff OIDC_ISSUERURL and OIDC_CRYPTOKEY
	// are both supplied. The gate helper emits a CapabilityProbe so
	// /system/info reflects state and logs a single structured line when
	// disabled, matching every other optional module.
	if composition.SkipIfDisabled[oidcconfig.Config](builder) {
		return nil
	}

	composition.ProvideFunc(builder, persistence.NewClientRepository)
	composition.ProvideFunc(builder, persistence.NewAuthRequestRepository)
	composition.ProvideFunc(builder, persistence.NewTokenRepository)
	composition.ProvideFunc(builder, persistence.NewAccessTokenRepository)
	composition.ProvideFunc(builder, services.NewOIDCService)
	composition.ProvideFunc(builder, newOIDCStorage)
	composition.ProvideFunc(builder, newTokenRevocationHandler)
	composition.ContributeEventHandlerFunc(builder, func(h *services.TokenRevocationHandler) any {
		return h.OnPasswordUpdated
	})

	if builder.Context().HasCapability(composition.CapabilityAPI) {
		pool := builder.Context().DB()
		composition.ContributeHooks(builder, func(container *composition.Container) ([]composition.Hook, error) {
			cfg, err := composition.Resolve[*oidcconfig.Config](container)
			if err != nil {
				return nil, err
			}
			cryptoKey := cfg.CryptoKey
			storage, err := composition.Resolve[*oidcinfra.Storage](container)
			if err != nil {
				return nil, err
			}
			return []composition.Hook{{
				Name: "oidc-bootstrap-keys",
				Start: func(ctx context.Context) (composition.StopFn, error) {
					const op serrors.Op = "oidc.bootstrap.Start"
					if pool == nil {
						return nil, serrors.New(serrors.Invalid, "database pool is nil").WithOp(op)
					}
					startCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
					defer cancel()
					if err := oidcinfra.BootstrapKeys(startCtx, pool, cryptoKey); err != nil {
						return nil, serrors.Wrap(op, err)
					}
					if err := storage.CheckAccessTokenStore(composables.WithPool(startCtx, pool)); err != nil {
						return nil, serrors.Wrap(op, err)
					}
					return func(context.Context) error { return nil }, nil
				},
			}}, nil
		})

		composition.ContributeControllersFunc(builder, func(
			cfg *oidcconfig.Config,
			httpCfg *httpconfig.Config,
			cookiesCfg *cookies.Config,
			storage *oidcinfra.Storage,
			oidcService *services.OIDCService,
			sessionService *coreservices.SessionService,
			browserSessions *coreservices.BrowserSessionService,
		) []application.Controller {
			return []application.Controller{
				controllers.NewOIDCController(storage, cfg, oidcService, sessionService, browserSessions, httpCfg),
			}
		})
	}

	return nil
}

// newOIDCStorage adapts the OIDC storage constructor (which mixes typed deps
// with config fields) into a function shape ProvideFunc can call.
func newOIDCStorage(
	cfg *oidcconfig.Config,
	clientRepo client.Repository,
	authRequestRepo authrequest.Repository,
	tokenRepo token.Repository,
	accessTokenRepo token.AccessTokenRepository,
	userRepo coreuser.Repository,
	pool *pgxpool.Pool,
) *oidcinfra.Storage {
	storage := oidcinfra.NewStorage(
		clientRepo,
		authRequestRepo,
		tokenRepo,
		userRepo,
		pool,
		cfg.CryptoKey,
		cfg.IssuerURL,
		cfg.AccessTokenLifetime,
		cfg.RefreshTokenLifetime,
	)
	storage.SetAccessTokenRepository(accessTokenRepo)
	return storage
}

func newTokenRevocationHandler(
	pool *pgxpool.Pool,
	tokenRepo token.Repository,
	accessTokenRepo token.AccessTokenRepository,
	logger *logrus.Logger,
) *services.TokenRevocationHandler {
	return services.NewTokenRevocationHandler(pool, tokenRepo, logger).WithAccessTokens(accessTokenRepo)
}
