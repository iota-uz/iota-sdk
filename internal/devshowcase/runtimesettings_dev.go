//go:build dev

// Package devshowcase holds the components only the SDK's development server (cmd/server built with
// -tags dev) carries: data that shows a screen working locally and in the E2E suite.
package devshowcase

import (
	"embed"
	"errors"
	"time"

	"github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/iota-uz/iota-sdk/pkg/runtimesettings"
)

//go:embed locales/*.json
var showcaseLocales embed.FS

// Components are the showcase components: runtime settings of every type that show /settings/runtime
// with data. A production build has none.
func Components() []composition.Component {
	return []composition.Component{runtimeSettingsShowcase{}}
}

type runtimeSettingsShowcase struct{}

func (runtimeSettingsShowcase) Descriptor() composition.Descriptor {
	return composition.Descriptor{Name: "showcase.runtime_settings", Requires: []string{"core"}}
}

func (runtimeSettingsShowcase) LocaleFS() []*embed.FS { return []*embed.FS{&showcaseLocales} }

func (runtimeSettingsShowcase) Build(b *composition.Builder) error {
	billing := runtimesettings.Group{Key: "showcase-billing", LabelKey: "Showcase.RuntimeSettings.Groups.Billing", Order: 10}
	registry := runtimesettings.Group{Key: "showcase-registry", LabelKey: "Showcase.RuntimeSettings.Groups.Registry", Order: 20}
	notifications := runtimesettings.Group{Key: "showcase-notifications", LabelKey: "Showcase.RuntimeSettings.Groups.Notifications", Order: 30}
	read, write := permissions.RuntimeSettingsRead, permissions.RuntimeSettingsUpdate
	composition.AddRuntimeSettings(b,
		runtimesettings.Definition{
			Key: "showcase.billing.min_payment", Group: billing, Order: 10, Type: runtimesettings.TypeInt64, Unit: "UZS", Default: int64(1000),
			LabelKey: "Showcase.RuntimeSettings.MinPayment.Label", DescriptionKey: "Showcase.RuntimeSettings.MinPayment.Text",
			Validate: func(v any) error {
				if n, _ := v.(int64); n < 0 || n > 10_000_000 {
					return errors.New("minimum payment must be between 0 and 10000000 UZS")
				}
				return nil
			},
			ReadPermission: read, WritePermission: write,
		},
		runtimesettings.Definition{
			Key: "showcase.billing.commission_rate", Group: billing, Order: 20, Type: runtimesettings.TypeFloat64, Unit: "%", Default: 2.5,
			LabelKey: "Showcase.RuntimeSettings.CommissionRate.Label", DescriptionKey: "Showcase.RuntimeSettings.CommissionRate.Text",
			Validate: func(v any) error {
				if f, _ := v.(float64); f < 0 || f > 100 {
					return errors.New("commission rate must be between 0 and 100")
				}
				return nil
			},
			ReadPermission: read, WritePermission: write,
		},
		runtimesettings.Definition{
			Key: "showcase.billing.payment_provider", Group: billing, Order: 30, Type: runtimesettings.TypeEnum, Default: "payme",
			LabelKey: "Showcase.RuntimeSettings.PaymentProvider.Label", DescriptionKey: "Showcase.RuntimeSettings.PaymentProvider.Text",
			Options: []runtimesettings.EnumOption{
				{Value: "payme", LabelKey: "Showcase.RuntimeSettings.PaymentProvider.Payme"},
				{Value: "click", LabelKey: "Showcase.RuntimeSettings.PaymentProvider.Click"},
				{Value: "uzum", LabelKey: "Showcase.RuntimeSettings.PaymentProvider.Uzum"},
			},
			RequireReason: true, ReadPermission: read, WritePermission: write,
		},
		runtimesettings.Definition{
			Key: "showcase.registry.sync_enabled", Group: registry, Order: 10, Type: runtimesettings.TypeBool, Default: true,
			LabelKey: "Showcase.RuntimeSettings.SyncEnabled.Label", DescriptionKey: "Showcase.RuntimeSettings.SyncEnabled.Text",
			RequireReason: true, ReadPermission: read, WritePermission: write,
		},
		runtimesettings.Definition{
			Key: "showcase.registry.request_timeout", Group: registry, Order: 20, Type: runtimesettings.TypeDuration, Default: 30 * time.Second,
			LabelKey: "Showcase.RuntimeSettings.RequestTimeout.Label", DescriptionKey: "Showcase.RuntimeSettings.RequestTimeout.Text",
			Validate: func(v any) error {
				if d, _ := v.(time.Duration); d <= 0 {
					return errors.New("timeout must be positive")
				}
				return nil
			},
			ReadPermission: read, WritePermission: write,
		},
		// No WritePermission: readable, never writable through the UI.
		runtimesettings.Definition{
			Key: "showcase.registry.partner_code", Group: registry, Order: 30, Type: runtimesettings.TypeString, Default: "EAI",
			LabelKey: "Showcase.RuntimeSettings.PartnerCode.Label", DescriptionKey: "Showcase.RuntimeSettings.PartnerCode.Text",
			ReadPermission: read,
		},
		runtimesettings.Definition{
			Key: "showcase.notifications.retry_backoff", Group: notifications, Order: 10, Type: runtimesettings.TypeDuration, Default: 5 * time.Minute,
			LabelKey: "Showcase.RuntimeSettings.RetryBackoff.Label", DescriptionKey: "Showcase.RuntimeSettings.RetryBackoff.Text",
			ReadPermission: read, WritePermission: write,
		},
		runtimesettings.Definition{
			Key: "showcase.notifications.digest_subject", Group: notifications, Order: 20, Type: runtimesettings.TypeString, Default: "Daily summary",
			LabelKey: "Showcase.RuntimeSettings.DigestSubject.Label", DescriptionKey: "Showcase.RuntimeSettings.DigestSubject.Text",
			ReadPermission: read, WritePermission: write,
		},
	)
	return nil
}
