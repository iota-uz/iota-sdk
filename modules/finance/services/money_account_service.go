// Package services provides this package.
package services

import (
	"context"
	"time"

	"github.com/go-faster/errors"
	"github.com/google/uuid"

	moneyaccount "github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/money_account"
	"github.com/iota-uz/iota-sdk/modules/finance/domain/entities/transaction"
	"github.com/iota-uz/iota-sdk/modules/logging/history"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/eventbus"
)

type MoneyAccountService struct {
	repo            moneyaccount.Repository
	transactionRepo transaction.Repository
	publisher       eventbus.EventBus
	historyWriter   history.Writer
}

func NewMoneyAccountService(
	repo moneyaccount.Repository,
	transactionRepo transaction.Repository,
	publisher eventbus.EventBus,
	historyWriter history.Writer,
) *MoneyAccountService {
	return &MoneyAccountService{
		repo:            repo,
		transactionRepo: transactionRepo,
		publisher:       publisher,
		historyWriter:   historyWriter,
	}
}

func (s *MoneyAccountService) GetByID(ctx context.Context, id uuid.UUID) (moneyaccount.Account, error) {
	return s.repo.GetByID(ctx, id)
}

func (s *MoneyAccountService) GetAll(ctx context.Context) ([]moneyaccount.Account, error) {
	return s.repo.GetAll(ctx)
}

func (s *MoneyAccountService) GetPaginated(
	ctx context.Context, params *moneyaccount.FindParams,
) ([]moneyaccount.Account, error) {
	return s.repo.GetPaginated(ctx, params)
}

func (s *MoneyAccountService) RecalculateBalance(ctx context.Context, id uuid.UUID) error {
	return s.repo.RecalculateBalance(ctx, id)
}

func (s *MoneyAccountService) Create(ctx context.Context, entity moneyaccount.Account) (moneyaccount.Account, error) {
	createdEvent, err := moneyaccount.NewCreatedEvent(ctx, entity, entity)
	if err != nil {
		return nil, err
	}

	var createdEntity moneyaccount.Account
	err = composables.InTx(ctx, func(txCtx context.Context) error {
		createdEntity, err = s.repo.Create(txCtx, entity)
		if err != nil {
			return errors.Wrap(err, "accountRepo.Create")
		}
		if createdEntity.Balance() != nil && createdEntity.Balance().Amount() != 0 {
			if _, err := s.transactionRepo.Create(txCtx, createdEntity.InitialTransaction()); err != nil {
				return errors.Wrap(err, "transactionRepo.Create")
			}
		}
		return history.RecordMutation(txCtx, s.historyWriter, history.Mutation{
			Type: MoneyAccountCreated, Version: 1, Resource: MoneyAccountResource, ID: createdEntity.ID().String(),
			Label: createdEntity.Name(), After: moneyAccountSnapshot(createdEntity),
		})
	})
	if err != nil {
		return nil, err
	}

	createdEvent.Result = createdEntity
	s.publisher.Publish(createdEvent)
	return createdEntity, nil
}

func (s *MoneyAccountService) Update(ctx context.Context, entity moneyaccount.Account) (moneyaccount.Account, error) {
	updatedEvent, err := moneyaccount.NewUpdatedEvent(ctx, entity, entity)
	if err != nil {
		return nil, err
	}

	var updatedEntity moneyaccount.Account
	err = composables.InTx(ctx, func(txCtx context.Context) error {
		before, err := s.recordAdjustment(txCtx, entity)
		if err != nil {
			return err
		}
		updatedEntity, err = s.repo.Update(txCtx, entity)
		if err != nil {
			return err
		}
		return history.RecordMutation(txCtx, s.historyWriter, history.Mutation{
			Type: MoneyAccountUpdated, Version: 1, Resource: MoneyAccountResource, ID: entity.ID().String(),
			Label: updatedEntity.Name(), Before: moneyAccountSnapshot(before), After: moneyAccountSnapshot(updatedEntity),
		})
	})
	if err != nil {
		return nil, err
	}

	updatedEvent.Result = updatedEntity
	s.publisher.Publish(updatedEvent)
	return updatedEntity, nil
}

// recordAdjustment keeps the balance explained by transactions: a balance
// typed by hand is booked as an adjustment for the difference. It returns the
// account as stored before the change.
func (s *MoneyAccountService) recordAdjustment(ctx context.Context, entity moneyaccount.Account) (moneyaccount.Account, error) {
	if err := s.repo.RecalculateBalance(ctx, entity.ID()); err != nil {
		return nil, errors.Wrap(err, "accountRepo.RecalculateBalance")
	}
	current, err := s.repo.GetByID(ctx, entity.ID())
	if err != nil {
		return nil, errors.Wrap(err, "accountRepo.GetByID")
	}
	if !current.Balance().SameCurrency(entity.Balance()) {
		return current, nil
	}
	diff, err := entity.Balance().Subtract(current.Balance())
	if err != nil {
		return nil, err
	}
	if diff.IsZero() {
		return current, nil
	}

	side := transaction.WithDestinationAccountID(entity.ID())
	if diff.IsNegative() {
		side = transaction.WithOriginAccountID(entity.ID())
	}
	now := time.Now()
	adjustment := transaction.New(
		diff.Absolute(),
		transaction.Adjustment,
		side,
		transaction.WithTransactionDate(now),
		transaction.WithAccountingPeriod(now),
	)
	if _, err := s.transactionRepo.Create(ctx, adjustment); err != nil {
		return nil, errors.Wrap(err, "transactionRepo.Create")
	}
	return current, nil
}

func (s *MoneyAccountService) Delete(ctx context.Context, id uuid.UUID) (moneyaccount.Account, error) {
	entity, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	deletedEvent, err := moneyaccount.NewDeletedEvent(ctx, entity)
	if err != nil {
		return nil, err
	}

	err = composables.InTx(ctx, func(txCtx context.Context) error {
		if err := s.repo.Delete(txCtx, id); err != nil {
			return err
		}
		return history.RecordMutation(txCtx, s.historyWriter, history.Mutation{
			Type: MoneyAccountDeleted, Version: 1, Resource: MoneyAccountResource, ID: id.String(),
			Label: entity.Name(), Before: moneyAccountSnapshot(entity),
		})
	})
	if err != nil {
		return nil, err
	}

	s.publisher.Publish(deletedEvent)
	return entity, nil
}

func (s *MoneyAccountService) Count(ctx context.Context, params *moneyaccount.FindParams) (int64, error) {
	return s.repo.Count(ctx, params)
}
