package persistence

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/iota-uz/iota-sdk/modules/oidc/domain/entities/token"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

const (
	// Each issue purges a bounded batch, so the table stays proportional to
	// the tokens still alive. The hour keeps records for verifiers that allow
	// clock skew on exp.
	insertAccessTokenQuery = `
		WITH purged AS (
			DELETE FROM oidc.access_tokens WHERE jti_hash IN (
				SELECT jti_hash FROM oidc.access_tokens
				WHERE expires_at < NOW() - INTERVAL '1 hour'
				ORDER BY expires_at LIMIT 100
				FOR UPDATE SKIP LOCKED
			)
		)
		INSERT INTO oidc.access_tokens (jti_hash, user_id, client_id, expires_at)
		VALUES ($1, $2, $3, $4)`

	selectAccessTokenQuery = `
		SELECT jti_hash, user_id, client_id, expires_at, revoked_at
		FROM oidc.access_tokens WHERE jti_hash = $1`

	revokeAccessTokenQuery = `
		INSERT INTO oidc.access_tokens (jti_hash, user_id, client_id, expires_at, revoked_at)
		VALUES ($1, $2, $3, $4, NOW())
		ON CONFLICT (jti_hash) DO UPDATE
		SET revoked_at = COALESCE(oidc.access_tokens.revoked_at, EXCLUDED.revoked_at)`

	// Bulk revocations skip rows the purge above may be deleting, and keep a
	// margin for the same clock skew.
	revokeAccessTokensByUserQuery = `
		UPDATE oidc.access_tokens SET revoked_at = NOW()
		WHERE user_id = $1 AND revoked_at IS NULL
			AND expires_at > NOW() - INTERVAL '30 minutes'`

	revokeAccessTokensByUserAndClientQuery = `
		UPDATE oidc.access_tokens SET revoked_at = NOW()
		WHERE user_id = $1 AND client_id = $2 AND revoked_at IS NULL
			AND expires_at > NOW() - INTERVAL '30 minutes'`

	revokeAccessTokensByRefreshTokenQuery = `
		UPDATE oidc.access_tokens a SET revoked_at = NOW()
		FROM oidc.refresh_tokens r
		WHERE r.token_hash = $1 AND a.user_id = r.user_id AND a.client_id = r.client_id
			AND a.revoked_at IS NULL AND a.expires_at > NOW() - INTERVAL '30 minutes'`

	undefinedTable = "42P01"
)

type AccessTokenRepository struct{}

func NewAccessTokenRepository() token.AccessTokenRepository {
	return &AccessTokenRepository{}
}

func (r *AccessTokenRepository) Create(ctx context.Context, t token.AccessToken) error {
	const op serrors.Op = "AccessTokenRepository.Create"
	return r.exec(ctx, op, insertAccessTokenQuery, t.JTIHash, t.UserID, t.ClientID, t.ExpiresAt)
}

func (r *AccessTokenRepository) GetByJTIHash(ctx context.Context, jtiHash string) (token.AccessToken, error) {
	const op serrors.Op = "AccessTokenRepository.GetByJTIHash"

	tx, err := composables.UseTx(ctx)
	if err != nil {
		return token.AccessToken{}, serrors.Wrap(op, err)
	}
	var t token.AccessToken
	err = tx.QueryRow(ctx, selectAccessTokenQuery, jtiHash).
		Scan(&t.JTIHash, &t.UserID, &t.ClientID, &t.ExpiresAt, &t.RevokedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return token.AccessToken{}, serrors.New(serrors.NotFound, "access token not found").WithOp(op)
	}
	if err != nil {
		return token.AccessToken{}, accessTokenDBError(op, err)
	}
	return t, nil
}

func (r *AccessTokenRepository) Revoke(ctx context.Context, t token.AccessToken) error {
	const op serrors.Op = "AccessTokenRepository.Revoke"
	return r.exec(ctx, op, revokeAccessTokenQuery, t.JTIHash, t.UserID, t.ClientID, t.ExpiresAt)
}

func (r *AccessTokenRepository) RevokeByUserID(ctx context.Context, userID int) error {
	const op serrors.Op = "AccessTokenRepository.RevokeByUserID"
	return r.exec(ctx, op, revokeAccessTokensByUserQuery, userID)
}

func (r *AccessTokenRepository) RevokeByUserAndClient(ctx context.Context, userID int, clientID string) error {
	const op serrors.Op = "AccessTokenRepository.RevokeByUserAndClient"
	return r.exec(ctx, op, revokeAccessTokensByUserAndClientQuery, userID, clientID)
}

func (r *AccessTokenRepository) RevokeByRefreshTokenHash(ctx context.Context, refreshTokenHash string) error {
	const op serrors.Op = "AccessTokenRepository.RevokeByRefreshTokenHash"
	return r.exec(ctx, op, revokeAccessTokensByRefreshTokenQuery, refreshTokenHash)
}

func (r *AccessTokenRepository) exec(ctx context.Context, op serrors.Op, query string, args ...any) error {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	if _, err := tx.Exec(ctx, query, args...); err != nil {
		return accessTokenDBError(op, err)
	}
	return nil
}

func accessTokenDBError(op serrors.Op, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == undefinedTable {
		return serrors.New(serrors.Internal,
			"table oidc.access_tokens is missing: apply the SDK migration changes-1798887900-oidc-access-tokens.sql").
			WithOp(op).WithCause(err)
	}
	return serrors.FromDB(op, err)
}
