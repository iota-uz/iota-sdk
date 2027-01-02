package services

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sirupsen/logrus"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/oidc/domain/entities/token"
	"github.com/iota-uz/iota-sdk/pkg/composables"
)

// TokenRevocationHandler revokes a user's refresh and access tokens when the
// password is replaced, so access granted to OIDC clients ends with it.
type TokenRevocationHandler struct {
	pool            *pgxpool.Pool
	tokenRepo       token.Repository
	accessTokenRepo token.AccessTokenRepository
	logger          *logrus.Logger
}

func NewTokenRevocationHandler(pool *pgxpool.Pool, tokenRepo token.Repository, logger *logrus.Logger) *TokenRevocationHandler {
	return &TokenRevocationHandler{pool: pool, tokenRepo: tokenRepo, logger: logger}
}

// WithAccessTokens makes the handler revoke issued access tokens as well;
// without it they stay valid until they expire.
func (h *TokenRevocationHandler) WithAccessTokens(repo token.AccessTokenRepository) *TokenRevocationHandler {
	h.accessTokenRepo = repo
	return h
}

func (h *TokenRevocationHandler) OnPasswordUpdated(event *user.UpdatedPasswordEvent) {
	ctx := composables.WithPool(context.Background(), h.pool)
	// One transaction: DeleteByUserID keeps tokens from being issued to the
	// user until the access tokens are revoked as well.
	err := composables.InTx(ctx, func(ctx context.Context) error {
		if err := h.tokenRepo.DeleteByUserID(ctx, int(event.UserID)); err != nil {
			return err
		}
		if h.accessTokenRepo == nil {
			return nil
		}
		return h.accessTokenRepo.RevokeByUserID(ctx, int(event.UserID))
	})
	if err != nil && h.logger != nil {
		h.logger.WithError(err).WithField("user_id", event.UserID).
			Error("failed to revoke tokens after password change")
	}
}
