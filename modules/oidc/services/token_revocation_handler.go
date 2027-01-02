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
// password is replaced, so a reset also ends access granted to OIDC clients.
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
	h.report(event, "refresh", h.tokenRepo.DeleteByUserID(ctx, int(event.UserID)))
	if h.accessTokenRepo != nil {
		h.report(event, "access", h.accessTokenRepo.RevokeByUserID(ctx, int(event.UserID)))
	}
}

func (h *TokenRevocationHandler) report(event *user.UpdatedPasswordEvent, kind string, err error) {
	if err != nil && h.logger != nil {
		h.logger.WithError(err).WithField("user_id", event.UserID).
			Errorf("failed to revoke %s tokens after password change", kind)
	}
}
