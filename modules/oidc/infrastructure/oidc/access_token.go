package oidc

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/iota-uz/iota-sdk/modules/oidc/domain/entities/token"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

// SetAccessTokenRepository replaces the store of issued access tokens.
// NewStorage uses the PostgreSQL one.
func (s *Storage) SetAccessTokenRepository(repo token.AccessTokenRepository) {
	s.accessTokenRepo = repo
}

// CheckAccessToken reports whether the access token with this jti is still
// accepted; call it after verifying the signature, issuer and expiry. A token
// that is revoked or was not issued here fails with serrors.Unauthenticated,
// and a store failure is returned as is: both mean the token must be refused.
// It fits mcpgateway.OAuth.RevocationChecker, which receives the verified jti.
func (s *Storage) CheckAccessToken(ctx context.Context, tokenID string) error {
	const op serrors.Op = "Storage.CheckAccessToken"

	record, err := s.accessTokenRepo.GetByJTIHash(s.withDB(ctx), hashTokenID(tokenID))
	if serrors.HasCode(err, serrors.NotFound) {
		if _, ok := parseUnrecordedTokenID(tokenID); ok {
			return nil
		}
		return serrors.NewUnauthenticated("access token is not recognized").WithOp(op)
	}
	if err != nil {
		return serrors.Wrap(op, err)
	}
	if record.RevokedAt != nil {
		return serrors.NewUnauthenticated("access token is revoked").WithOp(op)
	}
	return nil
}

// CheckAccessTokenStore fails when issued access tokens cannot be looked up,
// for example when the migration that creates their table was not applied.
func (s *Storage) CheckAccessTokenStore(ctx context.Context) error {
	const op serrors.Op = "Storage.CheckAccessTokenStore"

	_, err := s.accessTokenRepo.GetByJTIHash(s.withDB(ctx), "")
	if err != nil && !serrors.HasCode(err, serrors.NotFound) {
		return serrors.Wrap(op, err)
	}
	return nil
}

// AccessTokenKeySet verifies access token signatures and refuses tokens that
// CheckAccessToken refuses. Passed to op.WithAccessTokenKeySet it covers every
// endpoint of the provider that accepts an access token.
func (s *Storage) AccessTokenKeySet() oidc.KeySet {
	return acceptedTokenKeySet{storage: s}
}

type acceptedTokenKeySet struct{ storage *Storage }

func (k acceptedTokenKeySet) VerifySignature(ctx context.Context, jws *jose.JSONWebSignature) ([]byte, error) {
	payload, err := (&op.OpenIDKeySet{Storage: k.storage}).VerifySignature(ctx, jws)
	if err != nil {
		return nil, err
	}
	var claims struct {
		JTI string `json:"jti"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return nil, err
	}
	if err := k.storage.CheckAccessToken(ctx, claims.JTI); err != nil {
		if !serrors.HasCode(err, serrors.Unauthenticated) {
			slog.ErrorContext(ctx, "oidc: access token state is unavailable, refusing the token", "error", err)
		}
		return nil, err
	}
	return payload, nil
}

// newAccessToken returns a random token ID, which the library puts into the
// issued JWT as jti, and the record to store for it.
func newAccessToken(userID uint, clientID string, lifetime time.Duration) (string, token.AccessToken) {
	id := uuid.NewString()
	return id, token.AccessToken{
		JTIHash:   hashTokenID(id),
		UserID:    int(userID),
		ClientID:  clientID,
		ExpiresAt: time.Now().Add(lifetime),
	}
}

// parseUnrecordedTokenID recognizes access tokens issued before the upgrade
// that introduced records. They are accepted until they expire or are revoked.
// tokenID must come from a verified token.
func parseUnrecordedTokenID(tokenID string) (token.AccessToken, bool) {
	if strings.Count(tokenID, ".") != 2 {
		return token.AccessToken{}, false
	}
	claims := jwt.MapClaims{}
	if _, _, err := jwt.NewParser().ParseUnverified(tokenID, claims); err != nil {
		return token.AccessToken{}, false
	}
	subject, _ := claims.GetSubject()
	userID, err := parseUserID(subject)
	if err != nil {
		return token.AccessToken{}, false
	}
	expiresAt, err := claims.GetExpirationTime()
	if err != nil || expiresAt == nil {
		return token.AccessToken{}, false
	}
	clientID, _ := claims["client_id"].(string)
	if audience, _ := claims.GetAudience(); clientID == "" && len(audience) > 0 {
		clientID = audience[0]
	}
	return token.AccessToken{
		JTIHash:   hashTokenID(tokenID),
		UserID:    int(userID),
		ClientID:  clientID,
		ExpiresAt: expiresAt.Time,
	}, true
}

// RevokeToken implements RFC 7009 for access and refresh tokens. Only the
// client a token was issued to may revoke it; revoking a token that is already
// revoked, expired or unknown succeeds, and a store failure is a server_error.
//
// The library passes the ID and subject of a token it recognized, or the raw
// value and an empty userID otherwise.
func (s *Storage) RevokeToken(ctx context.Context, tokenOrTokenID string, userID string, clientID string) *oidc.Error {
	ctx = s.withDB(ctx)
	if userID == "" {
		return s.revokeRawToken(ctx, tokenOrTokenID, clientID)
	}

	record, err := s.accessTokenRepo.GetByJTIHash(ctx, hashTokenID(tokenOrTokenID))
	if err == nil {
		return s.revokeAccessToken(ctx, record, clientID)
	}
	if !serrors.HasCode(err, serrors.NotFound) {
		return revocationFailed(ctx, err)
	}
	if record, ok := parseUnrecordedTokenID(tokenOrTokenID); ok {
		return s.revokeAccessToken(ctx, record, clientID)
	}

	// Otherwise it is the ID GetRefreshTokenInfo returned for this client, or
	// a signed token that is neither an access nor a refresh token, such as an
	// ID token.
	refreshID, err := uuid.Parse(tokenOrTokenID)
	if err != nil {
		return nil //nolint:nilerr // RFC 7009 2.2: revoking an invalid token succeeds
	}
	uid, err := parseUserID(userID)
	if err != nil {
		return oidc.ErrInvalidRequest().WithDescription("invalid token subject")
	}
	return s.revokeRefreshToken(ctx, refreshID, int(uid), clientID)
}

func (s *Storage) revokeRawToken(ctx context.Context, raw, clientID string) *oidc.Error {
	t, err := s.tokenRepo.GetByTokenHash(ctx, hashRefreshToken(raw))
	if err == nil {
		if t.ClientID() != clientID {
			return oidc.ErrInvalidGrant().WithDescription("client ID mismatch")
		}
		return s.revokeRefreshToken(ctx, t.ID(), t.UserID(), clientID)
	}
	if !serrors.HasCode(err, serrors.NotFound) {
		return revocationFailed(ctx, err)
	}
	if strings.Count(raw, ".") != 2 {
		return nil
	}

	// The library also lands here when it could not load the keys or the
	// token's state, which must not be reported as a successful revocation.
	keys, err := s.KeySet(ctx)
	if err != nil {
		return revocationFailed(ctx, err)
	}
	claims, err := op.VerifyAccessToken[*oidc.AccessTokenClaims](ctx, raw,
		op.NewAccessTokenVerifier(s.issuerURL, &op.OpenIDKeySet{Storage: loadedKeys{Storage: s, keys: keys}}))
	if err != nil || claims.Subject == "" {
		return nil //nolint:nilerr // RFC 7009 2.2: revoking an invalid token succeeds
	}
	return s.RevokeToken(ctx, claims.JWTID, claims.Subject, clientID)
}

type loadedKeys struct {
	*Storage
	keys []op.Key
}

func (k loadedKeys) KeySet(context.Context) ([]op.Key, error) { return k.keys, nil }

func (s *Storage) revokeAccessToken(ctx context.Context, record token.AccessToken, clientID string) *oidc.Error {
	if record.ClientID != clientID {
		return oidc.ErrInvalidGrant().WithDescription("client ID mismatch")
	}
	if err := s.accessTokenRepo.Revoke(ctx, record); err != nil {
		return revocationFailed(ctx, err)
	}
	return nil
}

// revokeRefreshToken also revokes the access tokens of the same user and
// client (RFC 7009 2.1). id was read before the lock, so the token may have
// been rotated since; Delete covers its replacements.
func (s *Storage) revokeRefreshToken(ctx context.Context, id uuid.UUID, userID int, clientID string) *oidc.Error {
	err := s.inTx(ctx, func(ctx context.Context) error {
		if err := s.tokenRepo.LockGrant(ctx, userID, clientID); err != nil {
			return err
		}
		if err := s.tokenRepo.Delete(ctx, id); err != nil {
			return err
		}
		return s.accessTokenRepo.RevokeByUserAndClient(ctx, userID, clientID)
	})
	if err != nil && !serrors.HasCode(err, serrors.NotFound) {
		return revocationFailed(ctx, err)
	}
	return nil
}

// revocationFailed logs the cause, which the library neither logs nor returns.
func revocationFailed(ctx context.Context, err error) *oidc.Error {
	slog.ErrorContext(ctx, "oidc: token revocation failed", "error", err)
	return oidc.ErrServerError().WithParent(err)
}

// TerminateSession ends a user's grant to one client: its refresh tokens and
// pending authorization codes are deleted and its access tokens revoked.
func (s *Storage) TerminateSession(ctx context.Context, userID string, clientID string) error {
	const operation serrors.Op = "Storage.TerminateSession"

	uid, err := parseUserID(userID)
	if err != nil {
		return serrors.New(serrors.Invalid, "invalid user ID").WithOp(operation).WithCause(err)
	}
	return serrors.Wrap(operation, s.inTx(s.withDB(ctx), func(ctx context.Context) error {
		if err := s.tokenRepo.LockGrant(ctx, int(uid), clientID); err != nil {
			return err
		}
		if err := s.tokenRepo.DeleteByUserAndClient(ctx, int(uid), clientID); err != nil {
			return err
		}
		return s.accessTokenRepo.RevokeByUserAndClient(ctx, int(uid), clientID)
	}))
}

// withDB lets callers outside the SDK middleware, such as a resource server's
// revocation check, use the storage without putting a pool into ctx.
func (s *Storage) withDB(ctx context.Context) context.Context {
	if s.db == nil || ctx.Value(constants.TxKey) != nil || ctx.Value(constants.PoolKey) != nil {
		return ctx
	}
	return composables.WithPool(ctx, s.db)
}

func hashTokenID(tokenID string) string {
	return hashRefreshToken(tokenID)
}
