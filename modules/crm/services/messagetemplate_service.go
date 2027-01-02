// Package services provides this package.
package services

import (
	"context"

	messagetemplate "github.com/iota-uz/iota-sdk/modules/crm/domain/entities/message-template"
	"github.com/iota-uz/iota-sdk/modules/crm/permissions"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/eventbus"
	"github.com/iota-uz/iota-sdk/pkg/rbac"
)

type MessageTemplateService struct {
	repo      messagetemplate.Repository
	publisher eventbus.EventBus
}

func NewMessageTemplateService(
	repo messagetemplate.Repository, publisher eventbus.EventBus,
) *MessageTemplateService {
	return &MessageTemplateService{
		repo:      repo,
		publisher: publisher,
	}
}

// canReadTemplates also admits a user who reads clients: the chat offers the
// templates to everyone who writes in it.
func canReadTemplates(ctx context.Context) error {
	return composables.CanUserAny(ctx, rbac.Perm(permissions.MessageTemplateRead), rbac.Perm(permissions.ClientRead))
}

func (s *MessageTemplateService) Count(ctx context.Context) (int64, error) {
	if err := canReadTemplates(ctx); err != nil {
		return 0, err
	}
	return s.repo.Count(ctx)
}

func (s *MessageTemplateService) GetAll(ctx context.Context) ([]messagetemplate.MessageTemplate, error) {
	if err := canReadTemplates(ctx); err != nil {
		return nil, err
	}
	return s.repo.GetAll(ctx)
}

func (s *MessageTemplateService) GetByID(ctx context.Context, id uint) (messagetemplate.MessageTemplate, error) {
	if err := canReadTemplates(ctx); err != nil {
		return nil, err
	}
	return s.repo.GetByID(ctx, id)
}

func (s *MessageTemplateService) GetPaginated(
	ctx context.Context,
	params *messagetemplate.FindParams,
) ([]messagetemplate.MessageTemplate, error) {
	if err := canReadTemplates(ctx); err != nil {
		return nil, err
	}
	return s.repo.GetPaginated(ctx, params)
}

func (s *MessageTemplateService) Create(
	ctx context.Context,
	data *messagetemplate.CreateDTO,
) (messagetemplate.MessageTemplate, error) {
	if err := composables.CanUser(ctx, permissions.MessageTemplateCreate); err != nil {
		return nil, err
	}
	entity := data.ToEntity()
	createdEntity, err := s.repo.Create(ctx, entity)
	if err != nil {
		return nil, err
	}
	return createdEntity, nil
}

func (s *MessageTemplateService) Update(
	ctx context.Context,
	id uint,
	data *messagetemplate.UpdateDTO,
) (messagetemplate.MessageTemplate, error) {
	if err := composables.CanUser(ctx, permissions.MessageTemplateUpdate); err != nil {
		return nil, err
	}
	entity, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	updatedEntity, err := s.repo.Update(ctx, data.Apply(entity))
	if err != nil {
		return nil, err
	}
	return updatedEntity, nil
}

func (s *MessageTemplateService) Delete(ctx context.Context, id uint) (messagetemplate.MessageTemplate, error) {
	if err := composables.CanUser(ctx, permissions.MessageTemplateDelete); err != nil {
		return nil, err
	}
	entity, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.repo.Delete(ctx, id); err != nil {
		return nil, err
	}
	return entity, nil
}
