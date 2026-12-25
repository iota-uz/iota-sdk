package credentials_test

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/billing/domain/aggregates/billing"
	"github.com/iota-uz/iota-sdk/modules/billing/infrastructure/credentials"
	"github.com/iota-uz/iota-sdk/pkg/automation/secrets"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/paymentsconfig"
)

// kv is a KV v2-like reader: versions per path, tenant-isolated like the adapters.
type kv struct {
	mu       sync.Mutex
	versions map[string][]map[string]string
	owner    map[string]uuid.UUID
	err      error
}

func (s *kv) put(tenantID uuid.UUID, path string, data map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.versions == nil {
		s.versions, s.owner = map[string][]map[string]string{}, map[string]uuid.UUID{}
	}
	s.versions[path] = append(s.versions[path], data)
	s.owner[path] = tenantID
}

func (s *kv) Read(_ context.Context, ref secrets.Ref) (secrets.Value, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return secrets.Value{}, s.err
	}
	versions := s.versions[ref.Path]
	if len(versions) == 0 || s.owner[ref.Path] != ref.TenantID {
		return secrets.Value{}, secrets.ErrNotFound
	}
	v := ref.Version
	if v == 0 {
		v = len(versions)
	}
	if v > len(versions) {
		return secrets.Value{}, secrets.ErrNotFound
	}
	return secrets.Value{Data: versions[v-1], Version: v}, nil
}

func TestSecretsSource_ReadsEachCompanysVersionsWhole(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, b := uuid.New(), uuid.New()
	store := &kv{}
	locator := credentials.DefaultLocator("test/")
	pathA := "test/tenants/" + a.String() + "/billing/click"
	pathB := "test/tenants/" + b.String() + "/billing/click"
	store.put(a, pathA, map[string]string{"service_id": "101", "merchant_id": "1", "merchant_user_id": "5", "secret_key": "ka1"})
	store.put(b, pathB, map[string]string{"service_id": "201", "merchant_id": "2", "secret_key": "kb1"})
	store.put(a, pathA, map[string]string{"service_id": "102", "merchant_id": "1", "secret_key": "ka2"})

	src := credentials.NewSecretsSource(store, locator)

	current, err := src.Current(ctx, a, billing.Click)
	require.NoError(t, err)
	assert.Equal(t, billing.MerchantBinding{ConnectionID: "click", Version: 2, Account: "102"}, current.Binding)
	assert.Equal(t, "ka2", current.Click.SecretKey)

	first, err := src.Version(ctx, a, billing.Click, "click", 1)
	require.NoError(t, err)
	assert.Equal(t, billing.MerchantBinding{ConnectionID: "click", Version: 1, Account: "101"}, first.Binding)
	assert.Equal(t, int64(5), first.Click.MerchantUserID)

	other, err := src.Current(ctx, b, billing.Click)
	require.NoError(t, err)
	assert.Equal(t, "kb1", other.Click.SecretKey)

	_, err = src.Current(ctx, uuid.New(), billing.Click)
	require.ErrorIs(t, err, billing.ErrCredentialsNotConfigured, "a company without a connection has none")
	_, err = src.Version(ctx, a, billing.Click, "payme", 1)
	require.ErrorIs(t, err, billing.ErrCredentialsNotConfigured)
	_, err = src.Version(ctx, a, billing.Click, "click", 9)
	require.ErrorIs(t, err, billing.ErrCredentialsNotConfigured)
}

func TestSecretsSource_FailuresAreControlledAndCarryNoValue(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a := uuid.New()
	store := &kv{}
	path := "tenants/" + a.String() + "/billing/payme"
	store.put(a, path, map[string]string{"merchant_id": "m", "secret_key": ""})
	src := credentials.NewSecretsSource(store, credentials.DefaultLocator(""))

	_, err := src.Current(ctx, a, billing.Payme)
	require.ErrorIs(t, err, billing.ErrCredentialsInvalid, "an incomplete version is refused")

	store.put(a, path, map[string]string{"merchant_id": "m", "secret_key": "VALUE-1"})
	store.err = fmt.Errorf("%w: connection refused", secrets.ErrUnavailable)
	_, err = src.Current(ctx, a, billing.Payme)
	require.ErrorIs(t, err, billing.ErrCredentialsUnavailable, "an outage is an error, never another value")
	assert.NotContains(t, err.Error(), "VALUE-1")

	store.err = secrets.ErrForbidden
	_, err = src.Current(ctx, a, billing.Payme)
	require.ErrorIs(t, err, billing.ErrCredentialsUnavailable)

	store.err = nil
	octo := credentials.NewSecretsSource(&kv{versions: map[string][]map[string]string{}, owner: map[string]uuid.UUID{}}, credentials.DefaultLocator(""))
	_, err = octo.Current(ctx, a, billing.Octo)
	require.ErrorIs(t, err, billing.ErrCredentialsNotConfigured)
}

func TestEnvSource_IsOneAccountForEveryCompany(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	src := credentials.NewEnvSource(&paymentsconfig.Config{
		Payme: paymentsconfig.PaymeConfig{MerchantID: "env-merchant", SecretKey: "env-key"},
	})
	c, err := src.Current(ctx, uuid.New(), billing.Payme)
	require.NoError(t, err)
	assert.Equal(t, billing.MerchantBinding{ConnectionID: credentials.EnvConnectionID, Version: 1, Account: "env-merchant"}, c.Binding)

	_, err = src.Current(ctx, uuid.New(), billing.Click)
	require.ErrorIs(t, err, billing.ErrCredentialsNotConfigured)
	_, err = src.Version(ctx, uuid.New(), billing.Payme, "payme", 1)
	require.ErrorIs(t, err, billing.ErrCredentialsNotConfigured, "the environment serves only its own connection")
}

type failingLocator struct{ err error }

func (l failingLocator) Current(context.Context, uuid.UUID, billing.Gateway) (credentials.Connection, error) {
	return credentials.Connection{}, l.err
}

func (l failingLocator) Find(context.Context, uuid.UUID, billing.Gateway, string) (credentials.Connection, error) {
	return credentials.Connection{}, l.err
}

func TestSecretsSource_LocatorOutageIsUnavailable(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	src := credentials.NewSecretsSource(&kv{}, failingLocator{err: context.DeadlineExceeded})
	_, err := src.Current(ctx, uuid.New(), billing.Payme)
	require.ErrorIs(t, err, billing.ErrCredentialsUnavailable)
	_, err = src.Version(ctx, uuid.New(), billing.Payme, "payme", 1)
	require.ErrorIs(t, err, billing.ErrCredentialsUnavailable)

	absent := credentials.NewSecretsSource(&kv{}, failingLocator{err: billing.ErrCredentialsNotConfigured})
	_, err = absent.Current(ctx, uuid.New(), billing.Payme)
	require.ErrorIs(t, err, billing.ErrCredentialsNotConfigured)
	require.NotErrorIs(t, err, billing.ErrCredentialsUnavailable)
}

func TestMemorySource_StoredVersionsCannotBeChangedThroughPointers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	company := uuid.New()
	src := credentials.NewMemorySource()

	payload := &billing.PaymeCredentials{MerchantID: "m1", SecretKey: "k1"}
	got, err := src.Put(company, billing.Payme, "payme", billing.MerchantCredentials{Payme: payload})
	require.NoError(t, err)
	payload.MerchantID, payload.SecretKey = "m2", "k2"
	got.Payme.SecretKey = "changed"
	_, err = src.Put(company, billing.Payme, "payme", billing.MerchantCredentials{Payme: payload})
	require.NoError(t, err)

	first, err := src.Version(ctx, company, billing.Payme, "payme", 1)
	require.NoError(t, err)
	assert.Equal(t, billing.PaymeCredentials{MerchantID: "m1", SecretKey: "k1"}, *first.Payme)
}

type enumeratingLocator struct {
	credentials.ConnectionLocator
	tenants []uuid.UUID
}

func (l enumeratingLocator) Connections(ctx context.Context, gateway billing.Gateway) ([]credentials.TenantConnection, error) {
	out := make([]credentials.TenantConnection, 0, len(l.tenants))
	for _, tenantID := range l.tenants {
		conn, err := l.Current(ctx, tenantID, gateway)
		if err != nil {
			return nil, err
		}
		out = append(out, credentials.TenantConnection{TenantID: tenantID, Connection: conn})
	}
	return out, nil
}

func TestSecretsSource_ListsConnectionsOnlyThroughAnEnumeratingLocator(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, b := uuid.New(), uuid.New()
	store := &kv{}
	store.put(a, "tenants/"+a.String()+"/billing/payme", map[string]string{"merchant_id": "ma", "secret_key": "ka"})

	_, err := credentials.NewSecretsSource(store, credentials.DefaultLocator("")).Connections(ctx, billing.Payme)
	require.ErrorIs(t, err, billing.ErrConnectionsNotListed)

	listed, err := credentials.NewSecretsSource(store, enumeratingLocator{credentials.DefaultLocator(""), []uuid.UUID{a, b}}).
		Connections(ctx, billing.Payme)
	require.NoError(t, err)
	require.Len(t, listed, 1, "a company whose connection holds no value is skipped")
	assert.Equal(t, a, listed[0].TenantID)
	assert.Equal(t, "ka", listed[0].Payme.SecretKey)
}

type staticTenants []uuid.UUID

func (t staticTenants) TenantIDs(context.Context) ([]uuid.UUID, error) { return t, nil }

func TestDefaultLocatorFor_ListsEveryCompanysConnection(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, b := uuid.New(), uuid.New()
	store := &kv{}
	store.put(a, "prod/tenants/"+a.String()+"/billing/payme", map[string]string{"merchant_id": "ma", "secret_key": "ka"})
	store.put(b, "prod/tenants/"+b.String()+"/billing/payme", map[string]string{"merchant_id": "mb", "secret_key": "kb"})

	src := credentials.NewSecretsSource(store, credentials.DefaultLocatorFor("prod/", staticTenants{a, b, uuid.New()}))
	listed, err := src.Connections(ctx, billing.Payme)
	require.NoError(t, err)
	require.Len(t, listed, 2, "a company without a connection is skipped")
	got := map[uuid.UUID]string{}
	for _, c := range listed {
		got[c.TenantID] = c.Payme.MerchantID
	}
	assert.Equal(t, map[uuid.UUID]string{a: "ma", b: "mb"}, got)
}
