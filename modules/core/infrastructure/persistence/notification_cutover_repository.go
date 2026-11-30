package persistence

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/iota-uz/iota-sdk/modules/core/notifications"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

// NotificationCutoverRepository stores core.notification_cutovers.
type NotificationCutoverRepository struct{}

// NewNotificationCutoverRepository builds the repository.
func NewNotificationCutoverRepository() notifications.CutoverRepository {
	return &NotificationCutoverRepository{}
}

// cutoverLockKey is the advisory lock of a tenant's cutover.
const cutoverLockKey = `hashtextextended('core.notification_cutover:' || $1::text, 0)`

func (r *NotificationCutoverRepository) Lock(ctx context.Context, tenantID uuid.UUID) error {
	const op serrors.Op = "NotificationCutoverRepository.Lock"
	db, err := composables.UseTx(ctx)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	_, err = db.Exec(ctx, `SELECT pg_advisory_xact_lock(`+cutoverLockKey+`)`, tenantID)
	return serrors.Wrap(op, err)
}

func (r *NotificationCutoverRepository) Get(ctx context.Context, tenantID uuid.UUID) (notifications.Cutover, bool, error) {
	const op serrors.Op = "NotificationCutoverRepository.Get"
	db, err := composables.UseTx(ctx)
	if err != nil {
		return notifications.Cutover{}, false, serrors.Wrap(op, err)
	}
	if _, err := db.Exec(ctx, `SELECT pg_advisory_xact_lock_shared(`+cutoverLockKey+`)`, tenantID); err != nil {
		return notifications.Cutover{}, false, serrors.Wrap(op, err)
	}
	c := notifications.Cutover{TenantID: tenantID}
	err = db.QueryRow(ctx, `SELECT cutover_seq, migrated_at FROM core.notification_cutovers WHERE tenant_id = $1`, tenantID).Scan(&c.Seq, &c.MigratedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return notifications.Cutover{}, false, nil
	}
	if err != nil {
		return notifications.Cutover{}, false, serrors.Wrap(op, err)
	}
	return c, true, nil
}

func (r *NotificationCutoverRepository) Create(ctx context.Context, c notifications.Cutover) (bool, error) {
	const op serrors.Op = "NotificationCutoverRepository.Create"
	if c.TenantID == uuid.Nil || c.Seq < 0 {
		return false, serrors.New(serrors.Invalid, "invalid notification cutover").WithOp(op)
	}
	db, err := composables.UseTx(ctx)
	if err != nil {
		return false, serrors.Wrap(op, err)
	}
	tag, err := db.Exec(ctx, `INSERT INTO core.notification_cutovers (tenant_id, cutover_seq) VALUES ($1, $2) ON CONFLICT (tenant_id) DO NOTHING`, c.TenantID, c.Seq)
	if err != nil {
		return false, serrors.Wrap(op, err)
	}
	return tag.RowsAffected() == 1, nil
}

func (r *NotificationCutoverRepository) Delete(ctx context.Context, tenantID uuid.UUID) (bool, error) {
	const op serrors.Op = "NotificationCutoverRepository.Delete"
	db, err := composables.UseTx(ctx)
	if err != nil {
		return false, serrors.Wrap(op, err)
	}
	tag, err := db.Exec(ctx, `DELETE FROM core.notification_cutovers WHERE tenant_id = $1`, tenantID)
	if err != nil {
		return false, serrors.Wrap(op, err)
	}
	return tag.RowsAffected() == 1, nil
}
