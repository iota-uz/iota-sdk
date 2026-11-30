// Package persistence provides this package.
package persistence

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/go-faster/errors"
	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/finance/infrastructure/persistence/models"
	"github.com/iota-uz/iota-sdk/pkg/repo"
	"github.com/iota-uz/iota-sdk/pkg/serrors"

	"github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/payment"
	"github.com/iota-uz/iota-sdk/pkg/composables"
)

var (
	ErrPaymentNotFound = errors.New("payment not found")
)

const (
	paymentFindQuery = `
		SELECT p.id,
		p.counterparty_id,
		p.payment_category_id,
		p.created_at,
		p.updated_at,
		t.id,
		t.tenant_id,
		t.amount,
		t.destination_account_id,
		t.origin_account_id,
		t.accounting_period,
		t.transaction_date,
		t.transaction_type,
		t.comment,
		t.created_at
		FROM payments p LEFT JOIN transactions t ON t.id = p.transaction_id`
	paymentCountQuery  = `SELECT COUNT(*) as count FROM payments p LEFT JOIN transactions t ON t.id = p.transaction_id`
	paymentInsertQuery = `
	INSERT INTO payments (
		tenant_id,
		counterparty_id,
		transaction_id,
		payment_category_id,
		created_at,
		updated_at
	)
	VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`
	paymentUpdateQuery        = `UPDATE payments SET counterparty_id = $1, payment_category_id = $2, updated_at = $3 WHERE id = $4 AND tenant_id = $5`
	paymentCategoryOwnedQuery = `SELECT EXISTS (SELECT 1 FROM payment_categories WHERE id = $1 AND tenant_id = $2)`
	paymentDeleteRelatedQuery = `DELETE FROM transactions WHERE id = $1 AND tenant_id = $2`
	paymentDeleteQuery        = `DELETE FROM payments WHERE id = $1 AND tenant_id = $2`

	// Attachment queries
	paymentAttachmentsQuery = `SELECT upload_id FROM payment_attachments WHERE payment_id = $1`
	paymentAttachFileQuery  = `INSERT INTO payment_attachments (payment_id, upload_id, attached_at) VALUES ($1, $2, NOW()) ON CONFLICT (payment_id, upload_id) DO NOTHING`
	paymentDetachFileQuery  = `DELETE FROM payment_attachments WHERE payment_id = $1 AND upload_id = $2`
)

type GormPaymentRepository struct{}

func NewPaymentRepository() payment.Repository {
	return &GormPaymentRepository{}
}

func (g *GormPaymentRepository) GetPaginated(ctx context.Context, params *payment.FindParams) ([]payment.Payment, error) {
	const op serrors.Op = "GormPaymentRepository.GetPaginated"
	where, args, err := paymentFilters(ctx, params)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	q := repo.Join(
		paymentFindQuery,
		repo.JoinWhere(where...),
		"ORDER BY p.created_at DESC, p.id DESC",
		repo.FormatLimitOffset(params.Limit, params.Offset),
	)
	return g.queryPayments(ctx, q, args...)
}

func (g *GormPaymentRepository) Count(ctx context.Context, params *payment.FindParams) (int64, error) {
	const op serrors.Op = "GormPaymentRepository.Count"
	where, args, err := paymentFilters(ctx, params)
	if err != nil {
		return 0, serrors.Wrap(op, err)
	}
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return 0, serrors.Wrap(op, err)
	}
	var count int64
	if err := tx.QueryRow(ctx, repo.Join(paymentCountQuery, repo.JoinWhere(where...)), args...).Scan(&count); err != nil {
		return 0, serrors.FromDB(op, err)
	}
	return count, nil
}

// paymentFilters scopes payments to the tenant and applies the search and
// creation period, so a page and the count see the same payments.
func paymentFilters(ctx context.Context, params *payment.FindParams) ([]string, []interface{}, error) {
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get tenant from context: %w", err)
	}

	where := []string{"t.tenant_id = $1", "p.tenant_id = $1"}
	args := []interface{}{tenantID}
	if params.CategoryID != uuid.Nil {
		where = append(where, categoryCondition("p.payment_category_id", "payment_categories", len(args)+1, params.IncludeDescendants))
		args = append(args, params.CategoryID)
	}

	if params.CreatedAt.From != "" {
		where = append(where, fmt.Sprintf("p.created_at >= $%d", len(args)+1))
		args = append(args, params.CreatedAt.From)
	}
	if params.CreatedAt.To != "" {
		where = append(where, fmt.Sprintf("p.created_at <= $%d", len(args)+1))
		args = append(args, params.CreatedAt.To)
	}
	if params.Search != "" {
		where = append(where, fmt.Sprintf("t.comment ILIKE $%d", len(args)+1))
		args = append(args, "%"+params.Search+"%")
	}
	return where, args, nil
}

func (g *GormPaymentRepository) GetAll(ctx context.Context) ([]payment.Payment, error) {
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get tenant from context: %w", err)
	}

	query := repo.Join(paymentFindQuery, "WHERE t.tenant_id = $1")
	return g.queryPayments(ctx, query, tenantID)
}

func (g *GormPaymentRepository) GetByID(ctx context.Context, id uuid.UUID) (payment.Payment, error) {
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get tenant from context: %w", err)
	}

	// Load attachments for the payment
	attachments, err := g.GetAttachments(ctx, id)
	if err != nil {
		return nil, errors.Wrap(err, "failed to load payment attachments")
	}

	payments, err := g.queryPaymentsWithAttachments(ctx, repo.Join(paymentFindQuery, "WHERE p.id = $1 AND t.tenant_id = $2"), attachments, id, tenantID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get payment by id")
	}
	if len(payments) == 0 {
		return nil, ErrPaymentNotFound
	}

	return payments[0], nil
}

// Lock takes the row lock of the payment until the transaction ends.
func (g *GormPaymentRepository) Lock(ctx context.Context, id uuid.UUID) error {
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return fmt.Errorf("failed to get tenant from context: %w", err)
	}
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to get transaction")
	}
	var locked uuid.UUID
	if err := tx.QueryRow(ctx, "SELECT id FROM payments WHERE id = $1 AND tenant_id = $2 FOR UPDATE", id, tenantID).Scan(&locked); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrPaymentNotFound
		}
		return errors.Wrap(err, "failed to lock payment")
	}
	return nil
}

func (g *GormPaymentRepository) Create(ctx context.Context, data payment.Payment) (payment.Payment, error) {
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get tenant from context: %w", err)
	}

	// Set tenant ID on the domain entity
	data = data.UpdateTenantID(tenantID)

	dbPayment, dbTransaction := ToDBPayment(data)
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return nil, err
	}
	if err := checkPaymentCategoryTenant(ctx, tx, dbPayment, tenantID); err != nil {
		return nil, err
	}
	if err := tx.QueryRow(
		ctx,
		transactionInsertQuery,
		dbTransaction.TenantID,
		dbTransaction.Amount,
		dbTransaction.OriginAccountID,
		dbTransaction.DestinationAccountID,
		dbTransaction.TransactionDate,
		dbTransaction.AccountingPeriod,
		dbTransaction.TransactionType,
		dbTransaction.Comment,
		dbTransaction.CreatedAt,
		dbTransaction.ExchangeRate,
		dbTransaction.DestinationAmount,
	).Scan(&dbPayment.TransactionID); err != nil {
		return nil, errors.Wrap(err, "failed to create transaction")
	}
	row := tx.QueryRow(
		ctx,
		paymentInsertQuery,
		dbPayment.TenantID,
		dbPayment.CounterpartyID,
		dbPayment.TransactionID,
		dbPayment.PaymentCategoryID,
		dbPayment.CreatedAt,
		dbPayment.UpdatedAt,
	)
	var id uuid.UUID
	if err := row.Scan(&id); err != nil {
		return nil, errors.Wrap(err, "failed to create payment")
	}
	return g.GetByID(ctx, id)
}

func (g *GormPaymentRepository) Update(ctx context.Context, data payment.Payment) (payment.Payment, error) {
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get tenant from context: %w", err)
	}

	// Set tenant ID on the domain entity
	data = data.UpdateTenantID(tenantID)

	dbPayment, dbTransaction := ToDBPayment(data)
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return nil, err
	}
	if err := checkPaymentCategoryTenant(ctx, tx, dbPayment, tenantID); err != nil {
		return nil, err
	}
	tag, err := tx.Exec(
		ctx,
		paymentUpdateQuery,
		dbPayment.CounterpartyID,
		dbPayment.PaymentCategoryID,
		dbPayment.UpdatedAt,
		dbPayment.ID,
		tenantID,
	)
	if err != nil {
		return nil, errors.Wrap(err, "failed to update payment")
	}
	if tag.RowsAffected() == 0 {
		return nil, ErrPaymentNotFound
	}
	if err := g.execQuery(
		ctx,
		transactionUpdateQuery,
		dbTransaction.Amount,
		dbTransaction.OriginAccountID,
		dbTransaction.DestinationAccountID,
		dbTransaction.TransactionDate,
		dbTransaction.AccountingPeriod,
		dbTransaction.TransactionType,
		dbTransaction.Comment,
		dbTransaction.ID,
		dbTransaction.TenantID,
	); err != nil {
		return nil, err
	}
	return g.GetByID(ctx, data.ID())
}

func (g *GormPaymentRepository) Delete(ctx context.Context, id uuid.UUID) error {
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return fmt.Errorf("failed to get tenant from context: %w", err)
	}

	entity, err := g.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if err := g.execQuery(ctx, paymentDeleteQuery, id, tenantID); err != nil {
		return err
	}
	return g.execQuery(ctx, paymentDeleteRelatedQuery, entity.TransactionID(), tenantID)
}

// checkPaymentCategoryTenant refuses a category of another tenant: the
// foreign key references payment_categories.id alone. A NULL category clears it.
func checkPaymentCategoryTenant(ctx context.Context, tx repo.Tx, dbPayment *models.Payment, tenantID uuid.UUID) error {
	if !dbPayment.PaymentCategoryID.Valid {
		return nil
	}
	var exists bool
	if err := tx.QueryRow(ctx, paymentCategoryOwnedQuery, dbPayment.PaymentCategoryID.String, tenantID).Scan(&exists); err != nil {
		return errors.Wrap(err, "failed to check payment category")
	}
	if !exists {
		return errors.Wrap(ErrPaymentCategoryNotFound, fmt.Sprintf("id: %s", dbPayment.PaymentCategoryID.String))
	}
	return nil
}

func (g *GormPaymentRepository) queryPayments(ctx context.Context, query string, args ...interface{}) ([]payment.Payment, error) {
	return g.queryPaymentsWithAttachments(ctx, query, nil, args...)
}

func (g *GormPaymentRepository) queryPaymentsWithAttachments(ctx context.Context, query string, attachments []uint, args ...interface{}) ([]payment.Payment, error) {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var entities []payment.Payment
	for rows.Next() {
		var paymentRow models.Payment
		var transactionRow models.Transaction
		if err := rows.Scan(
			&paymentRow.ID,
			&paymentRow.CounterpartyID,
			&paymentRow.PaymentCategoryID,
			&paymentRow.CreatedAt,
			&paymentRow.UpdatedAt,
			&transactionRow.ID,
			&transactionRow.TenantID,
			&transactionRow.Amount,
			&transactionRow.DestinationAccountID,
			&transactionRow.OriginAccountID,
			&transactionRow.AccountingPeriod,
			&transactionRow.TransactionDate,
			&transactionRow.TransactionType,
			&transactionRow.Comment,
			&transactionRow.CreatedAt,
		); err != nil {
			return nil, err
		}
		var entity payment.Payment
		var entityErr error
		if attachments != nil {
			entity, entityErr = ToDomainPayment(&paymentRow, &transactionRow, attachments)
		} else {
			entity, entityErr = ToDomainPayment(&paymentRow, &transactionRow)
		}
		if entityErr != nil {
			return nil, entityErr
		}
		entities = append(entities, entity)
	}
	return entities, nil
}

func (g *GormPaymentRepository) execQuery(ctx context.Context, query string, args ...interface{}) error {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, query, args...)
	return err
}

// GetAttachments retrieves all attachment upload IDs for a payment
func (g *GormPaymentRepository) GetAttachments(ctx context.Context, paymentID uuid.UUID) ([]uint, error) {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get transaction: %w", err)
	}

	rows, err := tx.Query(ctx, paymentAttachmentsQuery, paymentID)
	if err != nil {
		return nil, fmt.Errorf("failed to query payment attachments: %w", err)
	}
	defer rows.Close()

	var attachments []uint
	for rows.Next() {
		var uploadID uint
		if err := rows.Scan(&uploadID); err != nil {
			return nil, fmt.Errorf("failed to scan upload ID: %w", err)
		}
		attachments = append(attachments, uploadID)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("row iteration error: %w", err)
	}

	return attachments, nil
}

// AttachFile associates an upload with a payment
func (g *GormPaymentRepository) AttachFile(ctx context.Context, paymentID uuid.UUID, uploadID uint) error {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return fmt.Errorf("failed to get transaction: %w", err)
	}

	_, err = tx.Exec(ctx, paymentAttachFileQuery, paymentID, uploadID)
	if err != nil {
		return fmt.Errorf("failed to attach file to payment: %w", err)
	}

	return nil
}

// DetachFile removes an upload association from a payment
func (g *GormPaymentRepository) DetachFile(ctx context.Context, paymentID uuid.UUID, uploadID uint) error {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return fmt.Errorf("failed to get transaction: %w", err)
	}

	result, err := tx.Exec(ctx, paymentDetachFileQuery, paymentID, uploadID)
	if err != nil {
		return fmt.Errorf("failed to detach file from payment: %w", err)
	}

	rowsAffected := result.RowsAffected()
	if rowsAffected == 0 {
		return fmt.Errorf("attachment not found for payment ID %s and upload ID %d", paymentID, uploadID)
	}

	return nil
}
