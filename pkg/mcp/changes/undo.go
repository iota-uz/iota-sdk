package changes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

type undoItemRecord struct {
	Index   int             `json:"index"`
	Entity  string          `json:"entity"`
	Op      string          `json:"op"`
	ID      string          `json:"id"`
	Payload json.RawMessage `json:"payload"`
}

// Undo reverses a committed, undoable operation in a single transaction.
// It checks caller authorization on every involved Kind, verifies no affected
// record was modified afterwards (returning mcp.CodeUndoConflict on drift),
// executes UndoableKind.Undo in reverse item order, and marks the operation
// undone.
func (s *Service) Undo(ctx context.Context, operationID string) (UndoReceipt, error) {
	const op serrors.Op = "changes.Service.Undo"
	p, err := principal(ctx)
	if err != nil {
		return UndoReceipt{}, err
	}
	operationID = strings.TrimSpace(operationID)
	if operationID == "" {
		return UndoReceipt{}, mcp.Fail(mcp.CodeInvalidInput, mcp.RecoveryFixInput, "operation_id is required")
	}

	orig, err := s.cfg.Store.OperationByID(ctx, p.TenantID.String(), operationID)
	if serrors.CodeOf(err) == serrors.NotFound {
		return UndoReceipt{}, mcp.Fail(mcp.CodeNotFound, mcp.RecoveryFixInput, "unknown operation "+operationID)
	}
	if err != nil {
		return UndoReceipt{}, serrors.Wrap(op, err)
	}
	if orig.UndoneAt != nil {
		return UndoReceipt{}, mcp.Fail(mcp.CodeConflict, mcp.RecoveryNone,
			"operation was already undone").WithOperation(orig.UndoOperationID)
	}
	if orig.Receipt == nil {
		return UndoReceipt{}, mcp.Fail(mcp.CodeConflict, mcp.RecoveryNone,
			"operation has no committed receipt to undo")
	}
	if !orig.Undoable || len(orig.UndoPayload) == 0 {
		return UndoReceipt{}, mcp.Fail(mcp.CodeConflict, mcp.RecoveryNone,
			"operation is not undoable")
	}

	var records []undoItemRecord
	if err := json.Unmarshal(orig.UndoPayload, &records); err != nil {
		return UndoReceipt{}, serrors.Wrap(op, err)
	}
	if len(records) == 0 {
		return UndoReceipt{}, mcp.Fail(mcp.CodeConflict, mcp.RecoveryNone,
			"operation has no undo records")
	}

	// Resolve kinds and pre-authorize the caller on every involved kind before
	// opening a database transaction.
	resolvedKinds := make([]Kind, len(records))
	resolvedUndo := make([]UndoableKind, len(records))
	for i, rec := range records {
		k, ok := s.kinds[kindKey(rec.Entity, rec.Op)]
		if !ok {
			return UndoReceipt{}, mcp.Fail(mcp.CodeConflict, mcp.RecoveryNone,
				"change kind "+kindKey(rec.Entity, rec.Op)+" is no longer available")
		}
		uk, ok := k.(UndoableKind)
		if !ok {
			return UndoReceipt{}, mcp.Fail(mcp.CodeConflict, mcp.RecoveryNone,
				"change kind "+kindKey(rec.Entity, rec.Op)+" does not support undo")
		}
		if _, err := s.cfg.Authorizer.Authorize(ctx, p, k.Policy()); err != nil {
			return UndoReceipt{}, mcp.FailureFrom(err)
		}
		resolvedKinds[i] = k
		resolvedUndo[i] = uk
	}

	receiptByIndex := make(map[int]ReceiptItem, len(orig.Receipt.Items))
	receiptByID := make(map[string]ReceiptItem, len(orig.Receipt.Items))
	for _, it := range orig.Receipt.Items {
		receiptByIndex[it.Index] = it
		if it.ID != "" {
			receiptByID[it.ID] = it
		}
	}

	undoOpID := uuid.NewString()
	var undoneAt time.Time

	err = s.cfg.Store.InTx(ctx, func(txCtx context.Context) error {
		locked, err := s.cfg.Store.LockOperation(txCtx, orig.ID)
		if err != nil {
			if errors.Is(err, ErrOperationLocked) {
				return mcp.Fail(mcp.CodeBusy, mcp.RecoveryRetryLater, "operation is currently locked")
			}
			return err
		}
		if locked.UndoneAt != nil {
			return mcp.Fail(mcp.CodeConflict, mcp.RecoveryNone,
				"operation was already undone").WithOperation(locked.UndoOperationID)
		}

		// Phase 1: check current revision for every record that still exists.
		for i, rec := range records {
			k := resolvedKinds[i]
			authCtx, err := s.cfg.Authorizer.Authorize(txCtx, p, k.Policy())
			if err != nil {
				return mcp.FailureFrom(err)
			}
			expectedItem, hasReceipt := receiptByIndex[rec.Index]
			if !hasReceipt && rec.ID != "" {
				expectedItem, hasReceipt = receiptByID[rec.ID]
			}
			id := rec.ID
			if id == "" && hasReceipt {
				id = expectedItem.ID
			}
			if id == "" {
				continue
			}
			currentRev, revErr := k.Revision(authCtx, id)
			if revErr != nil {
				if serrors.CodeOf(revErr) == serrors.NotFound {
					continue
				}
				return mcp.FailureFrom(revErr)
			}
			if hasReceipt && expectedItem.Revision != "" && currentRev != "" && currentRev != expectedItem.Revision {
				return mcp.Fail(mcp.CodeUndoConflict, mcp.RecoveryNone,
					fmt.Sprintf("%s %s was modified after operation %s (expected revision %s, current %s)",
						rec.Entity, id, orig.ID, expectedItem.Revision, currentRev))
			}
		}

		// Phase 2: undo in reverse item order.
		for i := len(records) - 1; i >= 0; i-- {
			rec := records[i]
			k := resolvedKinds[i]
			uk := resolvedUndo[i]
			authCtx, err := s.cfg.Authorizer.Authorize(txCtx, p, k.Policy())
			if err != nil {
				return mcp.FailureFrom(err)
			}
			undoCtx := withHistoryExecution(authCtx, p, undoOpID)
			if err := uk.Undo(undoCtx, rec.Payload); err != nil {
				return mcp.FailureFrom(err)
			}
		}

		undoneAt = s.cfg.Now().UTC()
		return s.cfg.Store.MarkOperationUndone(txCtx, orig.ID, p.Subject(), undoOpID, undoneAt)
	})
	if err != nil {
		var f *mcp.Failure
		if errors.As(err, &f) {
			return UndoReceipt{}, f
		}
		return UndoReceipt{}, serrors.Wrap(op, err)
	}

	mcp.Audit(ctx, "changes:undo", "", undoOpID)
	if s.cfg.Auditor != nil {
		entry := mcp.AuditEntry{
			RequestID:   mcp.RequestIDFrom(ctx),
			Tool:        "changes:undo",
			Subject:     p.Subject(),
			TenantID:    p.TenantID.String(),
			ClientID:    p.ClientID,
			OperationID: undoOpID,
		}
		if confirming, ok := s.cfg.Auditor.(mcp.ConfirmingAuditor); ok {
			_ = confirming.RecordConfirmed(ctx, entry)
		} else {
			s.cfg.Auditor.Record(ctx, entry)
		}
	}

	return UndoReceipt{
		UndoOperationID: undoOpID,
		OperationID:     orig.ID,
		UndoneItems:     len(records),
		UndoneAt:        undoneAt.Format(time.RFC3339),
	}, nil
}
