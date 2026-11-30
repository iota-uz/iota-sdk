// Package category provides this package.
package category

import (
	"context"

	"github.com/google/uuid"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/pkg/composables"
)

func NewCreatedEvent(ctx context.Context, data ExpenseCategory) (*CreatedEvent, error) {
	sender, err := composables.UseUser(ctx)
	if err != nil {
		return nil, err
	}
	sess, err := composables.UseSession(ctx)
	if err != nil {
		return nil, err
	}
	parentID, _ := data.ParentID()
	return &CreatedEvent{
		ParentID: uuid.NullUUID{UUID: parentID, Valid: parentID != uuid.Nil},
		Sender:   sender,
		Session:  sess,
		Data:     data,
		Result:   data,
	}, nil
}

func NewUpdatedEvent(ctx context.Context, data ExpenseCategory) (*UpdatedEvent, error) {
	sender, err := composables.UseUser(ctx)
	if err != nil {
		return nil, err
	}
	sess, err := composables.UseSession(ctx)
	if err != nil {
		return nil, err
	}
	parentID, _ := data.ParentID()
	return &UpdatedEvent{
		ParentID: uuid.NullUUID{UUID: parentID, Valid: parentID != uuid.Nil},
		Sender:   sender,
		Session:  sess,
		Data:     data,
		Result:   data,
	}, nil
}

func NewDeletedEvent(ctx context.Context) (*DeletedEvent, error) {
	sender, err := composables.UseUser(ctx)
	if err != nil {
		return nil, err
	}
	sess, err := composables.UseSession(ctx)
	if err != nil {
		return nil, err
	}
	return &DeletedEvent{
		Sender:  sender,
		Session: sess,
		Result:  nil,
	}, nil
}

type CreatedEvent struct {
	ParentID uuid.NullUUID `json:"parent_id"`
	Sender   user.User
	Session  session.Session
	Data     ExpenseCategory
	Result   ExpenseCategory
}

type UpdatedEvent struct {
	ParentID uuid.NullUUID `json:"parent_id"`
	Sender   user.User
	Session  session.Session
	Data     ExpenseCategory
	Result   ExpenseCategory
}

type DeletedEvent struct {
	Sender  user.User
	Session session.Session
	Result  ExpenseCategory
}
