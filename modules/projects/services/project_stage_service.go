// Package services provides this package.
package services

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/logging/history"
	projectstage "github.com/iota-uz/iota-sdk/modules/projects/domain/aggregates/project_stage"
	"github.com/iota-uz/iota-sdk/modules/projects/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/projects/permissions"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/eventbus"
)

type ProjectStageService struct {
	repo          projectstage.Repository
	publisher     eventbus.EventBus
	historyWriter history.Writer
}

func NewProjectStageService(repo projectstage.Repository, publisher eventbus.EventBus, historyWriter history.Writer) *ProjectStageService {
	return &ProjectStageService{
		repo:          repo,
		publisher:     publisher,
		historyWriter: historyWriter,
	}
}

func (s *ProjectStageService) GetByID(ctx context.Context, id uuid.UUID) (projectstage.ProjectStage, error) {
	if err := composables.CanUser(ctx, permissions.ProjectStageRead); err != nil {
		return nil, err
	}
	return s.repo.GetByID(ctx, id)
}

func (s *ProjectStageService) GetAll(ctx context.Context) ([]projectstage.ProjectStage, error) {
	if err := composables.CanUser(ctx, permissions.ProjectStageRead); err != nil {
		return nil, err
	}
	return s.repo.GetAll(ctx)
}

func (s *ProjectStageService) GetPaginated(
	ctx context.Context,
	limit, offset int,
	sortBy []string,
) ([]projectstage.ProjectStage, error) {
	if err := composables.CanUser(ctx, permissions.ProjectStageRead); err != nil {
		return nil, err
	}
	return s.repo.GetPaginated(ctx, limit, offset, sortBy)
}

// Find returns a page of stages matching the search and filters of params.
func (s *ProjectStageService) Find(ctx context.Context, params *projectstage.FindParams) ([]projectstage.ProjectStage, error) {
	if err := composables.CanUser(ctx, permissions.ProjectStageRead); err != nil {
		return nil, err
	}
	return s.repo.Find(ctx, params)
}

// CountFound counts the stages matching params, ignoring paging.
func (s *ProjectStageService) CountFound(ctx context.Context, params *projectstage.FindParams) (int64, error) {
	if err := composables.CanUser(ctx, permissions.ProjectStageRead); err != nil {
		return 0, err
	}
	return s.repo.CountFound(ctx, params)
}

func (s *ProjectStageService) Count(ctx context.Context) (int64, error) {
	if err := composables.CanUser(ctx, permissions.ProjectStageRead); err != nil {
		return 0, err
	}
	return s.repo.Count(ctx)
}

func (s *ProjectStageService) GetByProjectID(ctx context.Context, projectID uuid.UUID) ([]projectstage.ProjectStage, error) {
	if err := composables.CanUser(ctx, permissions.ProjectStageRead); err != nil {
		return nil, err
	}
	return s.repo.GetByProjectID(ctx, projectID)
}

func (s *ProjectStageService) Save(ctx context.Context, stage projectstage.ProjectStage) (projectstage.ProjectStage, error) {
	isNew := stage.ID() == uuid.Nil

	var savedStage projectstage.ProjectStage
	err := composables.InTx(ctx, func(txCtx context.Context) error {
		// Auto-generate stage number if not set and it's a new stage
		if isNew && stage.StageNumber() == 0 {
			nextNumber, err := s.repo.GetNextStageNumber(txCtx, stage.ProjectID())
			if err != nil {
				return err
			}
			stage = stage.UpdateStageNumber(nextNumber)
		}
		var before projectstage.ProjectStage
		if !isNew {
			existing, err := s.repo.GetByID(txCtx, stage.ID())
			if err != nil && !errors.Is(err, persistence.ErrProjectStageNotFound) {
				return err
			}
			before = existing
		}
		// A new entity may already carry an ID.
		needed := permissions.ProjectStageCreate
		if before != nil {
			needed = permissions.ProjectStageUpdate
		}
		if err := composables.CanUser(txCtx, needed); err != nil {
			return err
		}
		var err error
		savedStage, err = s.repo.Save(txCtx, stage)
		if err != nil {
			return err
		}
		m := history.Mutation{Type: ProjectStageCreated, Version: 1, Resource: ProjectStageResource, ID: savedStage.ID().String(), After: projectStageSnapshot(savedStage)}
		if before != nil {
			m.Type, m.Before = ProjectStageUpdated, projectStageSnapshot(before)
		}
		return history.RecordMutation(txCtx, s.historyWriter, m)
	})
	if err != nil {
		return nil, err
	}

	if isNew {
		createdEvent, err := projectstage.NewCreatedEvent(ctx, savedStage)
		if err != nil {
			return nil, err
		}
		s.publisher.Publish(createdEvent)
	} else {
		updatedEvent, err := projectstage.NewUpdatedEvent(ctx, savedStage)
		if err != nil {
			return nil, err
		}
		s.publisher.Publish(updatedEvent)
	}

	return savedStage, nil
}

func (s *ProjectStageService) Create(ctx context.Context, stage projectstage.ProjectStage) error {
	_, err := s.Save(ctx, stage)
	return err
}

func (s *ProjectStageService) Update(ctx context.Context, stage projectstage.ProjectStage) error {
	_, err := s.Save(ctx, stage)
	return err
}

func (s *ProjectStageService) Delete(ctx context.Context, id uuid.UUID) (projectstage.ProjectStage, error) {
	if err := composables.CanUser(ctx, permissions.ProjectStageDelete); err != nil {
		return nil, err
	}
	var entity projectstage.ProjectStage
	err := composables.InTx(ctx, func(txCtx context.Context) error {
		var err error
		entity, err = s.repo.GetByID(txCtx, id)
		if err != nil {
			return err
		}
		if err := s.repo.Delete(txCtx, id); err != nil {
			return err
		}
		return history.RecordMutation(txCtx, s.historyWriter, history.Mutation{
			Type: ProjectStageDeleted, Version: 1, Resource: ProjectStageResource, ID: id.String(),
			Before: projectStageSnapshot(entity),
		})
	})
	if err != nil {
		return nil, err
	}
	deletedEvent, err := projectstage.NewDeletedEvent(ctx, entity)
	if err != nil {
		return nil, err
	}
	s.publisher.Publish(deletedEvent)
	return entity, nil
}

// UpdatePaidAmounts recalculates the paid amount of a stage from its payments.
// It changes nothing the caller chose, so the permission of the payment decides.
func (s *ProjectStageService) UpdatePaidAmounts(ctx context.Context, stageID uuid.UUID) error {
	return s.repo.UpdatePaidAmounts(ctx, stageID)
}
