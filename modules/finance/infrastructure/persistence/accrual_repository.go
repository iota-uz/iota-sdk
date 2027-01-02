package persistence

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/accrual"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/money"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	"github.com/jackc/pgx/v5"
)

const accrualSelectQuery = `
SELECT a.id, a.tenant_id, a.direction, a.status, a.accounting_period, a.due_date,
       a.amount, a.currency_code, a.expense_category_id, a.payment_category_id,
       a.counterparty_id, a.employee_id, a.project_id, a.source_type, a.source_id,
       a.description, a.created_at, a.updated_at,
       COALESCE(alloc.allocated_amount, 0)::bigint AS allocated_amount
FROM public.accruals a
LEFT JOIN (
    SELECT tenant_id, accrual_id, SUM(accrual_amount) AS allocated_amount
    FROM public.payment_allocations
    GROUP BY tenant_id, accrual_id
) alloc ON alloc.tenant_id = a.tenant_id AND alloc.accrual_id = a.id`

type PgAccrualRepository struct{}

func NewAccrualRepository() accrual.Repository {
	return &PgAccrualRepository{}
}

func (r *PgAccrualRepository) GetByID(ctx context.Context, id uuid.UUID) (accrual.Accrual, error) {
	const op serrors.Op = "PgAccrualRepository.GetByID"
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	row := tx.QueryRow(ctx, accrualSelectQuery+` WHERE a.id = $1 AND a.tenant_id = $2`, id, tenantID)
	entity, err := scanAccrual(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, serrors.Wrap(op, accrual.ErrNotFound)
	}
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return entity, nil
}

func (r *PgAccrualRepository) GetBySource(ctx context.Context, sourceType string, sourceID uuid.UUID) (accrual.Accrual, error) {
	const op serrors.Op = "PgAccrualRepository.GetBySource"
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	row := tx.QueryRow(ctx, accrualSelectQuery+`
		WHERE a.tenant_id = $1 AND a.source_type = $2 AND a.source_id = $3 AND a.status <> 'CANCELLED'
		ORDER BY a.created_at DESC LIMIT 1`,
		tenantID, sourceType, sourceID)
	entity, err := scanAccrual(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, serrors.Wrap(op, accrual.ErrNotFound)
	}
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return entity, nil
}

func (r *PgAccrualRepository) Find(ctx context.Context, params accrual.FindParams) ([]accrual.Accrual, error) {
	const op serrors.Op = "PgAccrualRepository.Find"
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}

	where := []string{"a.tenant_id = $1"}
	args := []any{tenantID}
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}

	if params.Direction != "" {
		where = append(where, "a.direction = "+arg(string(params.Direction)))
	}
	if params.Status != "" {
		where = append(where, "a.status = "+arg(string(params.Status)))
	}
	if params.PeriodFrom != nil {
		where = append(where, "a.accounting_period >= "+arg(*params.PeriodFrom))
	}
	if params.PeriodTo != nil {
		where = append(where, "a.accounting_period <= "+arg(*params.PeriodTo))
	}
	if params.CounterpartyID != nil {
		where = append(where, "a.counterparty_id = "+arg(*params.CounterpartyID))
	}
	if params.EmployeeID != nil {
		where = append(where, "a.employee_id = "+arg(*params.EmployeeID))
	}
	if params.ProjectID != nil {
		where = append(where, "a.project_id = "+arg(*params.ProjectID))
	}
	if params.SourceType != "" {
		where = append(where, "a.source_type = "+arg(params.SourceType))
	}
	if params.OnlyOpen {
		where = append(where, "a.status = 'POSTED' AND COALESCE(alloc.allocated_amount, 0) < a.amount")
	}

	q := accrualSelectQuery + " WHERE " + strings.Join(where, " AND ") + " ORDER BY a.accounting_period DESC, a.created_at DESC"
	if params.Limit > 0 {
		q += " LIMIT " + arg(params.Limit)
	}
	if params.Offset > 0 {
		q += " OFFSET " + arg(params.Offset)
	}

	rows, err := tx.Query(ctx, q, args...)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	defer rows.Close()

	var out []accrual.Accrual
	for rows.Next() {
		item, err := scanAccrual(rows)
		if err != nil {
			return nil, serrors.Wrap(op, err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return out, nil
}

func (r *PgAccrualRepository) Create(ctx context.Context, entity accrual.Accrual) (accrual.Accrual, error) {
	const op serrors.Op = "PgAccrualRepository.Create"
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	id := entity.ID()
	if id == uuid.Nil {
		id = uuid.New()
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO public.accruals (
			id, tenant_id, direction, status, accounting_period, due_date,
			amount, currency_code, expense_category_id, payment_category_id,
			counterparty_id, employee_id, project_id, source_type, source_id,
			description, created_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)`,
		id, tenantID, string(entity.Direction()), string(entity.Status()),
		entity.AccountingPeriod(), entity.DueDate(),
		entity.Amount().Amount(), entity.Amount().Currency().Code,
		entity.ExpenseCategoryID(), entity.PaymentCategoryID(),
		entity.CounterpartyID(), entity.EmployeeID(), entity.ProjectID(),
		entity.SourceType(), entity.SourceID(),
		entity.Description(), entity.CreatedAt(), entity.UpdatedAt(),
	)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return r.GetByID(ctx, id)
}

func (r *PgAccrualRepository) Update(ctx context.Context, entity accrual.Accrual) (accrual.Accrual, error) {
	const op serrors.Op = "PgAccrualRepository.Update"
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	tag, err := tx.Exec(ctx, `
		UPDATE public.accruals
		SET status = $3,
			accounting_period = $4,
			due_date = $5,
			amount = $6,
			currency_code = $7,
			expense_category_id = $8,
			payment_category_id = $9,
			counterparty_id = $10,
			employee_id = $11,
			project_id = $12,
			description = $13,
			updated_at = $14
		WHERE id = $1 AND tenant_id = $2`,
		entity.ID(), tenantID, string(entity.Status()),
		entity.AccountingPeriod(), entity.DueDate(),
		entity.Amount().Amount(), entity.Amount().Currency().Code,
		entity.ExpenseCategoryID(), entity.PaymentCategoryID(),
		entity.CounterpartyID(), entity.EmployeeID(), entity.ProjectID(),
		entity.Description(), entity.UpdatedAt(),
	)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	if tag.RowsAffected() == 0 {
		return nil, serrors.Wrap(op, accrual.ErrNotFound)
	}
	return r.GetByID(ctx, entity.ID())
}

func (r *PgAccrualRepository) Delete(ctx context.Context, id uuid.UUID) error {
	const op serrors.Op = "PgAccrualRepository.Delete"
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	tag, err := tx.Exec(ctx, `DELETE FROM public.accruals WHERE id = $1 AND tenant_id = $2`, id, tenantID)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	if tag.RowsAffected() == 0 {
		return serrors.Wrap(op, accrual.ErrNotFound)
	}
	return nil
}

func (r *PgAccrualRepository) Lock(ctx context.Context, id uuid.UUID) error {
	const op serrors.Op = "PgAccrualRepository.Lock"
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	var locked uuid.UUID
	err = tx.QueryRow(ctx, `SELECT id FROM public.accruals WHERE id = $1 AND tenant_id = $2 FOR UPDATE`, id, tenantID).Scan(&locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return serrors.Wrap(op, accrual.ErrNotFound)
	}
	return serrors.Wrap(op, err)
}

func (r *PgAccrualRepository) GetAllocationByID(ctx context.Context, id uuid.UUID) (accrual.Allocation, error) {
	const op serrors.Op = "PgAccrualRepository.GetAllocationByID"
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	row := tx.QueryRow(ctx, `
		SELECT id, tenant_id, transaction_id, accrual_id, payment_amount, accrual_amount, allocated_at, note, created_at
		FROM public.payment_allocations
		WHERE id = $1 AND tenant_id = $2`, id, tenantID)
	item, err := scanAllocation(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, serrors.Wrap(op, accrual.ErrAllocationNotFound)
	}
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return item, nil
}

func (r *PgAccrualRepository) ListAllocationsByAccrual(ctx context.Context, accrualID uuid.UUID) ([]accrual.Allocation, error) {
	return r.listAllocations(ctx, "accrual_id = $2", accrualID)
}

func (r *PgAccrualRepository) ListAllocationsByTransaction(ctx context.Context, transactionID uuid.UUID) ([]accrual.Allocation, error) {
	return r.listAllocations(ctx, "transaction_id = $2", transactionID)
}

func (r *PgAccrualRepository) listAllocations(ctx context.Context, clause string, targetID uuid.UUID) ([]accrual.Allocation, error) {
	const op serrors.Op = "PgAccrualRepository.listAllocations"
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	rows, err := tx.Query(ctx, `
		SELECT id, tenant_id, transaction_id, accrual_id, payment_amount, accrual_amount, allocated_at, note, created_at
		FROM public.payment_allocations
		WHERE tenant_id = $1 AND `+clause+`
		ORDER BY allocated_at ASC, created_at ASC`, tenantID, targetID)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	defer rows.Close()
	var out []accrual.Allocation
	for rows.Next() {
		item, err := scanAllocation(rows)
		if err != nil {
			return nil, serrors.Wrap(op, err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return out, nil
}

func (r *PgAccrualRepository) SumAllocatedForAccrual(ctx context.Context, accrualID uuid.UUID) (int64, error) {
	const op serrors.Op = "PgAccrualRepository.SumAllocatedForAccrual"
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return 0, serrors.Wrap(op, err)
	}
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return 0, serrors.Wrap(op, err)
	}
	var total int64
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(SUM(accrual_amount), 0)::bigint
		FROM public.payment_allocations
		WHERE tenant_id = $1 AND accrual_id = $2`, tenantID, accrualID).Scan(&total); err != nil {
		return 0, serrors.Wrap(op, err)
	}
	return total, nil
}

func (r *PgAccrualRepository) SumAllocatedForTransaction(ctx context.Context, transactionID uuid.UUID) (int64, error) {
	const op serrors.Op = "PgAccrualRepository.SumAllocatedForTransaction"
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return 0, serrors.Wrap(op, err)
	}
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return 0, serrors.Wrap(op, err)
	}
	var total int64
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(SUM(payment_amount), 0)::bigint
		FROM public.payment_allocations
		WHERE tenant_id = $1 AND transaction_id = $2`, tenantID, transactionID).Scan(&total); err != nil {
		return 0, serrors.Wrap(op, err)
	}
	return total, nil
}

func (r *PgAccrualRepository) LockTransaction(ctx context.Context, transactionID uuid.UUID) (accrual.TransactionSummary, error) {
	const op serrors.Op = "PgAccrualRepository.LockTransaction"
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return accrual.TransactionSummary{}, serrors.Wrap(op, err)
	}
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return accrual.TransactionSummary{}, serrors.Wrap(op, err)
	}
	var (
		out      accrual.TransactionSummary
		originID uuid.NullUUID
		destID   uuid.NullUUID
		currency sql.NullString
	)
	err = tx.QueryRow(ctx, `
		SELECT t.id, t.tenant_id, t.transaction_type, t.amount,
		       t.origin_account_id, t.destination_account_id, t.transaction_date,
		       COALESCE(origin.balance_currency_id, dest.balance_currency_id, '')
		FROM public.transactions t
		LEFT JOIN public.money_accounts origin ON origin.id = t.origin_account_id
		LEFT JOIN public.money_accounts dest ON dest.id = t.destination_account_id
		WHERE t.id = $1 AND t.tenant_id = $2
		FOR UPDATE OF t`, transactionID, tenantID).Scan(
		&out.ID, &out.TenantID, &out.TransactionType, &out.Amount,
		&originID, &destID, &out.TransactionDate, &currency,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return accrual.TransactionSummary{}, serrors.Wrap(op, accrual.ErrTransactionNotFound)
	}
	if err != nil {
		return accrual.TransactionSummary{}, serrors.Wrap(op, err)
	}
	if originID.Valid {
		v := originID.UUID
		out.OriginAccountID = &v
	}
	if destID.Valid {
		v := destID.UUID
		out.DestinationAccountID = &v
	}
	if currency.Valid {
		out.CurrencyCode = currency.String
	}
	return out, nil
}

func (r *PgAccrualRepository) CreateAllocation(ctx context.Context, alloc accrual.Allocation) (accrual.Allocation, error) {
	const op serrors.Op = "PgAccrualRepository.CreateAllocation"
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	id := alloc.ID()
	if id == uuid.Nil {
		id = uuid.New()
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO public.payment_allocations (
			id, tenant_id, transaction_id, accrual_id,
			payment_amount, accrual_amount, allocated_at, note, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		id, tenantID, alloc.TransactionID(), alloc.AccrualID(),
		alloc.PaymentAmount(), alloc.AccrualAmount(),
		alloc.AllocatedAt(), alloc.Note(), alloc.CreatedAt(),
	)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return r.GetAllocationByID(ctx, id)
}

func (r *PgAccrualRepository) DeleteAllocation(ctx context.Context, id uuid.UUID) error {
	const op serrors.Op = "PgAccrualRepository.DeleteAllocation"
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	tag, err := tx.Exec(ctx, `DELETE FROM public.payment_allocations WHERE id = $1 AND tenant_id = $2`, id, tenantID)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	if tag.RowsAffected() == 0 {
		return serrors.Wrap(op, accrual.ErrAllocationNotFound)
	}
	return nil
}

func (r *PgAccrualRepository) DeleteAllocationsByTransaction(ctx context.Context, transactionID uuid.UUID) error {
	const op serrors.Op = "PgAccrualRepository.DeleteAllocationsByTransaction"
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	_, err = tx.Exec(ctx, `DELETE FROM public.payment_allocations WHERE tenant_id = $1 AND transaction_id = $2`, tenantID, transactionID)
	return serrors.Wrap(op, err)
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanAccrual(row rowScanner) (accrual.Accrual, error) {
	var (
		id, tenantID                    uuid.UUID
		direction, status, currencyCode string
		accountingPeriod                time.Time
		dueDate                         sql.NullTime
		amount, allocatedAmount         int64
		expenseCatID, paymentCatID      uuid.NullUUID
		counterpartyID, projectID       uuid.NullUUID
		employeeID                      sql.NullInt64
		sourceType, description         string
		sourceID                        uuid.NullUUID
		createdAt, updatedAt            time.Time
	)
	if err := row.Scan(
		&id, &tenantID, &direction, &status, &accountingPeriod, &dueDate,
		&amount, &currencyCode, &expenseCatID, &paymentCatID,
		&counterpartyID, &employeeID, &projectID, &sourceType, &sourceID,
		&description, &createdAt, &updatedAt, &allocatedAmount,
	); err != nil {
		return nil, err
	}
	opts := []accrual.Option{
		accrual.WithID(id),
		accrual.WithTenantID(tenantID),
		accrual.WithStatus(accrual.Status(status)),
		accrual.WithDescription(description),
		accrual.WithAllocatedAmount(allocatedAmount),
		accrual.WithCreatedAt(createdAt),
		accrual.WithUpdatedAt(updatedAt),
	}
	if dueDate.Valid {
		t := dueDate.Time
		opts = append(opts, accrual.WithDueDate(&t))
	}
	if expenseCatID.Valid {
		v := expenseCatID.UUID
		opts = append(opts, accrual.WithExpenseCategoryID(&v))
	}
	if paymentCatID.Valid {
		v := paymentCatID.UUID
		opts = append(opts, accrual.WithPaymentCategoryID(&v))
	}
	if counterpartyID.Valid {
		v := counterpartyID.UUID
		opts = append(opts, accrual.WithCounterpartyID(&v))
	}
	if employeeID.Valid {
		v := employeeID.Int64
		opts = append(opts, accrual.WithEmployeeID(&v))
	}
	if projectID.Valid {
		v := projectID.UUID
		opts = append(opts, accrual.WithProjectID(&v))
	}
	if sourceID.Valid {
		v := sourceID.UUID
		opts = append(opts, accrual.WithSource(sourceType, &v))
	} else {
		opts = append(opts, accrual.WithSource(sourceType, nil))
	}
	return accrual.New(accrual.Direction(direction), money.New(amount, currencyCode), accountingPeriod, opts...), nil
}

func scanAllocation(row rowScanner) (accrual.Allocation, error) {
	var (
		id, tenantID, txID, accrualID uuid.UUID
		paymentAmount, accrualAmount  int64
		allocatedAt, createdAt        time.Time
		note                          string
	)
	if err := row.Scan(&id, &tenantID, &txID, &accrualID, &paymentAmount, &accrualAmount, &allocatedAt, &note, &createdAt); err != nil {
		return nil, err
	}
	return accrual.NewAllocation(
		txID, accrualID, paymentAmount, accrualAmount,
		accrual.WithAllocationID(id),
		accrual.WithAllocationTenantID(tenantID),
		accrual.WithAllocatedAt(allocatedAt),
		accrual.WithAllocationNote(note),
		accrual.WithAllocationCreatedAt(createdAt),
	), nil
}
