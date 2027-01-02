// Package connectors holds the connector interfaces of automation graphs and the connections of
// tenants: the AES-256-GCM encrypted store in automation.connections with key rotation, platform
// credentials and their tenant grants, usage accounting, an OAuth2 helper and the bridge that serves
// connection secrets to extension packages (host.SecretResolver).
//
// connectors imports catalog; catalog never imports connectors.
package connectors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/iota-uz/iota-sdk/pkg/automation/catalog"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/manifest"
)

// Connector is a kind of external system: what it adds to the catalog, how it authenticates and how
// its credentials are checked.
type Connector interface {
	catalog.ConnectorContribution
	Descriptor() Descriptor
	// Test checks credentials with the provider and returns the identity behind them (a bot's name, a
	// number, an email). Neither its result nor its error carries credential values.
	Test(ctx context.Context, c Credentials) (Identity, error)
}

// AuthKind is how a connector authenticates.
type AuthKind string

const (
	AuthAPIKey AuthKind = "api_key"
	AuthBasic  AuthKind = "basic"
	AuthOAuth2 AuthKind = "oauth2"
	AuthCustom AuthKind = "custom"
)

// PlatformPolicy is who may use the platform credential of a connector: none; auto — every tenant;
// opt_in — a tenant whose administrator enabled it.
type PlatformPolicy string

const (
	PlatformNone  PlatformPolicy = "none"
	PlatformAuto  PlatformPolicy = "auto"
	PlatformOptIn PlatformPolicy = "opt_in"
)

// Category groups connectors on the integrations page; empty is CategoryOther.
type Category string

const (
	CategoryMessaging Category = "messaging"
	CategoryEmail     Category = "email"
	CategoryAI        Category = "ai"
	CategoryDocuments Category = "documents"
	CategoryOther     Category = "other"
)

// Descriptor describes a connector for the integrations page and the store.
type Descriptor struct {
	Kind  catalog.ConnectorKind
	Title manifest.Label
	// Description is one line on the connector's card (optional).
	Description manifest.Label
	// Category groups the card (empty: CategoryOther).
	Category Category
	Icon     string
	Auth     AuthKind
	// Credentials is the JSON Schema of the credentials form; a property with "x-secret": true is never
	// returned to a client.
	Credentials json.RawMessage
	OAuth2      *OAuth2Config // for Auth == oauth2
	// OAuth2Presets are the providers an Auth == custom connector may also sign in with (preset name →
	// the provider's OAuth2Config): the connection's "preset" credential names the one it uses, and
	// OAuth2.Token refreshes its tokens by that provider's config. A connector that has both a form
	// and a sign-in (an email box) declares them here.
	OAuth2Presets map[string]OAuth2Config
	Platform      PlatformPolicy
	Inbound       bool // the connector receives (a webhook or polling)
}

// Credentials are the decrypted fields of a connection.
type Credentials = catalog.Credentials

// Identity is who the credentials belong to at the provider.
type Identity struct {
	Display  string `json:"display"`
	External string `json:"external"` // the provider's identifier
	// Kind declares what Display is: a provider-issued public identifier of a known shape. Only a typed
	// Display (handle, email, phone) is shown to people; an untyped one is kept out of every response,
	// since free text from a provider may carry the credentials it was given.
	Kind IdentityKind `json:"kind,omitempty"`
}

// IdentityKind is the type of a public identity.
type IdentityKind string

const (
	IdentityHandle IdentityKind = "handle" // @name: a bot or account handle
	IdentityEmail  IdentityKind = "email"
	IdentityPhone  IdentityKind = "phone" // digits, optionally with + and separators
	// IdentityServer is a server's software name and version with the number of tools it offers.
	IdentityServer  IdentityKind = "server"
	IdentityCompany IdentityKind = "company"
)

// ConnectionStatus is the state of a connection.
type ConnectionStatus string

const (
	StatusConnected   ConnectionStatus = "connected"
	StatusNeedsReauth ConnectionStatus = "needs_reauth"
	StatusError       ConnectionStatus = "error"
	StatusDisabled    ConnectionStatus = "disabled"
)

func (s ConnectionStatus) valid() bool {
	switch s {
	case StatusConnected, StatusNeedsReauth, StatusError, StatusDisabled:
		return true
	}
	return false
}

// Connection is a tenant's connection, without its credentials.
type Connection struct {
	ID           uuid.UUID             `json:"id"`
	TenantID     uuid.UUID             `json:"tenant_id"`
	Kind         catalog.ConnectorKind `json:"kind"`
	Name         string                `json:"name"` // slug ^[a-z][a-z0-9_]{0,39}$, unique in (tenant, kind)
	DisplayName  string                `json:"display_name"`
	Identity     Identity              `json:"identity"`
	Status       ConnectionStatus      `json:"status"`
	StatusReason string                `json:"status_reason"`
	Version      int                   `json:"version"` // optimistic concurrency
	KeyID        string                `json:"key_id"`
	CreatedBy    int64                 `json:"created_by"`
	CreatedAt    time.Time             `json:"created_at"`
	UpdatedAt    time.Time             `json:"updated_at"`
}

// ConnectionStore keeps the connections of tenants. Every query is scoped to the tenant; a connection
// of another tenant is ErrNotFound.
type ConnectionStore interface {
	catalog.Availability
	// List is the connections of a tenant (kind "": of every kind), without credentials.
	List(ctx context.Context, tenantID uuid.UUID, kind catalog.ConnectorKind) ([]Connection, error)
	// Get returns the credentials too; only the engine and connectors call it, never presentation or
	// an API.
	Get(ctx context.Context, tenantID, id uuid.UUID) (Connection, Credentials, error)
	// Save creates (Version 0) or updates a connection when Version matches, else ErrVersionConflict.
	// creds == nil on an update keeps the credentials.
	Save(ctx context.Context, c Connection, creds Credentials) (Connection, error)
	SetStatus(ctx context.Context, tenantID, id uuid.UUID, s ConnectionStatus, reason string) error
	// SetStatusIf sets the status only when cond holds for the inbound state and the row's version, both
	// under the row lock (a poller sets needs_reauth only while it still owns the connection's poll and
	// the credentials it used are still the connection's); it reports whether the status was set.
	SetStatusIf(ctx context.Context, tenantID, id uuid.UUID, s ConnectionStatus, reason string, cond func(state json.RawMessage, version int) bool) (bool, error)
	// Delete refuses a connection in use with ErrConnectionInUse (an *InUseError).
	Delete(ctx context.Context, tenantID, id uuid.UUID) error
	// DeleteReturning is Delete that also returns the connection as it was when it was deleted, read in the
	// deleting transaction under the row's lock (credentials nil when they cannot be read): what the provider's
	// side of the deleted connection is cleaned up for, never a snapshot taken before a concurrent save.
	DeleteReturning(ctx context.Context, tenantID, id uuid.UUID) (Connection, Credentials, error)
	// UpdateInbound changes the inbound state (a polling cursor, a subscription id) under the row lock.
	// The state is stored in the clear: a webhook signing secret belongs in the credentials (Save).
	UpdateInbound(ctx context.Context, tenantID, id uuid.UUID, fn func(state json.RawMessage) (json.RawMessage, error)) error
	// Rewrap re-encrypts up to batch rows sealed with older keys with the active one; idempotent. It
	// returns how many rows it rewrapped: call it until it returns 0.
	Rewrap(ctx context.Context, batch int) (int, error)
}

// InboundReader is an optional interface of a ConnectionStore: it reads the inbound state of a
// connection without taking its row lock for a write (the built-in store implements it).
type InboundReader interface {
	InboundState(ctx context.Context, tenantID, id uuid.UUID) (json.RawMessage, error)
}

// CredentialSource is how the engine opens the connection a call runs with: a connection ID or
// "platform:<kind>", as catalog.ResolveConnection picked it. The store implements it.
type CredentialSource interface {
	Open(ctx context.Context, tenantID uuid.UUID, ref string) (catalog.ConnectionInfo, Credentials, error)
}

// Directory is every registered connector with its Descriptor, configured or not (the integrations
// page).
type Directory interface {
	// Register adds a connector and its contribution to the catalog registry; a kind twice is an error.
	Register(Connector) error
	List() []Connector // by Kind
	Get(kind catalog.ConnectorKind) (Connector, bool)
}

// Keyring is the master keys from configuration: id → 32 bytes; Active encrypts new records.
type Keyring interface {
	Active() (id string, key []byte)
	Key(id string) ([]byte, bool)
}

// UsageIndex is where a connection is used (the engine implements it over graph versions).
type UsageIndex interface {
	// Uses lists the uses that block deleting the connection: versions that are enabled or have
	// unfinished runs.
	Uses(ctx context.Context, tenantID, connectionID uuid.UUID) ([]Use, error)
}

// UsesCheck lists a connection's uses with the caller's transaction (UsageIndex.Uses semantics).
type UsesCheck func(ctx context.Context, tx pgx.Tx, connectionID uuid.UUID) ([]Use, error)

// ErrUsageChanged reports that the tenant's working connections changed between PrepareUses and the check, so the
// prepared view no longer tells which connection a graph resolves to. The caller prepares again.
var ErrUsageChanged = errors.New("automation connectors: the connections changed since the usage check was prepared")

// TxUsageIndex is a UsageIndex whose check runs inside the deleting transaction. PrepareUses reads
// what needs a pool connection of its own (the tenant's catalog) before the caller locks the row; the
// check it returns uses only the caller's transaction. A Delete that holds the row lock then never
// waits for a second connection that an Enable waiting on that row may hold. The check verifies, under
// the row lock, that the connections the prepared view resolved by are still the working ones, else it
// returns ErrUsageChanged.
type TxUsageIndex interface {
	UsageIndex
	PrepareUses(ctx context.Context, tenantID uuid.UUID) (UsesCheck, error)
}

// Use is a graph version that uses a connection.
type Use struct {
	AutomationID uuid.UUID
	Name         string
	Version      int
	NodeIDs      []string
	Enabled      bool
}

// InUseError is ErrConnectionInUse with the uses.
type InUseError struct {
	Uses []Use
}

func (e *InUseError) Error() string {
	names := make([]string, 0, len(e.Uses))
	for _, u := range e.Uses {
		names = append(names, fmt.Sprintf("%s v%d", u.Name, u.Version))
	}
	return ErrConnectionInUse.Error() + ": " + strings.Join(names, ", ")
}

func (e *InUseError) Is(target error) bool { return target == ErrConnectionInUse }

// PlatformCredentials are credentials from the application's environment or configuration, one per
// name (a connector kind, or the name of an OAuth2 client credential).
type PlatformCredentials interface {
	Platform(kind catalog.ConnectorKind) (Credentials, Identity, bool)
}

// PlatformCatalog is the optional part of PlatformCredentials the store lists platform connections
// with: the kinds offered to tenants and their policy (NewPlatformCredentials implements it). Without it
// no platform credential is available to tenants.
type PlatformCatalog interface {
	Kinds() []catalog.ConnectorKind
	Policy(kind catalog.ConnectorKind) PlatformPolicy
}

// PlatformGrants is whether a tenant administrator enabled an opt_in platform credential (the platform
// AI key is available to a tenant only after that).
type PlatformGrants interface {
	Enabled(ctx context.Context, tenantID uuid.UUID, kind catalog.ConnectorKind) (bool, error)
	SetEnabled(ctx context.Context, tenantID uuid.UUID, kind catalog.ConnectorKind, enabled bool, by int64) error
}

// OAuth2Config is how a connector authorizes with OAuth2 (authorization code with PKCE).
type OAuth2Config struct {
	AuthURL, TokenURL string
	Scopes            []string
	// ClientCredential is the name of the platform credential holding client_id and client_secret;
	// empty: the connector's kind.
	ClientCredential string
	// AuthParams are extra query parameters of the authorization URL (Google's prompt=consent, which makes
	// every sign-in come back with a refresh token).
	AuthParams map[string]string
	// IDTokenIssuers are the values of "iss" an OpenID Connect identity token of this provider may carry; a "*"
	// stands for one path segment (Microsoft's issuer has the directory's id in it). A connector that reads
	// who signed in from the identity token (OAuth2Finisher) needs it: a token with another issuer, or none, is
	// not read.
	IDTokenIssuers []string
}

// OAuth2Grant is an exchanged authorization: the connector kind of the state, who the token belongs
// to and the credentials to save.
type OAuth2Grant struct {
	Kind        catalog.ConnectorKind
	Identity    Identity
	Credentials Credentials
	// Companions are the grants of other kinds the same sign-in brings (OAuth2Finisher): one login of an
	// email provider is a connection to send and a connection to receive. The caller saves each as it
	// saves the grant itself.
	Companions []OAuth2Grant
}

// OAuth2Finisher is an optional interface of a Connector: it shapes the grant a sign-in produced before
// anything is saved — the credentials it keeps beside the tokens (the mailbox address the token is for)
// and the grants of other kinds the sign-in also creates. The grant it returns replaces the one given.
type OAuth2Finisher interface {
	FinishGrant(g OAuth2Grant) (OAuth2Grant, error)
}

// GroupItem is one connection of a sign-in that makes several.
type GroupItem struct {
	Connection  Connection
	Credentials Credentials
}

// GroupSaver is an optional interface of a Store: it saves the connections of one sign-in in one
// transaction (all or none). The first item holds the token set; each later one gets OAuth2TokenFrom set
// to the first's id, so one refresh serves them all. A successful call returns one connection per item, in
// the order of items (so the first is the primary); a custom store must keep that order. The built-in store
// implements it.
type GroupSaver interface {
	SaveGroup(ctx context.Context, items []GroupItem) ([]Connection, error)
}

// PresetOAuth2 is an optional interface of OAuth2: Begin for a preset of a connector's OAuth2Presets.
// The built-in OAuth2 implements it; the state it returns carries the preset, so Exchange and Complete
// use the provider's config and put "preset" into the credentials.
type PresetOAuth2 interface {
	BeginPreset(ctx context.Context, tenantID uuid.UUID, kind catalog.ConnectorKind, preset, redirectURL string) (authURL string, state string, err error)
}

// OAuth2 authorizes connections and keeps their tokens fresh.
type OAuth2 interface {
	// Begin returns the provider's authorization URL and the state to check on the callback.
	Begin(ctx context.Context, tenantID uuid.UUID, kind catalog.ConnectorKind, redirectURL string) (authURL string, state string, err error)
	// Complete exchanges the code and saves the connection (a new one, or the one of the same identity).
	Complete(ctx context.Context, tenantID uuid.UUID, state, code string) (Connection, error)
	// Exchange exchanges the code and checks the token with the connector without saving anything: the
	// caller saves the connection it chose (a re-authorization of a given connection, a new one under a
	// given name).
	Exchange(ctx context.Context, tenantID uuid.UUID, state, code string) (OAuth2Grant, error)
	// Token is a valid access token, refreshed 15 minutes before it expires under the row lock; when
	// the provider refuses the refresh the connection becomes needs_reauth and ErrNeedsReauth is returned.
	Token(ctx context.Context, tenantID, connectionID uuid.UUID) (string, error)
}

// OAuth2Checker is an OAuth2 that can refresh the token of a disabled connection, to check it before it
// is enabled again. The built-in OAuth2 implements it; a caller asserts it and falls back to the stored
// token without it.
type OAuth2Checker interface {
	// CheckToken is Token for a disabled connection: an expiring access token is refreshed and stored
	// and the status is kept (disabled). A refused refresh is ErrNeedsReauth and writes nothing, so the
	// caller records the outcome of its check with its own versioned save.
	CheckToken(ctx context.Context, tenantID, connectionID uuid.UUID) (string, error)
}

var (
	ErrNotConfigured   = errors.New("automation connections: encryption key is not configured")
	ErrNotFound        = errors.New("automation connections: not found")
	ErrVersionConflict = errors.New("automation connections: version conflict")
	ErrConnectionInUse = errors.New("automation connections: connection is in use")
	ErrNeedsReauth     = errors.New("automation connections: re-authorization required")
	// ErrNameTaken: another connection of the tenant and kind has the name.
	ErrNameTaken = errors.New("automation connections: name is taken")
	// ErrNotConnected: the connection exists but is not connected (Open).
	ErrNotConnected = errors.New("automation connections: connection is not connected")
	// ErrUndecryptable: the credentials do not decrypt (a row changed outside the store).
	ErrUndecryptable = errors.New("automation connections: credentials do not decrypt")
	// ErrOAuth2Refused: the connector refused the token the provider issued (Exchange, Complete).
	ErrOAuth2Refused = errors.New("automation connections: the connector refused the new token")
	// ErrInvalid: a connection or an argument the store refuses.
	ErrInvalid = errors.New("automation connections: invalid")
)
