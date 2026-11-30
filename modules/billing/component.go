// Package billing provides this package.
package billing

import (
	"embed"

	"github.com/iota-uz/iota-sdk/modules/core/notifications"

	billingdom "github.com/iota-uz/iota-sdk/modules/billing/domain/aggregates/billing"
	"github.com/iota-uz/iota-sdk/modules/billing/infrastructure/credentials"
	"github.com/iota-uz/iota-sdk/modules/billing/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/billing/infrastructure/providers"
	"github.com/iota-uz/iota-sdk/modules/billing/ports"
	"github.com/iota-uz/iota-sdk/modules/billing/presentation/controllers"
	"github.com/iota-uz/iota-sdk/modules/billing/services"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/headers"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/paymentsconfig"
	"github.com/iota-uz/iota-sdk/pkg/eventbus"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	"github.com/sirupsen/logrus"
)

type ComponentOption func(*component)

// WithEnvCredentials serves the one merchant account of PAYMENTS_* to every company: the single-account
// mode of an application that has no per-company credentials. Without it, and without an application's
// own billing.CredentialsSource, no company has Payme, Click or Octo credentials
// (billing.ErrCredentialsNotConfigured): the environment's account is never substituted on its own.
func WithEnvCredentials() ComponentOption {
	return func(c *component) {
		c.envCredentials = true
	}
}

func WithStripeEventHooks(hooks ...ports.StripeEventHook) ComponentOption {
	return func(c *component) {
		for _, hook := range hooks {
			if hook == nil {
				continue
			}
			c.stripeHooks = append(c.stripeHooks, hook)
		}
	}
}

//go:embed presentation/locales/*.json
var LocaleFiles embed.FS

func NewComponent(opts ...ComponentOption) composition.Component {
	component := &component{}
	for _, opt := range opts {
		if opt != nil {
			opt(component)
		}
	}
	return component
}

type component struct {
	stripeHooks    []ports.StripeEventHook
	envCredentials bool
}

func (c *component) Descriptor() composition.Descriptor {
	return composition.Descriptor{
		Name:     "billing",
		Requires: []string{"core"},
	}
}

func (c *component) LocaleFS() []*embed.FS {
	return []*embed.FS{&LocaleFiles}
}

func (c *component) Build(builder *composition.Builder) error {
	notifications.ContributeDefinitions(builder, eventNotifications()...)
	composition.ProvideFuncAs[billingdom.Repository](builder, persistence.NewBillingRepository)
	// No company has merchant credentials unless the application says where they are: its own
	// billing.CredentialsSource (credentials.NewSecretsSource over OpenBao, say), which replaces this
	// default, or WithEnvCredentials for the single PAYMENTS_* account.
	if c.envCredentials {
		composition.ProvideDefault[billingdom.CredentialsSource](builder, func(c *composition.Container) (billingdom.CredentialsSource, error) {
			cfg, err := composition.Resolve[*paymentsconfig.Config](c)
			if err != nil && !composition.IsNotProvided(err) {
				return nil, err
			}
			return credentials.NewEnvSource(cfg), nil
		})
	} else {
		composition.ProvideDefault[billingdom.CredentialsSource](builder, func(*composition.Container) (billingdom.CredentialsSource, error) {
			return credentials.None(), nil
		})
	}
	composition.ProvideFunc(builder, newBillingService)

	if builder.Context().HasCapability(composition.CapabilityAPI) {
		stripeHooks := append([]ports.StripeEventHook{}, c.stripeHooks...)
		composition.ContributeControllersFunc(builder, func(
			billingSvc *services.BillingService,
			paymentsCfg *paymentsconfig.Config,
			httpCfg *headers.Config,
		) []application.Controller {
			return newBillingControllers(billingSvc, paymentsCfg, httpCfg, stripeHooks)
		})
	}

	return nil
}

// newBillingService is the wide-dependency constructor that the reflection
// injector can wire directly. Configuration is injected through the
// composition container so callers can substitute a test/override config
// without touching process-global state.
func newBillingService(
	repo billingdom.Repository,
	bus eventbus.EventBus,
	paymentsCfg *paymentsconfig.Config,
	httpCfg *headers.Config,
	logger *logrus.Logger,
	source billingdom.CredentialsSource,
) *services.BillingService {
	resolver := billingdom.NewCredentialsResolver(source)
	logTransport := newOctoLogTransport(logger, httpCfg)
	clickProvider := providers.NewClickProvider(providers.ClickConfig{
		URL:         paymentsCfg.Click.URL,
		Credentials: resolver,
	})
	paymeProvider := providers.NewPaymeProvider(providers.PaymeConfig{
		URL:         paymentsCfg.Payme.URL,
		Credentials: resolver,
	})
	octoProvider := providers.NewOctoProvider(providers.OctoConfig{
		NotifyURL:   paymentsCfg.Octo.NotifyURL,
		Credentials: resolver,
	}, logTransport)
	stripeProvider := providers.NewStripeProvider(providers.StripeConfig{
		SecretKey: paymentsCfg.Stripe.SecretKey,
	})
	return services.NewBillingService(
		repo,
		[]billingdom.Provider{clickProvider, paymeProvider, octoProvider, stripeProvider},
		bus,
		services.WithCredentials(resolver),
	)
}

func newBillingControllers(
	billingSvc *services.BillingService,
	paymentsCfg *paymentsconfig.Config,
	httpCfg *headers.Config,
	stripeHooks []ports.StripeEventHook,
) []application.Controller {
	basePath := "/billing"
	logTransport := newOctoLogTransport(logrus.StandardLogger(), httpCfg)
	return []application.Controller{
		controllers.NewClickController(billingSvc, paymentsCfg.Click, basePath+"/click"),
		controllers.NewPaymeController(billingSvc, paymentsCfg.Payme, basePath+"/payme"),
		controllers.NewOctoController(billingSvc, paymentsCfg.Octo, basePath+"/octo", logTransport),
		controllers.NewStripeController(billingSvc, paymentsCfg.Stripe, basePath+"/stripe", stripeHooks...),
	}
}

// newOctoLogTransport logs Octo calls without their request bodies: those carry the company's octo_secret.
func newOctoLogTransport(logger *logrus.Logger, httpCfg *headers.Config) *middleware.LogTransport {
	return middleware.NewLogTransport(logger, httpCfg, false, true, "octo")
}
