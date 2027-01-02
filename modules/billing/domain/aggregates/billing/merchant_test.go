package billing_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/billing/domain/aggregates/billing"
	"github.com/iota-uz/iota-sdk/modules/billing/domain/aggregates/details"
)

// versionedSource keeps versions of one connection per company; a nil entry is a pruned version.
type versionedSource struct {
	versions map[uuid.UUID][]*billing.MerchantCredentials
	err      error
	reads    int
}

func (s *versionedSource) put(tenantID uuid.UUID, merchantID, key string) {
	if s.versions == nil {
		s.versions = map[uuid.UUID][]*billing.MerchantCredentials{}
	}
	c := &billing.MerchantCredentials{
		TenantID: tenantID,
		Gateway:  billing.Payme,
		Payme:    &billing.PaymeCredentials{MerchantID: merchantID, SecretKey: key},
	}
	c.Binding = billing.MerchantBinding{ConnectionID: "payme", Version: len(s.versions[tenantID]) + 1, Account: merchantID}
	s.versions[tenantID] = append(s.versions[tenantID], c)
}

func (s *versionedSource) Current(ctx context.Context, tenantID uuid.UUID, gateway billing.Gateway) (billing.MerchantCredentials, error) {
	return s.Version(ctx, tenantID, gateway, "payme", 0)
}

func (s *versionedSource) Version(_ context.Context, tenantID uuid.UUID, _ billing.Gateway, connectionID string, version int) (billing.MerchantCredentials, error) {
	s.reads++
	if s.err != nil {
		return billing.MerchantCredentials{}, s.err
	}
	versions := s.versions[tenantID]
	if connectionID != "payme" || len(versions) == 0 {
		return billing.MerchantCredentials{}, billing.ErrCredentialsNotConfigured
	}
	if version == 0 {
		version = len(versions)
	}
	if version > len(versions) || versions[version-1] == nil {
		return billing.MerchantCredentials{}, billing.ErrCredentialsNotConfigured
	}
	return *versions[version-1], nil
}

func paymePayment(tenantID uuid.UUID, binding billing.MerchantBinding, opts ...details.PaymeOption) billing.Transaction {
	return billing.New(100, billing.UZS, billing.Payme, details.NewPaymeDetails("tx", opts...),
		billing.WithID(uuid.New()), billing.WithTenantID(tenantID), billing.WithMerchant(binding))
}

func TestCredentialsResolver_Rules(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	company := uuid.New()

	src := &versionedSource{}
	src.put(company, "m1", "k1") // v1
	r := billing.NewCredentialsResolver(src)

	creds, err := r.ForNew(ctx, company, billing.Payme)
	require.NoError(t, err)
	bound := creds.Binding
	assert.Equal(t, billing.MerchantBinding{ConnectionID: "payme", Version: 1, Account: "m1"}, bound)
	tx := paymePayment(company, bound)

	src.put(company, "m1", "k2") // v2: key rotated on the same account
	creds, err = r.ForTransaction(ctx, tx)
	require.NoError(t, err)
	assert.Equal(t, "k2", creds.Payme.SecretKey, "same account: the latest key")

	src.put(company, "m2", "k3") // v3: moved to another account
	creds, err = r.ForTransaction(ctx, tx)
	require.NoError(t, err)
	assert.Equal(t, "m1", creds.Payme.MerchantID, "the payment stays with its account")
	assert.Equal(t, "k2", creds.Payme.SecretKey, "the newest key of that account")

	creds, err = r.ForNew(ctx, company, billing.Payme)
	require.NoError(t, err)
	assert.Equal(t, "m2", creds.Payme.MerchantID, "a new payment opens on the new account")

	src.versions[company][1] = nil // v2 pruned
	creds, err = r.ForTransaction(ctx, tx)
	require.NoError(t, err)
	assert.Equal(t, "k1", creds.Payme.SecretKey, "a pruned version is skipped down to the bound one")

	src.versions[company][0] = nil // v1 pruned too
	_, err = r.ForTransaction(ctx, tx)
	require.ErrorIs(t, err, billing.ErrMerchantMismatch, "never served by the new account")
}

func TestCredentialsResolver_LegacyTransactionWithoutBinding(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	company := uuid.New()
	src := &versionedSource{}
	src.put(company, "m1", "k1")
	r := billing.NewCredentialsResolver(src)

	legacy := paymePayment(company, billing.MerchantBinding{}, details.PaymeWithMerchantID("m1"))
	creds, err := r.ForTransaction(ctx, legacy)
	require.NoError(t, err)
	assert.Equal(t, "k1", creds.Payme.SecretKey)

	src.put(company, "m2", "k2")
	_, err = r.ForTransaction(ctx, legacy)
	require.ErrorIs(t, err, billing.ErrMerchantMismatch, "an unbound payment of an account the company left is not served")

	_, err = r.ForTransaction(ctx, paymePayment(company, billing.MerchantBinding{}))
	require.ErrorIs(t, err, billing.ErrMerchantMismatch, "a payment naming no account is not served")
}

func TestCredentialsResolver_RefusesWhatTheSourceMustNotAnswer(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	company, other := uuid.New(), uuid.New()

	src := &versionedSource{}
	src.put(other, "m-other", "k-other")
	src.versions[company] = src.versions[other] // a source answering another company's connection
	_, err := billing.NewCredentialsResolver(src).ForNew(ctx, company, billing.Payme)
	require.ErrorIs(t, err, billing.ErrCredentialsInvalid)

	outage := &versionedSource{err: fmt.Errorf("%w: store down", billing.ErrCredentialsUnavailable)}
	_, err = billing.NewCredentialsResolver(outage).ForTransaction(ctx, paymePayment(company, billing.MerchantBinding{ConnectionID: "payme", Version: 1, Account: "m1"}))
	require.ErrorIs(t, err, billing.ErrCredentialsUnavailable, "an outage is reported, not answered with other credentials")

	_, err = billing.NewCredentialsResolver(nil).ForNew(ctx, company, billing.Payme)
	require.ErrorIs(t, err, billing.ErrCredentialsNotConfigured)
}

func TestMerchantCredentials_NeverPrintSecrets(t *testing.T) {
	t.Parallel()
	c := billing.MerchantCredentials{
		TenantID: uuid.New(),
		Gateway:  billing.Click,
		Binding:  billing.MerchantBinding{ConnectionID: "c", Version: 1, Account: "1"},
		Click:    &billing.ClickCredentials{ServiceID: 1, MerchantID: 2, SecretKey: "TOP-SECRET"},
	}
	for _, s := range []string{fmt.Sprint(c), fmt.Sprintf("%+v", c), fmt.Sprintf("%#v", c), fmt.Sprint(*c.Click), fmt.Sprintf("%#v", *c.Click)} {
		assert.NotContains(t, s, "TOP-SECRET")
	}
	c.Click.SecretKey = ""
	err := c.Validate()
	require.ErrorIs(t, err, billing.ErrCredentialsInvalid)
	assert.NotErrorIs(t, err, billing.ErrCredentialsUnavailable)
}

func TestMerchantCredentials_ValidateRefusesForeignPayloadsAndMissingOctoHash(t *testing.T) {
	t.Parallel()
	click := billing.MerchantCredentials{
		Gateway: billing.Click,
		Binding: billing.MerchantBinding{ConnectionID: "c", Version: 1, Account: "m"},
		Click:   &billing.ClickCredentials{ServiceID: 1, MerchantID: 2, SecretKey: "k"},
		Payme:   &billing.PaymeCredentials{MerchantID: "m", SecretKey: "k"},
	}
	require.ErrorIs(t, click.Validate(), billing.ErrCredentialsInvalid)

	octo := billing.MerchantCredentials{
		Gateway: billing.Octo,
		Binding: billing.MerchantBinding{ConnectionID: "o", Version: 1, Account: "7"},
		Octo:    &billing.OctoCredentials{ShopID: 7, Secret: "s"},
	}
	require.ErrorIs(t, octo.Validate(), billing.ErrCredentialsInvalid, "a shop that cannot verify notifications is incomplete")
	octo.Octo.SecretHash = "h"
	require.NoError(t, octo.Validate())
}

func TestMerchantCredentials_ValidateRefusesAnEmptyConnection(t *testing.T) {
	t.Parallel()
	c := billing.MerchantCredentials{
		Gateway: billing.Payme,
		Binding: billing.MerchantBinding{Version: 1, Account: "m"},
		Payme:   &billing.PaymeCredentials{MerchantID: "m", SecretKey: "k"},
	}
	require.ErrorIs(t, c.Validate(), billing.ErrCredentialsInvalid)
	c.Binding.ConnectionID = "payme"
	require.NoError(t, c.Validate())
}
