// Package paymentcategory provides this package.
package paymentcategory

import (
	"context"

	"github.com/google/uuid"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/pkg/composables"
)

func NewCreatedEvent(ctx context.Context, data PaymentCategory) (*CreatedEvent, error) {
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

func NewUpdatedEvent(ctx context.Context, data PaymentCategory) (*UpdatedEvent, error) {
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
	Data     PaymentCategory
	Result   PaymentCategory
}

type UpdatedEvent struct {
	ParentID uuid.NullUUID `json:"parent_id"`
	Sender   user.User
	Session  session.Session
	Data     PaymentCategory
	Result   PaymentCategory
}

type DeletedEvent struct {
	Sender  user.User
	Session session.Session
	Result  PaymentCategory
}
