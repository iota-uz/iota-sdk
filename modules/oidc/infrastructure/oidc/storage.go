// Package oidc provides this package.
package oidc

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"
	"golang.org/x/crypto/bcrypt"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/oidc/domain/entities/authrequest"
	"github.com/iota-uz/iota-sdk/modules/oidc/domain/entities/client"
	"github.com/iota-uz/iota-sdk/modules/oidc/domain/entities/token"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

type storedResources struct {
	resources []string
	expiresAt time.Time
}

// Storage implements op.Storage interface from zitadel/oidc
// This is the bridge between zitadel's OIDC library and IOTA SDK's infrastructure
type Storage struct {
	clientRepo           client.Repository
	authRequestRepo      authrequest.Repository
	tokenRepo            token.Repository
	userRepo             user.Repository
	db                   *pgxpool.Pool
	cryptoKey            string
	issuerURL            string
	accessTokenLifetime  time.Duration
	refreshTokenLifetime time.Duration
	signingKeyLoader     func(ctx context.Context) (*rsa.PrivateKey, string, error)
	resourceMu           sync.Mutex
	allowedResources     []string
	authReqResources     map[uuid.UUID]storedResources
}

// SetAllowedResources restricts accepted RFC 8707 resource indicators to the
// provided canonical URIs. When empty, any syntactically valid RFC 8707 URI is
// accepted.
func (s *Storage) SetAllowedResources(resources ...string) {
	s.resourceMu.Lock()
	defer s.resourceMu.Unlock()
	s.allowedResources = slices.Clone(resources)
}

// AllowedResources returns a copy of the configured RFC 8707 resource allowlist.
func (s *Storage) AllowedResources() []string {
	s.resourceMu.Lock()
	defer s.resourceMu.Unlock()
	return slices.Clone(s.allowedResources)
}

func (s *Storage) validateRequestedResources(ctx context.Context) ([]string, error) {
	requested := RequestedResourcesFrom(ctx)
	if len(requested) == 0 {
		return nil, nil
	}
	return ValidateResourceIndicators(requested, s.AllowedResources())
}

func (s *Storage) storeAuthReqResources(id uuid.UUID, resources []string, expiresAt time.Time) {
	if len(resources) == 0 {
		return
	}
	s.resourceMu.Lock()
	defer s.resourceMu.Unlock()
	if s.authReqResources == nil {
		s.authReqResources = make(map[uuid.UUID]storedResources)
	}
	now := time.Now()
	for k, v := range s.authReqResources {
		if now.After(v.expiresAt) {
			delete(s.authReqResources, k)
		}
	}
	s.authReqResources[id] = storedResources{
		resources: slices.Clone(resources),
		expiresAt: expiresAt,
	}
}

func (s *Storage) takeAuthReqResources(id uuid.UUID) []string {
	s.resourceMu.Lock()
	defer s.resourceMu.Unlock()
	entry, ok := s.authReqResources[id]
	if !ok {
		return nil
	}
	delete(s.authReqResources, id)
	if time.Now().After(entry.expiresAt) {
		return nil
	}
	return entry.resources
}

func (s *Storage) deleteAuthReqResources(id uuid.UUID) {
	s.resourceMu.Lock()
	defer s.resourceMu.Unlock()
	delete(s.authReqResources, id)
}

// NewStorage creates a new OIDC storage adapter
func NewStorage(
	clientRepo client.Repository,
	authRequestRepo authrequest.Repository,
	tokenRepo token.Repository,
	userRepo user.Repository,
	db *pgxpool.Pool,
	cryptoKey string,
	issuerURL string,
	accessTokenLifetime time.Duration,
	refreshTokenLifetime time.Duration,
) *Storage {
	// Apply defaults if zero values provided
	if accessTokenLifetime == 0 {
		accessTokenLifetime = time.Hour // Default 1 hour
	}
	if refreshTokenLifetime == 0 {
		refreshTokenLifetime = 30 * 24 * time.Hour // Default 30 days
	}

	return &Storage{
		clientRepo:           clientRepo,
		authRequestRepo:      authRequestRepo,
		tokenRepo:            tokenRepo,
		userRepo:             userRepo,
		db:                   db,
		cryptoKey:            cryptoKey,
		issuerURL:            issuerURL,
		accessTokenLifetime:  accessTokenLifetime,
		refreshTokenLifetime: refreshTokenLifetime,
	}
}

// GetClientByClientID retrieves a client by its client_id
func (s *Storage) GetClientByClientID(ctx context.Context, clientID string) (op.Client, error) {
	const op serrors.Op = "Storage.GetClientByClientID"

	// Note: Transaction context is handled by repository via composables.UseTx(ctx)
	// if the caller wraps the context with a transaction
	c, err := s.clientRepo.GetByClientID(ctx, clientID)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}

	// Return domain client which implements op.Client interface
	return &oidcClient{Client: c}, nil
}

// AuthorizeClientIDSecret validates client credentials
func (s *Storage) AuthorizeClientIDSecret(ctx context.Context, clientID, clientSecret string) error {
	const op serrors.Op = "Storage.AuthorizeClientIDSecret"

	// Get client by client_id
	c, err := s.clientRepo.GetByClientID(ctx, clientID)
	if err != nil {
		return serrors.Wrap(op, err)
	}

	// Check if client is active
	if !c.IsActive() {
		return serrors.New(serrors.PermissionDenied, "client is not active").WithOp(op)
	}

	// Verify client secret
	// Public clients (PKCE-only) have no secret
	if c.ClientSecretHash() == nil {
		// Public client - no secret required
		return nil
	}

	// Compare provided secret with bcrypt hash
	if err := bcrypt.CompareHashAndPassword([]byte(*c.ClientSecretHash()), []byte(clientSecret)); err != nil {
		return serrors.NewUnauthenticated("invalid client secret").WithOp(op)
	}

	return nil
}

// CreateAuthRequest stores a new authorization request
func (s *Storage) CreateAuthRequest(ctx context.Context, authReq *oidc.AuthRequest, userID string) (op.AuthRequest, error) {
	const operation serrors.Op = "Storage.CreateAuthRequest"

	resources, err := s.validateRequestedResources(ctx)
	if err != nil {
		return nil, err
	}

	// Parse userID if provided (empty for unauthenticated requests)
	var parsedUserID *int
	var tenantID *uuid.UUID
	if userID != "" {
		uid, err := parseUserID(userID)
		if err != nil {
			return nil, serrors.New(serrors.Invalid, "invalid user ID").WithOp(operation).WithCause(err)
		}
		intUID := int(uid)
		parsedUserID = &intUID

		// Fetch user to get tenant_id
		u, err := s.userRepo.GetByID(ctx, uid)
		if err != nil {
			return nil, serrors.Wrap(operation, err)
		}
		tid := u.TenantID()
		tenantID = &tid
	}

	// Create domain auth request
	opts := []authrequest.Option{}

	if authReq.State != "" {
		opts = append(opts, authrequest.WithState(authReq.State))
	}

	if authReq.Nonce != "" {
		opts = append(opts, authrequest.WithNonce(authReq.Nonce))
	}

	if authReq.CodeChallenge != "" {
		opts = append(opts, authrequest.WithCodeChallenge(
			authReq.CodeChallenge,
			string(authReq.CodeChallengeMethod),
		))
	}

	if parsedUserID != nil {
		opts = append(opts, authrequest.WithUserID(*parsedUserID))
	}

	if tenantID != nil {
		opts = append(opts, authrequest.WithTenantID(*tenantID))
		opts = append(opts, authrequest.WithAuthTime(time.Now()))
	}

	domainAuthReq := authrequest.New(
		authReq.ClientID,
		authReq.RedirectURI,
		authReq.Scopes,
		string(authReq.ResponseType),
		opts...,
	)

	// Store in repository
	if err := s.authRequestRepo.Create(ctx, domainAuthReq); err != nil {
		return nil, serrors.Wrap(operation, err)
	}
	s.storeAuthReqResources(domainAuthReq.ID(), resources, domainAuthReq.ExpiresAt())

	// Return as op.AuthRequest wrapper
	return &oidcAuthRequest{authRequest: domainAuthReq, resources: resources}, nil
}

// AuthRequestByID retrieves an auth request by its ID
func (s *Storage) AuthRequestByID(ctx context.Context, id string) (op.AuthRequest, error) {
	const operation serrors.Op = "Storage.AuthRequestByID"

	// Parse UUID
	authID, err := uuid.Parse(id)
	if err != nil {
		return nil, serrors.New(serrors.Invalid, "invalid auth request ID").WithOp(operation).WithCause(err)
	}

	// Retrieve from repository
	authReq, err := s.authRequestRepo.GetByID(ctx, authID)
	if err != nil {
		return nil, serrors.Wrap(operation, err)
	}

	// Check if expired
	if authReq.IsExpired() {
		return nil, serrors.New(serrors.Invalid, "auth request has expired").WithOp(operation)
	}

	// Return as op.AuthRequest wrapper
	return &oidcAuthRequest{authRequest: authReq}, nil
}

// AuthRequestByCode retrieves an auth request by its authorization code
// The code is cryptographically random and generated by the zitadel library
func (s *Storage) AuthRequestByCode(ctx context.Context, code string) (op.AuthRequest, error) {
	const operation serrors.Op = "Storage.AuthRequestByCode"

	// Retrieve auth request by code
	authReq, err := s.authRequestRepo.GetByCode(ctx, code)
	if err != nil {
		return nil, serrors.Wrap(operation, err)
	}

	// Check if expired
	if authReq.IsExpired() {
		return nil, serrors.New(serrors.Invalid, "auth request has expired").WithOp(operation)
	}

	// Check if code was already used (replay attack prevention)
	if authReq.IsCodeUsed() {
		return nil, serrors.New(serrors.Invalid, "authorization code already used").WithOp(operation)
	}

	resources, err := s.validateRequestedResources(ctx)
	if err != nil {
		return nil, err
	}

	// Atomically mark code as used (one-time use per RFC 6749)
	if err := s.authRequestRepo.MarkCodeUsed(ctx, code); err != nil {
		return nil, serrors.Wrap(operation, err)
	}

	mergedResources := MergeAudience(s.takeAuthReqResources(authReq.ID()), resources)

	// Return as op.AuthRequest wrapper
	return &oidcAuthRequest{authRequest: authReq, resources: mergedResources}, nil
}

// SaveAuthCode saves the cryptographic authorization code for an auth request
// The code is generated by the zitadel library and passed to this method for storage
func (s *Storage) SaveAuthCode(ctx context.Context, id, code string) error {
	const operation serrors.Op = "Storage.SaveAuthCode"

	// Validate auth request ID
	authID, err := uuid.Parse(id)
	if err != nil {
		return serrors.New(serrors.Invalid, "invalid auth request ID").WithOp(operation).WithCause(err)
	}

	// Store the cryptographic code in the database
	if err := s.authRequestRepo.SaveCode(ctx, authID, code); err != nil {
		return serrors.Wrap(operation, err)
	}

	return nil
}

// DeleteAuthRequest removes an auth request
func (s *Storage) DeleteAuthRequest(ctx context.Context, id string) error {
	const operation serrors.Op = "Storage.DeleteAuthRequest"

	authID, err := uuid.Parse(id)
	if err != nil {
		return serrors.New(serrors.Invalid, "invalid auth request ID").WithOp(operation).WithCause(err)
	}

	s.deleteAuthReqResources(authID)

	// Delete from repository (transaction is handled by repository composables.UseTx)
	return s.authRequestRepo.Delete(ctx, authID)
}

// CreateAccessToken generates a new access token
func (s *Storage) CreateAccessToken(ctx context.Context, req op.TokenRequest) (string, time.Time, error) {
	accessLifetime, _ := s.resolveTokenLifetimes(ctx, req)
	return s.createAccessToken(ctx, req, accessLifetime)
}

func (s *Storage) createAccessToken(ctx context.Context, req op.TokenRequest, lifetime time.Duration) (string, time.Time, error) {
	const operation serrors.Op = "Storage.CreateAccessToken"

	if err := s.ensureUserMayReceiveTokens(ctx, req.GetSubject()); err != nil {
		return "", time.Time{}, serrors.Wrap(operation, err)
	}

	resources, err := s.validateRequestedResources(ctx)
	if err != nil {
		return "", time.Time{}, err
	}
	aud := MergeAudience(req.GetAudience(), resources)

	// Get signing key
	privateKey, keyID, err := s.activeSigningKey(ctx)
	if err != nil {
		return "", time.Time{}, serrors.Wrap(operation, fmt.Errorf("failed to get signing key: %w", err))
	}

	// Calculate expiration using resolved per-client or configured lifetime
	now := time.Now()
	expiresAt := now.Add(lifetime)

	// Create JWT claims
	claims := jwt.MapClaims{
		"iss":   s.issuerURL,
		"sub":   req.GetSubject(),
		"aud":   aud,
		"exp":   expiresAt.Unix(),
		"iat":   now.Unix(),
		"scope": req.GetScopes(),
	}
	if clientID := tokenRequestClientID(req); clientID != "" {
		claims["client_id"] = clientID
	}

	// Create and sign token
	jwtToken := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	jwtToken.Header["kid"] = keyID

	tokenString, err := jwtToken.SignedString(privateKey)
	if err != nil {
		return "", time.Time{}, serrors.Wrap(operation, fmt.Errorf("failed to sign token: %w", err))
	}

	return tokenString, expiresAt, nil
}

func (s *Storage) activeSigningKey(ctx context.Context) (*rsa.PrivateKey, string, error) {
	if s.signingKeyLoader != nil {
		return s.signingKeyLoader(ctx)
	}
	return GetActiveSigningKey(ctx, s.db, s.cryptoKey)
}

func tokenRequestClientID(req op.TokenRequest) string {
	if req == nil {
		return ""
	}
	if withClientID, ok := req.(interface{ GetClientID() string }); ok {
		if id := strings.TrimSpace(withClientID.GetClientID()); id != "" {
			return id
		}
	}
	if aud := req.GetAudience(); len(aud) > 0 {
		return strings.TrimSpace(aud[0])
	}
	return ""
}

func (s *Storage) resolveTokenLifetimes(ctx context.Context, req op.TokenRequest) (time.Duration, time.Duration) {
	accessLifetime := s.accessTokenLifetime
	refreshLifetime := s.refreshTokenLifetime
	if s.clientRepo == nil {
		return accessLifetime, refreshLifetime
	}
	clientID := tokenRequestClientID(req)
	if clientID == "" {
		return accessLifetime, refreshLifetime
	}
	c, err := s.clientRepo.GetByClientID(ctx, clientID)
	if err != nil {
		return accessLifetime, refreshLifetime
	}
	if c == nil {
		return accessLifetime, refreshLifetime
	}
	type explicitLifetimes interface {
		HasAccessTokenLifetime() bool
		HasRefreshTokenLifetime() bool
	}
	explicit, hasExplicit := c.(explicitLifetimes)
	if (!hasExplicit || explicit.HasAccessTokenLifetime()) && c.AccessTokenLifetime() > 0 {
		accessLifetime = c.AccessTokenLifetime()
	}
	if (!hasExplicit || explicit.HasRefreshTokenLifetime()) && c.RefreshTokenLifetime() > 0 {
		refreshLifetime = c.RefreshTokenLifetime()
	}
	return accessLifetime, refreshLifetime
}

// CreateAccessAndRefreshTokens generates the access token and a new refresh
// token. currentRefreshToken is empty for the authorization code grant and
// holds the presented token for the refresh grant; a presented token is
// consumed (rotation), so it cannot be replayed after a successful refresh.
func (s *Storage) CreateAccessAndRefreshTokens(
	ctx context.Context,
	req op.TokenRequest,
	currentRefreshToken string,
) (string, string, time.Time, error) {
	const operation serrors.Op = "Storage.CreateAccessAndRefreshTokens"

	accessLifetime, refreshLifetime := s.resolveTokenLifetimes(ctx, req)

	accessToken, expiresAt, err := s.createAccessToken(ctx, req, accessLifetime)
	if err != nil {
		return "", "", time.Time{}, serrors.Wrap(operation, err)
	}

	userID, err := parseUserID(req.GetSubject())
	if err != nil {
		return "", "", time.Time{}, serrors.Wrap(operation, err)
	}
	u, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return "", "", time.Time{}, serrors.Wrap(operation, err)
	}

	// The zitadel library passes extended request objects with these methods.
	authTime := time.Now()
	amr := []string{"pwd"}
	if authReq, ok := req.(interface {
		GetAuthTime() time.Time
		GetAMR() []string
	}); ok {
		authTime = authReq.GetAuthTime()
		if len(authReq.GetAMR()) > 0 {
			amr = authReq.GetAMR()
		}
	}
	clientID := tokenRequestClientID(req)

	refreshToken, err := newRefreshToken()
	if err != nil {
		return "", "", time.Time{}, serrors.Wrap(operation, err)
	}
	resources, err := s.validateRequestedResources(ctx)
	if err != nil {
		return "", "", time.Time{}, err
	}
	mergedAud := MergeAudience(req.GetAudience(), resources)

	domainToken := token.New(
		hashRefreshToken(refreshToken),
		clientID,
		int(userID),
		u.TenantID(),
		req.GetScopes(),
		authTime,
		refreshLifetime,
		token.WithAudience(mergedAud),
		token.WithAMR(amr),
	)

	// Storing the replacement and consuming the presented token commit
	// together: a failed insert keeps the presented token valid, and of two
	// concurrent redemptions only the one that consumes the row succeeds. The
	// consumed token stays with a link to its replacement, so a later reuse
	// revokes the chain (TokenRequestByRefreshToken).
	if err := s.inTx(ctx, func(ctx context.Context) error {
		// Rotation and reuse revocation of one grant never interleave: a
		// revoke that started first sees this replacement only after it
		// commits, which the lock guarantees by making the revoke wait.
		if err := s.tokenRepo.LockGrant(ctx, int(userID), clientID); err != nil {
			return err
		}
		if err := s.tokenRepo.Create(ctx, domainToken); err != nil {
			return err
		}
		if currentRefreshToken != "" {
			return s.tokenRepo.Consume(ctx, hashRefreshToken(currentRefreshToken), domainToken.ID())
		}
		return nil
	}); err != nil {
		return "", "", time.Time{}, serrors.Wrap(operation, err)
	}

	return accessToken, refreshToken, expiresAt, nil
}

// inTx runs fn in the caller's transaction, or in its own one when the
// context carries none.
func (s *Storage) inTx(ctx context.Context, fn func(context.Context) error) error {
	if _, ok := ctx.Value(constants.TxKey).(pgx.Tx); ok || s.db == nil {
		return fn(ctx)
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(composables.WithTx(ctx, tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// newRefreshToken returns an opaque, unguessable refresh token; only its
// SHA-256 hash is stored.
func newRefreshToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate refresh token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func hashRefreshToken(value string) string {
	hash := sha256.Sum256([]byte(value))
	return hex.EncodeToString(hash[:])
}

// TokenRequestByRefreshToken retrieves token request data by refresh token
func (s *Storage) TokenRequestByRefreshToken(ctx context.Context, refreshToken string) (op.RefreshTokenRequest, error) {
	const operation serrors.Op = "Storage.TokenRequestByRefreshToken"

	// Hash the refresh token to look up in database
	hash := sha256.Sum256([]byte(refreshToken))
	tokenHash := hex.EncodeToString(hash[:])

	// Get token from repository (transaction handled by composables.UseTx in repository)
	t, err := s.tokenRepo.GetByTokenHash(ctx, tokenHash)
	if err != nil {
		// A consumed token presented again means it leaked: whoever redeemed
		// it first holds the replacement. Revoke the whole rotation chain
		// (RFC 9700 4.14.2) and commit that before refusing.
		if serrors.CodeOf(err) == serrors.NotFound {
			if revokeErr := s.inTx(ctx, func(ctx context.Context) error {
				_, err := s.tokenRepo.RevokeReused(ctx, tokenHash)
				return err
			}); revokeErr != nil {
				return nil, serrors.Wrap(operation, revokeErr)
			}
		}
		return nil, serrors.Wrap(operation, err)
	}

	// Check if token is expired
	if t.IsExpired() {
		return nil, serrors.New(serrors.Invalid, "refresh token has expired").WithOp(operation)
	}

	// A deactivated client loses refresh for every auth method: public
	// clients never pass AuthorizeClientIDSecret, where activity is checked.
	if s.clientRepo != nil {
		c, err := s.clientRepo.GetByClientID(ctx, t.ClientID())
		if err != nil {
			return nil, serrors.Wrap(operation, err)
		}
		if !c.IsActive() {
			return nil, serrors.New(serrors.PermissionDenied, "client is not active").WithOp(operation)
		}
	}

	resources, err := s.validateRequestedResources(ctx)
	if err != nil {
		return nil, err
	}

	// Map to op.RefreshTokenRequest interface
	return &refreshTokenRequest{token: t, resources: resources}, nil
}

// GetRefreshTokenInfo retrieves user and token IDs from a refresh token
// This method is used for token revocation and validation
func (s *Storage) GetRefreshTokenInfo(ctx context.Context, clientID string, tokenValue string) (string, string, error) {
	const operation serrors.Op = "Storage.GetRefreshTokenInfo"

	// Hash the refresh token to look up in database
	hash := sha256.Sum256([]byte(tokenValue))
	tokenHash := hex.EncodeToString(hash[:])

	// Get token from repository (transaction handled by composables.UseTx)
	t, err := s.tokenRepo.GetByTokenHash(ctx, tokenHash)
	if err != nil {
		return "", "", serrors.Wrap(operation, err)
	}

	// Verify client ID matches
	if t.ClientID() != clientID {
		return "", "", serrors.NewUnauthenticated("client ID mismatch").WithOp(operation)
	}

	// Return user ID and token ID
	return fmt.Sprintf("%d", t.UserID()), t.ID().String(), nil
}

// RevokeToken revokes a token (access or refresh)
func (s *Storage) RevokeToken(ctx context.Context, tokenOrTokenID string, userID string, clientID string) *oidc.Error {
	// If userID is provided, this is an access token ID
	// If userID is empty, this is a refresh token value
	if userID != "" {
		// Access token revocation - tokenOrTokenID is the token ID
		// JWTs cannot be revoked server-side without a blacklist
		// This would require implementing a token blacklist in the database
		// For now, we rely on short token lifetimes
		return nil
	}

	// Refresh token revocation - tokenOrTokenID is the token value
	// Hash the refresh token to look up in database
	hash := sha256.Sum256([]byte(tokenOrTokenID))
	tokenHash := hex.EncodeToString(hash[:])

	// Get token from repository (transaction handled by composables.UseTx)
	t, err := s.tokenRepo.GetByTokenHash(ctx, tokenHash)
	if err != nil {
		// Return OIDC error for invalid token
		return oidc.ErrInvalidGrant().WithDescription("invalid refresh token")
	}

	// Verify client ID matches
	if t.ClientID() != clientID {
		return oidc.ErrInvalidGrant().WithDescription("client ID mismatch")
	}

	// Delete the refresh token
	if err := s.tokenRepo.Delete(ctx, t.ID()); err != nil {
		// Return generic server error without exposing internal details
		return oidc.ErrServerError()
	}

	return nil
}

// TerminateSession terminates a user's session for a specific client
func (s *Storage) TerminateSession(ctx context.Context, userID string, clientID string) error {
	const operation serrors.Op = "Storage.TerminateSession"

	// Parse user ID
	uid, err := parseUserID(userID)
	if err != nil {
		return serrors.New(serrors.Invalid, "invalid user ID").WithOp(operation).WithCause(err)
	}

	// Delete all refresh tokens for this user + client combination
	if err := s.tokenRepo.DeleteByUserAndClient(ctx, int(uid), clientID); err != nil {
		return serrors.Wrap(operation, err)
	}

	return nil
}

// SigningKey returns the active signing key for JWT signing
func (s *Storage) SigningKey(ctx context.Context) (op.SigningKey, error) {
	const operation serrors.Op = "Storage.SigningKey"

	// Retrieve active signing key
	privateKey, keyID, err := GetActiveSigningKey(ctx, s.db, s.cryptoKey)
	if err != nil {
		return nil, serrors.Wrap(operation, err)
	}

	// Return signing key wrapper
	return &signingKeyAdapter{
		id:        keyID,
		algorithm: jose.RS256,
		key:       privateKey,
	}, nil
}

// SignatureAlgorithms returns the supported signature algorithms
func (s *Storage) SignatureAlgorithms(ctx context.Context) ([]jose.SignatureAlgorithm, error) {
	// We only support RS256 for now
	return []jose.SignatureAlgorithm{jose.RS256}, nil
}

// KeySet returns all active public keys for JWKS publishing.
// Private keys are intentionally excluded from this set.
func (s *Storage) KeySet(ctx context.Context) ([]op.Key, error) {
	const operation serrors.Op = "Storage.KeySet"

	// Retrieve active public keys
	keysWithIDs, err := GetPublicKeysWithIDs(ctx, s.db)
	if err != nil {
		return nil, serrors.Wrap(operation, err)
	}

	keys := make([]op.Key, 0, len(keysWithIDs))
	for _, keyWithID := range keysWithIDs {
		keys = append(keys, &signingKey{
			id:        keyWithID.KeyID,
			algorithm: jose.RS256,
			use:       "sig",
			key:       keyWithID.PublicKey,
		})
	}

	return keys, nil
}

// GetKeySet returns the JSON Web Key Set for public key verification
func (s *Storage) GetKeySet(ctx context.Context) (*jose.JSONWebKeySet, error) {
	const op serrors.Op = "Storage.GetKeySet"

	// Get public keys with their key IDs from database
	keysWithIDs, err := GetPublicKeysWithIDs(ctx, s.db)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}

	keySet := &jose.JSONWebKeySet{
		Keys: make([]jose.JSONWebKey, len(keysWithIDs)),
	}

	for i, keyWithID := range keysWithIDs {
		keySet.Keys[i] = jose.JSONWebKey{
			Key:       keyWithID.PublicKey,
			KeyID:     keyWithID.KeyID, // Use actual key_id from database
			Algorithm: string(jose.RS256),
			Use:       "sig",
		}
	}

	return keySet, nil
}

// SaveNewKeyPair generates and stores a new signing key pair
func (s *Storage) SaveNewKeyPair(ctx context.Context) error {
	// Phase 2: Implement proper key rotation (generate new key, mark old as inactive)
	// For now, use BootstrapKeys which only generates if no keys exist
	return BootstrapKeys(ctx, s.db, s.cryptoKey)
}

// Health performs a health check on the storage
func (s *Storage) Health(ctx context.Context) error {
	const op serrors.Op = "Storage.Health"

	// Ping the database
	if err := s.db.Ping(ctx); err != nil {
		return serrors.Wrap(op, err)
	}

	return nil
}

// SetUserinfoFromScopes maps requested scopes onto OIDC userinfo claims.
func (s *Storage) SetUserinfoFromScopes(
	ctx context.Context,
	userinfo *oidc.UserInfo,
	userID, clientID string,
	scopes []string,
) error {
	const op serrors.Op = "Storage.SetUserinfoFromScopes"

	// Parse user ID
	uid, err := parseUserID(userID)
	if err != nil {
		return serrors.Wrap(op, err)
	}

	// Note: Transaction context is handled by repository via composables.UseTx(ctx)
	// if the caller wraps the context with a transaction
	u, err := s.userRepo.GetByID(ctx, uid)
	if err != nil {
		return serrors.Wrap(op, err)
	}

	// Set standard claims
	userinfo.Subject = userID

	// Map scopes to claims
	for _, scope := range scopes {
		switch scope {
		case oidc.ScopeEmail:
			userinfo.Email = u.Email().Value()
			// SECURITY: Set to false until proper email verification is implemented
			// Do not use this claim for authorization decisions in Phase 1
			userinfo.EmailVerified = oidc.Bool(false)

		case oidc.ScopeProfile:
			userinfo.GivenName = u.FirstName()
			userinfo.FamilyName = u.LastName()
			if u.MiddleName() != "" {
				userinfo.MiddleName = u.MiddleName()
			}
			// Phase 2: Add extended profile fields (locale, picture, timezone, etc.)

		case oidc.ScopePhone:
			if u.Phone() != nil {
				userinfo.PhoneNumber = u.Phone().Value()
				// SECURITY: Set to false until proper phone verification is implemented
				// Do not use this claim for authorization decisions in Phase 1
				userinfo.PhoneNumberVerified = oidc.Bool(false)
			}

		// Custom scopes
		case "tenant_id":
			// Add tenant_id as custom claim
			userinfo.AppendClaims("tenant_id", u.TenantID().String())

		case "roles":
			// Add roles as custom claim
			roleNames := make([]string, len(u.Roles()))
			for i, role := range u.Roles() {
				roleNames[i] = role.Name()
			}
			userinfo.AppendClaims("roles", roleNames)
		}
	}
	if permissions, requested := permissionClaims(u, scopes); requested {
		userinfo.AppendClaims("permissions", permissions)
	}

	return nil
}

// SetUserinfoFromToken sets userinfo claims from a token
func (s *Storage) SetUserinfoFromToken(
	ctx context.Context,
	userinfo *oidc.UserInfo,
	tokenID, subject, origin string,
) error {
	const op serrors.Op = "Storage.SetUserinfoFromToken"

	// Parse user ID from subject
	uid, err := parseUserID(subject)
	if err != nil {
		return serrors.Wrap(op, err)
	}

	// Fetch user from repository
	u, err := s.userRepo.GetByID(ctx, uid)
	if err != nil {
		return serrors.Wrap(op, err)
	}

	// Set standard claims
	userinfo.Subject = subject
	userinfo.Email = u.Email().Value()
	// SECURITY: Set to false until proper email verification is implemented
	// Do not use this claim for authorization decisions in Phase 1
	userinfo.EmailVerified = oidc.Bool(false)
	userinfo.GivenName = u.FirstName()
	userinfo.FamilyName = u.LastName()
	if u.MiddleName() != "" {
		userinfo.MiddleName = u.MiddleName()
	}
	if u.Phone() != nil {
		userinfo.PhoneNumber = u.Phone().Value()
		// SECURITY: Set to false until proper phone verification is implemented
		// Do not use this claim for authorization decisions in Phase 1
		userinfo.PhoneNumberVerified = oidc.Bool(false)
	}

	return nil
}

// SetIntrospectionFromToken sets introspection response from a token
func (s *Storage) SetIntrospectionFromToken(
	ctx context.Context,
	introspection *oidc.IntrospectionResponse,
	tokenID, subject, clientID string,
) error {
	const op serrors.Op = "Storage.SetIntrospectionFromToken"

	// Parse user ID from subject
	uid, err := parseUserID(subject)
	if err != nil {
		return serrors.Wrap(op, err)
	}

	// Fetch user from repository
	u, err := s.userRepo.GetByID(ctx, uid)
	if err != nil {
		return serrors.Wrap(op, err)
	}

	// Set introspection response
	introspection.Active = true
	introspection.Subject = subject
	introspection.ClientID = clientID
	introspection.Username = u.Email().Value()

	return nil
}

// GetPrivateClaimsFromScopes returns custom private claims based on scopes
func (s *Storage) GetPrivateClaimsFromScopes(
	ctx context.Context,
	userID, clientID string,
	scopes []string,
) (map[string]any, error) {
	const op serrors.Op = "Storage.GetPrivateClaimsFromScopes"

	// Parse user ID
	uid, err := parseUserID(userID)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}

	// Fetch user from repository
	u, err := s.userRepo.GetByID(ctx, uid)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}

	claims := make(map[string]any)
	// Granted scopes travel in the access token (RFC 9068 "scope"), so a
	// resource server such as mcpgateway can check them. The library passes
	// them here with the userinfo scopes already removed.
	if len(scopes) > 0 {
		claims["scope"] = strings.Join(scopes, " ")
	}

	// Add custom claims based on scopes
	for _, scope := range scopes {
		switch scope {
		case "tenant_id":
			claims["tenant_id"] = u.TenantID().String()
		case "roles":
			roleNames := make([]string, len(u.Roles()))
			for i, role := range u.Roles() {
				roleNames[i] = role.Name()
			}
			claims["roles"] = roleNames
		}
	}
	if permissions, requested := permissionClaims(u, scopes); requested {
		claims["permissions"] = permissions
	}

	return claims, nil
}

const permissionScopePrefix = "permission:"

func permissionClaims(u user.User, scopes []string) ([]string, bool) {
	requested := make(map[string]struct{})
	for _, scope := range scopes {
		if name := strings.TrimPrefix(scope, permissionScopePrefix); name != scope && name != "" {
			requested[name] = struct{}{}
		}
	}
	if len(requested) == 0 {
		return nil, false
	}

	granted := make([]string, 0, len(requested))
	for _, permission := range user.EffectivePermissions(u) {
		if _, ok := requested[permission.Name()]; ok {
			granted = append(granted, permission.Name())
		}
	}
	sort.Strings(granted)
	return granted, true
}

// GetKeyByIDAndClientID retrieves a specific key for a client
func (s *Storage) GetKeyByIDAndClientID(
	ctx context.Context,
	keyID, clientID string,
) (*jose.JSONWebKey, error) {
	const op serrors.Op = "Storage.GetKeyByIDAndClientID"

	// For now, return nil as we use shared signing keys
	// Individual client keys can be implemented later if needed
	return nil, serrors.Wrap(op, fmt.Errorf("client-specific keys not implemented"))
}

// ValidateJWTProfileScopes validates scopes for JWT profile authorization
func (s *Storage) ValidateJWTProfileScopes(
	_ context.Context,
	_ string,
	scopes []string,
) ([]string, error) {
	// For now, return all requested scopes as valid
	// Implement custom validation logic as needed
	return scopes, nil
}

// Helper types to adapt domain entities to op interfaces

// signingKeyAdapter wraps a private key to implement op.SigningKey interface
type signingKeyAdapter struct {
	id        string
	algorithm jose.SignatureAlgorithm
	key       any
}

func (k *signingKeyAdapter) ID() string                                  { return k.id }
func (k *signingKeyAdapter) SignatureAlgorithm() jose.SignatureAlgorithm { return k.algorithm }
func (k *signingKeyAdapter) Key() any                                    { return k.key }

// signingKey wraps key material (public for KeySet) to implement op.Key interface
type signingKey struct {
	id        string
	algorithm jose.SignatureAlgorithm
	use       string
	key       any
}

func (k *signingKey) ID() string                         { return k.id }
func (k *signingKey) Algorithm() jose.SignatureAlgorithm { return k.algorithm }
func (k *signingKey) Use() string                        { return k.use }
func (k *signingKey) Key() any                           { return k.key }

// oidcClient wraps client.Client to implement op.Client interface
type oidcClient struct {
	client.Client
}

func (c *oidcClient) GetID() string {
	return c.ClientID()
}

func (c *oidcClient) RedirectURIs() []string {
	return c.Client.RedirectURIs()
}

func (c *oidcClient) PostLogoutRedirectURIs() []string {
	// Phase 2: Add post_logout_redirect_uris field to client entity and validation
	return []string{}
}

func (c *oidcClient) ApplicationType() op.ApplicationType {
	switch c.Client.ApplicationType() {
	case "web":
		return op.ApplicationTypeWeb
	case "native":
		return op.ApplicationTypeNative
	case "user_agent":
		return op.ApplicationTypeUserAgent
	default:
		return op.ApplicationTypeWeb
	}
}

func (c *oidcClient) AuthMethod() oidc.AuthMethod {
	switch c.Client.AuthMethod() {
	case "client_secret_basic":
		return oidc.AuthMethodBasic
	case "client_secret_post":
		return oidc.AuthMethodPost
	case "none":
		return oidc.AuthMethodNone
	default:
		return oidc.AuthMethodBasic
	}
}

func (c *oidcClient) ResponseTypes() []oidc.ResponseType {
	types := make([]oidc.ResponseType, len(c.Client.ResponseTypes()))
	for i, rt := range c.Client.ResponseTypes() {
		types[i] = oidc.ResponseType(rt)
	}
	return types
}

func (c *oidcClient) GrantTypes() []oidc.GrantType {
	types := make([]oidc.GrantType, len(c.Client.GrantTypes()))
	for i, gt := range c.Client.GrantTypes() {
		types[i] = oidc.GrantType(gt)
	}
	return types
}

func (c *oidcClient) LoginURL(id string) string {
	// Note: Returns login URL with auth request ID for OIDC callback flow
	return fmt.Sprintf("/login?auth_request=%s", id)
}

func (c *oidcClient) AccessTokenType() op.AccessTokenType {
	return op.AccessTokenTypeJWT
}

func (c *oidcClient) IDTokenLifetime() time.Duration {
	return c.Client.IDTokenLifetime()
}

func (c *oidcClient) DevMode() bool {
	return false
}

// RestrictAdditionalIdTokenScopes is the interface-compatible legacy spelling.
//
//nolint:staticcheck
func (c *oidcClient) RestrictAdditionalIdTokenScopes() func(scopes []string) []string {
	return c.RestrictAdditionalIDTokenScopes()
}

// RestrictAdditionalIDTokenScopes is the preferred form requested by Staticcheck.
func (c *oidcClient) RestrictAdditionalIDTokenScopes() func(scopes []string) []string {
	return func(scopes []string) []string {
		return scopes
	}
}

func (c *oidcClient) RestrictAdditionalAccessTokenScopes() func(scopes []string) []string {
	return func(scopes []string) []string {
		return scopes
	}
}

func (c *oidcClient) IsScopeAllowed(scope string) bool {
	return c.ValidateScope(scope)
}

func (c *oidcClient) IDTokenUserinfoClaimsAssertion() bool {
	return false
}

func (c *oidcClient) ClockSkew() time.Duration {
	return 0
}

// refreshTokenRequest wraps token.RefreshToken to implement op.RefreshTokenRequest
type refreshTokenRequest struct {
	token token.RefreshToken
	// scopes narrowed by the refresh request; nil keeps the token's scopes.
	scopes    []string
	resources []string
}

func (r *refreshTokenRequest) GetAMR() []string {
	return r.token.AMR()
}

func (r *refreshTokenRequest) GetAudience() []string {
	return MergeAudience(r.token.Audience(), r.resources)
}

func (r *refreshTokenRequest) GetAuthTime() time.Time {
	return r.token.AuthTime()
}

func (r *refreshTokenRequest) GetClientID() string {
	return r.token.ClientID()
}

func (r *refreshTokenRequest) GetScopes() []string {
	if r.scopes != nil {
		return r.scopes
	}
	return r.token.Scopes()
}

func (r *refreshTokenRequest) GetSubject() string {
	return fmt.Sprintf("%d", r.token.UserID())
}

// SetCurrentScopes applies the subset requested on refresh; the library has
// already checked that it does not exceed the token's scopes. The narrowed
// set goes into the new access token and the replacement refresh token.
func (r *refreshTokenRequest) SetCurrentScopes(scopes []string) {
	r.scopes = append([]string{}, scopes...)
}

// oidcAuthRequest wraps authrequest.AuthRequest to implement op.AuthRequest
type oidcAuthRequest struct {
	authRequest authrequest.AuthRequest
	resources   []string
}

func (a *oidcAuthRequest) GetID() string {
	return a.authRequest.ID().String()
}

func (a *oidcAuthRequest) GetACR() string {
	// Authentication Context Class Reference - not implemented yet
	return ""
}

func (a *oidcAuthRequest) GetAMR() []string {
	// Authentication Methods References - default to password
	return []string{"pwd"}
}

func (a *oidcAuthRequest) GetAudience() []string {
	// Include requested RFC 8707 resource indicators alongside the client_id.
	return MergeAudience([]string{a.authRequest.ClientID()}, a.resources)
}

func (a *oidcAuthRequest) GetAuthTime() time.Time {
	if a.authRequest.AuthTime() != nil {
		return *a.authRequest.AuthTime()
	}
	return time.Time{}
}

func (a *oidcAuthRequest) GetClientID() string {
	return a.authRequest.ClientID()
}

func (a *oidcAuthRequest) GetCodeChallenge() *oidc.CodeChallenge {
	if a.authRequest.CodeChallenge() == nil {
		return nil
	}

	var method oidc.CodeChallengeMethod
	if a.authRequest.CodeChallengeMethod() != nil {
		method = oidc.CodeChallengeMethod(*a.authRequest.CodeChallengeMethod())
	}

	return &oidc.CodeChallenge{
		Challenge: *a.authRequest.CodeChallenge(),
		Method:    method,
	}
}

func (a *oidcAuthRequest) GetNonce() string {
	if a.authRequest.Nonce() != nil {
		return *a.authRequest.Nonce()
	}
	return ""
}

func (a *oidcAuthRequest) GetRedirectURI() string {
	return a.authRequest.RedirectURI()
}

func (a *oidcAuthRequest) GetResponseType() oidc.ResponseType {
	return oidc.ResponseType(a.authRequest.ResponseType())
}

func (a *oidcAuthRequest) GetScopes() []string {
	return a.authRequest.Scopes()
}

func (a *oidcAuthRequest) GetState() string {
	if a.authRequest.State() != nil {
		return *a.authRequest.State()
	}
	return ""
}

func (a *oidcAuthRequest) GetSubject() string {
	if a.authRequest.UserID() != nil {
		return fmt.Sprintf("%d", *a.authRequest.UserID())
	}
	return ""
}

func (a *oidcAuthRequest) Done() bool {
	return a.authRequest.IsAuthenticated()
}

func (a *oidcAuthRequest) GetResponseMode() oidc.ResponseMode {
	// Default response mode for authorization code flow
	return oidc.ResponseModeQuery
}

// Helper functions

// ensureUserMayReceiveTokens refuses tokens to blocked users and to users who
// have not finished onboarding, including on refresh.
func (s *Storage) ensureUserMayReceiveTokens(ctx context.Context, subject string) error {
	userID, err := parseUserID(subject)
	if err != nil {
		return err
	}
	u, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return err
	}
	if u.IsBlocked() || u.IsPendingOnboarding() {
		return oidc.ErrAccessDenied().WithDescription("user is not allowed to receive tokens")
	}
	return nil
}

func parseUserID(userID string) (uint, error) {
	var uid uint
	_, err := fmt.Sscanf(userID, "%d", &uid)
	if err != nil {
		return 0, fmt.Errorf("invalid user ID: %w", err)
	}
	return uid, nil
}
