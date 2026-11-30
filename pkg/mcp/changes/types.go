// Package changes implements guarded writes for AI callers: prepare_changes
// stores an immutable, hashed plan without touching business data,
// apply_changes executes a prepared plan or direct changes under autonomy
// policies in one transaction, plans_wait waits for approval outcomes,
// undo_operation reverses undoable operations, and operation_get recovers the
// outcome after a lost response.
package changes

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/iota-uz/iota-sdk/pkg/fielddiff"
	"github.com/iota-uz/iota-sdk/pkg/mcp"
)

// Change is one typed operation; the (entity, op) pair selects its Kind and
// Fields is validated against that Kind's schema.
type Change struct {
	Op               string          `json:"op"`
	Entity           string          `json:"entity"`
	ID               string          `json:"id,omitempty"`
	Ref              string          `json:"ref,omitempty"`
	ExpectedRevision string          `json:"expected_revision,omitempty"`
	Fields           json.RawMessage `json:"fields,omitempty"`
}

// Reversibility classifies whether an applied change can be undone.
type Reversibility string

const (
	ReversibilityReversible    Reversibility = "reversible"
	ReversibilityCompensatable Reversibility = "compensatable"
	ReversibilityIrreversible  Reversibility = "irreversible"
)

// ExecutionMode determines whether a change runs automatically, as a draft,
// under default guarded thresholds, or requires explicit human approval.
type ExecutionMode string

const (
	ModeAuto        ExecutionMode = "auto"
	ModeAutoGuarded ExecutionMode = "auto_guarded"
	ModeDraft       ExecutionMode = "draft"
	ModeApprove     ExecutionMode = "approve"
)

func (m ExecutionMode) Valid() bool {
	switch m {
	case ModeAuto, ModeAutoGuarded, ModeDraft, ModeApprove:
		return true
	default:
		return false
	}
}

// RiskProfile describes static risk characteristics of a Kind.
type RiskProfile struct {
	Reversibility      Reversibility `json:"reversibility,omitempty"`
	Category           string        `json:"category,omitempty"`
	Destructive        bool          `json:"destructive,omitempty"`
	ExternalSideEffect bool          `json:"external_side_effect,omitempty"`
	DefaultMode        ExecutionMode `json:"default_mode,omitempty"`
}

// RiskFacts holds per-change runtime facts extracted during planning for
// autonomy policy evaluation (e.g. monetary amount, closed period, count).
type RiskFacts struct {
	AmountMinor  int64          `json:"amount_minor,omitempty"`
	Currency     string         `json:"currency,omitempty"`
	PeriodClosed bool           `json:"period_closed,omitempty"`
	RecordCount  int            `json:"record_count,omitempty"`
	Attributes   map[string]any `json:"attributes,omitempty"`
}

// Kind is an application-registered operation on one entity. Implementations
// call the existing domain services; they never write past them.
type Kind interface {
	Entity() string
	Op() string
	Description() string
	// Fields describes Change.Fields. Patch kinds keep every field optional:
	// an absent field is left untouched, clearing is an explicit value.
	Fields() *jsonschema.Schema
	Policy() mcp.Policy
	// Existing reports that the change addresses a stored object, which makes
	// id and expected_revision mandatory.
	Existing() bool
	// Plan checks the change against current data without writing.
	Plan(ctx context.Context, c Change) (Planned, error)
	// Revision returns the current revision of an existing object; it is
	// compared with the planned one inside the apply transaction.
	Revision(ctx context.Context, id string) (string, error)
	// Apply performs the change; ctx carries the plan transaction.
	Apply(ctx context.Context, c Change) (Applied, error)
}

// RiskKind is an optional interface implemented by Kinds that expose static
// risk metadata to the autonomy policy engine.
type RiskKind interface {
	RiskProfile() RiskProfile
}

// FactsKind is an optional interface implemented by Kinds that produce runtime
// risk facts alongside the planned diff.
type FactsKind interface {
	PlanWithFacts(ctx context.Context, c Change) (Planned, RiskFacts, error)
}

// UndoableKind is an optional interface implemented by Kinds whose applied
// changes can be reversed via undo_operation.
type UndoableKind interface {
	ApplyWithUndo(ctx context.Context, c Change) (Applied, json.RawMessage, error)
	Undo(ctx context.Context, undoPayload json.RawMessage) error
}

// URLKind is an optional interface implemented by Kinds that can build a
// deep-link URL to an affected record in the ERP UI.
type URLKind interface {
	RecordURL(id string) string
}

type Planned struct {
	Diff []fielddiff.Diff
	// Revision is the revision Plan observed for an existing object.
	Revision      string
	Errors        []mcp.Issue
	Warnings      []mcp.Issue
	NeedsApproval bool
}

type Applied struct {
	ID       string
	Revision string
	// Result is what the kind reports about the applied change (a JSON object), returned in the
	// receipt item; it must hold nothing the caller may not read.
	Result json.RawMessage
	// Effects are delivered after commit through the transactional outbox.
	Effects []Effect
}

type Effect struct {
	Kind    string
	Payload json.RawMessage
}

// EffectHandler delivers one external effect. It may run more than once for
// the same effect id and must deduplicate on it.
type EffectHandler func(ctx context.Context, effectID string, e Effect) error

type IndexedIssue struct {
	Index   int    `json:"index"`
	Path    string `json:"path"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type PlanItem struct {
	Index            int              `json:"index"`
	Op               string           `json:"op"`
	Entity           string           `json:"entity"`
	ID               string           `json:"id,omitempty"`
	Ref              string           `json:"ref,omitempty"`
	ExpectedRevision string           `json:"expected_revision,omitempty"`
	Diff             []fielddiff.Diff `json:"diff"`
	URL              string           `json:"url,omitempty"`
}

type ApprovalState struct {
	Required bool   `json:"required"`
	URL      string `json:"url,omitempty"`
}

const (
	StatusInvalid = "invalid"
	StatusReady   = "ready"
)

const (
	PlanStatusPendingApproval = "pending_approval"
	PlanStatusApproved        = "approved"
	PlanStatusApplying        = "applying"
	PlanStatusApplied         = "applied"
	PlanStatusRejected        = "rejected"
	PlanStatusFailed          = "failed"
	PlanStatusExpired         = "expired"
)

const (
	DirectStatusPreview          = "preview"
	DirectStatusApplied          = "applied"
	DirectStatusApprovalRequired = "approval_required"
)

type Prepared struct {
	Status        string
	Errors        []IndexedIssue
	Warnings      []mcp.Issue
	PlanID        string
	PlanHash      string
	ExpiresAt     time.Time
	Items         []PlanItem
	Approval      ApprovalState
	ExecutionMode ExecutionMode
	PolicyReasons []string
}

func (p Prepared) MarshalJSON() ([]byte, error) {
	warnings := p.Warnings
	if warnings == nil {
		warnings = []mcp.Issue{}
	}
	if p.Status == StatusInvalid {
		return json.Marshal(struct {
			Status   string         `json:"status"`
			Errors   []IndexedIssue `json:"errors"`
			Warnings []mcp.Issue    `json:"warnings"`
		}{p.Status, p.Errors, warnings})
	}
	return json.Marshal(struct {
		Status        string        `json:"status"`
		PlanID        string        `json:"plan_id"`
		PlanHash      string        `json:"plan_hash"`
		ExpiresAt     string        `json:"expires_at"`
		Items         []PlanItem    `json:"items"`
		Warnings      []mcp.Issue   `json:"warnings"`
		Approval      ApprovalState `json:"approval"`
		ExecutionMode ExecutionMode `json:"execution_mode,omitempty"`
		PolicyReasons []string      `json:"policy_reasons,omitempty"`
	}{p.Status, p.PlanID, p.PlanHash, p.ExpiresAt.UTC().Format(time.RFC3339), p.Items, warnings, p.Approval, p.ExecutionMode, p.PolicyReasons})
}

type ReceiptItem struct {
	Index    int             `json:"index"`
	Entity   string          `json:"entity"`
	ID       string          `json:"id"`
	Revision string          `json:"revision"`
	Ref      string          `json:"ref,omitempty"`
	Result   json.RawMessage `json:"result,omitempty"`
	URL      string          `json:"url,omitempty"`
}

type Receipt struct {
	OperationID     string        `json:"operation_id"`
	PlanID          string        `json:"plan_id"`
	PlanHash        string        `json:"plan_hash"`
	CommittedAt     string        `json:"committed_at"`
	Items           []ReceiptItem `json:"items"`
	Undoable        bool          `json:"undoable,omitempty"`
	UndoOperationID string        `json:"undo_operation_id,omitempty"`
}

const (
	OperationPending   = "pending"
	OperationSucceeded = "succeeded"
	OperationFailed    = "failed"

	EffectsNone      = "none"
	EffectsPending   = "pending"
	EffectsSucceeded = "succeeded"
	EffectsFailed    = "failed"
)

// Operation is the durable record of one apply attempt. A receipt means the
// database commit happened, whatever the external effects did afterwards.
type Operation struct {
	ID              string
	TenantID        string
	Subject         string
	ClientID        string
	Reason          string
	IdempotencyKey  string
	PlanID          string
	PlanHash        string
	Status          string
	ExternalEffects string
	Receipt         *Receipt
	Error           *mcp.Failure
	RetryAfterMS    int64
	UndoPayload     json.RawMessage
	Undoable        bool
	UndoneAt        *time.Time
	UndoneBy        string
	UndoOperationID string
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func (o Operation) MarshalJSON() ([]byte, error) {
	var undoneAt string
	if o.UndoneAt != nil {
		undoneAt = o.UndoneAt.UTC().Format(time.RFC3339)
	}
	switch o.Status {
	case OperationPending:
		return json.Marshal(struct {
			OperationID     string   `json:"operation_id"`
			Status          string   `json:"status"`
			Receipt         *Receipt `json:"receipt"`
			ExternalEffects string   `json:"external_effects"`
			RetryAfterMS    int64    `json:"retry_after_ms"`
			Undoable        bool     `json:"undoable,omitempty"`
		}{o.ID, o.Status, o.Receipt, o.ExternalEffects, o.RetryAfterMS, o.Undoable})
	case OperationSucceeded:
		return json.Marshal(struct {
			OperationID     string   `json:"operation_id"`
			Status          string   `json:"status"`
			Receipt         *Receipt `json:"receipt"`
			ExternalEffects string   `json:"external_effects"`
			Undoable        bool     `json:"undoable,omitempty"`
			UndoneAt        string   `json:"undone_at,omitempty"`
			UndoOperationID string   `json:"undo_operation_id,omitempty"`
		}{o.ID, o.Status, o.Receipt, o.ExternalEffects, o.Undoable, undoneAt, o.UndoOperationID})
	default:
		return json.Marshal(struct {
			OperationID     string       `json:"operation_id"`
			Status          string       `json:"status"`
			Receipt         *Receipt     `json:"receipt"`
			ExternalEffects string       `json:"external_effects"`
			Error           *mcp.Failure `json:"error"`
		}{o.ID, o.Status, o.Receipt, o.ExternalEffects, o.Error})
	}
}

// Plan is the stored result of prepare_changes or an escalated apply_changes.
type Plan struct {
	ID                 string
	TenantID           string
	Subject            string
	ClientID           string
	Hash               string
	Reason             string
	Changes            []Change
	Items              []PlanItem
	Warnings           []mcp.Issue
	ApprovalRequired   bool
	Status             string
	ExecutionMode      ExecutionMode
	PolicyReasons      []string
	IdempotencyKey     string
	AppliedOperationID string
	ExcludedIndices    []int
	RejectedBy         string
	RejectedAt         *time.Time
	RejectionNote      string
	ExpiresAt          time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// Approval is issued by a trusted UI after a human saw the plan's diff.
type Approval struct {
	RefHash    string
	TenantID   string
	PlanID     string
	PlanHash   string
	Subject    string
	ApprovedBy string
	ExpiresAt  time.Time
}

type PendingEffect struct {
	ID          string
	OperationID string
	TenantID    string
	Attempts    int
	Effect      Effect
}

// AuditRecord is the audit event of one applied change, stored with the receipt and delivered to the
// MCP auditor after the commit; OperationID and Item identify it for idempotent delivery.
type AuditRecord struct {
	OperationID string
	Item        int
	TenantID    string
	Subject     string
	ClientID    string
	// RequestID is the transport request that applied the change.
	RequestID string
	Tool      string
}

// PolicyRule is a tenant-, client-, role-, or subject-scoped CEL autonomy rule.
type PolicyRule struct {
	ID          string        `json:"id"`
	TenantID    string        `json:"tenant_id"`
	ScopeType   string        `json:"scope_type"`
	ScopeID     string        `json:"scope_id"`
	Entity      string        `json:"entity"`
	Op          string        `json:"op"`
	Mode        ExecutionMode `json:"mode"`
	Expression  string        `json:"expression"`
	Priority    int           `json:"priority"`
	Description string        `json:"description"`
	Enabled     bool          `json:"enabled"`
	CreatedBy   string        `json:"created_by"`
	CreatedAt   time.Time     `json:"created_at"`
	UpdatedAt   time.Time     `json:"updated_at"`
}

// PolicyGrant is a standing approval rule created when a human chooses
// "Remember rule" while approving a plan.
type PolicyGrant struct {
	ID             string     `json:"id"`
	TenantID       string     `json:"tenant_id"`
	Subject        string     `json:"subject"`
	ClientID       string     `json:"client_id"`
	Entity         string     `json:"entity"`
	Op             string     `json:"op"`
	MaxAmountMinor *int64     `json:"max_amount_minor,omitempty"`
	Currency       string     `json:"currency,omitempty"`
	MaxBatch       int        `json:"max_batch"`
	ExpiresAt      *time.Time `json:"expires_at,omitempty"`
	CreatedBy      string     `json:"created_by"`
	CreatedAt      time.Time  `json:"created_at"`
	RevokedAt      *time.Time `json:"revoked_at,omitempty"`
}

// PlanFilter filters plans listed for UI or operational views.
type PlanFilter struct {
	Status   string
	Subject  string
	ClientID string
	Limit    int
	Offset   int
}

// OperationFilter filters operations listed for UI or operational views.
type OperationFilter struct {
	Status   string
	Subject  string
	ClientID string
	Undoable *bool
	Limit    int
	Offset   int
}

// PolicyGrantInput configures an optional standing grant created during
// ApproveAndApply.
type PolicyGrantInput struct {
	Entity         string
	Op             string
	ClientID       string
	MaxAmountMinor *int64
	Currency       string
	MaxBatch       int
	TTL            time.Duration
	ExpiresAt      *time.Time
}

// ApproveOptions controls Apply-on-Approve behavior.
type ApproveOptions struct {
	ExcludedIndices []int
	RememberGrant   *PolicyGrantInput
}

// ApplyDirectInput executes changes in one step without a prior prepare_changes call.
type ApplyDirectInput struct {
	Changes        []Change `json:"changes"`
	Reason         string   `json:"reason,omitempty"`
	IdempotencyKey string   `json:"idempotency_key,omitempty"`
	DryRun         bool     `json:"dry_run,omitempty"`
}

// ApplyDirectResult is the unified response for one-step apply_changes.
type ApplyDirectResult struct {
	Status          string         `json:"status"`
	ExecutionMode   ExecutionMode  `json:"execution_mode,omitempty"`
	OperationID     string         `json:"operation_id,omitempty"`
	ExternalEffects string         `json:"external_effects,omitempty"`
	Receipt         *Receipt       `json:"receipt,omitempty"`
	Undoable        bool           `json:"undoable,omitempty"`
	PlanID          string         `json:"plan_id,omitempty"`
	PlanHash        string         `json:"plan_hash,omitempty"`
	ApprovalURL     string         `json:"approval_url,omitempty"`
	PolicyReasons   []string       `json:"policy_reasons,omitempty"`
	ExpiresAt       string         `json:"expires_at,omitempty"`
	Items           []PlanItem     `json:"items,omitempty"`
	Warnings        []mcp.Issue    `json:"warnings,omitempty"`
	Errors          []IndexedIssue `json:"errors,omitempty"`
	Next            string         `json:"next,omitempty"`
	RetryAfterMS    int64          `json:"retry_after_ms,omitempty"`
}

// PlanWaitResult is returned by WaitPlan / plans_wait.
type PlanWaitResult struct {
	PlanID             string       `json:"plan_id"`
	PlanHash           string       `json:"plan_hash"`
	Status             string       `json:"status"`
	ApprovalURL        string       `json:"approval_url,omitempty"`
	AppliedOperationID string       `json:"applied_operation_id,omitempty"`
	Receipt            *Receipt     `json:"receipt,omitempty"`
	RejectedBy         string       `json:"rejected_by,omitempty"`
	RejectionNote      string       `json:"rejection_note,omitempty"`
	Error              *mcp.Failure `json:"error,omitempty"`
	ExpiresAt          string       `json:"expires_at,omitempty"`
	Next               string       `json:"next,omitempty"`
}

// UndoReceipt is returned when an operation is reversed via Undo / undo_operation.
type UndoReceipt struct {
	UndoOperationID string `json:"undo_operation_id"`
	OperationID     string `json:"operation_id"`
	UndoneItems     int    `json:"undone_items"`
	UndoneAt        string `json:"undone_at"`
}
