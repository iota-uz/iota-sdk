package token

import (
	"context"
	"time"
)

// AccessToken is the server-side record of an issued access token. It holds
// the SHA-256 of the token's jti, never the token or the jti itself.
type AccessToken struct {
	JTIHash   string
	UserID    int
	ClientID  string
	ExpiresAt time.Time
	// RevokedAt is nil while the token is accepted.
	RevokedAt *time.Time
}

// AccessTokenRepository stores issued access tokens so that they can be
// refused before they expire. Every method fails when the store is
// unavailable; none of them reports an unknown state as valid.
type AccessTokenRepository interface {
	// Create records an issued token and may purge expired records.
	Create(ctx context.Context, t AccessToken) error

	// GetByJTIHash returns NotFound for a token that was never recorded.
	GetByJTIHash(ctx context.Context, jtiHash string) (AccessToken, error)

	// Revoke marks a token revoked, recording it first when it is unknown;
	// revoking it again keeps the first revocation time.
	Revoke(ctx context.Context, t AccessToken) error

	// The bulk revocations below may skip tokens that have already expired. To
	// cover a token being issued at the same moment, call them in one
	// transaction after Repository.DeleteByUserID or Repository.LockGrant.

	// RevokeByUserID revokes every access token of a user.
	RevokeByUserID(ctx context.Context, userID int) error

	// RevokeByUserAndClient revokes every access token a user granted to a client.
	RevokeByUserAndClient(ctx context.Context, userID int, clientID string) error

	// RevokeByRefreshTokenHash revokes every access token of the user and
	// client the refresh token was issued for.
	RevokeByRefreshTokenHash(ctx context.Context, refreshTokenHash string) error
}
