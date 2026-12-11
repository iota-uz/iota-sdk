package credentials

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/google/uuid"

	"github.com/iota-uz/iota-sdk/modules/billing/domain/aggregates/billing"
	"github.com/iota-uz/iota-sdk/pkg/automation/secrets"
)

// Keys of a connection's value in the secrets store, one KV v2 secret per connection; every key of a
// version belongs to one account, and a rotation (a new key or another account) writes the next version
// whole.
const (
	KeyPaymeMerchantID = "merchant_id"
	KeyPaymeSecretKey  = "secret_key"

	KeyClickServiceID      = "service_id"
	KeyClickMerchantID     = "merchant_id"
	KeyClickMerchantUserID = "merchant_user_id"
	KeyClickSecretKey      = "secret_key"

	KeyOctoShopID     = "shop_id"
	KeyOctoSecret     = "secret"
	KeyOctoSecretHash = "secret_hash"
)

// Connection is where a company's connection to a gateway keeps its credentials.
type Connection struct {
	// ID is recorded on the transactions opened with it (billing.MerchantBinding.ConnectionID); it must
	// keep naming this connection for as long as a payment opened with it can be retried or called back.
	ID string
	// Ref is the secret's reference; its TenantID must be the company's, its Version is ignored.
	Ref secrets.Ref
}

// ConnectionLocator maps a company's connections to the secrets store; the application decides the paths
// (environment, owner) and which connection is current.
type ConnectionLocator interface {
	// Current is the connection a new payment of the company opens with; billing.ErrCredentialsNotConfigured
	// when the company has none to gateway.
	Current(ctx context.Context, tenantID uuid.UUID, gateway billing.Gateway) (Connection, error)
	// Find is the company's connection connectionID to gateway, including one that is no longer current;
	// billing.ErrCredentialsNotConfigured when the company has no such connection.
	Find(ctx context.Context, tenantID uuid.UUID, gateway billing.Gateway, connectionID string) (Connection, error)
}

// TenantConnection is a company's current connection, as a ConnectionEnumerator lists it.
type TenantConnection struct {
	TenantID   uuid.UUID
	Connection Connection
}

// ConnectionEnumerator is an optional capability of a ConnectionLocator: every company's current connection
// to a gateway. With it SecretsSource lists connections (billing.ConnectionLister), and a Payme statement
// recognises a connection before it has any payment.
type ConnectionEnumerator interface {
	Connections(ctx context.Context, gateway billing.Gateway) ([]TenantConnection, error)
}

// DefaultLocator gives each company one connection per gateway, at
// "<prefix>tenants/<tenant>/billing/<gateway>", with the gateway's name as its id; prefix is the
// environment ("prod/") and may be empty. It cannot list companies, so a SecretsSource over it does not
// list connections; use DefaultLocatorFor where Payme statements must recognise a connection that has no
// payment yet.
func DefaultLocator(prefix string) ConnectionLocator { return defaultLocator{prefix: prefix} }

// TenantLister lists the companies whose connections a locator enumerates.
type TenantLister interface {
	TenantIDs(ctx context.Context) ([]uuid.UUID, error)
}

// DefaultLocatorFor is DefaultLocator that also enumerates connections (ConnectionEnumerator): one per
// company tenants lists. DatabaseTenants lists the tenants table.
func DefaultLocatorFor(prefix string, tenants TenantLister) ConnectionLocator {
	return enumeratingLocator{defaultLocator: defaultLocator{prefix: prefix}, tenants: tenants}
}

type enumeratingLocator struct {
	defaultLocator
	tenants TenantLister
}

func (l enumeratingLocator) Connections(ctx context.Context, gateway billing.Gateway) ([]TenantConnection, error) {
	ids, err := l.tenants.TenantIDs(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]TenantConnection, 0, len(ids))
	for _, tenantID := range ids {
		conn, err := l.Current(ctx, tenantID, gateway)
		if err != nil {
			return nil, err
		}
		out = append(out, TenantConnection{TenantID: tenantID, Connection: conn})
	}
	return out, nil
}

type defaultLocator struct{ prefix string }

func (l defaultLocator) Current(_ context.Context, tenantID uuid.UUID, gateway billing.Gateway) (Connection, error) {
	if tenantID == uuid.Nil {
		return Connection{}, billing.ErrCredentialsNotConfigured
	}
	return Connection{
		ID:  string(gateway),
		Ref: secrets.Ref{TenantID: tenantID, Path: l.prefix + "tenants/" + tenantID.String() + "/billing/" + string(gateway)},
	}, nil
}

func (l defaultLocator) Find(ctx context.Context, tenantID uuid.UUID, gateway billing.Gateway, connectionID string) (Connection, error) {
	if connectionID != string(gateway) {
		return Connection{}, billing.ErrCredentialsNotConfigured
	}
	return l.Current(ctx, tenantID, gateway)
}

// SecretsSource reads a company's merchant credentials from the secrets store on every call: a rotation
// is visible to the next payment and the next callback without a restart, a version is read whole, and an
// outage is billing.ErrCredentialsUnavailable — never older or environment credentials.
type SecretsSource struct {
	reader  secrets.Reader
	locator ConnectionLocator
}

// NewSecretsSource reads through reader (a role that may read; it need not write) at locator's paths.
func NewSecretsSource(reader secrets.Reader, locator ConnectionLocator) *SecretsSource {
	return &SecretsSource{reader: reader, locator: locator}
}

var _ billing.CredentialsSource = (*SecretsSource)(nil)

// Current reads the latest version of the company's current connection to gateway.
func (s *SecretsSource) Current(ctx context.Context, tenantID uuid.UUID, gateway billing.Gateway) (billing.MerchantCredentials, error) {
	conn, err := s.locator.Current(ctx, tenantID, gateway)
	if err != nil {
		return billing.MerchantCredentials{}, locatorError(err)
	}
	return s.read(ctx, tenantID, gateway, conn, 0)
}

// Version reads version (0: the latest) of the company's connection connectionID to gateway.
func (s *SecretsSource) Version(ctx context.Context, tenantID uuid.UUID, gateway billing.Gateway, connectionID string, version int) (billing.MerchantCredentials, error) {
	if version < 0 {
		return billing.MerchantCredentials{}, billing.ErrCredentialsNotConfigured
	}
	conn, err := s.locator.Find(ctx, tenantID, gateway, connectionID)
	if err != nil {
		return billing.MerchantCredentials{}, locatorError(err)
	}
	return s.read(ctx, tenantID, gateway, conn, version)
}

// locatorError keeps an absent connection as such and reports any other locator failure (a database
// timeout) as an outage, so a caller answers it with a system error rather than a refusal.
func locatorError(err error) error {
	if errors.Is(err, billing.ErrCredentialsNotConfigured) || errors.Is(err, billing.ErrCredentialsUnavailable) {
		return err
	}
	return fmt.Errorf("%w: connection lookup failed: %w", billing.ErrCredentialsUnavailable, err)
}

func (s *SecretsSource) read(ctx context.Context, tenantID uuid.UUID, gateway billing.Gateway, conn Connection, version int) (billing.MerchantCredentials, error) {
	if conn.Ref.TenantID != tenantID {
		return billing.MerchantCredentials{}, fmt.Errorf("%w: the connection belongs to another company", billing.ErrCredentialsUnavailable)
	}
	ref := conn.Ref
	ref.Version = version
	value, err := s.reader.Read(ctx, ref)
	switch {
	case errors.Is(err, secrets.ErrNotFound):
		return billing.MerchantCredentials{}, billing.ErrCredentialsNotConfigured
	case errors.Is(err, secrets.ErrForbidden):
		return billing.MerchantCredentials{}, fmt.Errorf("%w: read refused", billing.ErrCredentialsUnavailable)
	case err != nil:
		// The secrets adapters keep values out of their errors; the cause stays for diagnosis.
		return billing.MerchantCredentials{}, fmt.Errorf("%w: %w", billing.ErrCredentialsUnavailable, err)
	}
	if version != 0 && value.Version != version {
		return billing.MerchantCredentials{}, fmt.Errorf("%w: the store answered version %d for %d", billing.ErrCredentialsUnavailable, value.Version, version)
	}

	c := billing.MerchantCredentials{TenantID: tenantID, Gateway: gateway}
	if err := decode(&c, value.Data); err != nil {
		return billing.MerchantCredentials{}, err
	}
	c.Binding = billing.MerchantBinding{ConnectionID: conn.ID, Version: value.Version, Account: billing.AccountOf(c)}
	if err := c.Validate(); err != nil {
		return billing.MerchantCredentials{}, err
	}
	return c, nil
}

// decode fills c from data; its errors name keys, never values.
func decode(c *billing.MerchantCredentials, data map[string]string) error {
	switch c.Gateway {
	case billing.Payme:
		c.Payme = &billing.PaymeCredentials{MerchantID: data[KeyPaymeMerchantID], SecretKey: data[KeyPaymeSecretKey]}
	case billing.Click:
		serviceID, err := parseInt(data, KeyClickServiceID, true)
		if err != nil {
			return err
		}
		merchantID, err := parseInt(data, KeyClickMerchantID, true)
		if err != nil {
			return err
		}
		merchantUserID, err := parseInt(data, KeyClickMerchantUserID, false)
		if err != nil {
			return err
		}
		c.Click = &billing.ClickCredentials{
			ServiceID:      serviceID,
			MerchantID:     merchantID,
			MerchantUserID: merchantUserID,
			SecretKey:      data[KeyClickSecretKey],
		}
	case billing.Octo:
		shopID, err := strconv.ParseInt(data[KeyOctoShopID], 10, 32)
		if err != nil {
			return fmt.Errorf("%w: octo %s is not a number", billing.ErrCredentialsInvalid, KeyOctoShopID)
		}
		c.Octo = &billing.OctoCredentials{ShopID: int32(shopID), Secret: data[KeyOctoSecret], SecretHash: data[KeyOctoSecretHash]}
	case billing.Stripe, billing.Cash, billing.Transfer, billing.Integrator, billing.Uzum:
		return fmt.Errorf("%w: gateway %s has no merchant credentials", billing.ErrCredentialsInvalid, c.Gateway)
	default:
		return fmt.Errorf("%w: unknown gateway %s", billing.ErrCredentialsInvalid, c.Gateway)
	}
	return nil
}

func parseInt(data map[string]string, key string, required bool) (int64, error) {
	raw, ok := data[key]
	if !ok || raw == "" {
		if required {
			return 0, fmt.Errorf("%w: click %s is missing", billing.ErrCredentialsInvalid, key)
		}
		return 0, nil
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%w: click %s is not a number", billing.ErrCredentialsInvalid, key)
	}
	return v, nil
}

var _ billing.ConnectionLister = (*SecretsSource)(nil)

// Connections reads the latest version of every company's current connection to gateway when the locator
// enumerates them (ConnectionEnumerator), and answers billing.ErrConnectionsNotListed otherwise. A company
// whose connection holds no value is skipped; any other failure is an error, never a shorter list.
func (s *SecretsSource) Connections(ctx context.Context, gateway billing.Gateway) ([]billing.MerchantCredentials, error) {
	enumerator, ok := s.locator.(ConnectionEnumerator)
	if !ok {
		return nil, billing.ErrConnectionsNotListed
	}
	connections, err := enumerator.Connections(ctx, gateway)
	if err != nil {
		return nil, locatorError(err)
	}
	out := make([]billing.MerchantCredentials, 0, len(connections))
	for _, tc := range connections {
		c, err := s.read(ctx, tc.TenantID, gateway, tc.Connection, 0)
		if errors.Is(err, billing.ErrCredentialsNotConfigured) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}
