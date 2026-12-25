package services_test

import (
	"embed"
	"os"
	"testing"

	"github.com/iota-uz/iota-sdk/modules/billing/domain/aggregates/billing"
	"github.com/iota-uz/iota-sdk/modules/billing/infrastructure/credentials"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/paymentsconfig"

	"github.com/iota-uz/iota-sdk/modules"
	"github.com/iota-uz/iota-sdk/modules/billing/services"
	"github.com/iota-uz/iota-sdk/pkg/itf"
)

func TestMain(m *testing.M) {
	if err := os.Chdir("../../../"); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

// setupTest creates all necessary dependencies for tests
func setupTest(t *testing.T) *itf.TestEnvironment {
	t.Helper()

	return itf.Setup(t, itf.WithComponents(testComponents()...))
}

// testComponents are the SDK's components with one test merchant account per gateway: billing reads no
// credentials from the environment of the test process.
func testComponents() []composition.Component {
	return append(modules.Components(), testCredentialsComponent{})
}

type testCredentialsComponent struct{}

func (testCredentialsComponent) Descriptor() composition.Descriptor {
	return composition.Descriptor{Name: "billing-test-credentials", Requires: []string{"billing"}}
}

func (testCredentialsComponent) LocaleFS() []*embed.FS { return nil }

func (testCredentialsComponent) Build(builder *composition.Builder) error {
	composition.Provide[billing.CredentialsSource](builder, credentials.NewEnvSource(&paymentsconfig.Config{
		Click: paymentsconfig.ClickConfig{ServiceID: 1001, MerchantID: 2001, MerchantUserID: 3001, SecretKey: "click-test-key"},
		Payme: paymentsconfig.PaymeConfig{MerchantID: "payme-test-merchant", SecretKey: "payme-test-key"},
		Octo:  paymentsconfig.OctoConfig{ShopID: 4001, Secret: "octo-test-secret", SecretHash: "octo-test-hash"},
	}))
	return nil
}

// Helper function to get BillingService from TestEnvironment
func getBillingService(env *itf.TestEnvironment) *services.BillingService {
	return itf.GetService[services.BillingService](env)
}
