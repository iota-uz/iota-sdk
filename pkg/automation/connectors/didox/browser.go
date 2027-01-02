package didox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/iota-uz/iota-sdk/pkg/automation/connectors"
)

func (c *PlatformConfig) Validate() error {
	for field, value := range map[string]string{"baseurl": c.BaseURL, "signingorigin": c.SigningOrigin} {
		if value == "" {
			continue
		}
		u, err := url.Parse(value)
		if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") ||
			(u.Scheme != "https" && (u.Scheme != "http" || !loopbackHost(u.Hostname()))) {
			return fmt.Errorf("automation.didox.%s: expected an HTTPS origin or HTTP on loopback", field)
		}
	}
	return nil
}

func loopbackHost(host string) bool {
	return host == "localhost" || net.ParseIP(host).IsLoopback()
}

type BrowserSettings struct {
	Origin, Host, APIKey string
	Development          bool
}

func (c *Connector) BrowserSettings() BrowserSettings {
	u, err := url.Parse(c.config.Platform.SigningOrigin)
	if err != nil || u.Host == "" {
		return BrowserSettings{}
	}
	hostname := strings.ToLower(u.Hostname())
	host := hostname
	port := u.Port()
	defaultPort := "443"
	if u.Scheme == "http" {
		defaultPort = "80"
	}
	switch {
	case port != "" && port != defaultPort:
		host = net.JoinHostPort(hostname, port)
	case strings.Contains(hostname, ":"):
		host = "[" + hostname + "]"
	}
	apiKey := c.config.Platform.EimzoAPIKeys[hostname]
	if apiKey == "" {
		apiKey = c.config.Platform.EimzoAPIKey
	}
	return BrowserSettings{
		Origin: u.Scheme + "://" + host, Host: host, APIKey: apiKey, Development: c.config.Development,
	}
}

func (s BrowserSettings) Configured() bool {
	return s.Origin != "" && (s.APIKey != "" || s.Development)
}

const authorizationStatePurpose = "didox-connection-authorization"

type authorizationState struct {
	Tenant     uuid.UUID `json:"Tenant"`
	Connection uuid.UUID `json:"Connection"`
	Nonce      uuid.UUID `json:"Nonce"`
	Version    int       `json:"Version"`
	Expires    time.Time `json:"Expires"`
}

func (*Connector) SignsIn(creds connectors.Credentials) bool { return creds["auth"] == signatureAuth }

func (c *Connector) NeedsAuthorization(creds connectors.Credentials) bool {
	expires, _ := time.Parse(time.RFC3339, creds[expiresAt])
	return c.SignsIn(creds) && (creds[userKey] == "" || !c.config.Now().Before(expires))
}

func (c *Connector) BeginAuthorization(ctx context.Context, in connectors.AuthorizationStart) (string, string, error) {
	settings := c.BrowserSettings()
	if settings.Origin == "" || c.config.AuthorizationPath == "" || c.config.Connections == nil || c.config.Sealer == nil {
		return "", "", connectors.ErrNotConfigured
	}
	conn, creds, err := c.config.Connections.Get(ctx, in.TenantID, in.ConnectionID)
	if err != nil {
		return "", "", err
	}
	if conn.Kind != Kind || !c.SignsIn(creds) {
		return "", "", connectors.ErrInvalid
	}
	state := authorizationState{in.TenantID, in.ConnectionID, uuid.New(), conn.Version, c.config.Now().Add(10 * time.Minute)}
	data, err := json.Marshal(state)
	if err != nil {
		return "", "", err
	}
	sealed, err := c.config.Sealer.Seal(authorizationStatePurpose, data)
	if err != nil {
		return "", "", err
	}
	return settings.Origin + c.config.AuthorizationPath + "?" + url.Values{"state": {sealed}}.Encode(), sealed, nil
}

func (c *Connector) openState(tenant uuid.UUID, sealed string) (authorizationState, error) {
	var state authorizationState
	if c.config.Sealer == nil || len(sealed) > 4096 {
		return state, connectors.ErrInvalid
	}
	raw, err := c.config.Sealer.Unseal(authorizationStatePurpose, sealed)
	if err != nil || json.Unmarshal(raw, &state) != nil || tenant != state.Tenant || !c.config.Now().Before(state.Expires) {
		return authorizationState{}, connectors.ErrInvalid
	}
	return state, nil
}

func (c *Connector) AuthorizationTIN(ctx context.Context, tenant uuid.UUID, sealed string) (string, error) {
	state, err := c.openState(tenant, sealed)
	if err != nil {
		return "", err
	}
	return c.CompanyTIN(ctx, Session{tenant, state.Connection}, true)
}

func (c *Connector) CompleteAuthorization(ctx context.Context, in connectors.AuthorizationReturn) (connectors.Credentials, error) {
	state, err := c.openState(in.TenantID, in.State)
	if err != nil || in.ConnectionID != state.Connection {
		return nil, connectors.ErrInvalid
	}
	return c.AuthorizeSignature(ctx, Session{in.TenantID, in.ConnectionID}, in.Code, func(conn connectors.Connection) bool {
		return conn.Version == state.Version
	})
}

func (c *Connector) FreshCredentials(ctx context.Context, tenant, id uuid.UUID, check bool) (connectors.Credentials, error) {
	if check {
		_, creds, err := c.config.Connections.Get(ctx, tenant, id)
		if err != nil {
			return nil, err
		}
		if c.NeedsAuthorization(creds) {
			return nil, connectors.ErrNeedsReauth
		}
		return creds, nil
	}
	creds, err := c.token(ctx, tenant, id, "", false)
	var loginErr *loginError
	if errors.As(err, &loginErr) {
		return nil, connectors.ErrNeedsReauth
	}
	return creds, err
}

var _ connectors.ConnectionAuthorizer = (*Connector)(nil)
