package persistence

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/notification"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	"github.com/jackc/pgx/v5"
)

type PgNotificationRepository struct{}

func NewNotificationRepository() notification.Repository { return &PgNotificationRepository{} }

// notificationFilterColumns maps filterable fields to their columns.
var notificationFilterColumns = map[notification.Field]string{
	notification.FieldCreatedAt: "created_at",
	notification.FieldReadAt:    "read_at",
	notification.FieldLevel:     "level",
}

const notificationColumns = `id,tenant_id,user_id,event_key,level,title,body,action_url,COALESCE(dedupe_key,''),created_at,read_at`

func scanNotification(row interface{ Scan(...any) error }) (notification.Notification, error) {
	var id, tenantID uuid.UUID
	var userID uint
	var level notification.Level
	var eventKey, title, body, actionURL, dedupeKey string
	var createdAt sql.NullTime
	var readAt sql.NullTime
	if err := row.Scan(&id, &tenantID, &userID, &eventKey, &level, &title, &body, &actionURL, &dedupeKey, &createdAt, &readAt); err != nil {
		return nil, err
	}
	opts := []notification.Option{notification.WithLevel(level), notification.WithID(id), notification.WithTenantID(tenantID), notification.WithEventKey(eventKey), notification.WithActionURL(actionURL), notification.WithDedupeKey(dedupeKey), notification.WithCreatedAt(createdAt.Time)}
	if readAt.Valid {
		opts = append(opts, notification.WithReadAt(&readAt.Time))
	}
	return notification.New(userID, title, body, opts...)
}
func (r *PgNotificationRepository) Create(ctx context.Context, n notification.Notification) (notification.Notification, error) {
	const op serrors.Op = "PgNotificationRepository.Create"
	if err := notification.Validate(n); err != nil {
		return nil, serrors.New(serrors.Invalid, "").WithOp(op).WithCause(err)
	}
	tenant, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	if n.TenantID() != uuid.Nil && n.TenantID() != tenant {
		return nil, serrors.New(serrors.Invalid, "notification tenant differs from context").WithOp(op)
	}
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	saved, err := scanNotification(tx.QueryRow(ctx, `INSERT INTO core.notifications (id,tenant_id,user_id,event_key,level,title,body,action_url,dedupe_key,created_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,NULLIF($9,''),$10) ON CONFLICT (tenant_id,user_id,dedupe_key) DO UPDATE SET dedupe_key=EXCLUDED.dedupe_key RETURNING `+notificationColumns, n.ID(), tenant, n.UserID(), n.EventKey(), n.Level(), n.Title(), n.Body(), n.ActionURL(), n.DedupeKey(), n.CreatedAt()))
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return saved, nil
}
func (r *PgNotificationRepository) List(ctx context.Context, userID uint, p notification.FindParams) ([]notification.Notification, error) {
	const op serrors.Op = "PgNotificationRepository.List"
	tenant, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	p = p.Bounded()
	cursorAt, cursorID, err := notification.ParseCursor(p.Cursor)
	if err != nil {
		return nil, serrors.New(serrors.Invalid, "invalid notification cursor").WithOp(op)
	}
	args := []any{tenant, userID, p.UnreadOnly, p.Limit, p.Offset, p.Cursor != "", cursorAt, cursorID}
	where := ""
	for _, f := range p.Filters {
		column, ok := notificationFilterColumns[f.Column]
		if !ok {
			return nil, serrors.New(serrors.Invalid, fmt.Sprintf("unknown notification filter field: %v", f.Column)).WithOp(op)
		}
		where += " AND " + f.Filter.String(column, len(args)+1)
		args = append(args, f.Filter.Value()...)
	}
	rows, err := tx.Query(ctx, `SELECT `+notificationColumns+` FROM core.notifications WHERE tenant_id=$1 AND user_id=$2 AND ($3=FALSE OR read_at IS NULL) AND ($6=FALSE OR (created_at,id)<($7,$8))`+where+` ORDER BY created_at DESC,id DESC LIMIT $4 OFFSET $5`, args...)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	defer rows.Close()
	result := make([]notification.Notification, 0)
	for rows.Next() {
		n, err := scanNotification(rows)
		if err != nil {
			return nil, serrors.Wrap(op, err)
		}
		result = append(result, n)
	}
	if err := rows.Err(); err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return result, nil
}
func (r *PgNotificationRepository) UnreadCount(ctx context.Context, userID uint) (int64, error) {
	const op serrors.Op = "PgNotificationRepository.UnreadCount"
	tenant, err := composables.UseTenantID(ctx)
	if err != nil {
		return 0, serrors.Wrap(op, err)
	}
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return 0, serrors.Wrap(op, err)
	}
	var count int64
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM core.notifications WHERE tenant_id=$1 AND user_id=$2 AND read_at IS NULL`, tenant, userID).Scan(&count); err != nil {
		return 0, serrors.Wrap(op, err)
	}
	return count, nil
}
func (r *PgNotificationRepository) MarkRead(ctx context.Context, userID uint, id uuid.UUID) (notification.Notification, error) {
	const op serrors.Op = "PgNotificationRepository.MarkRead"
	tenant, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	read, err := scanNotification(tx.QueryRow(ctx, `UPDATE core.notifications SET read_at=COALESCE(read_at,CURRENT_TIMESTAMP) WHERE tenant_id=$1 AND user_id=$2 AND id=$3 RETURNING `+notificationColumns, tenant, userID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, serrors.New(serrors.NotFound, "").WithOp(op).WithCause(notification.ErrNotFound)
	}
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return read, nil
}
func (r *PgNotificationRepository) MarkAllRead(ctx context.Context, userID uint) (notification.ReadBatch, error) {
	const op serrors.Op = "PgNotificationRepository.MarkAllRead"
	var batch notification.ReadBatch
	tenant, err := composables.UseTenantID(ctx)
	if err != nil {
		return batch, serrors.Wrap(op, err)
	}
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return batch, serrors.Wrap(op, err)
	}
	// clock_timestamp, unlike CURRENT_TIMESTAMP, differs from a MarkRead of the same transaction.
	err = tx.QueryRow(ctx, `WITH batch AS MATERIALIZED (SELECT clock_timestamp() AS read_at), read AS (UPDATE core.notifications n SET read_at=batch.read_at FROM batch WHERE n.tenant_id=$1 AND n.user_id=$2 AND n.read_at IS NULL RETURNING 1) SELECT (SELECT COUNT(*) FROM read),read_at FROM batch`, tenant, userID).Scan(&batch.Count, &batch.ReadAt)
	if err != nil {
		return notification.ReadBatch{}, serrors.Wrap(op, err)
	}
	return batch, nil
}
func (r *PgNotificationRepository) UndoMarkAllRead(ctx context.Context, userID uint, readAt time.Time) error {
	const op serrors.Op = "PgNotificationRepository.UndoMarkAllRead"
	tenant, err := composables.UseTenantID(ctx)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	if _, err := tx.Exec(ctx, `UPDATE core.notifications SET read_at=NULL WHERE tenant_id=$1 AND user_id=$2 AND read_at=$3`, tenant, userID, readAt); err != nil {
		return serrors.Wrap(op, err)
	}
	return nil
}
