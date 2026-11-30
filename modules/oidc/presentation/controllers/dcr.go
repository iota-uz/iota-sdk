package controllers

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/iota-uz/iota-sdk/modules/oidc/domain/entities/client"
	oidcinfra "github.com/iota-uz/iota-sdk/modules/oidc/infrastructure/oidc"
)

const (
	maxDCRBodyBytes = 64 * 1024
	maxClientName   = 200
)

var defaultDCRScopes = []string{"openid", "profile", "email", "offline_access"}

// DCRRequest is the RFC 7591 Dynamic Client Registration request payload.
type DCRRequest struct {
	ClientName              string   `json:"client_name,omitempty"`
	RedirectURIs            []string `json:"redirect_uris"`
	GrantTypes              []string `json:"grant_types,omitempty"`
	ResponseTypes           []string `json:"response_types,omitempty"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method,omitempty"`
	Scope                   string   `json:"scope,omitempty"`
	ApplicationType         string   `json:"application_type,omitempty"`
}

// DCRResponse is the RFC 7591 Dynamic Client Registration response payload.
type DCRResponse struct {
	ClientID                string   `json:"client_id"`
	ClientIDIssuedAt        int64    `json:"client_id_issued_at"`
	ClientName              string   `json:"client_name"`
	RedirectURIs            []string `json:"redirect_uris"`
	GrantTypes              []string `json:"grant_types"`
	ResponseTypes           []string `json:"response_types"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
	Scope                   string   `json:"scope,omitempty"`
	ApplicationType         string   `json:"application_type,omitempty"`
}

type dcrError struct {
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description,omitempty"`
}

func (c *OIDCController) handleRegisterClient(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")

	if c.dcrDisabled {
		writeDCRError(w, http.StatusForbidden, "access_denied", "dynamic client registration is disabled")
		return
	}
	if c.oidcService == nil {
		writeDCRError(w, http.StatusInternalServerError, "server_error", "client registration service unavailable")
		return
	}

	var req DCRRequest
	dec := json.NewDecoder(io.LimitReader(r.Body, maxDCRBodyBytes))
	if err := dec.Decode(&req); err != nil {
		writeDCRError(w, http.StatusBadRequest, "invalid_client_metadata", "invalid JSON registration payload")
		return
	}

	// RFC 7591 strict policy: public PKCE-only clients only.
	authMethod := strings.TrimSpace(req.TokenEndpointAuthMethod)
	if authMethod == "" {
		authMethod = "none"
	}
	if authMethod != "none" {
		writeDCRError(w, http.StatusBadRequest, "invalid_client_metadata", "only public PKCE clients with token_endpoint_auth_method=\"none\" are supported")
		return
	}

	grantTypes := req.GrantTypes
	if len(grantTypes) == 0 {
		grantTypes = []string{"authorization_code"}
	}
	if !validateDCRGrantTypes(grantTypes) {
		writeDCRError(w, http.StatusBadRequest, "invalid_client_metadata", "grant_types must be a non-empty subset of [authorization_code, refresh_token] including authorization_code")
		return
	}

	responseTypes := req.ResponseTypes
	if len(responseTypes) == 0 {
		responseTypes = []string{"code"}
	}
	for _, rt := range responseTypes {
		if rt != "code" {
			writeDCRError(w, http.StatusBadRequest, "invalid_client_metadata", "only response_type \"code\" is supported")
			return
		}
	}

	if len(req.RedirectURIs) == 0 {
		writeDCRError(w, http.StatusBadRequest, "invalid_redirect_uri", "at least one redirect_uri is required")
		return
	}
	redirectURIs := make([]string, 0, len(req.RedirectURIs))
	for _, rawURI := range req.RedirectURIs {
		trimmed := strings.TrimSpace(rawURI)
		if errMsg := validateDCRRedirectURI(trimmed); errMsg != "" {
			writeDCRError(w, http.StatusBadRequest, "invalid_redirect_uri", errMsg)
			return
		}
		if !slices.Contains(redirectURIs, trimmed) {
			redirectURIs = append(redirectURIs, trimmed)
		}
	}

	appType := strings.TrimSpace(req.ApplicationType)
	if appType == "" {
		appType = "native"
	}
	if appType != "native" && appType != "web" {
		writeDCRError(w, http.StatusBadRequest, "invalid_client_metadata", "application_type must be \"native\" or \"web\"")
		return
	}

	clientName := strings.TrimSpace(req.ClientName)
	if clientName == "" {
		clientName = "MCP Client"
	}
	if len([]rune(clientName)) > maxClientName {
		writeDCRError(w, http.StatusBadRequest, "invalid_client_metadata", "client_name is too long")
		return
	}

	scopes := strings.Fields(req.Scope)
	if len(scopes) == 0 {
		if len(c.dcrDefaultScopes) > 0 {
			scopes = slices.Clone(c.dcrDefaultScopes)
		} else {
			scopes = slices.Clone(defaultDCRScopes)
		}
	}

	clientID, err := generateDCRClientID()
	if err != nil {
		writeDCRError(w, http.StatusInternalServerError, "server_error", "failed to generate client_id")
		return
	}

	newClient := client.New(
		clientID,
		clientName,
		appType,
		redirectURIs,
		client.WithAuthMethod("none"),
		client.WithRequirePKCE(true),
		client.WithGrantTypes(grantTypes),
		client.WithResponseTypes(responseTypes),
		client.WithScopes(scopes),
	)

	if _, err := c.oidcService.CreateClient(r.Context(), newClient); err != nil {
		writeDCRError(w, http.StatusInternalServerError, "server_error", "failed to persist registered client")
		return
	}

	resp := DCRResponse{
		ClientID:                clientID,
		ClientIDIssuedAt:        time.Now().Unix(),
		ClientName:              clientName,
		RedirectURIs:            redirectURIs,
		GrantTypes:              grantTypes,
		ResponseTypes:           responseTypes,
		TokenEndpointAuthMethod: "none",
		Scope:                   strings.Join(scopes, " "),
		ApplicationType:         appType,
	}
	body, err := json.Marshal(resp)
	if err != nil {
		writeDCRError(w, http.StatusInternalServerError, "server_error", "failed to encode response")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_, _ = w.Write(body)
}

func validateDCRGrantTypes(grants []string) bool {
	hasAuthCode := false
	for _, g := range grants {
		switch g {
		case "authorization_code":
			hasAuthCode = true
		case "refresh_token":
		default:
			return false
		}
	}
	return hasAuthCode
}

func validateDCRRedirectURI(raw string) string {
	if raw == "" || strings.Contains(raw, "#") {
		return "redirect_uri must be an absolute URI without a fragment"
	}
	u, err := url.Parse(raw)
	if err != nil || !u.IsAbs() || u.Host == "" || u.User != nil || u.Fragment != "" {
		return "redirect_uri must be a valid absolute URI"
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return ""
	case "http":
		if oidcinfra.IsLoopbackHost(u.Hostname()) {
			return ""
		}
		return "http redirect_uri is only permitted for loopback hosts (127.0.0.1, localhost, [::1])"
	default:
		return "redirect_uri must use https or loopback http"
	}
}

func generateDCRClientID() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return "dcr_" + base64.RawURLEncoding.EncodeToString(buf), nil
}

func writeDCRError(w http.ResponseWriter, status int, code, desc string) {
	body, err := json.Marshal(dcrError{
		Error:            code,
		ErrorDescription: desc,
	})
	if err != nil {
		http.Error(w, `{"error":"server_error"}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
