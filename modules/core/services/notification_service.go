package services

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/notification"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

type notificationDeliveryBufferKey struct{}

type NotificationService struct {
	repo        notification.Repository
	invalidator NotificationInvalidator
}

func NewNotificationService(repo notification.Repository) *NotificationService {
	return &NotificationService{repo: repo}
}

func (s *NotificationService) WithRealtime(invalidator NotificationInvalidator) *NotificationService {
	s.invalidator = invalidator
	return s
}

func (s *NotificationService) NotifyCommitted(ctx context.Context, n notification.Notification) {
	if s.invalidator != nil {
		s.invalidator.Notify(ctx, n)
	}
}

func (s *NotificationService) invalidate(ctx context.Context) {
	if s.invalidator == nil || ctx.Value(constants.TxKey) != nil {
		return
	}
	u, err := composables.UseUser(ctx)
	if err == nil {
		s.invalidator.Invalidate(ctx, u.TenantID(), u.ID())
	}
}

// Deliver is a trusted producer API. Recipient ownership is enforced by the repository.
func (s *NotificationService) Deliver(ctx context.Context, n notification.Notification) (notification.Notification, error) {
	const op serrors.Op = "NotificationService.Deliver"
	if err := notification.Validate(n); err != nil {
		return nil, serrors.New(serrors.Invalid, "").WithOp(op).WithCause(err)
	}
	saved, err := s.repo.Create(ctx, n)
	if err != nil {
		return nil, err
	}
	if buffer, ok := ctx.Value(notificationDeliveryBufferKey{}).(*[]notification.Notification); ok {
		*buffer = append(*buffer, saved)
	} else if ctx.Value(constants.TxKey) == nil {
		s.NotifyCommitted(ctx, saved)
	}
	return saved, nil
}
func (s *NotificationService) List(ctx context.Context, p notification.FindParams) ([]notification.Notification, error) {
	u, err := composables.UseUser(ctx)
	if err != nil {
		return nil, serrors.Wrap("NotificationService.List", err)
	}
	return s.repo.List(ctx, u.ID(), p.Bounded())
}
func (s *NotificationService) UnreadCount(ctx context.Context) (int64, error) {
	u, err := composables.UseUser(ctx)
	if err != nil {
		return 0, serrors.Wrap("NotificationService.UnreadCount", err)
	}
	return s.repo.UnreadCount(ctx, u.ID())
}

// Open marks the notification read and returns it, for the caller to go where it leads.
func (s *NotificationService) Open(ctx context.Context, id uuid.UUID) (notification.Notification, error) {
	u, err := composables.UseUser(ctx)
	if err != nil {
		return nil, serrors.Wrap("NotificationService.Open", err)
	}
	opened, err := s.repo.MarkRead(ctx, u.ID(), id)
	if err != nil {
		return nil, err
	}
	s.invalidate(ctx)
	return opened, nil
}
func (s *NotificationService) MarkRead(ctx context.Context, id uuid.UUID) error {
	_, err := s.Open(ctx, id)
	return err
}

// MarkAllRead returns what it marked, for UndoMarkAllRead.
func (s *NotificationService) MarkAllRead(ctx context.Context) (notification.ReadBatch, error) {
	u, err := composables.UseUser(ctx)
	if err != nil {
		return notification.ReadBatch{}, serrors.Wrap("NotificationService.MarkAllRead", err)
	}
	batch, err := s.repo.MarkAllRead(ctx, u.ID())
	if err != nil {
		return notification.ReadBatch{}, err
	}
	s.invalidate(ctx)
	return batch, nil
}

// UndoMarkAllRead makes the notifications of one MarkAllRead unread again.
func (s *NotificationService) UndoMarkAllRead(ctx context.Context, readAt time.Time) error {
	u, err := composables.UseUser(ctx)
	if err != nil {
		return serrors.Wrap("NotificationService.UndoMarkAllRead", err)
	}
	if err := s.repo.UndoMarkAllRead(ctx, u.ID(), readAt); err != nil {
		return err
	}
	s.invalidate(ctx)
	return nil
}
