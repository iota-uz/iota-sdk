// Package persistence provides this package.
package persistence

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/billing/domain/aggregates/billing"
	"github.com/iota-uz/iota-sdk/modules/billing/infrastructure/persistence/models"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/repo"
	"github.com/jackc/pgx/v5"
	"github.com/pkg/errors"
)

var (
	ErrTransactionNotFound = errors.New("transaction not found")
)

const (
	selectTransactionQuery = `
		SELECT 
		    bt.id,
		    bt.tenant_id,
		    bt.status,
		    bt.quantity,
		    bt.currency,
		    bt.gateway,
		    bt.details,
		    bt.merchant_connection_id,
		    bt.merchant_credentials_version,
		    bt.merchant_account,
		    bt.created_at,
		    bt.updated_at
		FROM billing_transactions bt`

	countTransactionQuery = `SELECT COUNT(*) FROM billing_transactions bt`

	insertTransactionQuery = `
		INSERT INTO billing_transactions (
								  tenant_id,
                                  status,
                                  quantity,
                                  currency,
                                  gateway,
                                  details,
                                  created_at,
                                  merchant_connection_id,
                                  merchant_credentials_version,
                                  merchant_account
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING id`

	updateTransactionQuery = `
		UPDATE billing_transactions SET 
			tenant_id = $1,
			status = $2, 
			quantity = $3, 
			currency = $4, 
			gateway = $5, 
			details = $6,
			updated_at = $7,
			merchant_connection_id = COALESCE(merchant_connection_id, $9),
			merchant_credentials_version = COALESCE(merchant_credentials_version, $10),
			merchant_account = COALESCE(merchant_account, $11),
			provider_operation_settled_at = CASE
				WHEN $12 AND provider_operation IS NOT NULL THEN COALESCE(provider_operation_settled_at, NOW())
				ELSE provider_operation_settled_at END,
			operation_lease_until = CASE WHEN $12 THEN NULL ELSE operation_lease_until END,
			operation_lease_token = CASE WHEN $12 THEN NULL ELSE operation_lease_token END
		WHERE id = $8`

	upsertMerchantAccountQuery = `
		INSERT INTO billing_merchant_accounts (tenant_id, gateway, connection_id, account, credentials_version)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (tenant_id, gateway, connection_id, account) DO UPDATE
		SET credentials_version = GREATEST(billing_merchant_accounts.credentials_version, EXCLUDED.credentials_version)`

	deleteTransactionQuery = `DELETE FROM billing_transactions WHERE id = $1`
)

type BillingRepository struct {
	fieldMap map[billing.Field]string
}

func NewBillingRepository() *BillingRepository {
	return &BillingRepository{
		fieldMap: map[billing.Field]string{
			billing.CreatedAt:     "bt.created_at",
			billing.TenantIDField: "bt.tenant_id",
		},
	}
}

func (r *BillingRepository) Count(ctx context.Context, params *billing.FindParams) (int64, error) {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return 0, errors.Wrap(err, "failed to get transaction")
	}
	where, args, err := r.buildBillingFilters(params)
	if err != nil {
		return 0, err
	}

	baseQuery := countTransactionQuery

	query := repo.Join(
		baseQuery,
		repo.JoinWhere(where...),
	)

	var count int64
	if err := tx.QueryRow(ctx, query, args...).Scan(&count); err != nil {
		return 0, errors.Wrap(err, "failed to count transactions")
	}
	return count, nil
}

func (r *BillingRepository) GetPaginated(ctx context.Context, params *billing.FindParams) ([]billing.Transaction, error) {
	where, args, err := r.buildBillingFilters(params)
	if err != nil {
		return nil, err
	}

	baseQuery := selectTransactionQuery

	query := repo.Join(
		baseQuery,
		repo.JoinWhere(where...),
		params.SortBy.ToSQL(r.fieldMap),
		repo.FormatLimitOffset(params.Limit, params.Offset),
	)

	transactions, err := r.queryTransactions(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get paginated transactions")
	}
	return transactions, nil
}

func (r *BillingRepository) GetByID(ctx context.Context, id uuid.UUID) (billing.Transaction, error) {
	return r.getOne(ctx, selectTransactionQuery+" WHERE bt.id = $1", id)
}

func (r *BillingRepository) GetByIDForUpdate(ctx context.Context, id uuid.UUID) (billing.Transaction, error) {
	return r.getOne(ctx, selectTransactionQuery+" WHERE bt.id = $1 FOR UPDATE", id)
}

func (r *BillingRepository) getOne(ctx context.Context, query string, id uuid.UUID) (billing.Transaction, error) {
	transactions, err := r.queryTransactions(ctx, query, id)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to get transaction with id %s", id)
	}
	if len(transactions) == 0 {
		return nil, ErrTransactionNotFound
	}
	return transactions[0], nil
}

func (r *BillingRepository) GetByDetailsFields(
	ctx context.Context,
	gateway billing.Gateway,
	filters []billing.DetailsFieldFilter,
) ([]billing.Transaction, error) {
	if len(filters) == 0 {
		return nil, fmt.Errorf("at least one filter is required")
	}

	clauses := make([]string, 0, len(filters)+1)
	args := make([]any, 0, len(filters)+1)

	clauses = append(clauses, fmt.Sprintf("bt.gateway = $%d", len(args)+1))
	args = append(args, gateway)

	for _, f := range filters {
		if len(f.Path) == 0 {
			return nil, fmt.Errorf("filter path cannot be empty")
		}
		// The path is a bound text[] parameter, never SQL text: its segments come from gateway requests
		// (a Payme account's keys) and reach this query before the request is authenticated.
		pathParam := len(args) + 1
		args = append(args, f.Path)
		jsonField := fmt.Sprintf("bt.details #>> $%d::text[]", pathParam)

		switch f.Operator {
		case billing.OpEqual, billing.OpGreater, billing.OpLess, billing.OpGTE, billing.OpLTE:
			clauses = append(clauses, fmt.Sprintf("%s %s $%d", jsonField, f.Operator, len(args)+1))
			args = append(args, fmt.Sprintf("%v", f.Value))

		case billing.OpBetween:
			rangeVals, ok := f.Value.([2]any)
			if !ok {
				return nil, fmt.Errorf("value for 'between' must be [2]any")
			}
			clauses = append(clauses, fmt.Sprintf("(%s)::bigint BETWEEN $%d AND $%d", jsonField, len(args)+1, len(args)+2))
			args = append(args, rangeVals[0], rangeVals[1])

		default:
			return nil, fmt.Errorf("unsupported operator: %s", f.Operator)
		}
	}

	whereClause := "WHERE " + strings.Join(clauses, " AND ")

	query := repo.Join(
		selectTransactionQuery,
		whereClause,
	)

	transactions, err := r.queryTransactions(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to get transactions with gateway %s and filters: %+v", gateway, filters)
	}
	return transactions, nil
}

const merchantAccountsQuery = `
	SELECT tenant_id, connection_id, credentials_version, account
	FROM billing_merchant_accounts
	WHERE gateway = $1`

// MerchantAccounts lists the merchant accounts payments of gateway are recorded under, across companies and
// connections — each connection's account with its newest binding, and the accounts of payments recorded
// before bindings — from the billing_merchant_accounts directory, which holds one row per account rather
// than one per payment.
func (r *BillingRepository) MerchantAccounts(ctx context.Context, gateway billing.Gateway) ([]billing.MerchantAccount, error) {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get transaction")
	}
	rows, err := tx.Query(ctx, merchantAccountsQuery, gateway)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list merchant accounts")
	}
	defer rows.Close()

	var accounts []billing.MerchantAccount
	for rows.Next() {
		var (
			tenantID     uuid.UUID
			connectionID string
			version      *int32
			account      string
		)
		if err := rows.Scan(&tenantID, &connectionID, &version, &account); err != nil {
			return nil, errors.Wrap(err, "failed to scan merchant account")
		}
		entry := billing.MerchantAccount{TenantID: tenantID, Account: account}
		if connectionID != "" && version != nil {
			entry.Binding = billing.MerchantBinding{ConnectionID: connectionID, Version: int(*version), Account: account}
		}
		accounts = append(accounts, entry)
	}
	return accounts, errors.Wrap(rows.Err(), "failed to read merchant accounts")
}

var _ billing.MerchantDirectory = (*BillingRepository)(nil)

const (
	selectOperationQuery = `
		SELECT id, quantity, currency,
		       provider_operation_settled_at IS NOT NULL,
		       COALESCE(operation_lease_until > NOW(), false)
		FROM billing_transactions
		WHERE tenant_id = $1 AND gateway = $2 AND provider_operation = $3
		FOR UPDATE`

	leaseOperationQuery = `
		UPDATE billing_transactions SET
			operation_lease_until = NOW() + $2 * INTERVAL '1 millisecond',
			operation_lease_token = $3
		WHERE id = $1`

	insertOperationQuery = `
		INSERT INTO billing_transactions (
			tenant_id, status, quantity, currency, gateway, details, created_at,
			merchant_connection_id, merchant_credentials_version, merchant_account,
			provider_operation, operation_lease_until, operation_lease_token
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, NOW() + $12 * INTERVAL '1 millisecond', $13)
		ON CONFLICT (tenant_id, gateway, provider_operation) WHERE provider_operation IS NOT NULL DO NOTHING
		RETURNING id`

	releaseOperationQuery = `
		UPDATE billing_transactions SET operation_lease_until = NULL, operation_lease_token = NULL
		WHERE id = $1 AND operation_lease_token = $2 AND provider_operation_settled_at IS NULL`
)

// amountTolerance is the rounding slack between a retry's amount and the claimed payment's.
const amountTolerance = 0.001

// ClaimOperation implements billing.OperationStore on a transaction of its own, committed before it returns.
func (r *BillingRepository) ClaimOperation(
	ctx context.Context,
	t billing.Transaction,
	key string,
	lease time.Duration,
	bind func(context.Context) (billing.MerchantBinding, error),
) (billing.OperationClaim, error) {
	var none billing.OperationClaim
	if key == "" {
		return none, errors.New("a provider operation needs a key")
	}
	pool, err := composables.UsePool(ctx)
	if err != nil {
		return none, errors.Wrap(err, "a provider operation is claimed on its own transaction, which needs a pool")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return none, errors.Wrap(err, "failed to begin operation claim")
	}
	defer func() { _ = tx.Rollback(ctx) }()
	own := composables.WithTx(ctx, tx)

	var (
		id       uuid.UUID
		quantity float64
		currency string
		settled  bool
		leased   bool
	)
	err = tx.QueryRow(ctx, selectOperationQuery, t.TenantID(), string(t.Gateway()), key).
		Scan(&id, &quantity, &currency, &settled, &leased)
	found := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return none, errors.Wrap(err, "failed to read provider operation")
	}

	token := uuid.New()
	switch {
	case found && (math.Abs(quantity-t.Amount().Quantity()) > amountTolerance || currency != string(t.Amount().Currency())):
		return none, fmt.Errorf("%w: claimed %v %s, retry %v %s", billing.ErrOperationMismatch,
			quantity, currency, t.Amount().Quantity(), t.Amount().Currency())
	case found && settled:
		stored, err := r.GetByID(own, id)
		if err != nil {
			return none, err
		}
		return billing.OperationClaim{Transaction: stored, Settled: true}, nil
	case found && leased:
		return none, billing.ErrOperationInProgress
	case found:
		if _, err := tx.Exec(ctx, leaseOperationQuery, id, lease.Milliseconds(), token); err != nil {
			return none, errors.Wrap(err, "failed to lease provider operation")
		}
	default:
		binding, err := bind(ctx)
		if err != nil {
			return none, err
		}
		if binding.IsZero() || binding.Version < 1 || binding.Version > math.MaxInt32 {
			return none, errors.New("a provider operation needs a complete merchant binding")
		}
		d, err := ToDBDetails(t.Details())
		if err != nil {
			return none, errors.Wrap(err, "failed to serialize details")
		}
		var inserted string
		err = tx.QueryRow(ctx, insertOperationQuery,
			t.TenantID().String(), string(t.Status()), t.Amount().Quantity(), string(t.Amount().Currency()),
			string(t.Gateway()), d, t.CreatedAt(),
			binding.ConnectionID, int32(binding.Version), binding.Account,
			key, lease.Milliseconds(), token,
		).Scan(&inserted)
		if errors.Is(err, pgx.ErrNoRows) {
			return none, billing.ErrOperationInProgress
		}
		if err != nil {
			return none, errors.Wrap(err, "failed to store provider operation")
		}
		if err := upsertMerchantAccount(own, t.TenantID(), t.Gateway(), binding); err != nil {
			return none, err
		}
		id = uuid.MustParse(inserted)
	}

	claimed, err := r.GetByID(own, id)
	if err != nil {
		return none, err
	}
	if err := tx.Commit(ctx); err != nil {
		return none, errors.Wrap(err, "failed to commit operation claim")
	}
	return billing.OperationClaim{Transaction: claimed, Token: token}, nil
}

// ReleaseOperation implements billing.OperationStore on a transaction of its own.
func (r *BillingRepository) ReleaseOperation(ctx context.Context, id, token uuid.UUID) error {
	pool, err := composables.UsePool(ctx)
	if err != nil {
		return err
	}
	_, err = pool.Exec(ctx, releaseOperationQuery, id, token)
	return errors.Wrap(err, "failed to release provider operation")
}

const leaseTokenQuery = `SELECT operation_lease_token FROM billing_transactions WHERE id = $1 FOR UPDATE`

// SettleProviderResult implements billing.OperationStore in ctx's transaction.
func (r *BillingRepository) SettleProviderResult(ctx context.Context, t billing.Transaction, token uuid.UUID) (billing.Transaction, error) {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get transaction")
	}
	var held *uuid.UUID
	if err := tx.QueryRow(ctx, leaseTokenQuery, t.ID()).Scan(&held); err != nil {
		return nil, errors.Wrap(err, "failed to lock provider operation")
	}
	stored, err := r.GetByID(ctx, t.ID())
	if err != nil {
		return nil, err
	}
	// A notification may have recorded the provider's answer while the call ran: the stored payment then
	// carries a provider result or another status, and the call's snapshot must not overwrite it.
	if providerDone(stored) || stored.Status() != billing.Created {
		return stored, nil
	}
	// The lease expired and another attempt holds the operation now: that attempt settles it.
	if held == nil || *held != token {
		return nil, billing.ErrOperationInProgress
	}
	return r.update(ctx, t)
}

var _ billing.OperationStore = (*BillingRepository)(nil)

func (r *BillingRepository) GetAll(ctx context.Context) ([]billing.Transaction, error) {
	transactions, err := r.queryTransactions(ctx, selectTransactionQuery)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get all transactions")
	}
	return transactions, nil
}

func (r *BillingRepository) Save(ctx context.Context, data billing.Transaction) (billing.Transaction, error) {
	if data.ID() == uuid.Nil {
		return r.create(ctx, data)
	}
	return r.update(ctx, data)
}

func (r *BillingRepository) Delete(ctx context.Context, id uuid.UUID) error {
	return r.deleteTransaction(ctx, id.String())
}

func (r *BillingRepository) create(ctx context.Context, data billing.Transaction) (billing.Transaction, error) {
	dbTransaction, err := ToDBTransaction(data)
	if err != nil {
		return nil, errors.Wrap(err, "failed to convert to db transaction")
	}
	transactionID, err := r.insertTransaction(ctx, data, dbTransaction)
	if err != nil {
		return nil, err
	}
	return r.GetByID(ctx, uuid.MustParse(transactionID))
}

func (r *BillingRepository) update(ctx context.Context, data billing.Transaction) (billing.Transaction, error) {
	dbTransaction, err := ToDBTransaction(data)
	if err != nil {
		return nil, errors.Wrap(err, "failed to convert to db transaction")
	}
	if err := r.updateTransaction(ctx, data, dbTransaction); err != nil {
		return nil, err
	}
	return r.GetByID(ctx, data.ID())
}

func (r *BillingRepository) insertTransaction(ctx context.Context, data billing.Transaction, transaction *models.Transaction) (string, error) {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return "", errors.Wrap(err, "failed to get transaction")
	}

	if err := tx.QueryRow(
		ctx,
		insertTransactionQuery,
		transaction.TenantID,
		transaction.Status,
		transaction.Quantity,
		transaction.Currency,
		transaction.Gateway,
		transaction.Details,
		transaction.CreatedAt,
		transaction.MerchantConnectionID,
		transaction.MerchantCredentialsVersion,
		transaction.MerchantAccount,
	).Scan(&transaction.ID); err != nil {
		return "", errors.Wrap(err, "failed to insert transaction")
	}
	if err := upsertMerchantAccount(ctx, data.TenantID(), data.Gateway(), data.Merchant()); err != nil {
		return "", err
	}
	return transaction.ID, nil
}

// upsertMerchantAccount records binding's account in the billing_merchant_accounts directory.
func upsertMerchantAccount(ctx context.Context, tenantID uuid.UUID, gateway billing.Gateway, binding billing.MerchantBinding) error {
	if binding.IsZero() || tenantID == uuid.Nil {
		return nil
	}
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to get transaction")
	}
	if _, err := tx.Exec(ctx, upsertMerchantAccountQuery,
		tenantID, string(gateway), binding.ConnectionID, binding.Account, int32(binding.Version)); err != nil { //nolint:gosec // versions are checked against MaxInt32 when mapped
		return errors.Wrap(err, "failed to record merchant account")
	}
	return nil
}

// providerDone reports whether a payment's provider result is in: then its provider operation is settled.
func providerDone(t billing.Transaction) bool {
	if op, ok := t.Details().(billing.ProviderOperation); ok {
		return op.ProviderDone()
	}
	return true
}

func (r *BillingRepository) updateTransaction(ctx context.Context, data billing.Transaction, transaction *models.Transaction) error {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to get transaction")
	}

	if _, err := tx.Exec(
		ctx,
		updateTransactionQuery,
		transaction.TenantID,
		transaction.Status,
		transaction.Quantity,
		transaction.Currency,
		transaction.Gateway,
		transaction.Details,
		transaction.UpdatedAt,
		transaction.ID,
		transaction.MerchantConnectionID,
		transaction.MerchantCredentialsVersion,
		transaction.MerchantAccount,
		providerDone(data),
	); err != nil {
		return errors.Wrap(err, "failed to update transaction")
	}
	return nil
}

func (r *BillingRepository) deleteTransaction(ctx context.Context, id string) error {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to get transaction")
	}

	if _, err := tx.Exec(ctx, deleteTransactionQuery, id); err != nil {
		return errors.Wrapf(err, "failed to delete transaction with id %s", id)
	}
	return nil
}

func (r *BillingRepository) queryTransactions(ctx context.Context, query string, args ...interface{}) ([]billing.Transaction, error) {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get transaction")
	}

	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to execute transaction query")
	}
	defer rows.Close()

	dbTransactions := make([]*models.Transaction, 0)
	for rows.Next() {
		var t models.Transaction
		if err := rows.Scan(
			&t.ID,
			&t.TenantID,
			&t.Status,
			&t.Quantity,
			&t.Currency,
			&t.Gateway,
			&t.Details,
			&t.MerchantConnectionID,
			&t.MerchantCredentialsVersion,
			&t.MerchantAccount,
			&t.CreatedAt,
			&t.UpdatedAt,
		); err != nil {
			return nil, errors.Wrap(err, "failed to scan transaction")
		}
		dbTransactions = append(dbTransactions, &t)
	}

	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "error occurred while iterating transaction rows")
	}

	transactions := make([]billing.Transaction, 0, len(dbTransactions))

	for _, t := range dbTransactions {
		domainTransaction, err := ToDomainTransaction(t)
		if err != nil {
			return nil, errors.Wrap(err, "failed to convert to domain transaction")
		}
		transactions = append(transactions, domainTransaction)
	}

	return transactions, nil
}

func (r *BillingRepository) buildBillingFilters(params *billing.FindParams) ([]string, []interface{}, error) {
	where := []string{"1 = 1"}
	var args []interface{}

	for _, filter := range params.Filters {
		column, ok := r.fieldMap[filter.Column]
		if !ok {
			return nil, nil, errors.Wrap(fmt.Errorf("unknown filter field: %v", filter.Column), "invalid filter")
		}
		where = append(where, filter.Filter.String(column, len(args)+1))
		args = append(args, filter.Filter.Value()...)
	}

	return where, args, nil
}
