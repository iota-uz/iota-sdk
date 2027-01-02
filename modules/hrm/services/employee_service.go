// Package services provides this package.
package services

import (
	"context"
	"strconv"

	"github.com/iota-uz/iota-sdk/modules/hrm/domain/aggregates/employee"
	"github.com/iota-uz/iota-sdk/modules/hrm/permissions"
	"github.com/iota-uz/iota-sdk/modules/logging/history"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/eventbus"
)

type EmployeeService struct {
	repo          employee.Repository
	publisher     eventbus.EventBus
	historyWriter history.Writer
}

func NewEmployeeService(repo employee.Repository, publisher eventbus.EventBus, historyWriter history.Writer) *EmployeeService {
	return &EmployeeService{
		repo:          repo,
		publisher:     publisher,
		historyWriter: historyWriter,
	}
}

func (s *EmployeeService) Count(ctx context.Context) (int64, error) {
	if err := composables.CanUser(ctx, permissions.EmployeeRead); err != nil {
		return 0, err
	}
	return s.repo.Count(ctx)
}

func (s *EmployeeService) GetAll(ctx context.Context) ([]employee.Employee, error) {
	if err := composables.CanUser(ctx, permissions.EmployeeRead); err != nil {
		return nil, err
	}
	return s.repo.GetAll(ctx)
}

func (s *EmployeeService) GetByID(ctx context.Context, id uint) (employee.Employee, error) {
	if err := composables.CanUser(ctx, permissions.EmployeeRead); err != nil {
		return nil, err
	}
	return s.repo.GetByID(ctx, id)
}

func (s *EmployeeService) GetPaginated(ctx context.Context, params *employee.FindParams) ([]employee.Employee, error) {
	if err := composables.CanUser(ctx, permissions.EmployeeRead); err != nil {
		return nil, err
	}
	return s.repo.GetPaginated(ctx, params)
}

func (s *EmployeeService) Create(ctx context.Context, data *employee.CreateDTO) error {
	if err := composables.CanUser(ctx, permissions.EmployeeCreate); err != nil {
		return err
	}
	entity, err := data.ToEntity()
	if err != nil {
		return err
	}
	var createdEntity employee.Employee
	err = composables.InTx(ctx, func(txCtx context.Context) error {
		createdEntity, err = s.repo.Create(txCtx, entity)
		if err != nil {
			return err
		}
		if err := history.RecordMutation(txCtx, s.historyWriter, history.Mutation{
			Type: EmployeeCreated, Version: 1, Resource: EmployeeResource, ID: employeeID(createdEntity.ID()),
			After: employeeSnapshot(createdEntity),
		}); err != nil {
			return err
		}
		return publishEmployeeCreated(txCtx, createdEntity)
	})
	if err != nil {
		return err
	}
	ev, err := employee.NewCreatedEvent(composables.WithoutTx(ctx), *data, createdEntity)
	if err != nil {
		return err
	}
	if err := composables.AfterCommit(ctx, func() { s.publisher.Publish(ev) }); err != nil {
		return err
	}
	return nil
}

func (s *EmployeeService) Update(ctx context.Context, id uint, data *employee.UpdateDTO) error {
	if err := composables.CanUser(ctx, permissions.EmployeeUpdate); err != nil {
		return err
	}
	entity, err := data.ToEntity(id)
	if err != nil {
		return err
	}
	err = composables.InTx(ctx, func(txCtx context.Context) error {
		// The row is locked before the baseline of the diff is read: of two
		// concurrent saves of one change only the first reports it.
		if err := s.repo.LockByID(txCtx, id); err != nil {
			return err
		}
		before, err := s.repo.GetByID(txCtx, id)
		if err != nil {
			return err
		}
		if err := s.repo.Update(txCtx, entity); err != nil {
			return err
		}
		after, err := s.repo.GetByID(txCtx, id)
		if err != nil {
			return err
		}
		if err := history.RecordMutation(txCtx, s.historyWriter, history.Mutation{
			Type: EmployeeUpdated, Version: 1, Resource: EmployeeResource, ID: employeeID(id),
			Before: employeeSnapshot(before), After: employeeSnapshot(after),
		}); err != nil {
			return err
		}
		return publishEmployeeUpdated(txCtx, before, after)
	})
	if err != nil {
		return err
	}
	ev, err := employee.NewUpdatedEvent(composables.WithoutTx(ctx), *data, entity)
	if err != nil {
		return err
	}
	if err := composables.AfterCommit(ctx, func() { s.publisher.Publish(ev) }); err != nil {
		return err
	}
	return nil
}

func (s *EmployeeService) Delete(ctx context.Context, id uint) (employee.Employee, error) {
	if err := composables.CanUser(ctx, permissions.EmployeeDelete); err != nil {
		return nil, err
	}
	var entity employee.Employee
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
			Type: EmployeeDeleted, Version: 1, Resource: EmployeeResource, ID: employeeID(id),
			Before: employeeSnapshot(entity),
		})
	})
	if err != nil {
		return nil, err
	}
	ev, err := employee.NewDeletedEvent(composables.WithoutTx(ctx), entity)
	if err != nil {
		return nil, err
	}
	if err := composables.AfterCommit(ctx, func() { s.publisher.Publish(ev) }); err != nil {
		return nil, err
	}
	return entity, nil
}

func employeeID(id uint) string {
	return strconv.FormatUint(uint64(id), 10)
}
