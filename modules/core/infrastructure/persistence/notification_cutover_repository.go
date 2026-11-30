package persistence

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/iota-uz/iota-sdk/modules/core/notifications"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/repo"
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
	rows, err := db.Query(ctx, `SELECT event_key, cutover_seq FROM core.notification_cutover_events WHERE tenant_id = $1`, tenantID)
	if err != nil {
		return notifications.Cutover{}, false, serrors.Wrap(op, err)
	}
	defer rows.Close()
	c.Events = map[string]int64{}
	for rows.Next() {
		var key string
		var seq int64
		if err := rows.Scan(&key, &seq); err != nil {
			return notifications.Cutover{}, false, serrors.Wrap(op, err)
		}
		c.Events[key] = seq
	}
	if err := rows.Err(); err != nil {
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
	if tag.RowsAffected() != 1 {
		return false, nil
	}
	if err := handOff(ctx, db, c.TenantID, c.Events); err != nil {
		return false, serrors.Wrap(op, err)
	}
	return true, nil
}

func (r *NotificationCutoverRepository) HandOff(ctx context.Context, tenantID uuid.UUID, events map[string]int64) error {
	const op serrors.Op = "NotificationCutoverRepository.HandOff"
	db, err := composables.UseTx(ctx)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	return serrors.Wrap(op, handOff(ctx, db, tenantID, events))
}

// handOff inserts the events of a cutover; one already listed keeps its position.
func handOff(ctx context.Context, db repo.Tx, tenantID uuid.UUID, events map[string]int64) error {
	if len(events) == 0 {
		return nil
	}
	keys := make([]string, 0, len(events))
	seqs := make([]int64, 0, len(events))
	for key, seq := range events {
		if seq < 0 {
			return serrors.New(serrors.Invalid, "invalid notification cutover position of "+key)
		}
		keys = append(keys, key)
		seqs = append(seqs, seq)
	}
	_, err := db.Exec(ctx, `
		INSERT INTO core.notification_cutover_events (tenant_id, event_key, cutover_seq)
		SELECT $1, k, s FROM unnest($2::text[], $3::bigint[]) AS e(k, s)
		ON CONFLICT (tenant_id, event_key) DO NOTHING`, tenantID, keys, seqs)
	return err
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
