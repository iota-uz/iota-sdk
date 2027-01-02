package controllers_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	zoidc "github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"
	"golang.org/x/crypto/bcrypt"

	"github.com/iota-uz/iota-sdk/modules"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	corepersistence "github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	mcpservices "github.com/iota-uz/iota-sdk/modules/mcp/services"
	"github.com/iota-uz/iota-sdk/modules/oidc/domain/entities/authrequest"
	"github.com/iota-uz/iota-sdk/modules/oidc/domain/entities/client"
	oidcstorage "github.com/iota-uz/iota-sdk/modules/oidc/infrastructure/oidc"
	"github.com/iota-uz/iota-sdk/modules/oidc/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/oidc/presentation/controllers"
	"github.com/iota-uz/iota-sdk/modules/oidc/services"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/oidcconfig"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/itf"
)

const (
	testIssuer   = "https://issuer.example.test/oidc"
	testCallback = "https://client.example.test/callback"
	testResource = "https://api.example.test/mcp"
	testSecret   = "client-secret"
)

var tokenScopes = []string{"openid", "email", "offline_access", "tenant_id", "roles", "app:read"}

type issuedTokens struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	ID      string `json:"id_token"`
	Expires int    `json:"expires_in"`
}

// provider drives the real OIDC endpoints over HTTP.
type provider struct {
	t       *testing.T
	env     *itf.TestEnvironment
	ctx     context.Context
	storage *oidcstorage.Storage
	router  *mux.Router
	userID  uint
}

func newProvider(t *testing.T, clientIDs ...string) *provider {
	t.Helper()
	env := itf.Setup(t, itf.WithComponents(modules.Components()...))
	clients := persistence.NewClientRepository()
	authRequests := persistence.NewAuthRequestRepository()
	users := corepersistence.NewUserRepository(corepersistence.NewUploadRepository())
	secretHash, err := bcrypt.GenerateFromPassword([]byte(testSecret), bcrypt.MinCost)
	require.NoError(t, err)
	for _, id := range clientIDs {
		_, err := clients.Create(env.Ctx, client.New(id, id, "web", []string{testCallback},
			client.WithScopes(tokenScopes),
			client.WithGrantTypes([]string{"authorization_code", "refresh_token"}),
			client.WithClientSecretHash(string(secretHash)),
			client.WithAccessTokenLifetime(15*time.Minute),
		))
		require.NoError(t, err)
	}
	email, err := internet.NewEmail("holder-" + uuid.NewString() + "@example.test")
	require.NoError(t, err)
	holder, err := user.New("Token", "Holder", email, user.UILanguageEN, user.WithTenantID(env.TenantID())).SetPassword("Permanent123!")
	require.NoError(t, err)
	holder, err = users.Create(env.Ctx, holder)
	require.NoError(t, err)

	cryptoKey := base64.StdEncoding.EncodeToString(make([]byte, 32))
	require.NoError(t, oidcstorage.BootstrapKeys(env.Ctx, env.Pool, cryptoKey))
	storage := oidcstorage.NewStorage(clients, authRequests, persistence.NewTokenRepository(), users,
		env.Pool, cryptoKey, testIssuer, 0, 0)
	controller := controllers.NewOIDCController(storage,
		&oidcconfig.Config{IssuerURL: testIssuer, CryptoKey: cryptoKey},
		services.NewOIDCService(clients, authRequests), nil, nil, &httpconfig.Config{})
	router := mux.NewRouter()
	controller.Register(router)
	return &provider{
		t: t, env: env, storage: storage, router: router, userID: holder.ID(),
		ctx: context.WithValue(env.Ctx, constants.LoggerKey, logrus.New().WithField("test", true)),
	}
}

func (p *provider) subject() string { return strconv.FormatUint(uint64(p.userID), 10) }

func (p *provider) post(path, clientID string, pairs ...string) *httptest.ResponseRecorder {
	p.t.Helper()
	form := url.Values{}
	for i := 0; i < len(pairs); i += 2 {
		form.Set(pairs[i], pairs[i+1])
	}
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode())).WithContext(p.ctx)
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.SetBasicAuth(clientID, testSecret)
	recorder := httptest.NewRecorder()
	p.router.ServeHTTP(recorder, request)
	return recorder
}

// signIn runs the authorization code grant.
func (p *provider) signIn(clientID string) issuedTokens {
	p.t.Helper()
	request := authrequest.New(clientID, testCallback, tokenScopes, "code").
		CompleteAuthentication(int(p.userID), p.env.TenantID())
	require.NoError(p.t, persistence.NewAuthRequestRepository().Create(p.ctx, request))
	recorder := httptest.NewRecorder()
	p.router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet,
		"/oidc/authorize/callback?id="+request.ID().String(), nil).WithContext(p.ctx))
	require.Equal(p.t, http.StatusFound, recorder.Code, recorder.Body.String())
	location, err := url.Parse(recorder.Header().Get("Location"))
	require.NoError(p.t, err)
	return p.token(clientID, "grant_type", "authorization_code",
		"code", location.Query().Get("code"), "redirect_uri", testCallback, "resource", testResource)
}

func (p *provider) refresh(clientID, refreshToken string) issuedTokens {
	p.t.Helper()
	return p.token(clientID, "grant_type", "refresh_token", "refresh_token", refreshToken)
}

func (p *provider) token(clientID string, pairs ...string) issuedTokens {
	p.t.Helper()
	recorder := p.post("/oidc/oauth/token", clientID, pairs...)
	require.Equal(p.t, http.StatusOK, recorder.Code, recorder.Body.String())
	var out issuedTokens
	require.NoError(p.t, json.Unmarshal(recorder.Body.Bytes(), &out))
	require.NotEmpty(p.t, out.Access)
	require.NotEmpty(p.t, out.Refresh)
	return out
}

func (p *provider) revoke(clientID, token, hint string) *httptest.ResponseRecorder {
	p.t.Helper()
	if hint == "" {
		return p.post("/oidc/revoke", clientID, "token", token)
	}
	return p.post("/oidc/revoke", clientID, "token", token, "token_type_hint", hint)
}

func (p *provider) userinfo(access string) int {
	p.t.Helper()
	request := httptest.NewRequest(http.MethodGet, "/oidc/userinfo", nil).WithContext(p.ctx)
	request.Header.Set("Authorization", "Bearer "+access)
	recorder := httptest.NewRecorder()
	p.router.ServeHTTP(recorder, request)
	return recorder.Code
}

func (p *provider) introspect(access string) bool {
	p.t.Helper()
	recorder := p.post("/oidc/oauth/introspect", "client-a", "token", access)
	require.Equal(p.t, http.StatusOK, recorder.Code, recorder.Body.String())
	var out struct {
		Active bool `json:"active"`
	}
	require.NoError(p.t, json.Unmarshal(recorder.Body.Bytes(), &out))
	return out.Active
}

func (p *provider) requireAccepted(access string) {
	p.t.Helper()
	require.Equal(p.t, http.StatusOK, p.userinfo(access))
	require.True(p.t, p.introspect(access))
}

func (p *provider) requireRefused(access string) {
	p.t.Helper()
	require.Equal(p.t, http.StatusUnauthorized, p.userinfo(access))
	require.False(p.t, p.introspect(access))
}

// claims verifies the token the way a resource server does, by the JWKS.
func (p *provider) claims(raw string) jwt.MapClaims {
	p.t.Helper()
	keys, err := p.storage.GetKeySet(p.ctx)
	require.NoError(p.t, err)
	parsed, err := jwt.Parse(raw, func(t *jwt.Token) (any, error) {
		return keys.Key(t.Header["kid"].(string))[0].Key, nil
	}, jwt.WithIssuer(testIssuer), jwt.WithExpirationRequired())
	require.NoError(p.t, err)
	return parsed.Claims.(jwt.MapClaims)
}

// sign issues a token with the provider's own key.
func (p *provider) sign(claims jwt.MapClaims) string {
	p.t.Helper()
	key, err := p.storage.SigningKey(p.ctx)
	require.NoError(p.t, err)
	unsigned := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	unsigned.Header["kid"] = key.ID()
	raw, err := unsigned.SignedString(key.Key())
	require.NoError(p.t, err)
	return raw
}

// legacyToken is what releases before random token IDs issued: the jti is a
// JWT itself.
func (p *provider) legacyToken(clientID string, lifetime time.Duration) string {
	now := time.Now()
	claims := func() jwt.MapClaims {
		return jwt.MapClaims{
			"iss": testIssuer, "sub": p.subject(), "aud": []string{clientID}, "client_id": clientID,
			"iat": now.Add(-time.Hour).Unix(), "exp": now.Add(lifetime).Unix(),
		}
	}
	outer := claims()
	outer["jti"] = p.sign(claims())
	return p.sign(outer)
}

// Falsely green if the claims were read from a storage method instead of the
// token the client receives. Passes unchanged on releases without random IDs.
func TestTokenEndpoint_AccessTokenClaims(t *testing.T) {
	t.Parallel()
	p := newProvider(t, "client-a")

	first := p.signIn("client-a")
	for name, issued := range map[string]issuedTokens{"code": first, "refresh": p.refresh("client-a", first.Refresh)} {
		claims := p.claims(issued.Access)
		names := make([]string, 0, len(claims))
		for claim := range claims {
			names = append(names, claim)
		}
		require.ElementsMatch(t, []string{
			"iss", "sub", "aud", "exp", "iat", "nbf", "client_id", "jti", "scope", "tenant_id", "roles",
		}, names, name)
		require.Equal(t, p.subject(), claims["sub"], name)
		require.Equal(t, []any{"client-a", testResource}, claims["aud"], name)
		require.Equal(t, "client-a", claims["client_id"], name)
		require.Equal(t, "openid offline_access tenant_id roles app:read", claims["scope"], name)
		require.Equal(t, p.env.TenantID().String(), claims["tenant_id"], name)
		require.Equal(t, []any{}, claims["roles"], name)
		require.InDelta(t, (15 * time.Minute).Seconds(), claims["exp"].(float64)-claims["iat"].(float64), 2, name)
		require.InDelta(t, (15 * time.Minute).Seconds(), issued.Expires, 2, name)
	}
}

// Falsely green if the jti is unique but not a plain random ID, for example a
// token of its own.
func TestTokenEndpoint_JTIIsRandomID(t *testing.T) {
	t.Parallel()
	p := newProvider(t, "client-a")

	first := p.signIn("client-a")
	second := p.refresh("client-a", first.Refresh)
	seen := map[string]bool{}
	for _, issued := range []issuedTokens{first, second} {
		jti, _ := p.claims(issued.Access)["jti"].(string)
		id, err := uuid.Parse(jti)
		require.NoError(t, err)
		require.Equal(t, uuid.Version(4), id.Version())
		require.False(t, seen[jti])
		seen[jti] = true
	}
}

func TestRevokeEndpoint_AccessToken(t *testing.T) {
	t.Parallel()
	for _, hint := range []string{"", "access_token", "refresh_token"} {
		t.Run("hint="+hint, func(t *testing.T) {
			t.Parallel()
			p := newProvider(t, "client-a", "client-b")
			revoked, other := p.signIn("client-a"), p.signIn("client-a")
			p.requireAccepted(revoked.Access)

			foreign := p.revoke("client-b", revoked.Access, hint)
			require.Equal(t, http.StatusBadRequest, foreign.Code, foreign.Body.String())
			p.requireAccepted(revoked.Access)

			for range 2 {
				recorder := p.revoke("client-a", revoked.Access, hint)
				require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
				p.requireRefused(revoked.Access)
			}
			require.Equal(t, http.StatusBadRequest, p.revoke("client-b", revoked.Access, hint).Code)
			p.requireAccepted(other.Access)
			p.refresh("client-a", revoked.Refresh)

			jti, _ := p.claims(revoked.Access)["jti"].(string)
			require.Error(t, p.storage.CheckAccessToken(p.ctx, jti))
			require.Error(t, p.storage.SetUserinfoFromToken(p.ctx, new(zoidc.UserInfo), jti, p.subject(), ""))
			require.Error(t, p.storage.SetIntrospectionFromToken(p.ctx, new(zoidc.IntrospectionResponse), jti, p.subject(), "client-a"))
		})
	}
}

// RFC 7009 2.2: an invalid token is already in the state the client wants.
// The last one decrypts to "id:subject" with the provider's key, as a random
// opaque token does by chance.
func TestRevokeEndpoint_ExpiredAndUnknownTokensSucceed(t *testing.T) {
	t.Parallel()
	p := newProvider(t, "client-a")
	opaque, err := op.NewAESCrypto([32]byte{}).Encrypt("junk:1")
	require.NoError(t, err)
	for _, token := range []string{p.legacyToken("client-a", -time.Minute), "unknown", "a.b.c", opaque} {
		for _, hint := range []string{"", "access_token"} {
			recorder := p.revoke("client-a", token, hint)
			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
		}
	}
}

func TestRevokeEndpoint_RefreshToken(t *testing.T) {
	t.Parallel()
	for _, hint := range []string{"", "access_token", "refresh_token"} {
		t.Run("hint="+hint, func(t *testing.T) {
			t.Parallel()
			p := newProvider(t, "client-a", "client-b")
			issued, foreignGrant := p.signIn("client-a"), p.signIn("client-b")

			require.Equal(t, http.StatusBadRequest, p.revoke("client-b", issued.Refresh, hint).Code)
			p.requireAccepted(issued.Access)

			for range 2 {
				recorder := p.revoke("client-a", issued.Refresh, hint)
				require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
			}
			p.requireRefused(issued.Access)
			_, err := p.storage.TokenRequestByRefreshToken(p.ctx, issued.Refresh)
			require.Error(t, err)
			p.requireAccepted(foreignGrant.Access)
		})
	}
}

func TestLegacyAccessToken_AcceptedUntilRevoked(t *testing.T) {
	t.Parallel()
	p := newProvider(t, "client-a", "client-b")
	revoked, kept := p.legacyToken("client-a", 10*time.Minute), p.legacyToken("client-a", 11*time.Minute)
	p.requireAccepted(revoked)

	require.Equal(t, http.StatusBadRequest, p.revoke("client-b", revoked, "").Code)
	p.requireAccepted(revoked)
	require.Equal(t, http.StatusOK, p.revoke("client-a", revoked, "").Code)
	p.requireRefused(revoked)
	p.requireAccepted(kept)
}

// Falsely green if only tokens with a stored revocation are refused: a signed
// token this server never issued as an access token must not pass either.
func TestAccessToken_UnknownIDIsRefused(t *testing.T) {
	t.Parallel()
	p := newProvider(t, "client-a")
	base := jwt.MapClaims{"iss": testIssuer, "sub": p.subject(), "aud": "client-a", "exp": time.Now().Add(time.Hour).Unix()}
	p.requireRefused(p.sign(base))
	base["jti"] = uuid.NewString()
	p.requireRefused(p.sign(base))
	p.requireRefused(p.signIn("client-a").ID)
}

func TestEndSession_RevokesAccessTokensOfTheClient(t *testing.T) {
	t.Parallel()
	p := newProvider(t, "client-a", "client-b")
	ended, other := p.signIn("client-a"), p.signIn("client-b")

	recorder := httptest.NewRecorder()
	p.router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet,
		"/oidc/end_session?id_token_hint="+url.QueryEscape(ended.ID), nil).WithContext(p.ctx))
	require.Equal(t, http.StatusFound, recorder.Code, recorder.Body.String())

	p.requireRefused(ended.Access)
	p.requireAccepted(other.Access)
	p.requireAccepted(p.signIn("client-a").Access)
}

func TestRefreshTokenReuse_RevokesAccessTokensOfTheGrant(t *testing.T) {
	t.Parallel()
	p := newProvider(t, "client-a", "client-b")
	first, other := p.signIn("client-a"), p.signIn("client-b")
	second := p.refresh("client-a", first.Refresh)
	p.requireAccepted(second.Access)

	recorder := p.post("/oidc/oauth/token", "client-a", "grant_type", "refresh_token", "refresh_token", first.Refresh)
	require.NotEqual(t, http.StatusOK, recorder.Code)
	p.requireRefused(first.Access)
	p.requireRefused(second.Access)
	p.requireAccepted(other.Access)
}

func TestPasswordChange_RevokesAccessTokens(t *testing.T) {
	t.Parallel()
	p := newProvider(t, "client-a", "client-b")
	a, b := p.signIn("client-a"), p.signIn("client-b")
	p.env.CommitTx(t)
	p.ctx = context.WithValue(p.ctx, constants.TxKey, nil)

	services.NewTokenRevocationHandler(p.env.Pool, persistence.NewTokenRepository(), logrus.New()).
		WithAccessTokens(persistence.NewAccessTokenRepository()).
		OnPasswordUpdated(&user.UpdatedPasswordEvent{UserID: p.userID})

	p.requireRefused(a.Access)
	p.requireRefused(b.Access)
	p.requireAccepted(p.signIn("client-a").Access)
}

func TestMCPConnectionRevocation_RevokesAccessTokensOfTheClient(t *testing.T) {
	t.Parallel()
	p := newProvider(t, "client-a", "client-b")
	revoked, other := p.signIn("client-a"), p.signIn("client-b")

	require.NoError(t, mcpservices.NewPostgresConnectionStore(p.env.Pool).
		RevokeClient(p.ctx, p.env.TenantID(), p.userID, "client-a", time.Now()))
	p.requireRefused(revoked.Access)
	p.requireAccepted(other.Access)
}

// Resource servers call it with a context that carries no pool.
func TestCheckAccessToken_UsesTheStoragePool(t *testing.T) {
	t.Parallel()
	p := newProvider(t, "client-a")
	jti, _ := p.claims(p.signIn("client-a").Access)["jti"].(string)
	p.env.CommitTx(t)
	require.NoError(t, p.storage.CheckAccessToken(context.Background(), jti))
}

// Falsely green if an unavailable store reads as "not revoked" or as a
// successful revocation.
func TestMissingAccessTokenTable_IsAnError(t *testing.T) {
	t.Parallel()
	p := newProvider(t, "client-a")
	issued, legacy := p.signIn("client-a"), p.legacyToken("client-a", time.Hour)
	p.env.CommitTx(t)
	p.ctx = context.WithValue(p.ctx, constants.TxKey, nil)
	require.NoError(t, p.storage.CheckAccessTokenStore(p.ctx))
	_, err := p.env.Pool.Exec(p.ctx, `DROP TABLE oidc.access_tokens`)
	require.NoError(t, err)

	require.ErrorContains(t, p.storage.CheckAccessTokenStore(p.ctx), "apply the SDK migration")
	for _, access := range []string{issued.Access, legacy} {
		p.requireRefused(access)
		for _, hint := range []string{"", "access_token"} {
			recorder := p.revoke("client-a", access, hint)
			require.Equal(t, http.StatusInternalServerError, recorder.Code, recorder.Body.String())
		}
	}
	require.Equal(t, http.StatusInternalServerError, p.revoke("client-a", issued.Refresh, "").Code)
	recorder := p.post("/oidc/oauth/token", "client-a", "grant_type", "refresh_token", "refresh_token", issued.Refresh)
	require.NotEqual(t, http.StatusOK, recorder.Code)
	_, err = p.storage.TokenRequestByRefreshToken(p.ctx, issued.Refresh)
	require.NoError(t, err, "the presented refresh token is not consumed")
}
