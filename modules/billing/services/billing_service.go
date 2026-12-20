// Package services provides this package.
package services

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/billing/domain/aggregates/billing"
	"github.com/iota-uz/iota-sdk/modules/billing/domain/aggregates/details"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/eventbus"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

type CreateTransactionCommand struct {
	TenantID uuid.UUID
	Quantity float64
	Currency billing.Currency
	Gateway  billing.Gateway
	Details  details.Details
}

type CancelTransactionCommand struct {
	TransactionID uuid.UUID
}

type RefundTransactionCommand struct {
	TransactionID uuid.UUID
	Quantity      float64
}

type BillingService struct {
	repo        billing.Repository
	providers   map[billing.Gateway]billing.Provider
	publisher   eventbus.EventBus
	credentials *billing.CredentialsResolver
	lease       time.Duration
	callback    billing.TransactionCallback
	mu          sync.RWMutex
}

// Option configures a BillingService.
type Option func(*BillingService)

// WithCredentials sets the resolver of the companies' merchant credentials: the gateway controllers verify
// an incoming request with the credentials of the transaction it names, through it. Without one every
// gateway callback is refused.
func WithCredentials(resolver *billing.CredentialsResolver) Option {
	return func(s *BillingService) {
		s.credentials = resolver
	}
}

// WithOperationLease sets how long an attempt of a provider operation holds it (default OperationLease).
func WithOperationLease(lease time.Duration) Option {
	return func(s *BillingService) {
		if lease > 0 {
			s.lease = lease
		}
	}
}

func NewBillingService(
	repo billing.Repository,
	providers []billing.Provider,
	publisher eventbus.EventBus,
	opts ...Option,
) *BillingService {
	providerMap := make(map[billing.Gateway]billing.Provider)
	for _, provider := range providers {
		providerMap[provider.Gateway()] = provider
	}

	s := &BillingService{
		repo:      repo,
		providers: providerMap,
		publisher: publisher,
		lease:     OperationLease,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// Credentials is the resolver of merchant credentials; it answers ErrCredentialsNotConfigured when none
// was set.
func (s *BillingService) Credentials() *billing.CredentialsResolver {
	return s.credentials
}

// MerchantAccounts lists the merchant accounts payments of gateway are recorded under; ok is false when the
// repository cannot list them (it does not implement billing.MerchantDirectory).
func (s *BillingService) MerchantAccounts(ctx context.Context, gateway billing.Gateway) ([]billing.MerchantAccount, bool, error) {
	directory, ok := s.repo.(billing.MerchantDirectory)
	if !ok {
		return nil, false, nil
	}
	accounts, err := directory.MerchantAccounts(ctx, gateway)
	return accounts, true, err
}

// Provider is the provider registered for gateway, nil when there is none.
func (s *BillingService) Provider(gateway billing.Gateway) billing.Provider {
	return s.providers[gateway]
}

func (s *BillingService) Count(ctx context.Context, params *billing.FindParams) (int64, error) {
	return s.repo.Count(ctx, params)
}

func (s *BillingService) GetByID(ctx context.Context, id uuid.UUID) (billing.Transaction, error) {
	return s.repo.GetByID(ctx, id)
}

func (s *BillingService) GetByDetailsFields(
	ctx context.Context,
	gateway billing.Gateway,
	filters []billing.DetailsFieldFilter,
) ([]billing.Transaction, error) {
	return s.repo.GetByDetailsFields(ctx, gateway, filters)
}

func (s *BillingService) GetPaginated(ctx context.Context, params *billing.FindParams) ([]billing.Transaction, error) {
	return s.repo.GetPaginated(ctx, params)
}

// OperationLease is how long an attempt of a provider operation holds it before another attempt may call
// the provider again (after a lost result).
const OperationLease = time.Minute

// releaseTimeout bounds releasing a failed attempt's lease.
const releaseTimeout = 5 * time.Second

// Create opens a payment.
//
// A payment of a gateway provider is bound to the company's current merchant account
// (billing.MerchantBinding). When its details key a remote provider call (billing.ProviderOperation: an Octo
// prepare) and the repository is a billing.OperationStore, the operation is claimed before the provider is
// called — the bound payment stored and committed on its own transaction, whatever transaction ctx
// carries:
//
//   - a provider result lost afterwards (a failed save, a rolled-back caller transaction) leaves the claimed
//     payment and its binding; a retry of the same operation id resumes it with the account it was bound
//     to, never one the company rotated to in between, and with the same amount and currency
//     (billing.ErrOperationMismatch otherwise);
//   - a retry of an operation whose result is saved returns the stored payment and calls nothing;
//   - a concurrent attempt gets billing.ErrOperationInProgress instead of calling the provider again;
//   - the provider's result is saved under a row lock and does not overwrite an answer a notification
//     recorded during the call.
//
// The tenant is cmd.TenantID, or the request's when that is empty.
func (s *BillingService) Create(ctx context.Context, cmd *CreateTransactionCommand) (billing.Transaction, error) {
	tenantID := cmd.TenantID
	if tenantID == uuid.Nil {
		if fromCtx, err := composables.UseTenantID(ctx); err == nil {
			tenantID = fromCtx
		}
	}
	entity := billing.New(
		cmd.Quantity,
		cmd.Currency,
		cmd.Gateway,
		cmd.Details,
		billing.WithTenantID(tenantID),
	)

	provider := s.providers[entity.Gateway()]

	createdEvent, err := billing.NewCreatedEvent(ctx, entity)
	if err != nil {
		return nil, err
	}

	var (
		store billing.OperationStore
		claim billing.OperationClaim
	)
	if operation, keyed := entity.Details().(billing.ProviderOperation); keyed && provider != nil {
		st, ok := s.repo.(billing.OperationStore)
		if !ok || s.credentials == nil {
			return nil, billing.ErrOperationStoreRequired
		}
		store = st
		_, key := operation.OperationKey()
		claim, err = store.ClaimOperation(ctx, entity, key, s.lease, func(ctx context.Context) (billing.MerchantBinding, error) {
			creds, err := s.credentials.ForNew(ctx, entity.TenantID(), entity.Gateway())
			return creds.Binding, err
		})
		if err != nil {
			return nil, err
		}
		if claim.Settled {
			return claim.Transaction, nil
		}
		entity = claim.Transaction
	}

	var createdTransaction billing.Transaction
	err = composables.InTx(ctx, func(txCtx context.Context) error {
		if _, keyed := entity.Details().(billing.InvoiceKey); keyed && provider != nil {
			resumed, found, err := s.unpaidInvoice(txCtx, entity)
			if err != nil {
				return err
			}
			if found {
				entity = resumed
			}
		}
		// If provider exists (Click, Payme, Octo, Stripe), use it
		if provider != nil {
			callCtx := txCtx
			if store != nil {
				// The call may not outlive the lease: past it another attempt may call the provider.
				var cancel context.CancelFunc
				callCtx, cancel = context.WithTimeout(txCtx, s.lease)
				defer cancel()
			}
			providedTransaction, err := provider.Create(callCtx, entity)
			if err != nil {
				return err
			}
			if store != nil {
				createdTransaction, err = store.SettleProviderResult(txCtx, providedTransaction, claim.Token)
				return err
			}
			createdTransaction, err = s.repo.Save(txCtx, providedTransaction)
			return err
		}

		// For Details-only gateways (Cash, Integrator), save directly
		createdTransaction, err = s.repo.Save(txCtx, entity)
		return err
	})
	if err != nil {
		if store != nil {
			// The attempt ended here; a retry need not wait for the lease. A result Octo did accept is
			// recovered from its notification (OctoController) or by the retry under the same binding.
			// The caller's context may be what ended the attempt (a deadline during the provider call); the
			// release keeps its values but not its cancellation, bounded on its own.
			releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseTimeout)
			if releaseErr := store.ReleaseOperation(releaseCtx, claim.Transaction.ID(), claim.Token); releaseErr != nil {
				err = errors.Join(err, releaseErr)
			}
			cancel()
		}
		return nil, err
	}

	createdEvent.Result = createdTransaction
	s.publisher.Publish(createdEvent)

	return createdTransaction, nil
}

// ErrInvoiceAmbiguous is returned when several unpaid invoices of a company carry the invoice id a Create
// names, so it cannot tell which one it resumes.
var ErrInvoiceAmbiguous = errors.New("several unpaid invoices carry this id")

// unpaidInvoice is the company's stored invoice with entity's invoice id (billing.InvoiceKey) that is still
// unpaid, locked: Create resumes it under its own merchant binding rather than opening a second invoice
// under the company's current account. One the customer is paying is ErrOperationInProgress; another amount
// or currency is ErrOperationMismatch. found is false when there is none.
func (s *BillingService) unpaidInvoice(txCtx context.Context, entity billing.Transaction) (billing.Transaction, bool, error) {
	path, value := entity.Details().(billing.InvoiceKey).InvoiceKey()
	if value == "" {
		return nil, false, nil
	}
	rows, err := s.repo.GetByDetailsFields(txCtx, entity.Gateway(), []billing.DetailsFieldFilter{
		{Path: path, Operator: billing.OpEqual, Value: value},
	})
	if err != nil {
		return nil, false, err
	}
	var unpaid []billing.Transaction
	for _, row := range rows {
		if row.TenantID() == entity.TenantID() && row.Status().IsActive() {
			unpaid = append(unpaid, row)
		}
	}
	switch {
	case len(unpaid) == 0:
		return nil, false, nil
	case len(unpaid) > 1:
		return nil, false, fmt.Errorf("%w: %s %q", ErrInvoiceAmbiguous, entity.Gateway(), value)
	}
	stored, err := s.repo.GetByIDForUpdate(txCtx, unpaid[0].ID())
	if err != nil {
		return nil, false, err
	}
	switch {
	case stored.Status() != billing.Created:
		return nil, false, fmt.Errorf("%w: invoice %q is being paid", billing.ErrOperationInProgress, value)
	case math.Abs(stored.Amount().Quantity()-entity.Amount().Quantity()) > refundTolerance ||
		stored.Amount().Currency() != entity.Amount().Currency():
		return nil, false, fmt.Errorf("%w: invoice %q", billing.ErrOperationMismatch, value)
	}
	return stored, true, nil
}

func (s *BillingService) Save(ctx context.Context, entity billing.Transaction) (billing.Transaction, error) {
	var (
		createdEvent *billing.CreatedEvent
		updatedEvent *billing.UpdatedEvent
		err          error
	)

	isCreate := entity.ID() == uuid.Nil

	if isCreate {
		createdEvent, err = billing.NewCreatedEvent(ctx, entity)
		if err != nil {
			return nil, err
		}
	} else {
		updatedEvent, err = billing.NewUpdatedEvent(ctx, entity)
		if err != nil {
			return nil, err
		}
	}

	var savedTransaction billing.Transaction
	if err := composables.InTx(ctx, func(txCtx context.Context) error {
		// The previous status is read under a row lock held until commit, so
		// concurrent callbacks of a gateway see each other's outcome and only
		// the one that changes the status announces it.
		var from billing.Status
		if !isCreate {
			before, err := s.repo.GetByIDForUpdate(txCtx, entity.ID())
			if err != nil {
				return err
			}
			from = before.Status()
		}
		saved, err := s.repo.Save(txCtx, entity)
		if err != nil {
			return err
		}
		savedTransaction = saved
		if isCreate {
			return nil
		}
		return publishStatusChange(txCtx, from, saved)
	}); err != nil {
		return nil, err
	}

	if isCreate {
		createdEvent.Result = savedTransaction
		s.publisher.Publish(createdEvent)
	} else {
		updatedEvent.Result = savedTransaction
		s.publisher.Publish(updatedEvent)
	}

	for _, e := range savedTransaction.Events() {
		s.publisher.Publish(e)
	}

	return savedTransaction, nil
}

// ErrTransactionNotCancellable is returned when a cancellation is asked for a
// transaction that has already left the active set: refunded, partially
// refunded, expired, failed, completed, or cancelled once already.
//
// Cancelling one of those describes nothing that can still happen to the money.
// The record would be rewritten to say the payment was never taken, and for a
// refunded transaction that is worse than wrong — the refund disappears from
// the history, leaving money that went back to the customer recorded as money
// that never arrived.
//
// The gateway providers each refuse a *completed* transaction in their own
// protocol's terms (ErrPaymeCancelAfterCompletion, ErrOctoCancelAfterCapture,
// ErrClickCancelAfterPayment). This refuses every other terminal state, and
// refuses it for every gateway — including Cash and Integrator, which have no
// provider at all and whose cancellation is a bare status write with nothing
// standing in front of it.
var ErrTransactionNotCancellable = errors.New("transaction is not active; only a created or pending transaction can be cancelled")

// Cancel voids an unpaid transaction.
//
// A transaction that is no longer active is refused (ErrTransactionNotCancellable)
// before the provider is called and before the updated event is built: a
// cancellation that must not happen should neither reach the gateway nor
// announce a status change that did not occur. The status is read under a row
// lock, so concurrent callers are checked one at a time against the outcome of
// the previous one.
//
// The refusal is an error rather than a silent no-op, including for a
// transaction that is already cancelled. Nothing in this SDK cancels twice — a
// gateway-initiated cancellation (Payme's CancelTransaction) is handled by
// PaymeController.cancel through Save and never arrives here — so the only way
// to reach this method with a dead transaction is a caller that believes the
// transaction is alive, and that caller is better told than humoured.
func (s *BillingService) Cancel(ctx context.Context, cmd *CancelTransactionCommand) (billing.Transaction, error) {
	const op serrors.Op = "BillingService.Cancel"

	var (
		updatedEvent       *billing.UpdatedEvent
		updatedTransaction billing.Transaction
	)
	err := composables.InTx(ctx, func(txCtx context.Context) error {
		entity, err := s.repo.GetByIDForUpdate(txCtx, cmd.TransactionID)
		if err != nil {
			return err
		}

		if !entity.Status().IsActive() {
			return fmt.Errorf("%w: status %q", ErrTransactionNotCancellable, entity.Status())
		}

		updatedEvent, err = billing.NewUpdatedEvent(txCtx, entity)
		if err != nil {
			return err
		}

		from := entity.Status()

		// If provider exists, use it
		if provider := s.providers[entity.Gateway()]; provider != nil {
			providedTransaction, err := provider.Cancel(txCtx, entity)
			if err != nil {
				return err
			}
			updatedTransaction, err = s.repo.Save(txCtx, providedTransaction)
			if err != nil {
				return err
			}
			return publishStatusChange(txCtx, from, updatedTransaction)
		}

		// For Details-only gateways, just update status to Canceled
		entity = entity.SetStatus(billing.Canceled)
		updatedTransaction, err = s.repo.Save(txCtx, entity)
		if err != nil {
			return err
		}
		return publishStatusChange(txCtx, from, updatedTransaction)
	})
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}

	updatedEvent.Result = updatedTransaction
	s.publisher.Publish(updatedEvent)
	for _, e := range updatedTransaction.Events() {
		s.publisher.Publish(e)
	}

	return updatedTransaction, nil
}

// ErrTransactionNotRefundable is returned when a refund is asked for a
// transaction holding no captured money: it was never paid, or it has already
// been refunded in full.
var ErrTransactionNotRefundable = errors.New("transaction has no captured money to refund; only a completed or partially refunded transaction can be refunded")

// ErrInvalidRefundAmount is returned when a refund amount is not positive or
// exceeds what the transaction can still give back.
var ErrInvalidRefundAmount = errors.New("refund amount must be positive and must not exceed the refundable amount")

// refundTolerance matches the rounding slack the providers allow on amounts.
const refundTolerance = 0.001

// refundableQuantity returns what can still be refunded. Only details that
// record a refunded sum can reduce it; for any other gateway the ceiling is the
// transaction total, because earlier partial refunds are not recorded.
func refundableQuantity(t billing.Transaction) float64 {
	if tracked, ok := t.Details().(details.RefundTracker); ok {
		return t.Amount().Quantity() - tracked.RefundedSum()
	}
	return t.Amount().Quantity()
}

// Refund sends captured money back.
//
// The refusal is decided by Status.IsRefundable and refundableQuantity under a
// row lock held until commit, before the provider is called: concurrent refunds
// of one transaction reach the gateway one at a time, and each one sees the
// status and refunded sum the previous one stored.
func (s *BillingService) Refund(ctx context.Context, cmd *RefundTransactionCommand) (billing.Transaction, error) {
	const op serrors.Op = "BillingService.Refund"

	var (
		updatedEvent       *billing.UpdatedEvent
		updatedTransaction billing.Transaction
	)
	err := composables.InTx(ctx, func(txCtx context.Context) error {
		entity, err := s.repo.GetByIDForUpdate(txCtx, cmd.TransactionID)
		if err != nil {
			return err
		}

		if !entity.Status().IsRefundable() {
			return fmt.Errorf("%w: status %q", ErrTransactionNotRefundable, entity.Status())
		}

		// Written so that NaN, which fails every comparison, is refused too. The
		// tolerance only absorbs rounding on a positive balance; it must not make
		// a fully refunded transaction refundable again.
		remaining := refundableQuantity(entity)
		if !(remaining > 0 && cmd.Quantity > 0 && cmd.Quantity <= remaining+refundTolerance) {
			return fmt.Errorf("%w: requested %v, refundable %v", ErrInvalidRefundAmount, cmd.Quantity, remaining)
		}

		updatedEvent, err = billing.NewUpdatedEvent(txCtx, entity)
		if err != nil {
			return err
		}

		from := entity.Status()
		provider := s.providers[entity.Gateway()]

		// A gateway that records refunded sums can only learn the new sum from its
		// provider. Without one the status would change but the sum would not, and
		// the same balance could be refunded again.
		if _, tracked := entity.Details().(details.RefundTracker); tracked && provider == nil {
			return fmt.Errorf("%w: no provider registered for gateway %q", ErrTransactionNotRefundable, entity.Gateway())
		}

		// If provider exists, use it
		if provider != nil {
			providedTransaction, err := provider.Refund(txCtx, entity, cmd.Quantity)
			if err != nil {
				return err
			}
			updatedTransaction, err = s.repo.Save(txCtx, providedTransaction)
			if err != nil {
				return err
			}
			return publishStatusChange(txCtx, from, updatedTransaction)
		}

		// For Details-only gateways, update status based on refund amount
		if cmd.Quantity >= entity.Amount().Quantity() {
			entity = entity.SetStatus(billing.Refunded)
		} else {
			entity = entity.SetStatus(billing.PartiallyRefunded)
		}
		updatedTransaction, err = s.repo.Save(txCtx, entity)
		if err != nil {
			return err
		}
		return publishStatusChange(txCtx, from, updatedTransaction)
	})
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}

	updatedEvent.Result = updatedTransaction
	s.publisher.Publish(updatedEvent)
	for _, e := range updatedTransaction.Events() {
		s.publisher.Publish(e)
	}

	return updatedTransaction, nil
}

func (s *BillingService) Delete(ctx context.Context, id uuid.UUID) (billing.Transaction, error) {
	var (
		deletedEvent       *billing.DeletedEvent
		deletedTransaction billing.Transaction
	)
	err := composables.InTx(ctx, func(txCtx context.Context) error {
		entity, err := s.repo.GetByIDForUpdate(txCtx, id)
		if err != nil {
			return err
		}

		deletedEvent, err = billing.NewDeletedEvent(txCtx, entity)
		if err != nil {
			return err
		}

		if err := s.repo.Delete(txCtx, id); err != nil {
			return err
		}
		deletedTransaction = entity
		return nil
	})
	if err != nil {
		return nil, err
	}
	deletedEvent.Result = deletedTransaction

	s.publisher.Publish(deletedEvent)

	return deletedTransaction, nil
}

// RegisterCallback registers a callback function to be invoked during transaction processing.
// This method is thread-safe and can be called concurrently.
func (s *BillingService) RegisterCallback(callback billing.TransactionCallback) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.callback = callback
}

// InvokeCallback safely invokes the registered callback if it exists.
// This method is thread-safe and can be called concurrently.
// If the callback panics, the panic is recovered and returned as an error.
func (s *BillingService) InvokeCallback(ctx context.Context, transaction billing.Transaction) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("callback panic: %v", r)
		}
	}()

	s.mu.RLock()
	callback := s.callback
	s.mu.RUnlock()

	if callback == nil {
		return nil
	}
	return callback(ctx, transaction)
}
