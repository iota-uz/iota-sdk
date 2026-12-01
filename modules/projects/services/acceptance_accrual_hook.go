package services

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/accrual"
	"github.com/iota-uz/iota-sdk/modules/projects/domain/aggregates/acceptance"
	"github.com/iota-uz/iota-sdk/modules/projects/domain/aggregates/project"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

// AccrualSyncer is the narrow finance contract needed to mirror signed
// acceptance documents into revenue accruals.
type AccrualSyncer interface {
	UpsertFromSource(ctx context.Context, entity accrual.Accrual) (accrual.Accrual, error)
	CancelBySource(ctx context.Context, sourceType string, sourceID uuid.UUID) error
}

// AcceptanceAccrualHook synchronizes revenue accruals when acceptance
// documents are signed, revised, cancelled, or deleted.
type AcceptanceAccrualHook interface {
	SyncSigned(ctx context.Context, doc acceptance.Document) error
	OnUnrecognized(ctx context.Context, doc acceptance.Document) error
}

type noAcceptanceAccrualHook struct{}

func NewNoAcceptanceAccrualHook() AcceptanceAccrualHook {
	return noAcceptanceAccrualHook{}
}

func (noAcceptanceAccrualHook) SyncSigned(context.Context, acceptance.Document) error     { return nil }
func (noAcceptanceAccrualHook) OnUnrecognized(context.Context, acceptance.Document) error { return nil }

type financeAcceptanceAccrualHook struct {
	accruals    AccrualSyncer
	projectRepo project.Repository
}

// NewFinanceAcceptanceAccrualHook creates a hook that posts an INCOME accrual
// when a project acceptance document is signed and cancels it when the
// document is reverted to draft, cancelled, or deleted.
func NewFinanceAcceptanceAccrualHook(
	accruals AccrualSyncer,
	projectRepo project.Repository,
) AcceptanceAccrualHook {
	return &financeAcceptanceAccrualHook{
		accruals:    accruals,
		projectRepo: projectRepo,
	}
}

func (h *financeAcceptanceAccrualHook) SyncSigned(ctx context.Context, doc acceptance.Document) error {
	const op serrors.Op = "financeAcceptanceAccrualHook.SyncSigned"
	if doc == nil || doc.Status() != acceptance.StatusSigned {
		return nil
	}
	if doc.Amount() == nil || doc.Amount().Amount() <= 0 {
		return h.OnUnrecognized(ctx, doc)
	}
	period := doc.SignedOn()
	if period.IsZero() {
		period = doc.Date()
	}
	projectID := doc.ProjectID()
	docID := doc.ID()
	opts := []accrual.Option{
		accrual.WithTenantID(doc.TenantID()),
		accrual.WithStatus(accrual.StatusPosted),
		accrual.WithProjectID(&projectID),
		accrual.WithSource(accrual.SourceProjectAct, &docID),
		accrual.WithDescription(acceptanceAccrualDescription(doc)),
	}
	if h.projectRepo != nil {
		if proj, err := h.projectRepo.GetByID(ctx, projectID); err == nil && proj != nil {
			if cpID := proj.CounterpartyID(); cpID != uuid.Nil {
				opts = append(opts, accrual.WithCounterpartyID(&cpID))
			}
		}
	}
	entity := accrual.New(accrual.DirectionIncome, doc.Amount(), period, opts...)
	if _, err := h.accruals.UpsertFromSource(ctx, entity); err != nil {
		return serrors.Wrap(op, err)
	}
	return nil
}

func (h *financeAcceptanceAccrualHook) OnUnrecognized(ctx context.Context, doc acceptance.Document) error {
	const op serrors.Op = "financeAcceptanceAccrualHook.OnUnrecognized"
	if doc == nil {
		return nil
	}
	if err := h.accruals.CancelBySource(ctx, accrual.SourceProjectAct, doc.ID()); err != nil {
		return serrors.Wrap(op, err)
	}
	return nil
}

func acceptanceAccrualDescription(doc acceptance.Document) string {
	num := strings.TrimSpace(doc.Number())
	desc := strings.TrimSpace(doc.Description())
	switch {
	case num != "" && desc != "":
		return fmt.Sprintf("%s: %s", num, desc)
	case num != "":
		return num
	default:
		return desc
	}
}
