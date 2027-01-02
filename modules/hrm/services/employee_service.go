// Package services provides this package.
package services

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/iota-uz/iota-sdk/modules/hrm/domain/aggregates/employee"
	"github.com/iota-uz/iota-sdk/modules/hrm/domain/entities/position"
	"github.com/iota-uz/iota-sdk/modules/logging/history"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/eventbus"
)

type EmployeeService struct {
	repo          employee.Repository
	publisher     eventbus.EventBus
	historyWriter history.Writer
	positions     *PositionService
}

func NewEmployeeService(repo employee.Repository, publisher eventbus.EventBus, historyWriter history.Writer) *EmployeeService {
	return &EmployeeService{
		repo:          repo,
		publisher:     publisher,
		historyWriter: historyWriter,
	}
}

// NewEmployeeServiceWithPositions is NewEmployeeService that also finds and
// creates the positions submitted by name. Without the position service a new
// position name is refused.
func NewEmployeeServiceWithPositions(
	repo employee.Repository, publisher eventbus.EventBus, historyWriter history.Writer, positions *PositionService,
) *EmployeeService {
	s := NewEmployeeService(repo, publisher, historyWriter)
	s.positions = positions
	return s
}

// PositionNames lists the position names of the tenant to suggest in a form.
func (s *EmployeeService) PositionNames(ctx context.Context) ([]string, error) {
	if s.positions == nil {
		return nil, nil
	}
	positions, err := s.positions.GetAll(ctx)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(positions))
	for _, p := range positions {
		names = append(names, p.Name)
	}
	return employee.PositionNames(names), nil
}

// resolvePositions maps submitted names to positions. A name that is exactly the
// one of a held position keeps that position, so names that differ only in
// spaces stay apart; any other name is trimmed, then kept, found or created.
func (s *EmployeeService) resolvePositions(ctx context.Context, held []*position.Position, submitted []string) ([]*position.Position, error) {
	resolved := make([]*position.Position, 0, len(submitted))
	keep := func(same func(held string) bool) bool {
		for _, p := range held {
			if !slices.Contains(resolved, p) && same(p.Name) {
				resolved = append(resolved, p)
				return true
			}
		}
		return false
	}
	var rest []string
	for _, name := range submitted {
		if !keep(func(held string) bool { return held == name || inputValue.Replace(held) == name }) {
			rest = append(rest, name)
		}
	}
	for _, name := range employee.PositionNames(rest) {
		if keep(func(held string) bool { return strings.TrimSpace(held) == name }) {
			continue
		}
		if s.positions == nil {
			return nil, employee.ErrInvalidPosition
		}
		p, err := s.positions.FindOrCreate(ctx, name)
		if err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(resolved, func(r *position.Position) bool { return r.ID == p.ID }) {
			resolved = append(resolved, p)
		}
	}
	return resolved, nil
}

// inputValue gives a name as a text input submits it: browsers drop line breaks.
var inputValue = strings.NewReplacer("\r", "", "\n", "")

func (s *EmployeeService) Count(ctx context.Context) (int64, error) {
	return s.repo.Count(ctx)
}

func (s *EmployeeService) GetAll(ctx context.Context) ([]employee.Employee, error) {
	return s.repo.GetAll(ctx)
}

func (s *EmployeeService) GetByID(ctx context.Context, id uint) (employee.Employee, error) {
	return s.repo.GetByID(ctx, id)
}

func (s *EmployeeService) GetPaginated(ctx context.Context, params *employee.FindParams) ([]employee.Employee, error) {
	return s.repo.GetPaginated(ctx, params)
}

func (s *EmployeeService) Create(ctx context.Context, data *employee.CreateDTO) error {
	entity, err := data.ToEntity()
	if err != nil {
		return err
	}
	var createdEntity employee.Employee
	err = composables.InTx(ctx, func(txCtx context.Context) error {
		positions, err := s.resolvePositions(txCtx, nil, data.Positions)
		if err != nil {
			return err
		}
		entity = entity.UpdateJobInfo(positions, entity.Level(), entity.EmploymentStatus())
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
		positions, level, status := before.Positions(), before.Level(), before.EmploymentStatus()
		if data.Positions != nil {
			if positions, err = s.resolvePositions(txCtx, before.Positions(), data.Positions); err != nil {
				return err
			}
		}
		if data.Level != nil {
			level = entity.Level()
		}
		if data.EmploymentStatus != nil {
			status = entity.EmploymentStatus()
		}
		entity = entity.UpdateJobInfo(positions, level, status)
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
