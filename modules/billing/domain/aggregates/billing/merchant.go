package billing

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
)

// MerchantBinding names the merchant account a transaction was opened under: the company's connection to a
// gateway, the version of that connection's credentials, and the account the gateway knows the merchant by
// (Payme merchant id, Click service id, Octo shop id).
//
// A transaction is bound once, when it is created, and the binding is never rewritten: a retry, a refund or
// a gateway callback works with the credentials of this account, not with whatever the company is connected
// to now, so a rotation or a switch to another account cannot move a payment that is already under way.
type MerchantBinding struct {
	// ConnectionID is the application's identifier of the connection (a row id, a secret path); opaque to
	// the SDK.
	ConnectionID string
	// Version is the credentials version the transaction was created with, from 1.
	Version int
	// Account is the public identifier of the merchant at the gateway. It is not a secret.
	Account string
}

// IsZero reports whether no binding is recorded (a transaction created before bindings existed, or by a
// gateway without credentials).
func (b MerchantBinding) IsZero() bool {
	return b.ConnectionID == "" && b.Version == 0 && b.Account == ""
}

// PaymeCredentials are a Payme cashbox's: the merchant id put into checkout links and the key Payme signs
// its Merchant API calls with (Basic auth, "Paycom:<key>").
type PaymeCredentials struct {
	MerchantID string
	SecretKey  string
}

// String never prints the key.
func (c PaymeCredentials) String() string { return "payme{merchant_id=" + c.MerchantID + "}" }

// GoString never prints the key.
func (c PaymeCredentials) GoString() string { return c.String() }

// ClickCredentials are a Click service's: the identifiers put into checkout links and callbacks' signatures,
// and the secret key the callbacks are signed with. MerchantUserID authenticates Merchant API calls
// (reversal) and may be zero when those are not used.
type ClickCredentials struct {
	ServiceID      int64
	MerchantID     int64
	MerchantUserID int64
	SecretKey      string
}

// String never prints the key.
func (c ClickCredentials) String() string {
	return "click{service_id=" + strconv.FormatInt(c.ServiceID, 10) + " merchant_id=" + strconv.FormatInt(c.MerchantID, 10) + "}"
}

// GoString never prints the key.
func (c ClickCredentials) GoString() string { return c.String() }

// OctoCredentials are an Octo shop's: the shop id and secret of outbound API calls (prepare, check status,
// refund) and the hash Octo signs its notifications with.
type OctoCredentials struct {
	ShopID     int32
	Secret     string
	SecretHash string
}

// String never prints the secrets.
func (c OctoCredentials) String() string {
	return "octo{shop_id=" + strconv.FormatInt(int64(c.ShopID), 10) + "}"
}

// GoString never prints the secrets.
func (c OctoCredentials) GoString() string { return c.String() }

// MerchantCredentials is one version of a company's connection to a gateway, read whole: exactly one of
// Payme, Click and Octo is set, the one of Gateway.
type MerchantCredentials struct {
	TenantID uuid.UUID
	Gateway  Gateway
	Binding  MerchantBinding
	Payme    *PaymeCredentials
	Click    *ClickCredentials
	Octo     *OctoCredentials
}

// String never prints a secret.
func (c MerchantCredentials) String() string {
	return fmt.Sprintf("merchant{tenant=%s gateway=%s connection=%s version=%d account=%s}",
		c.TenantID, c.Gateway, c.Binding.ConnectionID, c.Binding.Version, c.Binding.Account)
}

// GoString never prints a secret.
func (c MerchantCredentials) GoString() string { return c.String() }

// Validate checks that the credentials are complete for their gateway and that Binding.Account names the
// account they belong to.
func (c MerchantCredentials) Validate() error {
	if c.Binding.Version < 1 {
		return fmt.Errorf("%w: %s credentials have no version", ErrCredentialsInvalid, c.Gateway)
	}
	if c.Binding.ConnectionID == "" {
		return fmt.Errorf("%w: %s credentials have no connection id", ErrCredentialsInvalid, c.Gateway)
	}
	switch c.Gateway {
	case Payme:
		if c.Payme == nil || c.Payme.MerchantID == "" || c.Payme.SecretKey == "" {
			return fmt.Errorf("%w: payme needs a merchant id and a secret key", ErrCredentialsInvalid)
		}
	case Click:
		if c.Click == nil || c.Click.ServiceID == 0 || c.Click.MerchantID == 0 || c.Click.SecretKey == "" {
			return fmt.Errorf("%w: click needs a service id, a merchant id and a secret key", ErrCredentialsInvalid)
		}
	case Octo:
		if c.Octo == nil || c.Octo.ShopID == 0 || c.Octo.Secret == "" || c.Octo.SecretHash == "" {
			return fmt.Errorf("%w: octo needs a shop id, a secret and a secret hash", ErrCredentialsInvalid)
		}
	case Stripe, Cash, Transfer, Integrator, Uzum:
		return fmt.Errorf("%w: gateway %s has no merchant credentials", ErrCredentialsInvalid, c.Gateway)
	default:
		return fmt.Errorf("%w: unknown gateway %s", ErrCredentialsInvalid, c.Gateway)
	}
	if (c.Payme != nil && c.Gateway != Payme) || (c.Click != nil && c.Gateway != Click) || (c.Octo != nil && c.Gateway != Octo) {
		return fmt.Errorf("%w: %s credentials carry another gateway's payload", ErrCredentialsInvalid, c.Gateway)
	}
	if account := AccountOf(c); account != c.Binding.Account {
		return fmt.Errorf("%w: binding names account %q, credentials belong to %q", ErrCredentialsInvalid, c.Binding.Account, account)
	}
	return nil
}

// AccountOf is the public account identifier of credentials: Payme merchant id, Click service id, Octo shop id.
func AccountOf(c MerchantCredentials) string {
	switch {
	case c.Payme != nil:
		return c.Payme.MerchantID
	case c.Click != nil:
		return strconv.FormatInt(c.Click.ServiceID, 10)
	case c.Octo != nil:
		return strconv.FormatInt(int64(c.Octo.ShopID), 10)
	}
	return ""
}

var (
	// ErrCredentialsNotConfigured is returned when the company has no connection to the gateway. A caller
	// never substitutes credentials from the environment or another company.
	ErrCredentialsNotConfigured = errors.New("billing: the company has no credentials for this gateway")
	// ErrCredentialsUnavailable is returned when the credentials store cannot be read (an outage, a denied
	// read). It is never answered with older or environment credentials.
	ErrCredentialsUnavailable = errors.New("billing: merchant credentials are unavailable")
	// ErrCredentialsInvalid is returned when a stored version is incomplete or contradicts its binding.
	ErrCredentialsInvalid = errors.New("billing: merchant credentials are invalid")
	// ErrMerchantMismatch is returned when a transaction's merchant account can no longer be resolved to
	// credentials: the version it is bound to is gone and the connection now names another account.
	ErrMerchantMismatch = errors.New("billing: the transaction's merchant account has no credentials")
)

// CredentialsSource reads a company's merchant credentials at run time. Implementations read the current
// value on every call (or cache no longer than a rotation may take to apply) and never fall back to the
// environment, a shared account or another company's connection; their errors never carry a secret.
//
// The tenant is always passed explicitly: gateway callbacks arrive without a session, and their tenant is
// the transaction's.
type CredentialsSource interface {
	// Current is the credentials a new payment of the company opens with: the latest version of its
	// connection to gateway. ErrCredentialsNotConfigured when there is none.
	Current(ctx context.Context, tenantID uuid.UUID, gateway Gateway) (MerchantCredentials, error)
	// Version is exactly version of the company's connection connectionID to gateway, 0 meaning the
	// latest. ErrCredentialsNotConfigured when that connection or version does not exist (any more).
	Version(ctx context.Context, tenantID uuid.UUID, gateway Gateway, connectionID string, version int) (MerchantCredentials, error)
}

// CredentialsResolver applies the binding rules on top of a CredentialsSource:
//
//   - a new payment takes the company's current credentials and is bound to them (ForNew);
//   - an existing payment — a retry, a cancel, a refund, a status check, an incoming callback — is served
//     with the credentials of the account it is bound to (ForTransaction). When the connection's latest
//     version still names that account, the latest version is used: a gateway signs with the key the
//     merchant has now, so after a key rotation the old key stops being accepted for in-flight payments
//     too. When the connection has moved to another account, the payment stays with its own account: the
//     newest version that still names it, from the bound version on — the old account still owns the
//     payment and its callbacks come signed with that account's (possibly rotated) key. When no such
//     version is left the payment cannot be served (ErrMerchantMismatch); it is never moved.
//
// A transaction recorded without a binding is treated as bound to the account its details name, version
// unknown: it is served only by the connection's latest version, and only while that names the same account.
type CredentialsResolver struct {
	source CredentialsSource
}

// NewCredentialsResolver wraps source.
func NewCredentialsResolver(source CredentialsSource) *CredentialsResolver {
	return &CredentialsResolver{source: source}
}

// Source is the wrapped source, nil for a nil resolver.
func (r *CredentialsResolver) Source() CredentialsSource {
	if r == nil {
		return nil
	}
	return r.source
}

// ForNew returns the company's current credentials for gateway.
func (r *CredentialsResolver) ForNew(ctx context.Context, tenantID uuid.UUID, gateway Gateway) (MerchantCredentials, error) {
	if r == nil || r.source == nil {
		return MerchantCredentials{}, ErrCredentialsNotConfigured
	}
	creds, err := r.source.Current(ctx, tenantID, gateway)
	if err != nil {
		return MerchantCredentials{}, err
	}
	return checked(creds, tenantID, gateway)
}

// ForTransaction returns the credentials that serve t, by the rules above. The account t's details name
// (DetailsAccount) is consulted only when t carries no binding.
func (r *CredentialsResolver) ForTransaction(ctx context.Context, t Transaction) (MerchantCredentials, error) {
	if r == nil || r.source == nil {
		return MerchantCredentials{}, ErrCredentialsNotConfigured
	}
	binding := t.Merchant()
	if binding.IsZero() {
		account := DetailsAccount(t)
		if account == "" {
			return MerchantCredentials{}, fmt.Errorf("%w: transaction %s has neither a binding nor an account", ErrMerchantMismatch, t.ID())
		}
		latest, err := r.ForNew(ctx, t.TenantID(), t.Gateway())
		if err != nil {
			return MerchantCredentials{}, err
		}
		if latest.Binding.Account != account {
			return MerchantCredentials{}, fmt.Errorf("%w: transaction %s belongs to account %q", ErrMerchantMismatch, t.ID(), account)
		}
		return latest, nil
	}

	latest, err := r.source.Version(ctx, t.TenantID(), t.Gateway(), binding.ConnectionID, 0)
	if errors.Is(err, ErrCredentialsNotConfigured) {
		return MerchantCredentials{}, fmt.Errorf("%w: connection %q of transaction %s is gone", ErrMerchantMismatch, binding.ConnectionID, t.ID())
	}
	if err != nil {
		return MerchantCredentials{}, err
	}
	latest, err = checked(latest, t.TenantID(), t.Gateway())
	if err != nil {
		return MerchantCredentials{}, err
	}
	if latest.Binding.Account == binding.Account && latest.Binding.Version >= binding.Version {
		return latest, nil
	}

	// The connection has moved to another account. The payment stays with its own: the newest version
	// that still names it (a key rotated on the old account before the move is that account's key now),
	// down to the version the payment was bound to. A pruned version is skipped, never replaced.
	for version := latest.Binding.Version - 1; version >= binding.Version; version-- {
		candidate, err := r.source.Version(ctx, t.TenantID(), t.Gateway(), binding.ConnectionID, version)
		if errors.Is(err, ErrCredentialsNotConfigured) {
			continue
		}
		if err != nil {
			return MerchantCredentials{}, err
		}
		candidate, err = checked(candidate, t.TenantID(), t.Gateway())
		if err != nil {
			return MerchantCredentials{}, err
		}
		if candidate.Binding.Version != version {
			return MerchantCredentials{}, fmt.Errorf("%w: the source answered version %d for %d", ErrCredentialsInvalid, candidate.Binding.Version, version)
		}
		if candidate.Binding.Account == binding.Account {
			return candidate, nil
		}
	}
	return MerchantCredentials{}, fmt.Errorf("%w: no version of connection %q from %d on names account %q",
		ErrMerchantMismatch, binding.ConnectionID, binding.Version, binding.Account)
}

// checked refuses credentials a source returned for another company or gateway, or incomplete ones.
func checked(c MerchantCredentials, tenantID uuid.UUID, gateway Gateway) (MerchantCredentials, error) {
	if c.TenantID != tenantID || c.Gateway != gateway {
		return MerchantCredentials{}, fmt.Errorf("%w: the source answered for another company or gateway", ErrCredentialsInvalid)
	}
	if err := c.Validate(); err != nil {
		return MerchantCredentials{}, err
	}
	return c, nil
}

// MerchantAccount is one merchant account a company's payments of a gateway are recorded under on one
// connection: the newest binding of that account on that connection, or a zero Binding for an account only
// payments without a binding name.
type MerchantAccount struct {
	TenantID uuid.UUID
	Binding  MerchantBinding
	Account  string
}

// MerchantDirectory is an optional capability of a Repository: the merchant accounts payments of gateway
// are recorded under, one per company, connection and account. A gateway request that names no payment (a Payme
// statement) is authenticated against these accounts rather than against the rows it asks for.
type MerchantDirectory interface {
	MerchantAccounts(ctx context.Context, gateway Gateway) ([]MerchantAccount, error)
}

// ErrOperationInProgress is returned when another attempt of the same provider operation holds it: its
// provider call may still be under way, so this attempt must not call the provider too.
var ErrOperationInProgress = errors.New("billing: another attempt of this provider operation is in progress")

// ErrOperationMismatch is returned when a retry of a provider operation asks for another amount or currency
// than the payment already claimed for it: the provider holds the first one under the operation id.
var ErrOperationMismatch = errors.New("billing: a retry of this provider operation differs from the claimed payment")

// OperationClaim is an attempt's hold on a provider operation.
type OperationClaim struct {
	// Transaction is the operation's payment, with its id and binding.
	Transaction Transaction
	// Settled reports that the operation's provider result is already saved: the attempt must not call the
	// provider again, and Transaction is the stored payment.
	Settled bool
	// Token identifies this attempt's lease (zero for a settled operation).
	Token uuid.UUID
}

// OperationStore is an optional capability of a Repository that makes a provider call's merchant binding
// durable before the call. BillingService.Create uses it for details that implement ProviderOperation.
type OperationStore interface {
	// ClaimOperation finds or stores the payment of operation key, on a transaction of its own committed
	// before it returns — whatever transaction ctx carries — so a rollback after the provider call cannot
	// lose it:
	//   - no payment yet: t is stored, bound by bind, and leased to this attempt;
	//   - a payment whose result is saved: it is returned Settled, nothing changes (t asking for another
	//     amount or currency is ErrOperationMismatch);
	//   - a payment pending, lease free: it is leased to this attempt with its stored binding, amount and
	//     details; t asking for another amount or currency is ErrOperationMismatch;
	//   - a payment pending, leased to another attempt: ErrOperationInProgress.
	ClaimOperation(ctx context.Context, t Transaction, key string, lease time.Duration,
		bind func(context.Context) (MerchantBinding, error)) (OperationClaim, error)
	// ReleaseOperation ends the lease token grants early (the provider call failed); a lease since granted
	// to another attempt is left alone.
	ReleaseOperation(ctx context.Context, id, token uuid.UUID) error
	// SettleProviderResult saves the provider's result t of a claimed operation, unless the payment moved on
	// since the claim (a notification recorded the provider's answer first): then the stored payment is
	// returned unchanged. It runs in ctx's transaction and locks the row. A token that no longer holds the
	// lease — it expired and another attempt claimed the operation — saves nothing: ErrOperationInProgress.
	SettleProviderResult(ctx context.Context, t Transaction, token uuid.UUID) (Transaction, error)
}

// ErrOperationStoreRequired is returned when a payment whose creation is a remote provider operation
// (ProviderOperation) cannot be claimed before the call: the repository is not an OperationStore, or no
// credentials resolver is set. The provider is not called.
var ErrOperationStoreRequired = errors.New("billing: a remote provider operation needs a durable claim (OperationStore and credentials)")

// InvoiceKey is implemented by gateway details whose invoice the merchant identifies by an id it chose,
// with no remote call at creation (Click merchant_trans_id). Creating an invoice again under the same id
// while the company's unpaid one exists resumes that one under its merchant binding.
type InvoiceKey interface {
	InvoiceKey() (path []string, value string)
}

// ConnectionLister is an optional capability of a CredentialsSource: the latest credentials of every
// company's connection to gateway. A gateway request that names no payment (a Payme statement) is
// authenticated against them, so a connection is recognised before it has any payment.
type ConnectionLister interface {
	// Connections answers ErrConnectionsNotListed when the source cannot enumerate companies.
	Connections(ctx context.Context, gateway Gateway) ([]MerchantCredentials, error)
}

// ErrConnectionsNotListed is a ConnectionLister's answer when it cannot enumerate connections.
var ErrConnectionsNotListed = errors.New("billing: the credentials source does not list connections")

// ProviderOperation is implemented by gateway details whose provider call at creation is a remote operation
// keyed by an id the merchant chose and the gateway knows the payment by (Octo shop_transaction_id). BillingService.Create stores the payment with its merchant binding before that call,
// and a retry of the same operation reuses the stored binding instead of resolving the company's current
// account again.
type ProviderOperation interface {
	// OperationKey is the details path and value of the operation's id.
	OperationKey() (path []string, value string)
	// ProviderDone reports whether the provider call has completed (Octo answered a payment uuid).
	ProviderDone() bool
}

// AccountDetails is implemented by gateway details that record the merchant account a payment was opened
// under (Payme merchant id, Click service id, Octo shop id).
type AccountDetails interface {
	MerchantAccount() string
}

// DetailsAccount is the account t's details name, "" when they name none.
func DetailsAccount(t Transaction) string {
	if d, ok := t.Details().(AccountDetails); ok {
		return d.MerchantAccount()
	}
	return ""
}
