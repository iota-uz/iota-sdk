// Package controllers provides this package.
package controllers

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/gorilla/mux"
	zoidc "github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	coreservices "github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/modules/oidc/infrastructure/oidc"
	oidcservices "github.com/iota-uz/iota-sdk/modules/oidc/services"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/oidcconfig"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	"github.com/iota-uz/iota-sdk/pkg/shared"
)

// CallbackQueryDTO represents the query parameters for the OIDC callback endpoint
type CallbackQueryDTO struct {
	ID string `form:"id"`
}

type OIDCController struct {
	storage          *oidc.Storage
	oidcCfg          *oidcconfig.Config
	httpCfg          *httpconfig.Config
	oidcService      *oidcservices.OIDCService
	sessionSvc       *coreservices.SessionService
	browserSessions  *coreservices.BrowserSessionService
	provider         op.OpenIDProvider
	dcrDisabled      bool
	dcrDefaultScopes []string
}

// SetDynamicClientRegistration enables or disables RFC 7591 Dynamic Client Registration
// (POST /oidc/register) and its registration_endpoint discovery advertisement.
func (c *OIDCController) SetDynamicClientRegistration(enabled bool) {
	c.dcrDisabled = !enabled
}

// SetDCRDefaultScopes sets the default scopes granted to dynamically registered clients
// when the registration request omits scope.
func (c *OIDCController) SetDCRDefaultScopes(scopes []string) {
	c.dcrDefaultScopes = slices.Clone(scopes)
}

func NewOIDCController(
	storage *oidc.Storage,
	oidcCfg *oidcconfig.Config,
	oidcService *oidcservices.OIDCService,
	sessionService *coreservices.SessionService,
	browserSessions *coreservices.BrowserSessionService,
	httpCfg *httpconfig.Config,
) *OIDCController {
	if browserSessions != nil {
		browserSessions.SetAuthorizationRequestValidator(oidcService)
	}
	return &OIDCController{
		storage:         storage,
		oidcCfg:         oidcCfg,
		httpCfg:         httpCfg,
		oidcService:     oidcService,
		sessionSvc:      sessionService,
		browserSessions: browserSessions,
	}
}

func (c *OIDCController) Descriptor() application.ControllerDescriptor {
	return application.Descriptor("oidc.oidc", 0, application.Route("", "/oidc"))
}

// Register mounts the OIDC provider router and custom routes
func (c *OIDCController) Register(r *mux.Router) {
	// Convert base64-encoded crypto key to [32]byte array
	var cryptoKey [32]byte
	// Decode base64 crypto key
	decodedKey, err := base64.StdEncoding.DecodeString(c.oidcCfg.CryptoKey)
	if err != nil {
		panic(fmt.Sprintf("Failed to decode crypto key (must be base64-encoded): %v", err))
	}
	if len(decodedKey) != 32 {
		panic(fmt.Sprintf("Crypto key must be exactly 32 bytes after base64 decoding, got %d bytes", len(decodedKey)))
	}
	copy(cryptoKey[:], decodedKey)

	// Initialize zitadel OIDC provider configuration
	providerConfig := &op.Config{
		CryptoKey:                cryptoKey,
		DefaultLogoutRedirectURI: "/",
		CodeMethodS256:           true, // Enable PKCE with S256
		// Clients registered with the refresh_token grant (and offline_access)
		// get refresh tokens; without this the token endpoint refuses them.
		GrantTypeRefreshToken: true,
	}

	// Initialize zitadel OIDC provider
	provider, err := op.NewProvider(
		providerConfig,
		c.storage,
		op.StaticIssuer(c.oidcCfg.IssuerURL),
		op.WithAccessTokenKeySet(c.storage.AccessTokenKeySet()),
		op.WithCrypto(codeCrypto{op.NewAESCrypto(cryptoKey)}),
		// op.WithAllowInsecure() can be added for development without HTTPS
	)
	if err != nil {
		panic(fmt.Sprintf("Failed to initialize OIDC provider: %v", err))
	}

	c.provider = provider

	// Mount OIDC provider routes (all routes are intentionally public)
	//
	// IMPORTANT: No authorization middleware is applied to these routes because:
	// - /.well-known/openid-configuration is a public discovery endpoint (OAuth 2.0 spec)
	// - /oidc/authorize is the public authorization endpoint (requires client_id but not auth)
	// - /oidc/token is the public token endpoint (authenticated via client credentials)
	// - /oidc/userinfo requires Bearer token in Authorization header (self-protected)
	// - /oidc/keys is a public JWKS endpoint for verifying JWT signatures
	// - /oidc/revoke is the public token revocation endpoint (authenticated via client credentials)
	// - /oidc/end_session is the public logout endpoint
	//
	// Security is enforced via:
	// 1. Client authentication (client_id + client_secret or PKCE)
	// 2. Bearer token validation (for /userinfo)
	// 3. Authorization code flow validation
	// 4. Redirect URI validation
	//
	// This provides:
	// - /.well-known/openid-configuration (discovery endpoint)
	// - /authorize (authorization endpoint)
	// - /oauth/token (token endpoint)
	// - /userinfo (userinfo endpoint)
	// - /keys (JWKS endpoint)
	// - /revoke (revocation endpoint)
	// - /end_session (logout endpoint)
	// - /callback (auth callback after login)
	// RFC 8414 & OIDC Discovery endpoints (including path-based alias for /oidc issuer).
	// Registered before catch-all handlers so every discovery path serves consistent metadata
	// with registration_endpoint and S256 PKCE support.
	r.HandleFunc("/.well-known/oauth-authorization-server", c.handleDiscovery).Methods(http.MethodGet)
	r.HandleFunc("/.well-known/oauth-authorization-server/oidc", c.handleDiscovery).Methods(http.MethodGet)
	r.HandleFunc("/.well-known/openid-configuration", c.handleDiscovery).Methods(http.MethodGet)
	r.HandleFunc("/oidc/.well-known/openid-configuration", c.handleDiscovery).Methods(http.MethodGet)
	r.HandleFunc("/oidc/.well-known/oauth-authorization-server", c.handleDiscovery).Methods(http.MethodGet)
	r.PathPrefix("/.well-known/").Handler(provider)

	// Register custom handlers BEFORE catch-all /oidc/ handler to avoid being shadowed.
	middleware.CSRFExemptRoute(r.HandleFunc("/oidc/register", c.handleRegisterClient).Methods(http.MethodPost))
	r.HandleFunc("/oidc/authorize/callback", c.handleCallback).Methods(http.MethodGet)
	r.HandleFunc("/oidc/authorize/select", c.handleAccountSelection).Methods(http.MethodPost)

	// Register catch-all OIDC provider routes last, wrapped to extract RFC 8707 resource indicators.
	// Clients on other origins post to them (authorize, token, end_session); the provider identifies
	// the caller by what the request carries and never by a browser session.
	middleware.CSRFExemptRoute(r.PathPrefix("/oidc/").Handler(c.withResourceIndicators(http.StripPrefix("/oidc", provider))))
}

// codeCrypto encrypts authorization codes only. The library decrypts a token
// to recognize an opaque access token, without authentication: a refresh token
// may decrypt to something that looks like one. Every access token is a JWT,
// so nothing is decrypted.
type codeCrypto struct{ op.Crypto }

func (codeCrypto) Decrypt(string) (string, error) {
	return "", errors.New("opaque access tokens are not issued")
}

func (c *OIDCController) handleDiscovery(w http.ResponseWriter, r *http.Request) {
	ctx := op.ContextWithIssuer(r.Context(), c.oidcCfg.IssuerURL)
	cfg := op.CreateDiscoveryConfig(ctx, c.provider, c.storage)
	if !slices.Contains(cfg.CodeChallengeMethodsSupported, zoidc.CodeChallengeMethodS256) {
		cfg.CodeChallengeMethodsSupported = append(cfg.CodeChallengeMethodsSupported, zoidc.CodeChallengeMethodS256)
	}
	if !c.dcrDisabled {
		cfg.RegistrationEndpoint = strings.TrimRight(c.oidcCfg.IssuerURL, "/") + "/register"
	}
	body, err := json.Marshal(cfg)
	if err != nil {
		http.Error(w, "failed to encode discovery metadata", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body)
}

func (c *OIDCController) withResourceIndicators(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawResources := collectResourceParams(r)
		if len(rawResources) > 0 {
			var allowed []string
			if c.storage != nil {
				allowed = c.storage.AllowedResources()
			}
			valid, err := oidc.ValidateResourceIndicators(rawResources, allowed)
			if err != nil {
				writeDCRError(w, http.StatusBadRequest, "invalid_target", err.Error())
				return
			}
			r = r.WithContext(oidc.WithRequestedResources(r.Context(), valid...))
		}
		next.ServeHTTP(w, r)
	})
}

func collectResourceParams(r *http.Request) []string {
	var out []string
	if vals := r.URL.Query()["resource"]; len(vals) > 0 {
		out = append(out, vals...)
	}
	if r.Method == http.MethodPost && strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/x-www-form-urlencoded") {
		if err := r.ParseForm(); err == nil {
			if vals := r.PostForm["resource"]; len(vals) > 0 {
				out = append(out, vals...)
			}
		}
	}
	return out
}

func (c *OIDCController) handleAccountSelection(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid account selection", http.StatusBadRequest)
		return
	}
	authRequestID := r.URL.Query().Get("auth_request")
	authReq, err := c.oidcService.GetAuthRequest(r.Context(), authRequestID)
	if err != nil || authReq.IsExpired() || authReq.IsAuthenticated() || authReq.IsCodeUsed() || authReq.Code() != nil {
		http.Error(w, "This authorization request is no longer valid. Return to the application and start again.", http.StatusBadRequest)
		return
	}

	browserSession, err := c.browserSessions.Activate(w, r, r.FormValue("SessionReference"))
	if err != nil || !browserSession.Session.IsActive() {
		shared.SetFlash(w, "error", []byte("That account session expired. Sign in again or choose another account."))
		http.Redirect(w, r, "/login?auth_request="+url.QueryEscape(authRequestID), http.StatusSeeOther)
		return
	}
	if err := c.oidcService.CompleteAuthRequest(
		r.Context(),
		authRequestID,
		int(browserSession.Session.UserID()),
		browserSession.Session.TenantID(),
	); err != nil {
		http.Error(w, "This authorization request is no longer valid. Return to the application and start again.", http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/oidc/authorize/callback?id="+url.QueryEscape(authRequestID), http.StatusSeeOther)
}

// handleCallback completes the authorization flow after successful login
func (c *OIDCController) handleCallback(w http.ResponseWriter, r *http.Request) {
	logger := composables.UseLogger(r.Context())

	// Parse query parameters using UseQuery pattern
	query, err := composables.UseQuery(&CallbackQueryDTO{}, r)
	if err != nil {
		logger.WithError(err).Error("Failed to parse callback query parameters")
		http.Error(w, "Invalid query parameters", http.StatusBadRequest)
		return
	}

	if query.ID == "" {
		logger.Error("Missing auth request ID in callback")
		http.Error(w, "Missing auth request ID", http.StatusBadRequest)
		return
	}

	// Get auth request to validate it exists and is authenticated
	authReq, err := c.oidcService.GetAuthRequest(r.Context(), query.ID)
	if err != nil {
		logger.WithError(err).Error("Failed to get auth request")
		http.Error(w, "Invalid auth request", http.StatusBadRequest)
		return
	}
	if authReq.IsExpired() || authReq.IsCodeUsed() || authReq.Code() != nil {
		http.Error(w, "This authorization request is no longer valid. Return to the application and start again.", http.StatusBadRequest)
		return
	}

	// Complete auth request from active session if not already authenticated.
	// This ensures users finish 2FA before OIDC authorization can proceed.
	if !authReq.IsAuthenticated() {
		browserSession, err := c.browserSessions.Active(w, r)
		if err != nil {
			logger.WithError(err).Error("Failed to load session for OIDC callback")
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		sess := browserSession.Session

		if sess.Status() != session.StatusActive {
			logger.Error("Session not active for OIDC callback", "status", sess.Status())
			http.Error(w, "Auth request not authenticated", http.StatusUnauthorized)
			return
		}

		if err := c.oidcService.CompleteAuthRequest(r.Context(), query.ID, int(sess.UserID()), sess.TenantID()); err != nil {
			logger.WithError(err).Error("Failed to complete auth request from session")
			http.Error(w, "Invalid auth request", http.StatusBadRequest)
			return
		}
	}

	// Resume the stored authorization request through the provider callback.
	// The public authorize endpoint expects the original OIDC parameters and
	// cannot resume an existing request from its internal ID.
	op.AuthorizeCallback(w, r, c.provider)
}
