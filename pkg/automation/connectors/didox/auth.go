package didox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/iota-uz/iota-sdk/pkg/automation/catalog"
	"github.com/iota-uz/iota-sdk/pkg/automation/code"
	"github.com/iota-uz/iota-sdk/pkg/automation/connectors"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/manifest"
)

const (
	userKey       = "user_key"
	expiresAt     = "user_key_expires_at"
	passwordAuth  = "password"
	signatureAuth = "eimzo"
	tokenTTL      = 6 * time.Hour
	refreshAhead  = 30 * time.Minute
)

const credentialSchema = `{
	"type":"object",
	"additionalProperties":false,
	"required":["tin","auth"],
	"properties":{
		"tin":{"type":"string","pattern":"^([0-9]{9}|[0-9]{14})$","x-label":{"en":"TIN or PINFL","ru":"ИНН или ПИНФЛ","uz":"STIR yoki JSHSHIR"}},
		"auth":{"type":"string","enum":["password","eimzo"],"default":"password","x-label":{"en":"Sign-in method","ru":"Способ входа","uz":"Kirish usuli"}},
		"password":{"type":"string","x-secret":true,"x-authorization-only":true,"x-label":{"en":"Didox password","ru":"Пароль Didox","uz":"Didox paroli"}},
		"company_tin":{"type":"string","pattern":"^[0-9]{9}$","x-label":{"en":"Company TIN","ru":"ИНН компании","uz":"Kompaniya STIR"}},
		"locale":{"type":"string","enum":["ru","uz"],"default":"ru","x-label":{"en":"Document language","ru":"Язык документов","uz":"Hujjat tili"}},
		"user_key":{"type":"string","x-secret":true,"x-authorization-only":true,"x-internal":true},
		"user_key_expires_at":{"type":"string","x-secret":true,"x-authorization-only":true,"x-internal":true},
		"company_name":{"type":"string","x-internal":true},
		"login_blocked":{"type":"string","x-internal":true}
	}
}`

var tinPattern = regexp.MustCompile(`^(?:[0-9]{9}|[0-9]{14})$`)

func (c *Connector) Kind() catalog.ConnectorKind { return Kind }

func (c *Connector) Descriptor() connectors.Descriptor {
	return connectors.Descriptor{
		Kind: Kind, Title: manifest.Label{"en": "Didox", "ru": "Didox", "uz": "Didox"},
		Description: manifest.Label{"en": "Exchange electronic documents", "ru": "Обмен электронными документами", "uz": "Elektron hujjatlar almashinuvi"},
		Category:    connectors.CategoryDocuments, Auth: connectors.AuthCustom, Platform: connectors.PlatformNone,
		Credentials: json.RawMessage(credentialSchema), Inbound: true,
	}
}

func parseCredentials(raw connectors.Credentials) (Credentials, error) {
	p := Credentials{TIN: raw["tin"], Auth: raw["auth"], Password: raw["password"], CompanyTIN: raw["company_tin"], Locale: raw["locale"]}
	if p.Locale == "" {
		p.Locale = "ru"
	}
	if !tinPattern.MatchString(p.TIN) || p.CompanyTIN != "" && (len(p.CompanyTIN) != 9 || !tinPattern.MatchString(p.CompanyTIN)) ||
		(p.Auth != passwordAuth && p.Auth != signatureAuth) || (p.Auth == passwordAuth && p.Password == "") ||
		(p.Locale != "ru" && p.Locale != "uz") {
		return Credentials{}, callError(catalog.CallInvalidRequest, "Check the Didox sign-in settings")
	}
	return p, nil
}

func (p Credentials) company() string {
	if p.CompanyTIN != "" {
		return p.CompanyTIN
	}
	return p.TIN
}

type loginReply struct {
	Token     string `json:"token"`
	Name      string `json:"name"`
	Companies []struct {
		TaxID string `json:"taxId"`
		Name  string `json:"name"`
	} `json:"related_companies"`
}

type loginError struct {
	*catalog.CallError
	status connectors.ConnectionStatus
	reason string
}

func (f *loginError) Unwrap() error { return f.CallError }

func (c *Connector) login(ctx context.Context, id uuid.UUID, p Credentials, signature string) (loginReply, error) {
	mode := passwordAuth
	body := map[string]string{"password": p.Password}
	if p.Auth == signatureAuth {
		if signature == "" {
			return loginReply{}, reauth()
		}
		mode, body = "token", map[string]string{"signature": signature}
	}
	first, err := c.loginRequest(ctx, id, "", p.Locale, "/v1/auth/"+p.TIN+"/"+mode+"/"+p.Locale, body)
	if err != nil || p.CompanyTIN == "" {
		return first, err
	}
	company, err := c.loginRequest(ctx, id, first.Token, p.Locale, "/v1/auth/company/"+p.CompanyTIN+"/login/"+p.Locale, nil)
	if err != nil {
		return loginReply{}, err
	}
	if company.Name == "" {
		for _, candidate := range first.Companies {
			if candidate.TaxID == p.CompanyTIN {
				company.Name = candidate.Name
				break
			}
		}
	}
	return company, nil
}

func (c *Connector) loginRequest(ctx context.Context, id uuid.UUID, key, locale, path string, body map[string]string) (loginReply, error) {
	var payload any
	if body != nil {
		payload = body
	}
	res, err := c.raw(ctx, id, key, locale, request{method: http.MethodPost, path: path, body: payload, mutation: true})
	if err != nil {
		var failure *catalog.CallError
		if body["password"] != "" && errors.As(err, &failure) && failure.Code == catalog.CallOutcomeUnknown {
			return loginReply{}, reauth()
		}
		return loginReply{}, err
	}
	switch res.status {
	case http.StatusLocked, http.StatusTooManyRequests:
		return loginReply{}, &loginError{callError(catalog.CallUnauthorized, "The Didox account is locked. Contact Didox support"), connectors.StatusError, "account_locked"}
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusUnprocessableEntity:
		return loginReply{}, reauth()
	}
	if err := res.err(); err != nil {
		return loginReply{}, err
	}
	var result loginReply
	if json.Unmarshal(res.body, &result) != nil || strings.TrimSpace(result.Token) == "" || strings.ContainsAny(result.Token, "\r\n") {
		return loginReply{}, callError(catalog.CallUnavailable, "Invalid Didox sign-in response")
	}
	return result, nil
}

func reauth() *loginError {
	return &loginError{callError(catalog.CallUnauthorized, "Reconnect the Didox company in Integrations"), connectors.StatusNeedsReauth, "didox_reauth"}
}

func (c *Connector) verify(ctx context.Context, id uuid.UUID, p Credentials, token string) error {
	res, err := c.raw(ctx, id, token, p.Locale, request{method: http.MethodGet, path: "/v2/documents/statistics/all", query: map[string][]string{"owner": {"1"}}, retry: true})
	if err != nil {
		return err
	}
	return res.err()
}

func (c *Connector) identity(p Credentials, name string, secrets ...string) connectors.Identity {
	name = c.mask(name, secrets...)
	return connectors.Identity{External: p.company(), Display: strings.TrimSpace(p.company() + " " + name), Kind: connectors.IdentityCompany}
}

func (c *Connector) Test(ctx context.Context, creds connectors.Credentials) (connectors.Identity, error) {
	p, err := parseCredentials(creds)
	if err != nil {
		return connectors.Identity{}, err
	}
	if p.Auth == signatureAuth {
		if creds[userKey] == "" {
			return connectors.Identity{}, reauth()
		}
		if err := c.verify(ctx, uuid.Nil, p, creds[userKey]); err != nil {
			return connectors.Identity{}, err
		}
		return c.identity(p, creds["company_name"], creds[userKey]), nil
	}
	return c.checkNewCredentials(ctx, creds)
}

// checkNewCredentials caches the token in the credentials that Integrations saves.
func (c *Connector) checkNewCredentials(ctx context.Context, creds connectors.Credentials) (connectors.Identity, error) {
	p, err := parseCredentials(creds)
	if err != nil {
		return connectors.Identity{}, err
	}
	result, err := c.login(ctx, uuid.Nil, p, "")
	if err != nil {
		return connectors.Identity{}, err
	}
	if err := c.verify(ctx, uuid.Nil, p, result.Token); err != nil {
		return connectors.Identity{}, err
	}
	c.setLogin(creds, result)
	return c.identity(p, result.Name, p.Password, result.Token), nil
}

func (c *Connector) setLogin(creds connectors.Credentials, result loginReply) {
	delete(creds, "login_blocked")
	creds[userKey] = result.Token
	creds[expiresAt] = c.config.Now().UTC().Add(tokenTTL).Format(time.RFC3339)
	creds["company_name"] = c.mask(result.Name, creds["password"], result.Token)
}

type reconciliationContextKey struct{}

func (c *Connector) token(ctx context.Context, tenant, id uuid.UUID, refused string, markOnly bool) (connectors.Credentials, error) {
	if c.config.Connections == nil || id == uuid.Nil {
		return nil, callError(catalog.CallUnavailable, "Didox connection storage is unavailable")
	}
	var loginErr error
	parent := context.WithoutCancel(ctx)
	if ctx.Value(reconciliationContextKey{}) != nil {
		// Reconciliation already detached from the browser and has its own deadline.
		parent = ctx
	}
	locked, cancel := context.WithTimeout(parent, 25*time.Second)
	defer cancel()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	_, creds, err := c.config.Connections.UpdateCredentials(locked, tenant, id, func(conn connectors.Connection, creds connectors.Credentials) (*connectors.CredentialChange, error) {
		if conn.Kind != Kind || conn.Status != connectors.StatusConnected {
			if conn.StatusReason == "account_locked" {
				return nil, &loginError{callError(catalog.CallUnauthorized, "The Didox account is locked. Contact Didox support"), connectors.StatusError, "account_locked"}
			}
			return nil, reauth()
		}
		p, err := parseCredentials(creds)
		if err != nil {
			return nil, err
		}
		exp, _ := time.Parse(time.RFC3339, creds[expiresAt])
		lead := refreshAhead
		if p.Auth == signatureAuth {
			lead = 0
		}
		if creds[userKey] != "" && creds[userKey] != refused && (markOnly || c.config.Now().Add(lead).Before(exp)) {
			return nil, nil //nolint:nilnil // UpdateCredentials uses nil to leave the cached credentials in place.
		}
		var result loginReply
		if creds["login_blocked"] == "account_locked" {
			loginErr = &loginError{callError(catalog.CallUnauthorized, "The Didox account is locked. Contact Didox support"), connectors.StatusError, "account_locked"}
		} else if creds["login_blocked"] != "" || markOnly || p.Auth == signatureAuth {
			loginErr = reauth()
		} else if ctx.Err() == nil {
			result, loginErr = c.login(locked, id, p, "")
		} else {
			loginErr = ctx.Err()
		}
		var failed *loginError
		switch {
		case errors.As(loginErr, &failed):
			delete(creds, userKey)
			delete(creds, expiresAt)
			creds["login_blocked"] = failed.reason
			return &connectors.CredentialChange{Credentials: creds, Status: failed.status, StatusReason: failed.reason, SecretFields: didoxSecret}, nil
		case loginErr != nil:
			return nil, loginErr
		default:
			c.setLogin(creds, result)
			identity := c.identity(p, result.Name, p.Password, result.Token)
			return &connectors.CredentialChange{Credentials: creds, Identity: &identity, SecretFields: didoxSecret}, nil
		}
	})
	if err != nil {
		return nil, err
	}
	return creds, loginErr
}

func (c *Connector) authorized(ctx context.Context, tenant, id uuid.UUID, in request) (response, connectors.Credentials, error) {
	creds, err := c.token(ctx, tenant, id, "", false)
	if err != nil {
		return response{}, nil, err
	}
	res, used, err := c.withToken(ctx, tenant, id, creds, in)
	if err == nil && res.status == http.StatusUnauthorized {
		creds, err = c.token(ctx, tenant, id, used[userKey], false)
		if err != nil {
			return response{}, nil, err
		}
		res, used, err = c.withToken(ctx, tenant, id, creds, in)
		if err == nil && res.status == http.StatusUnauthorized {
			if _, markErr := c.token(ctx, tenant, id, used[userKey], true); markErr != nil {
				return res, used, markErr
			}
		}
	}
	if err == nil {
		err = c.responseError(res, used)
	}
	return res, used, err
}

// The row lock covers the provider request across all replicas and prevents
// authorization from changing between reading a token and sending the request.
func (c *Connector) withToken(ctx context.Context, tenant, id uuid.UUID, expected connectors.Credentials, in request) (response, connectors.Credentials, error) {
	var res response
	var requestErr error
	_, used, storeErr := c.config.Connections.UpdateCredentials(ctx, tenant, id, func(conn connectors.Connection, current connectors.Credentials) (*connectors.CredentialChange, error) {
		if conn.Kind != Kind || conn.Status != connectors.StatusConnected || current[userKey] == "" ||
			current["tin"] != expected["tin"] || current["company_tin"] != expected["company_tin"] {
			return nil, reauth()
		}
		p, err := parseCredentials(current)
		if err != nil {
			return nil, err
		}
		res, requestErr = c.raw(ctx, id, current[userKey], p.Locale, in)
		return nil, nil //nolint:nilnil // The provider request uses the row lock without changing credentials.
	})
	if requestErr != nil {
		return res, used, requestErr
	}
	if storeErr != nil {
		// The row-lock transaction has no writes. A failed COMMIT may not
		// hide a known provider result of a non-idempotent request.
		if res.status != 0 && in.mutation {
			return res, expected, nil
		}
		return response{}, nil, storeErr
	}
	return res, used, nil
}

func (c *Connector) masker(secrets ...string) code.Masker {
	entries := map[string]string{"partner": c.config.Platform.PartnerToken}
	for i, secret := range secrets {
		entries[fmt.Sprint(i)] = secret
	}
	return code.NewMasker(entries)
}

func (c *Connector) mask(value string, secrets ...string) string {
	return c.masker(secrets...).Mask(value)
}

func (c *Connector) PrepareCredentialChange(current, next connectors.Credentials) (bool, bool, error) {
	if _, err := parseCredentials(next); err != nil {
		return false, false, err
	}
	loginChanged := current["tin"] != next["tin"] || current["auth"] != next["auth"] || current["password"] != next["password"]
	changed := loginChanged || current["company_tin"] != next["company_tin"]
	if changed {
		delete(next, userKey)
		delete(next, expiresAt)
		delete(next, "company_name")
	}
	if loginChanged {
		delete(next, "login_blocked")
	}
	if next["auth"] == signatureAuth {
		delete(next, "password")
	}
	return changed, next["auth"] == passwordAuth && next["login_blocked"] == "", nil
}

func (c *Connector) CheckSavedCredentials(ctx context.Context, tenant, id uuid.UUID) (connectors.Identity, error) {
	if c.config.Connections == nil {
		return connectors.Identity{}, connectors.ErrNotConfigured
	}
	conn, saved, err := c.config.Connections.Get(ctx, tenant, id)
	if err != nil {
		return connectors.Identity{}, err
	}
	if conn.Kind == Kind && conn.Status == connectors.StatusDisabled {
		p, err := parseCredentials(saved)
		if err != nil {
			return connectors.Identity{}, err
		}
		expires, _ := time.Parse(time.RFC3339, saved[expiresAt])
		if saved[userKey] == "" || saved["login_blocked"] != "" || !c.config.Now().Before(expires) {
			return connectors.Identity{}, connectors.ErrNeedsReauth
		}
		if err := c.verify(ctx, id, p, saved[userKey]); err != nil {
			if refused(err) {
				return connectors.Identity{}, connectors.ErrNeedsReauth
			}
			return connectors.Identity{}, err
		}
		return c.identity(p, saved["company_name"], p.Password, saved[userKey]), nil
	}
	res, creds, err := c.authorized(ctx, tenant, id, request{
		method: http.MethodGet, path: "/v2/documents/statistics/all", query: map[string][]string{"owner": {"1"}}, retry: true,
	})
	if err != nil {
		if refused(err) {
			return connectors.Identity{}, connectors.ErrNeedsReauth
		}
		return connectors.Identity{}, err
	}
	if err := res.err(); err != nil {
		return connectors.Identity{}, err
	}
	p, _ := parseCredentials(creds)
	return c.identity(p, creds["company_name"], p.Password, creds[userKey]), nil
}

var _ connectors.SavedCredentialChecker = (*Connector)(nil)

func didoxSecret(field string) bool {
	return field == "password" || field == userKey || field == expiresAt
}
