package services

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/accrual"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/eventbus"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

type AllocationSpec struct {
	AccrualID     uuid.UUID
	PaymentAmount int64
	AccrualAmount int64
	AllocatedAt   time.Time
	Note          string
}

type AccrualService struct {
	repo      accrual.Repository
	publisher eventbus.EventBus
}

func NewAccrualService(repo accrual.Repository, publisher eventbus.EventBus) *AccrualService {
	return &AccrualService{
		repo:      repo,
		publisher: publisher,
	}
}

func (s *AccrualService) GetByID(ctx context.Context, id uuid.UUID) (accrual.Accrual, error) {
	return s.repo.GetByID(ctx, id)
}

func (s *AccrualService) GetBySource(ctx context.Context, sourceType string, sourceID uuid.UUID) (accrual.Accrual, error) {
	return s.repo.GetBySource(ctx, sourceType, sourceID)
}

func (s *AccrualService) Find(ctx context.Context, params accrual.FindParams) ([]accrual.Accrual, error) {
	return s.repo.Find(ctx, params)
}

func (s *AccrualService) ListAllocationsByAccrual(ctx context.Context, accrualID uuid.UUID) ([]accrual.Allocation, error) {
	return s.repo.ListAllocationsByAccrual(ctx, accrualID)
}

func (s *AccrualService) ListAllocationsByTransaction(ctx context.Context, transactionID uuid.UUID) ([]accrual.Allocation, error) {
	return s.repo.ListAllocationsByTransaction(ctx, transactionID)
}

func (s *AccrualService) publishAfterCommit(txCtx context.Context, event any) error {
	if s.publisher == nil || event == nil {
		return nil
	}
	err := composables.AfterCommit(txCtx, func() {
		s.publisher.Publish(event)
	})
	if errors.Is(err, composables.ErrNoCommitOwner) {
		return nil
	}
	return err
}

func (s *AccrualService) Create(ctx context.Context, entity accrual.Accrual) (accrual.Accrual, error) {
	const op serrors.Op = "AccrualService.Create"
	if err := validateAccrual(entity); err != nil {
		return nil, serrors.Wrap(op, err)
	}
	var created accrual.Accrual
	err := composables.InTx(ctx, func(txCtx context.Context) error {
		var err error
		created, err = s.repo.Create(txCtx, entity)
		if err != nil {
			return err
		}
		return s.publishAfterCommit(txCtx, &accrual.CreatedEvent{Result: created})
	})
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return created, nil
}

func (s *AccrualService) Update(ctx context.Context, entity accrual.Accrual) (accrual.Accrual, error) {
	const op serrors.Op = "AccrualService.Update"
	if err := validateAccrual(entity); err != nil {
		return nil, serrors.Wrap(op, err)
	}
	var before, updated accrual.Accrual
	err := composables.InTx(ctx, func(txCtx context.Context) error {
		if err := s.repo.Lock(txCtx, entity.ID()); err != nil {
			return err
		}
		var err error
		before, err = s.repo.GetByID(txCtx, entity.ID())
		if err != nil {
			return err
		}
		if !before.Status().IsOpen() {
			return accrual.ErrNotOpen
		}
		if entity.Status() != before.Status() {
			return accrual.ErrStatusChangeNotAllowed
		}
		allocated, err := s.repo.SumAllocatedForAccrual(txCtx, entity.ID())
		if err != nil {
			return err
		}
		if allocated > 0 && !strings.EqualFold(before.Amount().Currency().Code, entity.Amount().Currency().Code) {
			return accrual.ErrCurrencyChangeAllocated
		}
		if entity.Amount().Amount() < allocated {
			return accrual.ErrAmountBelowAllocated
		}
		updated, err = s.repo.Update(txCtx, entity)
		if err != nil {
			return err
		}
		return s.publishAfterCommit(txCtx, &accrual.UpdatedEvent{Before: before, Result: updated})
	})
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return updated, nil
}

func (s *AccrualService) Post(ctx context.Context, id uuid.UUID) (accrual.Accrual, error) {
	const op serrors.Op = "AccrualService.Post"
	var before, updated accrual.Accrual
	err := composables.InTx(ctx, func(txCtx context.Context) error {
		if err := s.repo.Lock(txCtx, id); err != nil {
			return err
		}
		var err error
		before, err = s.repo.GetByID(txCtx, id)
		if err != nil {
			return err
		}
		if before.Status() == accrual.StatusCancelled {
			return accrual.ErrNotOpen
		}
		if before.Status() == accrual.StatusPosted {
			updated = before
			return nil
		}
		updated, err = s.repo.Update(txCtx, before.Post())
		if err != nil {
			return err
		}
		return s.publishAfterCommit(txCtx, &accrual.UpdatedEvent{Before: before, Result: updated})
	})
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return updated, nil
}

func (s *AccrualService) Cancel(ctx context.Context, id uuid.UUID) (accrual.Accrual, error) {
	const op serrors.Op = "AccrualService.Cancel"
	var updated accrual.Accrual
	err := composables.InTx(ctx, func(txCtx context.Context) error {
		if err := s.repo.Lock(txCtx, id); err != nil {
			return err
		}
		existing, err := s.repo.GetByID(txCtx, id)
		if err != nil {
			return err
		}
		if existing.Status() == accrual.StatusCancelled {
			updated = existing
			return nil
		}
		allocated, err := s.repo.SumAllocatedForAccrual(txCtx, id)
		if err != nil {
			return err
		}
		if allocated > 0 {
			return accrual.ErrHasAllocations
		}
		updated, err = s.repo.Update(txCtx, existing.Cancel())
		if err != nil {
			return err
		}
		return s.publishAfterCommit(txCtx, &accrual.CancelledEvent{Result: updated})
	})
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return updated, nil
}

func (s *AccrualService) Delete(ctx context.Context, id uuid.UUID) error {
	const op serrors.Op = "AccrualService.Delete"
	var existing accrual.Accrual
	err := composables.InTx(ctx, func(txCtx context.Context) error {
		if err := s.repo.Lock(txCtx, id); err != nil {
			return err
		}
		var err error
		existing, err = s.repo.GetByID(txCtx, id)
		if err != nil {
			return err
		}
		allocated, err := s.repo.SumAllocatedForAccrual(txCtx, id)
		if err != nil {
			return err
		}
		if allocated > 0 {
			return accrual.ErrHasAllocations
		}
		if err := s.repo.Delete(txCtx, id); err != nil {
			return err
		}
		return s.publishAfterCommit(txCtx, &accrual.DeletedEvent{Result: existing})
	})
	if err != nil {
		return serrors.Wrap(op, err)
	}
	return nil
}

// UpsertFromSource idempotently creates or updates a POSTED accrual owned by a
// source document (such as a signed project acceptance document).
func (s *AccrualService) UpsertFromSource(ctx context.Context, entity accrual.Accrual) (accrual.Accrual, error) {
	const op serrors.Op = "AccrualService.UpsertFromSource"
	if err := validateAccrual(entity); err != nil {
		return nil, serrors.Wrap(op, err)
	}
	sourceID := entity.SourceID()
	if sourceID == nil || *sourceID == uuid.Nil {
		return nil, serrors.Wrap(op, errors.New("source_id is required"))
	}
	var result accrual.Accrual
	err := composables.InTx(ctx, func(txCtx context.Context) error {
		existing, err := s.repo.GetBySource(txCtx, entity.SourceType(), *sourceID)
		if errors.Is(err, accrual.ErrNotFound) {
			result, err = s.repo.Create(txCtx, entity.Post())
			if err != nil {
				return err
			}
			return s.publishAfterCommit(txCtx, &accrual.CreatedEvent{Result: result})
		}
		if err != nil {
			return err
		}
		if err := s.repo.Lock(txCtx, existing.ID()); err != nil {
			return err
		}
		existing, err = s.repo.GetByID(txCtx, existing.ID())
		if err != nil {
			return err
		}
		if existing.Status() == accrual.StatusCancelled {
			result, err = s.repo.Create(txCtx, entity.Post())
			if err != nil {
				return err
			}
			return s.publishAfterCommit(txCtx, &accrual.CreatedEvent{Result: result})
		}
		allocated, err := s.repo.SumAllocatedForAccrual(txCtx, existing.ID())
		if err != nil {
			return err
		}
		if allocated > 0 && !strings.EqualFold(existing.Amount().Currency().Code, entity.Amount().Currency().Code) {
			return accrual.ErrCurrencyChangeAllocated
		}
		if entity.Amount().Amount() < allocated {
			return accrual.ErrAmountBelowAllocated
		}
		updated := existing.
			UpdateAmount(entity.Amount()).
			UpdateAccountingPeriod(entity.AccountingPeriod()).
			UpdateDueDate(entity.DueDate()).
			UpdateExpenseCategoryID(entity.ExpenseCategoryID()).
			UpdatePaymentCategoryID(entity.PaymentCategoryID()).
			UpdateCounterpartyID(entity.CounterpartyID()).
			UpdateEmployeeID(entity.EmployeeID()).
			UpdateProjectID(entity.ProjectID()).
			UpdateDescription(entity.Description()).
			Post()
		result, err = s.repo.Update(txCtx, updated)
		if err != nil {
			return err
		}
		return s.publishAfterCommit(txCtx, &accrual.UpdatedEvent{Before: existing, Result: result})
	})
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return result, nil
}

// CancelBySource cancels the open accrual owned by (sourceType, sourceID).
// It is a no-op if no open accrual exists, and refuses with ErrHasAllocations
// if payments have already been allocated to it.
func (s *AccrualService) CancelBySource(ctx context.Context, sourceType string, sourceID uuid.UUID) error {
	const op serrors.Op = "AccrualService.CancelBySource"
	err := composables.InTx(ctx, func(txCtx context.Context) error {
		existing, err := s.repo.GetBySource(txCtx, sourceType, sourceID)
		if errors.Is(err, accrual.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := s.repo.Lock(txCtx, existing.ID()); err != nil {
			return err
		}
		existing, err = s.repo.GetByID(txCtx, existing.ID())
		if err != nil {
			return err
		}
		if existing.Status() == accrual.StatusCancelled {
			return nil
		}
		allocated, err := s.repo.SumAllocatedForAccrual(txCtx, existing.ID())
		if err != nil {
			return err
		}
		if allocated > 0 {
			return accrual.ErrHasAllocations
		}
		cancelled, err := s.repo.Update(txCtx, existing.Cancel())
		if err != nil {
			return err
		}
		return s.publishAfterCommit(txCtx, &accrual.CancelledEvent{Result: cancelled})
	})
	if err != nil {
		return serrors.Wrap(op, err)
	}
	return nil
}

func (s *AccrualService) Allocate(ctx context.Context, transactionID uuid.UUID, spec AllocationSpec) (accrual.Allocation, error) {
	created, err := s.AllocateBatch(ctx, transactionID, []AllocationSpec{spec})
	if err != nil {
		return nil, err
	}
	return created[0], nil
}

// AllocateBatch settles one or more posted accruals against a single money
// transaction atomically (enabling e.g. 2 monthly accruals settled by 1 payout).
func (s *AccrualService) AllocateBatch(ctx context.Context, transactionID uuid.UUID, specs []AllocationSpec) ([]accrual.Allocation, error) {
	const op serrors.Op = "AccrualService.AllocateBatch"
	if len(specs) == 0 {
		return nil, serrors.Wrap(op, errors.New("at least one allocation is required"))
	}

	var results []accrual.Allocation
	var events []accrual.AllocatedEvent

	err := composables.InTx(ctx, func(txCtx context.Context) error {
		txInfo, err := s.repo.LockTransaction(txCtx, transactionID)
		if err != nil {
			return err
		}
		txAbsAmount := txInfo.Amount
		if txAbsAmount < 0 {
			txAbsAmount = -txAbsAmount
		}
		if txAbsAmount <= 0 {
			return accrual.ErrInvalidAmount
		}

		// Lock accruals in deterministic UUID order to avoid deadlocks.
		lockIDs := make([]uuid.UUID, 0, len(specs))
		for _, sp := range specs {
			if !slices.Contains(lockIDs, sp.AccrualID) {
				lockIDs = append(lockIDs, sp.AccrualID)
			}
		}
		slices.SortFunc(lockIDs, func(a, b uuid.UUID) int {
			return strings.Compare(a.String(), b.String())
		})
		for _, id := range lockIDs {
			if err := s.repo.Lock(txCtx, id); err != nil {
				return err
			}
		}

		txAllocated, err := s.repo.SumAllocatedForTransaction(txCtx, transactionID)
		if err != nil {
			return err
		}
		accrualAllocated := make(map[uuid.UUID]int64, len(lockIDs))

		results = make([]accrual.Allocation, 0, len(specs))
		events = make([]accrual.AllocatedEvent, 0, len(specs))

		for _, sp := range specs {
			if sp.PaymentAmount <= 0 {
				return accrual.ErrInvalidAmount
			}
			item, err := s.repo.GetByID(txCtx, sp.AccrualID)
			if err != nil {
				return err
			}
			if item.Status() != accrual.StatusPosted {
				return accrual.ErrNotPosted
			}
			if !transactionMatchesDirection(txInfo, item.Direction()) {
				return accrual.ErrDirectionMismatch
			}

			accrualAmt := sp.AccrualAmount
			txCurrency := strings.ToUpper(strings.TrimSpace(txInfo.CurrencyCode))
			accCurrency := strings.ToUpper(strings.TrimSpace(item.Amount().Currency().Code))
			if accrualAmt <= 0 {
				if txCurrency == "" || txCurrency == accCurrency {
					accrualAmt = sp.PaymentAmount
				} else {
					return accrual.ErrCrossCurrencyAmountRequired
				}
			}

			if txAllocated+sp.PaymentAmount > txAbsAmount {
				return accrual.ErrTransactionOverAllocated
			}

			alreadyOnAccrual, ok := accrualAllocated[sp.AccrualID]
			if !ok {
				alreadyOnAccrual, err = s.repo.SumAllocatedForAccrual(txCtx, sp.AccrualID)
				if err != nil {
					return err
				}
			}
			if alreadyOnAccrual+accrualAmt > item.Amount().Amount() {
				return accrual.ErrAccrualOverAllocated
			}

			when := sp.AllocatedAt
			if when.IsZero() {
				when = txInfo.TransactionDate
				if when.IsZero() {
					when = time.Now().UTC()
				}
			}

			created, err := s.repo.CreateAllocation(txCtx, accrual.NewAllocation(
				transactionID, sp.AccrualID, sp.PaymentAmount, accrualAmt,
				accrual.WithAllocatedAt(when),
				accrual.WithAllocationNote(sp.Note),
			))
			if err != nil {
				return err
			}
			txAllocated += sp.PaymentAmount
			accrualAllocated[sp.AccrualID] = alreadyOnAccrual + accrualAmt

			refreshed, err := s.repo.GetByID(txCtx, sp.AccrualID)
			if err != nil {
				return err
			}
			results = append(results, created)
			events = append(events, accrual.AllocatedEvent{Allocation: created, Accrual: refreshed})
		}
		for i := range events {
			ev := events[i]
			if err := s.publishAfterCommit(txCtx, &ev); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return results, nil
}

func (s *AccrualService) Deallocate(ctx context.Context, allocationID uuid.UUID) error {
	const op serrors.Op = "AccrualService.Deallocate"
	err := composables.InTx(ctx, func(txCtx context.Context) error {
		existing, err := s.repo.GetAllocationByID(txCtx, allocationID)
		if err != nil {
			return err
		}
		if err := s.repo.Lock(txCtx, existing.AccrualID()); err != nil {
			return err
		}
		if err := s.repo.DeleteAllocation(txCtx, allocationID); err != nil {
			return err
		}
		return s.publishAfterCommit(txCtx, &accrual.DeallocatedEvent{Allocation: existing})
	})
	if err != nil {
		return serrors.Wrap(op, err)
	}
	return nil
}

func validateAccrual(entity accrual.Accrual) error {
	if entity == nil {
		return accrual.ErrInvalidAmount
	}
	if !entity.Direction().IsValid() {
		return accrual.ErrInvalidDirection
	}
	if !entity.Status().IsValid() {
		return accrual.ErrInvalidStatus
	}
	if entity.Amount() == nil || entity.Amount().Amount() <= 0 || strings.TrimSpace(entity.Amount().Currency().Code) == "" {
		return accrual.ErrInvalidAmount
	}
	if entity.AccountingPeriod().IsZero() {
		return accrual.ErrInvalidAccountingPeriod
	}
	if entity.Direction() == accrual.DirectionExpense && entity.PaymentCategoryID() != nil {
		return accrual.ErrCategoryDirectionMismatch
	}
	if entity.Direction() == accrual.DirectionIncome && entity.ExpenseCategoryID() != nil {
		return accrual.ErrCategoryDirectionMismatch
	}
	return nil
}

func transactionMatchesDirection(tx accrual.TransactionSummary, dir accrual.Direction) bool {
	kind := strings.ToUpper(strings.TrimSpace(tx.TransactionType))
	switch dir {
	case accrual.DirectionExpense:
		return kind == "WITHDRAWAL" && tx.DestinationAccountID == nil
	case accrual.DirectionIncome:
		return kind == "DEPOSIT" && tx.OriginAccountID == nil
	default:
		return false
	}
}
