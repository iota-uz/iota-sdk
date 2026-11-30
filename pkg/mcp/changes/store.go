package changes

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/repo"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

var (
	// ErrOperationLocked means another apply of the same operation is running.
	ErrOperationLocked = errors.New("operation is locked by a running apply")
	errNotFound        = serrors.New(serrors.NotFound, "not found")
)

const (
	defaultListLimit = 50
	maxListLimit     = 200
)

// Store keeps plans, approvals, operations, policies, grants and the effect
// outbox durable; results of writes are never served from memory.
type Store interface {
	// InTx runs fn in a transaction that domain services join via ctx.
	InTx(ctx context.Context, fn func(ctx context.Context) error) error
	SavePlan(ctx context.Context, p Plan) error
	UpdatePlan(ctx context.Context, p Plan) error
	Plan(ctx context.Context, tenantID, planID string) (Plan, error)
	ListPlans(ctx context.Context, tenantID string, filter PlanFilter) ([]Plan, error)
	SaveApproval(ctx context.Context, a Approval) error
	Approval(ctx context.Context, tenantID, refHash string) (Approval, error)
	PlanApproval(ctx context.Context, tenantID, planID, planHash, subject string, at time.Time) (Approval, error)
	// ClaimOperation records a pending operation for the idempotency key in
	// its own commit, or returns the operation that already holds the key.
	ClaimOperation(ctx context.Context, op Operation) (Operation, error)
	Operation(ctx context.Context, tenantID, subject, operationID string) (Operation, error)
	OperationByID(ctx context.Context, tenantID, operationID string) (Operation, error)
	OperationByKey(ctx context.Context, tenantID, subject, key string) (Operation, error)
	ListOperations(ctx context.Context, tenantID string, filter OperationFilter) ([]Operation, error)
	// LockOperation row-locks an operation inside InTx; a concurrent holder
	// yields ErrOperationLocked.
	LockOperation(ctx context.Context, operationID string) (Operation, error)
	CompleteOperation(ctx context.Context, operationID string, receipt Receipt, effects []Effect) error
	SaveOperationUndo(ctx context.Context, operationID string, undoPayload json.RawMessage, undoable bool) error
	MarkOperationUndone(ctx context.Context, operationID, undoneBy, undoOperationID string, undoneAt time.Time) error
	FailOperation(ctx context.Context, operationID string, receipt *Receipt, effects string, f *mcp.Failure) error
	// PendingEffects claims undelivered effects inside InTx, skipping ones
	// another dispatcher holds.
	PendingEffects(ctx context.Context, limit int) ([]PendingEffect, error)
	FinishEffect(ctx context.Context, effectID string, delivered bool, attempts int, lastError string, final bool) error
	SettleEffects(ctx context.Context, operationID string) error
	// SaveAudit records, inside the apply transaction, the audit events of the changes it applied.
	SaveAudit(ctx context.Context, records []AuditRecord) error
	// UndeliveredAudit lists audit events not delivered yet whose next attempt is due: of one operation,
	// or ("") of any, the earliest due first.
	UndeliveredAudit(ctx context.Context, operationID string, limit int) ([]AuditRecord, error)
	// MarkAudited records that an audit event was delivered.
	MarkAudited(ctx context.Context, operationID string, item int) error
	// DeferAudit puts off an event the auditor did not confirm, with a growing backoff: the others are
	// delivered meanwhile.
	DeferAudit(ctx context.Context, operationID string, item int) error
	// Policy rules and standing grants.
	ListPolicyRules(ctx context.Context, tenantID string) ([]PolicyRule, error)
	UpsertPolicyRule(ctx context.Context, rule PolicyRule) error
	DeletePolicyRule(ctx context.Context, tenantID, ruleID string) error
	ListPolicyGrants(ctx context.Context, tenantID string, activeOnly bool, at time.Time) ([]PolicyGrant, error)
	CreatePolicyGrant(ctx context.Context, grant PolicyGrant) error
	RevokePolicyGrant(ctx context.Context, tenantID, grantID string, at time.Time) error
}

type PostgresStore struct {
	pool *pgxpool.Pool
}

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{pool: pool}
}

func (s *PostgresStore) db(ctx context.Context) repo.Tx {
	if tx, err := composables.UseTx(ctx); err == nil {
		return tx
	}
	return s.pool
}

func (s *PostgresStore) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	callbacks := &composables.TxCallbacks{}
	if err := fn(composables.WithAfterCommit(composables.WithTx(ctx, tx), tx, callbacks.Add)); err != nil {
		if rbErr := tx.Rollback(context.WithoutCancel(ctx)); rbErr != nil {
			return errors.Join(err, rbErr)
		}
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	callbacks.Run()
	return nil
}

func nullableUUID(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func clampLimit(limit int) int {
	if limit <= 0 {
		return defaultListLimit
	}
	if limit > maxListLimit {
		return maxListLimit
	}
	return limit
}

func marshalSliceJSON[T any](items []T) ([]byte, error) {
	if len(items) == 0 {
		return []byte("[]"), nil
	}
	return json.Marshal(items)
}

const planColumns = `
	id::text, tenant_id::text, subject, client_id, hash, reason,
	changes, items, warnings, approval_required,
	status, execution_mode, policy_reasons, idempotency_key,
	COALESCE(applied_operation_id::text, ''), excluded_indices,
	rejected_by, rejected_at, rejection_note,
	expires_at, created_at, updated_at`

func scanPlan(row pgx.Row) (Plan, error) {
	var p Plan
	var changes, items, warnings, policyReasons, excluded []byte
	var execMode string
	err := row.Scan(
		&p.ID, &p.TenantID, &p.Subject, &p.ClientID, &p.Hash, &p.Reason,
		&changes, &items, &warnings, &p.ApprovalRequired,
		&p.Status, &execMode, &policyReasons, &p.IdempotencyKey,
		&p.AppliedOperationID, &excluded,
		&p.RejectedBy, &p.RejectedAt, &p.RejectionNote,
		&p.ExpiresAt, &p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		return Plan{}, err
	}
	p.ExecutionMode = ExecutionMode(execMode)
	if err := json.Unmarshal(changes, &p.Changes); err != nil {
		return Plan{}, err
	}
	if err := json.Unmarshal(items, &p.Items); err != nil {
		return Plan{}, err
	}
	if len(warnings) > 0 {
		if err := json.Unmarshal(warnings, &p.Warnings); err != nil {
			return Plan{}, err
		}
	}
	if len(policyReasons) > 0 {
		if err := json.Unmarshal(policyReasons, &p.PolicyReasons); err != nil {
			return Plan{}, err
		}
	}
	if len(excluded) > 0 {
		if err := json.Unmarshal(excluded, &p.ExcludedIndices); err != nil {
			return Plan{}, err
		}
	}
	return p, nil
}

func (s *PostgresStore) SavePlan(ctx context.Context, p Plan) error {
	const op serrors.Op = "changes.PostgresStore.SavePlan"
	changes, err := marshalSliceJSON(p.Changes)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	items, err := marshalSliceJSON(p.Items)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	warnings, err := marshalSliceJSON(p.Warnings)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	policyReasons, err := marshalSliceJSON(p.PolicyReasons)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	excluded, err := marshalSliceJSON(p.ExcludedIndices)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	status := p.Status
	if status == "" {
		if p.ApprovalRequired {
			status = PlanStatusPendingApproval
		} else {
			status = PlanStatusApproved
		}
	}
	execMode := string(p.ExecutionMode)
	if execMode == "" {
		if p.ApprovalRequired {
			execMode = string(ModeApprove)
		} else {
			execMode = string(ModeAuto)
		}
	}
	_, err = s.db(ctx).Exec(ctx, `
		INSERT INTO mcp.plans (
			id, tenant_id, subject, client_id, hash, reason,
			changes, items, warnings, approval_required,
			status, execution_mode, policy_reasons, idempotency_key,
			applied_operation_id, excluded_indices,
			rejected_by, rejected_at, rejection_note,
			expires_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6,
			$7, $8, $9, $10,
			$11, $12, $13, $14,
			$15, $16,
			$17, $18, $19,
			$20, CURRENT_TIMESTAMP
		)`,
		p.ID, p.TenantID, p.Subject, p.ClientID, p.Hash, p.Reason,
		changes, items, warnings, p.ApprovalRequired,
		status, execMode, policyReasons, p.IdempotencyKey,
		nullableUUID(p.AppliedOperationID), excluded,
		p.RejectedBy, p.RejectedAt, p.RejectionNote,
		p.ExpiresAt,
	)
	return serrors.FromDB(op, err)
}

func (s *PostgresStore) UpdatePlan(ctx context.Context, p Plan) error {
	const op serrors.Op = "changes.PostgresStore.UpdatePlan"
	changes, err := marshalSliceJSON(p.Changes)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	items, err := marshalSliceJSON(p.Items)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	policyReasons, err := marshalSliceJSON(p.PolicyReasons)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	excluded, err := marshalSliceJSON(p.ExcludedIndices)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	_, err = s.db(ctx).Exec(ctx, `
		UPDATE mcp.plans SET
			hash = $3,
			changes = $4,
			items = $5,
			status = $6,
			execution_mode = $7,
			policy_reasons = $8,
			idempotency_key = $9,
			applied_operation_id = $10,
			excluded_indices = $11,
			rejected_by = $12,
			rejected_at = $13,
			rejection_note = $14,
			updated_at = CURRENT_TIMESTAMP
		WHERE id = $1 AND tenant_id = $2`,
		p.ID, p.TenantID, p.Hash, changes, items,
		p.Status, string(p.ExecutionMode), policyReasons, p.IdempotencyKey,
		nullableUUID(p.AppliedOperationID), excluded,
		p.RejectedBy, p.RejectedAt, p.RejectionNote,
	)
	return serrors.FromDB(op, err)
}

func (s *PostgresStore) Plan(ctx context.Context, tenantID, planID string) (Plan, error) {
	const op serrors.Op = "changes.PostgresStore.Plan"
	if _, err := uuid.Parse(planID); err != nil {
		return Plan{}, serrors.Wrap(op, errNotFound)
	}
	p, err := scanPlan(s.db(ctx).QueryRow(ctx,
		`SELECT `+planColumns+` FROM mcp.plans WHERE id = $1 AND tenant_id = $2`, planID, tenantID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Plan{}, serrors.Wrap(op, errNotFound)
	}
	if err != nil {
		return Plan{}, serrors.FromDB(op, err)
	}
	return p, nil
}

func (s *PostgresStore) ListPlans(ctx context.Context, tenantID string, filter PlanFilter) ([]Plan, error) {
	const op serrors.Op = "changes.PostgresStore.ListPlans"
	limit := clampLimit(filter.Limit)
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}
	rows, err := s.db(ctx).Query(ctx, `
		SELECT `+planColumns+`
		FROM mcp.plans
		WHERE tenant_id = $1
		  AND ($2 = '' OR status = $2)
		  AND ($3 = '' OR subject = $3)
		  AND ($4 = '' OR client_id = $4)
		ORDER BY created_at DESC
		LIMIT $5 OFFSET $6`,
		tenantID, filter.Status, filter.Subject, filter.ClientID, limit, offset)
	if err != nil {
		return nil, serrors.FromDB(op, err)
	}
	defer rows.Close()
	var out []Plan
	for rows.Next() {
		p, err := scanPlan(rows)
		if err != nil {
			return nil, serrors.FromDB(op, err)
		}
		out = append(out, p)
	}
	return out, serrors.FromDB(op, rows.Err())
}

func (s *PostgresStore) SaveApproval(ctx context.Context, a Approval) error {
	const op serrors.Op = "changes.PostgresStore.SaveApproval"
	_, err := s.db(ctx).Exec(ctx, `
		INSERT INTO mcp.approvals (ref_hash, tenant_id, plan_id, plan_hash, subject, approved_by, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		a.RefHash, a.TenantID, a.PlanID, a.PlanHash, a.Subject, a.ApprovedBy, a.ExpiresAt)
	return serrors.FromDB(op, err)
}

const approvalColumns = `ref_hash, tenant_id::text, plan_id::text, plan_hash, subject, approved_by, expires_at`

func scanApproval(row pgx.Row) (Approval, error) {
	var a Approval
	err := row.Scan(&a.RefHash, &a.TenantID, &a.PlanID, &a.PlanHash, &a.Subject, &a.ApprovedBy, &a.ExpiresAt)
	return a, err
}

func (s *PostgresStore) Approval(ctx context.Context, tenantID, refHash string) (Approval, error) {
	const op serrors.Op = "changes.PostgresStore.Approval"
	a, err := scanApproval(s.db(ctx).QueryRow(ctx,
		`SELECT `+approvalColumns+` FROM mcp.approvals WHERE ref_hash = $1 AND tenant_id = $2`, refHash, tenantID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Approval{}, serrors.Wrap(op, errNotFound)
	}
	return a, serrors.FromDB(op, err)
}

func (s *PostgresStore) PlanApproval(ctx context.Context, tenantID, planID, planHash, subject string, at time.Time) (Approval, error) {
	const op serrors.Op = "changes.PostgresStore.PlanApproval"
	a, err := scanApproval(s.db(ctx).QueryRow(ctx, `
		SELECT `+approvalColumns+` FROM mcp.approvals
		WHERE tenant_id = $1 AND plan_id = $2 AND plan_hash = $3 AND subject = $4 AND expires_at > $5
		ORDER BY created_at DESC LIMIT 1`, tenantID, planID, planHash, subject, at))
	if errors.Is(err, pgx.ErrNoRows) {
		return Approval{}, serrors.Wrap(op, errNotFound)
	}
	return a, serrors.FromDB(op, err)
}

const operationColumns = `
	id::text, tenant_id::text, subject, client_id, reason, idempotency_key,
	plan_id::text, plan_hash, status, external_effects, receipt, error,
	undo_payload, undoable, undone_at, undone_by, COALESCE(undo_operation_id::text, ''),
	created_at, updated_at`

func scanOperation(row pgx.Row) (Operation, error) {
	var o Operation
	var receipt, failure, undoPayload []byte
	if err := row.Scan(
		&o.ID, &o.TenantID, &o.Subject, &o.ClientID, &o.Reason, &o.IdempotencyKey,
		&o.PlanID, &o.PlanHash, &o.Status, &o.ExternalEffects, &receipt, &failure,
		&undoPayload, &o.Undoable, &o.UndoneAt, &o.UndoneBy, &o.UndoOperationID,
		&o.CreatedAt, &o.UpdatedAt,
	); err != nil {
		return Operation{}, err
	}
	if receipt != nil {
		o.Receipt = &Receipt{}
		if err := json.Unmarshal(receipt, o.Receipt); err != nil {
			return Operation{}, err
		}
		if o.Undoable {
			o.Receipt.Undoable = true
		}
		if o.UndoOperationID != "" {
			o.Receipt.UndoOperationID = o.UndoOperationID
		}
	}
	if failure != nil {
		o.Error = &mcp.Failure{}
		if err := json.Unmarshal(failure, o.Error); err != nil {
			return Operation{}, err
		}
	}
	if undoPayload != nil {
		o.UndoPayload = json.RawMessage(undoPayload)
	}
	return o, nil
}

func (s *PostgresStore) ClaimOperation(ctx context.Context, o Operation) (Operation, error) {
	const op serrors.Op = "changes.PostgresStore.ClaimOperation"
	claimed, err := scanOperation(s.db(ctx).QueryRow(ctx, `
		INSERT INTO mcp.operations (id, tenant_id, subject, client_id, reason, idempotency_key, plan_id, plan_hash, status)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'pending')
		ON CONFLICT (tenant_id, subject, idempotency_key) DO NOTHING
		RETURNING `+operationColumns,
		o.ID, o.TenantID, o.Subject, o.ClientID, o.Reason, o.IdempotencyKey, o.PlanID, o.PlanHash))
	if errors.Is(err, pgx.ErrNoRows) {
		return s.OperationByKey(ctx, o.TenantID, o.Subject, o.IdempotencyKey)
	}
	return claimed, serrors.FromDB(op, err)
}

func (s *PostgresStore) Operation(ctx context.Context, tenantID, subject, operationID string) (Operation, error) {
	const op serrors.Op = "changes.PostgresStore.Operation"
	if _, err := uuid.Parse(operationID); err != nil {
		return Operation{}, serrors.Wrap(op, errNotFound)
	}
	o, err := scanOperation(s.db(ctx).QueryRow(ctx,
		`SELECT `+operationColumns+` FROM mcp.operations WHERE id = $1 AND tenant_id = $2 AND subject = $3`,
		operationID, tenantID, subject))
	if errors.Is(err, pgx.ErrNoRows) {
		return Operation{}, serrors.Wrap(op, errNotFound)
	}
	return o, serrors.FromDB(op, err)
}

func (s *PostgresStore) OperationByID(ctx context.Context, tenantID, operationID string) (Operation, error) {
	const op serrors.Op = "changes.PostgresStore.OperationByID"
	if _, err := uuid.Parse(operationID); err != nil {
		return Operation{}, serrors.Wrap(op, errNotFound)
	}
	o, err := scanOperation(s.db(ctx).QueryRow(ctx,
		`SELECT `+operationColumns+` FROM mcp.operations WHERE id = $1 AND tenant_id = $2`,
		operationID, tenantID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Operation{}, serrors.Wrap(op, errNotFound)
	}
	return o, serrors.FromDB(op, err)
}

func (s *PostgresStore) OperationByKey(ctx context.Context, tenantID, subject, key string) (Operation, error) {
	const op serrors.Op = "changes.PostgresStore.OperationByKey"
	o, err := scanOperation(s.db(ctx).QueryRow(ctx,
		`SELECT `+operationColumns+` FROM mcp.operations WHERE tenant_id = $1 AND subject = $2 AND idempotency_key = $3`,
		tenantID, subject, key))
	if errors.Is(err, pgx.ErrNoRows) {
		return Operation{}, serrors.Wrap(op, errNotFound)
	}
	return o, serrors.FromDB(op, err)
}

func (s *PostgresStore) ListOperations(ctx context.Context, tenantID string, filter OperationFilter) ([]Operation, error) {
	const op serrors.Op = "changes.PostgresStore.ListOperations"
	limit := clampLimit(filter.Limit)
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}
	rows, err := s.db(ctx).Query(ctx, `
		SELECT `+operationColumns+`
		FROM mcp.operations
		WHERE tenant_id = $1
		  AND ($2 = '' OR status = $2)
		  AND ($3 = '' OR subject = $3)
		  AND ($4 = '' OR client_id = $4)
		  AND ($5::boolean IS NULL OR undoable = $5)
		ORDER BY created_at DESC
		LIMIT $6 OFFSET $7`,
		tenantID, filter.Status, filter.Subject, filter.ClientID, filter.Undoable, limit, offset)
	if err != nil {
		return nil, serrors.FromDB(op, err)
	}
	defer rows.Close()
	var out []Operation
	for rows.Next() {
		o, err := scanOperation(rows)
		if err != nil {
			return nil, serrors.FromDB(op, err)
		}
		out = append(out, o)
	}
	return out, serrors.FromDB(op, rows.Err())
}

func (s *PostgresStore) LockOperation(ctx context.Context, operationID string) (Operation, error) {
	const op serrors.Op = "changes.PostgresStore.LockOperation"
	o, err := scanOperation(s.db(ctx).QueryRow(ctx,
		`SELECT `+operationColumns+` FROM mcp.operations WHERE id = $1 FOR UPDATE NOWAIT`, operationID))
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "55P03" {
		return Operation{}, ErrOperationLocked
	}
	return o, serrors.FromDB(op, err)
}

func (s *PostgresStore) CompleteOperation(ctx context.Context, operationID string, receipt Receipt, effects []Effect) error {
	const op serrors.Op = "changes.PostgresStore.CompleteOperation"
	raw, err := json.Marshal(receipt)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	db := s.db(ctx)
	status, external := OperationSucceeded, EffectsNone
	if len(effects) > 0 {
		status, external = OperationPending, EffectsPending
	}
	if _, err := db.Exec(ctx, `
		UPDATE mcp.operations SET status = $2, external_effects = $3, receipt = $4, updated_at = now()
		WHERE id = $1`, operationID, status, external, raw); err != nil {
		return serrors.FromDB(op, err)
	}
	for _, e := range effects {
		if _, err := db.Exec(ctx, `
			INSERT INTO mcp.operation_effects (id, operation_id, tenant_id, kind, payload)
			SELECT $1, id, tenant_id, $3, $4 FROM mcp.operations WHERE id = $2`,
			uuid.New(), operationID, e.Kind, []byte(e.Payload)); err != nil {
			return serrors.FromDB(op, err)
		}
	}
	return nil
}

func (s *PostgresStore) SaveOperationUndo(ctx context.Context, operationID string, undoPayload json.RawMessage, undoable bool) error {
	const op serrors.Op = "changes.PostgresStore.SaveOperationUndo"
	var raw []byte
	if len(undoPayload) > 0 {
		raw = []byte(undoPayload)
	}
	_, err := s.db(ctx).Exec(ctx, `
		UPDATE mcp.operations SET undo_payload = $2, undoable = $3, updated_at = now()
		WHERE id = $1`, operationID, raw, undoable)
	return serrors.FromDB(op, err)
}

func (s *PostgresStore) MarkOperationUndone(ctx context.Context, operationID, undoneBy, undoOperationID string, undoneAt time.Time) error {
	const op serrors.Op = "changes.PostgresStore.MarkOperationUndone"
	_, err := s.db(ctx).Exec(ctx, `
		UPDATE mcp.operations
		SET undone_at = $2, undone_by = $3, undo_operation_id = $4, updated_at = now()
		WHERE id = $1`, operationID, undoneAt, undoneBy, nullableUUID(undoOperationID))
	return serrors.FromDB(op, err)
}

func (s *PostgresStore) FailOperation(ctx context.Context, operationID string, receipt *Receipt, effects string, f *mcp.Failure) error {
	const op serrors.Op = "changes.PostgresStore.FailOperation"
	failure, err := json.Marshal(f)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	var rawReceipt []byte
	if receipt != nil {
		if rawReceipt, err = json.Marshal(receipt); err != nil {
			return serrors.Wrap(op, err)
		}
	}
	_, err = s.db(ctx).Exec(ctx, `
		UPDATE mcp.operations SET status = 'failed', external_effects = $2, receipt = $3, error = $4, updated_at = now()
		WHERE id = $1`, operationID, effects, rawReceipt, failure)
	return serrors.FromDB(op, err)
}

func (s *PostgresStore) PendingEffects(ctx context.Context, limit int) ([]PendingEffect, error) {
	const op serrors.Op = "changes.PostgresStore.PendingEffects"
	rows, err := s.db(ctx).Query(ctx, `
		SELECT id::text, operation_id::text, tenant_id::text, attempts, kind, payload
		FROM mcp.operation_effects WHERE status = 'pending'
		ORDER BY created_at LIMIT $1 FOR UPDATE SKIP LOCKED`, limit)
	if err != nil {
		return nil, serrors.FromDB(op, err)
	}
	defer rows.Close()
	var out []PendingEffect
	for rows.Next() {
		var e PendingEffect
		var payload []byte
		if err := rows.Scan(&e.ID, &e.OperationID, &e.TenantID, &e.Attempts, &e.Effect.Kind, &payload); err != nil {
			return nil, serrors.FromDB(op, err)
		}
		e.Effect.Payload = payload
		out = append(out, e)
	}
	return out, serrors.FromDB(op, rows.Err())
}

func (s *PostgresStore) FinishEffect(ctx context.Context, effectID string, delivered bool, attempts int, lastError string, final bool) error {
	const op serrors.Op = "changes.PostgresStore.FinishEffect"
	status := "pending"
	switch {
	case delivered:
		status = "succeeded"
	case final:
		status = "failed"
	}
	_, err := s.db(ctx).Exec(ctx, `
		UPDATE mcp.operation_effects SET status = $2, attempts = $3, last_error = $4, updated_at = now()
		WHERE id = $1`, effectID, status, attempts, lastError)
	return serrors.FromDB(op, err)
}

// SettleEffects derives the operation state from its outbox once no effect
// is pending: all delivered means succeeded, any lost one fails the operation
// while keeping its receipt.
func (s *PostgresStore) SettleEffects(ctx context.Context, operationID string) error {
	const op serrors.Op = "changes.PostgresStore.SettleEffects"
	failure, err := json.Marshal(mcp.Fail(mcp.CodeDependencyUnavailable, mcp.RecoveryNone,
		"the change was committed but an external effect could not be delivered").WithOperation(operationID))
	if err != nil {
		return serrors.Wrap(op, err)
	}
	_, err = s.db(ctx).Exec(ctx, `
		WITH counts AS (
			SELECT count(*) FILTER (WHERE status = 'pending') AS pending,
			       count(*) FILTER (WHERE status = 'failed') AS failed
			FROM mcp.operation_effects WHERE operation_id = $1
		)
		UPDATE mcp.operations o SET
			status = CASE WHEN c.failed > 0 THEN 'failed' ELSE 'succeeded' END,
			external_effects = CASE WHEN c.failed > 0 THEN 'failed' ELSE 'succeeded' END,
			error = CASE WHEN c.failed > 0 THEN $2::jsonb ELSE NULL END,
			updated_at = now()
		FROM counts c
		WHERE o.id = $1 AND c.pending = 0 AND o.external_effects = 'pending'`, operationID, failure)
	return serrors.FromDB(op, err)
}

func (s *PostgresStore) SaveAudit(ctx context.Context, records []AuditRecord) error {
	const op serrors.Op = "changes.PostgresStore.SaveAudit"
	for _, r := range records {
		if _, err := s.db(ctx).Exec(ctx, `
			INSERT INTO mcp.operation_audit (operation_id, item, tenant_id, subject, client_id, request_id, tool)
			VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT (operation_id, item) DO NOTHING`,
			r.OperationID, r.Item, r.TenantID, r.Subject, r.ClientID, r.RequestID, r.Tool); err != nil {
			return serrors.FromDB(op, err)
		}
	}
	return nil
}

func (s *PostgresStore) UndeliveredAudit(ctx context.Context, operationID string, limit int) ([]AuditRecord, error) {
	const op serrors.Op = "changes.PostgresStore.UndeliveredAudit"
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db(ctx).Query(ctx, `
		SELECT operation_id::text, item, tenant_id::text, subject, client_id, request_id, tool FROM mcp.operation_audit
		WHERE delivered_at IS NULL AND next_attempt_at <= now() AND ($1 = '' OR operation_id::text = $1)
		ORDER BY next_attempt_at, created_at, operation_id, item LIMIT $2`, operationID, limit)
	if err != nil {
		return nil, serrors.FromDB(op, err)
	}
	defer rows.Close()
	var out []AuditRecord
	for rows.Next() {
		var r AuditRecord
		if err := rows.Scan(&r.OperationID, &r.Item, &r.TenantID, &r.Subject, &r.ClientID, &r.RequestID, &r.Tool); err != nil {
			return nil, serrors.FromDB(op, err)
		}
		out = append(out, r)
	}
	return out, serrors.FromDB(op, rows.Err())
}

func (s *PostgresStore) MarkAudited(ctx context.Context, operationID string, item int) error {
	_, err := s.db(ctx).Exec(ctx, `UPDATE mcp.operation_audit SET delivered_at = now() WHERE operation_id = $1 AND item = $2 AND delivered_at IS NULL`, operationID, item)
	return serrors.FromDB("changes.PostgresStore.MarkAudited", err)
}

// auditBackoffMax bounds the wait before an unconfirmed audit event is delivered again.
const auditBackoffMax = time.Hour

func (s *PostgresStore) DeferAudit(ctx context.Context, operationID string, item int) error {
	_, err := s.db(ctx).Exec(ctx, `
		UPDATE mcp.operation_audit SET attempts = attempts + 1,
			next_attempt_at = now() + least(interval '1 second' * power(2, least(attempts, 12)), $3::interval)
		WHERE operation_id = $1 AND item = $2 AND delivered_at IS NULL`, operationID, item, auditBackoffMax.String())
	return serrors.FromDB("changes.PostgresStore.DeferAudit", err)
}

func (s *PostgresStore) ListPolicyRules(ctx context.Context, tenantID string) ([]PolicyRule, error) {
	const op serrors.Op = "changes.PostgresStore.ListPolicyRules"
	rows, err := s.db(ctx).Query(ctx, `
		SELECT id::text, tenant_id::text, scope_type, scope_id, entity, op, mode, expression,
		       priority, description, enabled, created_by, created_at, updated_at
		FROM mcp.policy_rules
		WHERE tenant_id = $1
		ORDER BY priority ASC, created_at ASC`, tenantID)
	if err != nil {
		return nil, serrors.FromDB(op, err)
	}
	defer rows.Close()
	var out []PolicyRule
	for rows.Next() {
		var r PolicyRule
		var mode string
		if err := rows.Scan(
			&r.ID, &r.TenantID, &r.ScopeType, &r.ScopeID, &r.Entity, &r.Op, &mode, &r.Expression,
			&r.Priority, &r.Description, &r.Enabled, &r.CreatedBy, &r.CreatedAt, &r.UpdatedAt,
		); err != nil {
			return nil, serrors.FromDB(op, err)
		}
		r.Mode = ExecutionMode(mode)
		out = append(out, r)
	}
	return out, serrors.FromDB(op, rows.Err())
}

func (s *PostgresStore) UpsertPolicyRule(ctx context.Context, r PolicyRule) error {
	const op serrors.Op = "changes.PostgresStore.UpsertPolicyRule"
	_, err := s.db(ctx).Exec(ctx, `
		INSERT INTO mcp.policy_rules (
			id, tenant_id, scope_type, scope_id, entity, op, mode, expression,
			priority, description, enabled, created_by, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, CURRENT_TIMESTAMP)
		ON CONFLICT (id) DO UPDATE SET
			scope_type = EXCLUDED.scope_type,
			scope_id = EXCLUDED.scope_id,
			entity = EXCLUDED.entity,
			op = EXCLUDED.op,
			mode = EXCLUDED.mode,
			expression = EXCLUDED.expression,
			priority = EXCLUDED.priority,
			description = EXCLUDED.description,
			enabled = EXCLUDED.enabled,
			updated_at = CURRENT_TIMESTAMP
		WHERE mcp.policy_rules.tenant_id = EXCLUDED.tenant_id`,
		r.ID, r.TenantID, r.ScopeType, r.ScopeID, r.Entity, r.Op, string(r.Mode), r.Expression,
		r.Priority, r.Description, r.Enabled, r.CreatedBy)
	return serrors.FromDB(op, err)
}

func (s *PostgresStore) DeletePolicyRule(ctx context.Context, tenantID, ruleID string) error {
	const op serrors.Op = "changes.PostgresStore.DeletePolicyRule"
	if _, err := uuid.Parse(ruleID); err != nil {
		return serrors.Wrap(op, errNotFound)
	}
	_, err := s.db(ctx).Exec(ctx, `DELETE FROM mcp.policy_rules WHERE id = $1 AND tenant_id = $2`, ruleID, tenantID)
	return serrors.FromDB(op, err)
}

func (s *PostgresStore) ListPolicyGrants(ctx context.Context, tenantID string, activeOnly bool, at time.Time) ([]PolicyGrant, error) {
	const op serrors.Op = "changes.PostgresStore.ListPolicyGrants"
	rows, err := s.db(ctx).Query(ctx, `
		SELECT id::text, tenant_id::text, subject, client_id, entity, op,
		       max_amount_minor, currency, max_batch, expires_at, created_by, created_at, revoked_at
		FROM mcp.policy_grants
		WHERE tenant_id = $1
		  AND (NOT $2 OR (revoked_at IS NULL AND (expires_at IS NULL OR expires_at > $3)))
		ORDER BY created_at DESC`, tenantID, activeOnly, at)
	if err != nil {
		return nil, serrors.FromDB(op, err)
	}
	defer rows.Close()
	var out []PolicyGrant
	for rows.Next() {
		var g PolicyGrant
		if err := rows.Scan(
			&g.ID, &g.TenantID, &g.Subject, &g.ClientID, &g.Entity, &g.Op,
			&g.MaxAmountMinor, &g.Currency, &g.MaxBatch, &g.ExpiresAt, &g.CreatedBy, &g.CreatedAt, &g.RevokedAt,
		); err != nil {
			return nil, serrors.FromDB(op, err)
		}
		out = append(out, g)
	}
	return out, serrors.FromDB(op, rows.Err())
}

func (s *PostgresStore) CreatePolicyGrant(ctx context.Context, g PolicyGrant) error {
	const op serrors.Op = "changes.PostgresStore.CreatePolicyGrant"
	_, err := s.db(ctx).Exec(ctx, `
		INSERT INTO mcp.policy_grants (
			id, tenant_id, subject, client_id, entity, op,
			max_amount_minor, currency, max_batch, expires_at, created_by
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
		g.ID, g.TenantID, g.Subject, g.ClientID, g.Entity, g.Op,
		g.MaxAmountMinor, g.Currency, g.MaxBatch, g.ExpiresAt, g.CreatedBy)
	return serrors.FromDB(op, err)
}

func (s *PostgresStore) RevokePolicyGrant(ctx context.Context, tenantID, grantID string, at time.Time) error {
	const op serrors.Op = "changes.PostgresStore.RevokePolicyGrant"
	if _, err := uuid.Parse(grantID); err != nil {
		return serrors.Wrap(op, errNotFound)
	}
	_, err := s.db(ctx).Exec(ctx, `
		UPDATE mcp.policy_grants SET revoked_at = $3
		WHERE id = $1 AND tenant_id = $2 AND revoked_at IS NULL`, grantID, tenantID, at)
	return serrors.FromDB(op, err)
}
