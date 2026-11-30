package oidc

import (
	"context"
	"crypto/rsa"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	zoidc "github.com/zitadel/oidc/v3/pkg/oidc"

	"github.com/iota-uz/iota-sdk/modules/oidc/domain/entities/authrequest"
	"github.com/iota-uz/iota-sdk/modules/oidc/domain/entities/client"
)

type stubAuthRequestRepo struct {
	authrequest.Repository
	byID   map[uuid.UUID]authrequest.AuthRequest
	byCode map[string]authrequest.AuthRequest
}

func newStubAuthRequestRepo() *stubAuthRequestRepo {
	return &stubAuthRequestRepo{
		byID:   make(map[uuid.UUID]authrequest.AuthRequest),
		byCode: make(map[string]authrequest.AuthRequest),
	}
}

func (r *stubAuthRequestRepo) Create(_ context.Context, req authrequest.AuthRequest) error {
	r.byID[req.ID()] = req
	if req.Code() != nil {
		r.byCode[*req.Code()] = req
	}
	return nil
}

func (r *stubAuthRequestRepo) GetByCode(_ context.Context, code string) (authrequest.AuthRequest, error) {
	return r.byCode[code], nil
}

func (r *stubAuthRequestRepo) MarkCodeUsed(_ context.Context, _ string) error { return nil }
func (r *stubAuthRequestRepo) Delete(_ context.Context, id uuid.UUID) error {
	delete(r.byID, id)
	return nil
}

func TestValidateResourceIndicator(t *testing.T) {
	valid := []struct {
		in   string
		want string
	}{
		{"https://erp.example.test/mcp", "https://erp.example.test/mcp"},
		{"HTTPS://ERP.EXAMPLE.TEST/mcp/", "https://erp.example.test/mcp"},
		{"http://127.0.0.1:8080/mcp", "http://127.0.0.1:8080/mcp"},
		{"http://localhost:3000/mcp", "http://localhost:3000/mcp"},
		{"http://[::1]:8080/mcp", "http://[::1]:8080/mcp"},
	}
	for _, tc := range valid {
		got, err := ValidateResourceIndicator(tc.in, nil)
		require.NoError(t, err, tc.in)
		assert.Equal(t, tc.want, got)
	}

	invalid := []string{
		"",
		"not-a-uri",
		"http://erp.example.test/mcp",
		"https://erp.example.test/mcp#frag",
		"https://user:pass@erp.example.test/mcp",
		"javascript:alert(1)",
	}
	for _, bad := range invalid {
		_, err := ValidateResourceIndicator(bad, nil)
		require.Error(t, err, bad)
	}

	// Allowlist enforcement.
	_, err := ValidateResourceIndicator("https://erp.example.test/mcp", []string{"https://erp.example.test/mcp"})
	require.NoError(t, err)
	_, err = ValidateResourceIndicator("https://other.example.test/mcp", []string{"https://erp.example.test/mcp"})
	require.Error(t, err)
}

func TestStorage_RFC8707ResourceIncludedInAccessAndRefreshAudience(t *testing.T) {
	const mcpResource = "https://erp.example.test/mcp"
	c := client.New("mcp-client", "MCP", "native", []string{"http://127.0.0.1:9999/cb"}, client.WithAuthMethod("none"))
	storage, tokenRepo, key := newLifetimeTestStorage(t, map[string]client.Client{"mcp-client": c}, time.Hour, 24*time.Hour)
	authRepo := newStubAuthRequestRepo()
	storage.authRequestRepo = authRepo

	// 1. Resource passed on authorize request is remembered through AuthRequestByCode.
	authCtx := WithRequestedResources(context.Background(), mcpResource)
	created, err := storage.CreateAuthRequest(authCtx, &zoidc.AuthRequest{
		ClientID:     "mcp-client",
		RedirectURI:  "http://127.0.0.1:9999/cb",
		Scopes:       []string{"openid", "offline_access", "erp:read"},
		ResponseType: zoidc.ResponseTypeCode,
	}, "")
	require.NoError(t, err)
	assert.Equal(t, []string{"mcp-client", mcpResource}, created.GetAudience())

	authID := uuid.MustParse(created.GetID())
	authRepo.byCode["code-1"] = authRepo.byID[authID].CompleteAuthentication(42, uuid.New())

	byCode, err := storage.AuthRequestByCode(context.Background(), "code-1")
	require.NoError(t, err)
	assert.Equal(t, []string{"mcp-client", mcpResource}, byCode.GetAudience())

	// 2. Resource passed on token request is merged into JWT aud AND persisted on refresh token.
	tokenCtx := WithRequestedResources(context.Background(), "https://erp.example.test/mcp/")
	req := lifetimeTokenReq{
		subject:  "42",
		clientID: "mcp-client",
		audience: []string{"mcp-client"},
		scopes:   []string{"openid", "offline_access", "erp:read"},
	}
	accessJWT, refreshTok, _, err := storage.CreateAccessAndRefreshTokens(tokenCtx, req, "")
	require.NoError(t, err)
	require.NotEmpty(t, refreshTok)

	claims := parseResourceTestClaims(t, accessJWT, key)
	aud, err := claims.GetAudience()
	require.NoError(t, err)
	assert.Contains(t, []string(aud), "mcp-client")
	assert.Contains(t, []string(aud), mcpResource)
	assert.Equal(t, "mcp-client", claims["client_id"])

	// Refresh token keeps the resource audience on subsequent refreshes.
	require.Len(t, tokenRepo.created, 1)
	assert.Equal(t, []string{"mcp-client", mcpResource}, tokenRepo.created[0].Audience())

	refReq, err := storage.TokenRequestByRefreshToken(context.Background(), refreshTok)
	require.NoError(t, err)
	assert.Equal(t, []string{"mcp-client", mcpResource}, refReq.GetAudience())

	// 3. Invalid resource indicator is rejected.
	badCtx := WithRequestedResources(context.Background(), "http://evil.example.test/mcp")
	_, _, err = storage.CreateAccessToken(badCtx, req)
	require.Error(t, err)
}

func parseResourceTestClaims(t *testing.T, raw string, key *rsa.PrivateKey) jwt.MapClaims {
	t.Helper()
	tok, err := jwt.Parse(raw, func(*jwt.Token) (any, error) { return &key.PublicKey, nil })
	require.NoError(t, err)
	claims, ok := tok.Claims.(jwt.MapClaims)
	require.True(t, ok)
	return claims
}
