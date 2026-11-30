package controllers_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/oidc/domain/entities/client"
	oidcstorage "github.com/iota-uz/iota-sdk/modules/oidc/infrastructure/oidc"
	"github.com/iota-uz/iota-sdk/modules/oidc/presentation/controllers"
	"github.com/iota-uz/iota-sdk/modules/oidc/services"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/oidcconfig"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

type memClientRepo struct {
	client.Repository
	mu      sync.Mutex
	clients map[string]client.Client
}

func newMemClientRepo() *memClientRepo {
	return &memClientRepo{clients: make(map[string]client.Client)}
}

func (r *memClientRepo) Create(_ context.Context, c client.Client) (client.Client, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.clients[c.ClientID()] = c
	return c, nil
}

func (r *memClientRepo) GetByClientID(_ context.Context, clientID string) (client.Client, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.clients[clientID]
	if !ok {
		return nil, serrors.New(serrors.NotFound, "client not found")
	}
	return c, nil
}

func newUnitOIDCController(t *testing.T) (*controllers.OIDCController, *mux.Router, *memClientRepo) {
	t.Helper()
	repo := newMemClientRepo()
	cryptoKey := base64.StdEncoding.EncodeToString(make([]byte, 32))
	storage := oidcstorage.NewStorage(repo, nil, nil, nil, nil, cryptoKey, "https://issuer.example.test/oidc", 0, 0)
	ctrl := controllers.NewOIDCController(
		storage,
		&oidcconfig.Config{IssuerURL: "https://issuer.example.test/oidc", CryptoKey: cryptoKey},
		services.NewOIDCService(repo, nil),
		nil,
		nil,
		&httpconfig.Config{},
	)
	router := mux.NewRouter()
	ctrl.Register(router)
	return ctrl, router, repo
}

func TestRFC8414DiscoveryAliasesAndMetadata(t *testing.T) {
	t.Parallel()
	_, router, _ := newUnitOIDCController(t)

	paths := []string{
		"/.well-known/oauth-authorization-server",
		"/.well-known/oauth-authorization-server/oidc",
		"/.well-known/openid-configuration",
		"/oidc/.well-known/openid-configuration",
		"/oidc/.well-known/oauth-authorization-server",
	}
	for _, p := range paths {
		t.Run(p, func(t *testing.T) {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
			require.Equal(t, http.StatusOK, rec.Code)

			var doc map[string]any
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &doc))
			assert.Equal(t, "https://issuer.example.test/oidc", doc["issuer"])
			assert.Equal(t, "https://issuer.example.test/oidc/register", doc["registration_endpoint"])
			assert.Contains(t, doc["code_challenge_methods_supported"], "S256")
			assert.Contains(t, doc["grant_types_supported"], "refresh_token")
		})
	}
}

func TestRFC7591DynamicClientRegistration(t *testing.T) {
	t.Parallel()
	ctrl, router, repo := newUnitOIDCController(t)

	t.Run("accepts public PKCE client with loopback and https redirect URIs", func(t *testing.T) {
		body := `{
			"client_name": "Claude Desktop",
			"redirect_uris": [
				"http://127.0.0.1:49152/callback",
				"http://localhost:8765/cb",
				"http://[::1]:8765/cb",
				"https://claude.ai/api/mcp/auth_callback"
			],
			"grant_types": ["authorization_code", "refresh_token"],
			"response_types": ["code"],
			"token_endpoint_auth_method": "none",
			"scope": "openid offline_access erp:read"
		}`
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/oidc/register", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)

		require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
		assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))

		var resp controllers.DCRResponse
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		assert.True(t, strings.HasPrefix(resp.ClientID, "dcr_"))
		assert.Equal(t, "none", resp.TokenEndpointAuthMethod)
		assert.Equal(t, []string{"authorization_code", "refresh_token"}, resp.GrantTypes)
		assert.Len(t, resp.RedirectURIs, 4)

		stored, err := repo.GetByClientID(context.Background(), resp.ClientID)
		require.NoError(t, err)
		assert.Equal(t, "none", stored.AuthMethod())
		assert.True(t, stored.RequirePKCE())
		assert.Nil(t, stored.ClientSecretHash())
		assert.Equal(t, []string{"openid", "offline_access", "erp:read"}, stored.Scopes())
	})

	rejectCases := []struct {
		name     string
		body     string
		wantCode string
	}{
		{
			name:     "rejects non-loopback http redirect URI",
			body:     `{"redirect_uris":["http://evil.example.com/cb"]}`,
			wantCode: "invalid_redirect_uri",
		},
		{
			name:     "rejects fragment in redirect URI",
			body:     `{"redirect_uris":["https://app.example.com/cb#frag"]}`,
			wantCode: "invalid_redirect_uri",
		},
		{
			name:     "rejects confidential auth method",
			body:     `{"redirect_uris":["http://127.0.0.1:8080/cb"],"token_endpoint_auth_method":"client_secret_basic"}`,
			wantCode: "invalid_client_metadata",
		},
		{
			name:     "rejects unsupported grant_type",
			body:     `{"redirect_uris":["http://127.0.0.1:8080/cb"],"grant_types":["client_credentials"]}`,
			wantCode: "invalid_client_metadata",
		},
		{
			name:     "rejects empty redirect_uris",
			body:     `{"redirect_uris":[]}`,
			wantCode: "invalid_redirect_uri",
		},
	}
	for _, tc := range rejectCases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/oidc/register", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			router.ServeHTTP(rec, req)
			require.Equal(t, http.StatusBadRequest, rec.Code)
			assert.Contains(t, rec.Body.String(), tc.wantCode)
		})
	}

	t.Run("disabling DCR removes registration_endpoint and returns 403", func(t *testing.T) {
		ctrl.SetDynamicClientRegistration(false)
		t.Cleanup(func() { ctrl.SetDynamicClientRegistration(true) })

		disc := httptest.NewRecorder()
		router.ServeHTTP(disc, httptest.NewRequest(http.MethodGet, "/.well-known/oauth-authorization-server", nil))
		require.Equal(t, http.StatusOK, disc.Code)
		assert.NotContains(t, disc.Body.String(), "registration_endpoint")

		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/oidc/register", strings.NewReader(`{"redirect_uris":["http://127.0.0.1:8080/cb"]}`))
		router.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusForbidden, rec.Code)
	})
}

func TestRFC8707ResourceMiddlewareRejectsInvalidTarget(t *testing.T) {
	t.Parallel()
	_, router, _ := newUnitOIDCController(t)

	form := url.Values{
		"grant_type": {"authorization_code"},
		"code":       {"abc"},
		"resource":   {"http://not-loopback.example.test/mcp"},
	}
	req := httptest.NewRequest(http.MethodPost, "/oidc/oauth/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "invalid_target")
}
