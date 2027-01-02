package handlers_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/authlog"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/core/handlers"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/eventbus"
	"github.com/iota-uz/iota-sdk/pkg/itf"
)

func newSession(t *testing.T, userID uint, tenantID uuid.UUID) *session.CreatedEvent {
	t.Helper()
	dto := &session.CreateDTO{Token: uuid.NewString(), UserID: userID, TenantID: tenantID, IP: "192.0.2.7", UserAgent: "test"}
	event, err := session.NewCreatedEvent(dto.ToEntity())
	require.NoError(t, err)
	return event
}

// A handler that exits the process would end the whole test run here.
func TestSessionCreated_DatabaseFailureIsNotFatal(t *testing.T) {
	t.Parallel()
	pool, err := pgxpool.New(context.Background(), "postgres://iota:iota@127.0.0.1:1/iota?sslmode=disable")
	require.NoError(t, err)
	pool.Close()
	bus := eventbus.NewEventPublisher(logrus.New())
	handlers.RegisterSessionEventHandlers(pool, bus, services.NewAuthLogService(persistence.NewAuthLogRepository(), bus))

	require.NoError(t, eventbus.PublishCtx(context.Background(), bus, newSession(t, 1, uuid.New())))
}

func TestSessionCreated_WritesTheAuthenticationLog(t *testing.T) {
	t.Parallel()
	env := itf.Setup(t, itf.WithComponents(modules.Components()...))
	tenantID := env.TenantID()
	ctx := composables.WithTenantID(composables.WithPool(context.Background(), env.Pool), tenantID)
	account, err := persistence.NewUserRepository(persistence.NewUploadRepository()).Create(ctx, user.New(
		"Log", "User", internet.MustParseEmail("authlog@example.com"), user.UILanguageEN, user.WithTenantID(tenantID)))
	require.NoError(t, err)

	repo := persistence.NewAuthLogRepository()
	bus := eventbus.NewEventPublisher(logrus.New())
	handlers.RegisterSessionEventHandlers(env.Pool, bus, services.NewAuthLogService(repo, bus))
	require.NoError(t, eventbus.PublishCtx(ctx, bus, newSession(t, account.ID(), tenantID)))

	logs, err := repo.GetPaginated(ctx, &authlog.FindParams{Limit: 10})
	require.NoError(t, err)
	require.Len(t, logs, 1)
	require.Equal(t, account.ID(), logs[0].UserID())
	require.Equal(t, "192.0.2.7", logs[0].IP())
}

// The first sign-in with a temporary password creates the session in the
// transaction that locks the user row, and the log entry references that row.
func TestSessionCreated_InsideATransaction(t *testing.T) {
	t.Parallel()
	env := itf.Setup(t, itf.WithComponents(modules.Components()...))
	tenantID := env.TenantID()
	ctx := composables.WithTenantID(composables.WithPool(context.Background(), env.Pool), tenantID)
	pending, err := user.New("Log", "User", internet.MustParseEmail("onboarding@example.com"), user.UILanguageEN, user.WithTenantID(tenantID)).
		IssueTemporaryPassword("Temporary123!", time.Now().Add(time.Hour))
	require.NoError(t, err)
	account, err := persistence.NewUserRepository(persistence.NewUploadRepository()).Create(ctx, pending)
	require.NoError(t, err)

	repo := persistence.NewAuthLogRepository()
	bus := env.App.EventPublisher()
	handlers.RegisterSessionEventHandlers(env.Pool, bus, services.NewAuthLogService(repo, bus))
	auth := itf.GetService[services.AuthService](env)
	entries := func() int {
		logs, err := repo.GetPaginated(ctx, &authlog.FindParams{Limit: 10})
		require.NoError(t, err)
		return len(logs)
	}

	rolledBack := errors.New("rolled back")
	require.ErrorIs(t, composables.InTx(ctx, func(txCtx context.Context) error {
		_, err := auth.CreateOnboardingSession(txCtx, account)
		require.NoError(t, err)
		return rolledBack
	}), rolledBack)
	require.Zero(t, entries())

	_, err = auth.CreateOnboardingSession(ctx, account)
	require.NoError(t, err)
	require.Equal(t, 1, entries())
}
