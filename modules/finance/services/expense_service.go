// Package services provides this package.
package services

import (
	"bytes"
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	"github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/expense"
	"github.com/iota-uz/iota-sdk/modules/finance/permissions"
	"github.com/iota-uz/iota-sdk/modules/logging/history"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/eventbus"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

type ExpenseService struct {
	repo           expense.Repository
	publisher      eventbus.EventBus
	accountService *MoneyAccountService
	uploadRepo     upload.Repository
	historyWriter  history.Writer
}

func NewExpenseService(
	repo expense.Repository,
	publisher eventbus.EventBus,
	accountService *MoneyAccountService,
	uploadRepo upload.Repository,
	historyWriter history.Writer,
) *ExpenseService {
	return &ExpenseService{
		repo:           repo,
		publisher:      publisher,
		accountService: accountService,
		uploadRepo:     uploadRepo,
		historyWriter:  historyWriter,
	}
}

func (s *ExpenseService) GetByID(ctx context.Context, id uuid.UUID) (expense.Expense, error) {
	if err := composables.CanUser(ctx, permissions.ExpenseRead); err != nil {
		return nil, err
	}
	return s.repo.GetByID(ctx, id)
}

func (s *ExpenseService) GetAll(ctx context.Context) ([]expense.Expense, error) {
	if err := composables.CanUser(ctx, permissions.ExpenseRead); err != nil {
		return nil, err
	}
	return s.repo.GetAll(ctx)
}

func (s *ExpenseService) GetPaginated(
	ctx context.Context, params *expense.FindParams,
) ([]expense.Expense, error) {
	if err := composables.CanUser(ctx, permissions.ExpenseRead); err != nil {
		return nil, err
	}
	return s.repo.GetPaginated(ctx, params)
}

func (s *ExpenseService) Create(ctx context.Context, entity expense.Expense) (expense.Expense, error) {
	if err := composables.CanUser(ctx, permissions.ExpenseCreate); err != nil {
		return nil, err
	}
	if err := composables.CheckAfterCommit(ctx); err != nil {
		return nil, err
	}

	createdEvent, err := expense.NewCreatedEvent(ctx, entity)
	if err != nil {
		return nil, err
	}

	var created expense.Expense
	err = composables.InTx(ctx, func(txCtx context.Context) error {
		created, err = s.repo.Create(txCtx, entity)
		if err != nil {
			return err
		}
		if err := s.accountService.RecalculateBalance(txCtx, entity.Account().ID()); err != nil {
			return err
		}
		if err := history.RecordMutation(txCtx, s.historyWriter, history.Mutation{
			Type: ExpenseCreated, Version: 1, Resource: ExpenseResource, ID: created.ID().String(),
			After: expenseSnapshot(created),
		}); err != nil {
			return err
		}
		return publishExpenseCreated(txCtx, entity, created)
	})
	if err != nil {
		return nil, err
	}

	if err := composables.AfterCommit(ctx, func() { s.publisher.Publish(createdEvent) }); err != nil {
		return nil, err
	}
	return created, nil
}

func (s *ExpenseService) Update(ctx context.Context, entity expense.Expense) (expense.Expense, error) {
	if err := composables.CanUser(ctx, permissions.ExpenseUpdate); err != nil {
		return nil, err
	}
	if err := composables.CheckAfterCommit(ctx); err != nil {
		return nil, err
	}

	updatedEvent, err := expense.NewUpdatedEvent(ctx, entity)
	if err != nil {
		return nil, err
	}

	var updated expense.Expense
	err = composables.InTx(ctx, func(txCtx context.Context) error {
		before, err := s.repo.GetByID(txCtx, entity.ID())
		if err != nil {
			return err
		}
		updated, err = s.repo.Update(txCtx, entity)
		if err != nil {
			return err
		}
		if err := s.recalculateAccounts(txCtx, expenseAccountID(before), expenseAccountID(entity)); err != nil {
			return err
		}
		return history.RecordMutation(txCtx, s.historyWriter, history.Mutation{
			Type: ExpenseUpdated, Version: 1, Resource: ExpenseResource, ID: entity.ID().String(),
			Before: expenseSnapshot(before), After: expenseSnapshot(updated),
		})
	})
	if err != nil {
		return nil, err
	}

	if err := composables.AfterCommit(ctx, func() { s.publisher.Publish(updatedEvent) }); err != nil {
		return nil, err
	}
	return updated, nil
}

func expenseAccountID(e expense.Expense) uuid.UUID {
	if e == nil || e.Account() == nil {
		return uuid.Nil
	}
	return e.Account().ID()
}

func (s *ExpenseService) recalculateAccounts(ctx context.Context, first, second uuid.UUID) error {
	if first != uuid.Nil && second != uuid.Nil && first != second && bytes.Compare(first[:], second[:]) > 0 {
		first, second = second, first
	}
	if first != uuid.Nil {
		if err := s.accountService.RecalculateBalance(ctx, first); err != nil {
			return err
		}
	}
	if second != uuid.Nil && second != first {
		if err := s.accountService.RecalculateBalance(ctx, second); err != nil {
			return err
		}
	}
	return nil
}

func (s *ExpenseService) Delete(ctx context.Context, id uuid.UUID) (expense.Expense, error) {
	if err := composables.CanUser(ctx, permissions.ExpenseDelete); err != nil {
		return nil, err
	}

	entity, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	deletedEvent, err := expense.NewDeletedEvent(ctx, entity)
	if err != nil {
		return nil, err
	}

	err = composables.InTx(ctx, func(txCtx context.Context) error {
		if err := s.repo.Delete(txCtx, id); err != nil {
			return err
		}
		if entity.Account() != nil && entity.Account().ID() != uuid.Nil {
			if err := s.accountService.RecalculateBalance(txCtx, entity.Account().ID()); err != nil {
				return err
			}
		}
		return history.RecordMutation(txCtx, s.historyWriter, history.Mutation{
			Type: ExpenseDeleted, Version: 1, Resource: ExpenseResource, ID: id.String(),
			Before: expenseSnapshot(entity),
		})
	})
	if err != nil {
		return nil, err
	}

	s.publisher.Publish(deletedEvent)
	return entity, nil
}

func (s *ExpenseService) Count(ctx context.Context, params *expense.FindParams) (uint, error) {
	count, err := s.repo.Count(ctx, params)
	if err != nil {
		return 0, err
	}
	return uint(count), nil
}

// AttachFileToExpense attaches an upload to an expense
func (s *ExpenseService) AttachFileToExpense(ctx context.Context, expenseID uuid.UUID, uploadID uint) error {
	if err := composables.CanUser(ctx, permissions.ExpenseUpdate); err != nil {
		return err
	}

	// Validate expense exists and user has access
	_, err := s.repo.GetByID(ctx, expenseID)
	if err != nil {
		return fmt.Errorf("failed to find expense: %w", err)
	}

	// Validate upload exists and belongs to same tenant
	upload, err := s.uploadRepo.GetByID(ctx, uploadID)
	if err != nil {
		return fmt.Errorf("failed to find upload: %w", err)
	}

	// Check tenant isolation
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return fmt.Errorf("failed to get tenant ID: %w", err)
	}
	if upload.TenantID() != tenantID {
		return serrors.NewPermissionDenied("upload does not belong to this tenant").WithReason("TENANT_MISMATCH").WithPublic(serrors.Message{ID: "upload.tenant_mismatch"})
	}

	return composables.InTx(ctx, func(txCtx context.Context) error {
		if err := s.repo.AttachFile(txCtx, expenseID, uploadID); err != nil {
			return err
		}
		return recordFileEvent(txCtx, s.historyWriter, ExpenseFileAttached, ExpenseResource, expenseID.String(), uploadID)
	})
}

// DetachFileFromExpense detaches an upload from an expense
func (s *ExpenseService) DetachFileFromExpense(ctx context.Context, expenseID uuid.UUID, uploadID uint) error {
	if err := composables.CanUser(ctx, permissions.ExpenseUpdate); err != nil {
		return err
	}

	// Validate expense exists and user has access
	_, err := s.repo.GetByID(ctx, expenseID)
	if err != nil {
		return fmt.Errorf("failed to find expense: %w", err)
	}

	return composables.InTx(ctx, func(txCtx context.Context) error {
		if err := s.repo.DetachFile(txCtx, expenseID, uploadID); err != nil {
			return err
		}
		return recordFileEvent(txCtx, s.historyWriter, ExpenseFileDetached, ExpenseResource, expenseID.String(), uploadID)
	})
}

// GetExpenseAttachments returns all upload IDs attached to an expense
func (s *ExpenseService) GetExpenseAttachments(ctx context.Context, expenseID uuid.UUID) ([]uint, error) {
	if err := composables.CanUser(ctx, permissions.ExpenseRead); err != nil {
		return nil, err
	}

	// Validate expense exists and user has access
	_, err := s.repo.GetByID(ctx, expenseID)
	if err != nil {
		return nil, fmt.Errorf("failed to find expense: %w", err)
	}

	return s.repo.GetAttachments(ctx, expenseID)
}
