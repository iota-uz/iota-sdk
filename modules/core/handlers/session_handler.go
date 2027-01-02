// Package handlers provides this package.
package handlers

import (
	"context"
	"time"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/authlog"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/eventbus"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sirupsen/logrus"
)

// authLogTimeout bounds how long a sign-in can wait for its log entry.
const authLogTimeout = 3 * time.Second

type SessionEventsHandler struct {
	pool           *pgxpool.Pool
	publisher      eventbus.EventBus
	authLogService *services.AuthLogService
}

func RegisterSessionEventHandlers(
	pool *pgxpool.Pool,
	publisher eventbus.EventBus,
	authLogService *services.AuthLogService,
) *SessionEventsHandler {
	handler := &SessionEventsHandler{
		pool:           pool,
		publisher:      publisher,
		authLogService: authLogService,
	}
	publisher.Subscribe(handler.onSessionCreated)
	return handler
}

// onSessionCreated writes the sign-in to the authentication log. A failure is
// logged: the session already exists, and the sign-in must not depend on it.
func (h *SessionEventsHandler) onSessionCreated(event *session.CreatedEvent) {
	sess := event.Result
	logEntity := authlog.New(
		sess.IP(),
		sess.UserAgent(),
		authlog.WithUserID(sess.UserID()),
		authlog.WithCreatedAt(time.Now()),
	)
	timeout, cancel := context.WithTimeout(context.Background(), authLogTimeout)
	defer cancel()
	ctx := composables.WithPool(composables.WithTenantID(timeout, sess.TenantID()), h.pool)
	err := composables.InTx(ctx, func(txCtx context.Context) error {
		return h.authLogService.Create(txCtx, logEntity)
	})
	if err != nil {
		logrus.WithError(err).WithField("user_id", sess.UserID()).Error("failed to record the sign-in in the authentication log")
	}
}
