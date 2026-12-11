package billing

import (
	"context"
	"embed"
	"testing"

	"github.com/google/uuid"
	billingdom "github.com/iota-uz/iota-sdk/modules/billing/domain/aggregates/billing"
	"github.com/iota-uz/iota-sdk/modules/core/notifications"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/headers"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/paymentsconfig"
	"github.com/iota-uz/iota-sdk/pkg/eventbus"
	"github.com/sirupsen/logrus"

	"github.com/iota-uz/iota-sdk/modules/billing/ports"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v82"
)

type noopStripeHook struct{}

func (noopStripeHook) HandleStripeEvent(context.Context, stripe.Event) error {
	return nil
}

var _ ports.StripeEventHook = noopStripeHook{}

func TestNewComponent_WithStripeEventHooks(t *testing.T) {
	t.Parallel()

	hook := noopStripeHook{}
	billingComponent := NewComponent(WithStripeEventHooks(hook))

	typed, ok := billingComponent.(*component)
	require.True(t, ok)
	require.Len(t, typed.stripeHooks, 1)
}

// stubCore stands in for the core component and provides PAYMENTS_* settings, as a deployment does.
type stubCore struct{}

func (stubCore) Descriptor() composition.Descriptor { return composition.Descriptor{Name: "core"} }

func (stubCore) LocaleFS() []*embed.FS { return nil }

func (stubCore) Build(builder *composition.Builder) error {
	composition.Provide[*paymentsconfig.Config](builder, &paymentsconfig.Config{
		Payme: paymentsconfig.PaymeConfig{MerchantID: "env-merchant", SecretKey: "env-key"},
	})
	composition.Provide[eventbus.EventBus](builder, eventbus.NewEventPublisher(logrus.New()))
	composition.Provide[*headers.Config](builder, &headers.Config{})
	composition.Provide[*logrus.Logger](builder, logrus.New())
	composition.Provide[*notifications.Catalog](builder, notifications.NewCatalog())
	return nil
}

func credentialsSourceOf(t *testing.T, opts ...ComponentOption) billingdom.CredentialsSource {
	t.Helper()
	engine := composition.NewEngine()
	require.NoError(t, engine.Register(stubCore{}, NewComponent(opts...)))
	container, err := engine.Compile(composition.NewBuildContext(nil, nil))
	require.NoError(t, err)
	source, err := composition.Resolve[billingdom.CredentialsSource](container)
	require.NoError(t, err)
	return source
}

// With PAYMENTS_* set and no source registered, no company is given the environment's account.
func TestComponent_DefaultSourceServesNoCompany(t *testing.T) {
	t.Parallel()
	source := credentialsSourceOf(t)
	for _, company := range []uuid.UUID{uuid.New(), uuid.New()} {
		_, err := source.Current(context.Background(), company, billingdom.Payme)
		require.ErrorIs(t, err, billingdom.ErrCredentialsNotConfigured)
	}
}

// The single PAYMENTS_* account is served only when the application opts into it.
func TestComponent_WithEnvCredentialsServesTheEnvironmentAccount(t *testing.T) {
	t.Parallel()
	source := credentialsSourceOf(t, WithEnvCredentials())
	creds, err := source.Current(context.Background(), uuid.New(), billingdom.Payme)
	require.NoError(t, err)
	require.Equal(t, "env-merchant", creds.Payme.MerchantID)
}
