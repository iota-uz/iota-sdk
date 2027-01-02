package bootstrap

import (
	"context"
	"crypto/ed25519"
	"embed"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/iota-uz/go-i18n/v2/i18n"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/iota-uz/iota-sdk/pkg/entitlements"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
)

func TestWithSupportedLanguagesCopiesInput(t *testing.T) {
	languages := []string{"en", "ru", "uz", "uz-Cyrl"}
	opts := &options{}

	option := WithSupportedLanguages(languages)
	languages[0] = "changed"
	option(opts)

	require.Equal(t, []string{"en", "ru", "uz", "uz-Cyrl"}, opts.supportedLanguages)
}

func TestWithSignedLicenseRejectsMissingLicenseBeforeResourceSetup(t *testing.T) {
	t.Parallel()

	publicKey, _, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	runtime, cleanup, err := NewRuntime(t.Context(), WithSignedLicense(nil, "vendor", publicKey, uuid.New()))
	require.ErrorContains(t, err, "parse signed license")
	require.Nil(t, runtime)
	require.Nil(t, cleanup)
}

type entitlementTestComponent struct {
	feature composition.FeatureKey
	build   func(*composition.Builder) error
}

func (c entitlementTestComponent) Descriptor() composition.Descriptor {
	return composition.Descriptor{Name: string(c.feature), Feature: c.feature}
}
func (c entitlementTestComponent) LocaleFS() []*embed.FS { return nil }
func (c entitlementTestComponent) Build(b *composition.Builder) error {
	return c.build(b)
}

func TestRuntimeInstallsBuildAndLicenseIntersection(t *testing.T) {
	t.Parallel()

	profile, err := entitlements.NewBuildProfile("starter", map[composition.FeatureKey]bool{
		"claims": true, "edo": true, "reports": false,
	})
	require.NoError(t, err)
	publicKey, privateKey, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	tenant := uuid.New()
	license, err := entitlements.SignLicense(fmt.Appendf(nil,
		`{"customer":"Example","tenant":%q,"edition":"starter","features":["claims","reports"],"issued_at":"2020-01-01T00:00:00Z","key_id":"vendor"}`,
		tenant,
	), privateKey)
	require.NoError(t, err)

	rt, cleanup, err := NewRuntime(t.Context(),
		WithBuildProfile(profile),
		WithSignedLicense(license, "vendor", publicKey, tenant),
		WithLoggerFactory(func(context.Context, any) (*logrus.Logger, func() error, error) { return logrus.New(), nil, nil }),
		WithPoolFactory(func(context.Context, any, *logrus.Logger) (*pgxpool.Pool, func() error, error) {
			return nil, nil, nil
		}),
		WithBundleFactory(func(context.Context, any) (*i18n.Bundle, error) { return &i18n.Bundle{}, nil }),
		WithApplicationFactory(func(context.Context, *Runtime) (application.Application, error) { return nil, nil }), //nolint:nilnil // Composition is sufficient for this test.
	)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, cleanup()) })

	var mounted []composition.FeatureKey
	components := make([]composition.Component, 0, 3)
	for _, key := range profile.Features() {
		components = append(components, entitlementTestComponent{feature: key, build: func(*composition.Builder) error {
			mounted = append(mounted, key)
			return nil
		}})
	}
	require.NoError(t, rt.Install(t.Context(), InstallComponents(nil, components...)))
	require.Equal(t, []composition.FeatureKey{"claims"}, mounted)
}
