package changes

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	validator "github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/iota-uz/iota-sdk/modules/logging/domain/aggregates/businessevent"
	"github.com/iota-uz/iota-sdk/modules/logging/history"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/fielddiff"
	"github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

const (
	defaultPlanTTL           = 30 * time.Minute
	defaultApprovalTTL       = 30 * time.Minute
	defaultMaxChanges        = 200
	defaultMaxEffectAttempts = 5
	pendingRetryAfter        = 2 * time.Second
	maxRejectionNoteRunes    = 1000
)

type Config struct {
	Store      Store
	Authorizer mcp.Authorizer
	Kinds      []Kind
	Effects    map[string]EffectHandler
	// ApprovalURL points to the trusted page that shows a plan's diff to a
	// human; the link itself is not an approval.
	ApprovalURL       func(planID string) string
	PlanTTL           time.Duration
	ApprovalTTL       time.Duration
	MaxChanges        int
	MaxEffectAttempts int
	// ToolPolicy guards the tools themselves; every change is additionally
	// checked against its Kind policy.
	ToolPolicy mcp.Policy
	// Auditor receives one entry per applied change (Tool "changes:<entity>.<op>", OperationID, Item),
	// stored with the receipt in the apply transaction and delivered after the commit. Default: the
	// auditor of the MCP engine running the call (mcp.AuditorFrom). An entry left undelivered (a lost
	// commit response, a stopped process) is delivered by the next call about the operation and, with
	// Auditor set, by DispatchEffects; it may arrive twice, identified by OperationID and Item.
	Auditor mcp.Auditor
	// PolicyEngine evaluates autonomy rules and standing grants. When nil,
	// legacy Planned.NeedsApproval behavior is preserved.
	PolicyEngine *PolicyEngine
	// Notifier wakes WaitPlan listeners when a plan transitions state. When nil,
	// an in-process PlanNotifier is created automatically.
	Notifier *PlanNotifier
	Now      func() time.Time
}

type Service struct {
	cfg          Config
	kinds        map[string]Kind
	fieldSchemas map[string]*validator.Schema
	notifier     *PlanNotifier
}

func kindKey(entity, op string) string { return entity + "." + op }

func NewService(cfg Config) (*Service, error) {
	const op serrors.Op = "changes.NewService"
	if cfg.Store == nil || cfg.Authorizer == nil {
		return nil, serrors.New(serrors.Invalid, "store and authorizer are required").WithOp(op)
	}
	if cfg.ApprovalURL == nil {
		return nil, serrors.New(serrors.Invalid, "approval URL builder is required").WithOp(op)
	}
	if cfg.PlanTTL == 0 {
		cfg.PlanTTL = defaultPlanTTL
	}
	if cfg.ApprovalTTL == 0 {
		cfg.ApprovalTTL = defaultApprovalTTL
	}
	if cfg.MaxChanges == 0 {
		cfg.MaxChanges = defaultMaxChanges
	}
	if cfg.MaxEffectAttempts == 0 {
		cfg.MaxEffectAttempts = defaultMaxEffectAttempts
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	notifier := cfg.Notifier
	if notifier == nil {
		notifier = NewPlanNotifier()
	}
	s := &Service{
		cfg:          cfg,
		kinds:        make(map[string]Kind, len(cfg.Kinds)),
		fieldSchemas: make(map[string]*validator.Schema, len(cfg.Kinds)),
		notifier:     notifier,
	}
	for _, k := range cfg.Kinds {
		key := kindKey(k.Entity(), k.Op())
		if _, dup := s.kinds[key]; dup {
			return nil, serrors.New(serrors.AlreadyExists, "change kind "+key+" is already registered").WithOp(op)
		}
		s.kinds[key] = k
		if fs := k.Fields(); fs != nil {
			compiled, err := compileKindFieldsSchema(key, fs)
			if err != nil {
				return nil, serrors.WrapContext(op, err, "compile fields schema of "+key)
			}
			s.fieldSchemas[key] = compiled
		}
	}
	return s, nil
}

// Notifier returns the in-process PlanNotifier used by this service.
func (s *Service) Notifier() *PlanNotifier { return s.notifier }

// Kinds returns the registered change kinds ordered by entity.op.
func (s *Service) Kinds() []Kind {
	keys := make([]string, 0, len(s.kinds))
	for k := range s.kinds {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := make([]Kind, 0, len(keys))
	for _, k := range keys {
		out = append(out, s.kinds[k])
	}
	return out
}

func principal(ctx context.Context) (mcp.Principal, error) {
	p, ok := mcp.PrincipalFrom(ctx)
	if !ok {
		return mcp.Principal{}, mcp.Fail(mcp.CodeForbidden, mcp.RecoveryReauthenticate, "the caller is not authenticated")
	}
	return p, nil
}

func (s *Service) kind(c Change) (Kind, bool) {
	k, ok := s.kinds[kindKey(c.Entity, c.Op)]
	return k, ok
}

func withHistoryExecution(ctx context.Context, p mcp.Principal, operationID string) context.Context {
	ch := businessevent.ChannelMCP
	if p.Channel == string(businessevent.ChannelChat) {
		ch = businessevent.ChannelChat
	}
	return history.WithExecution(ctx, history.Execution{
		Channel:     ch,
		OperationID: operationID,
		RequestID:   mcp.RequestIDFrom(ctx),
		ClientID:    p.ClientID,
	})
}

type plannedBatch struct {
	plan     Plan
	errs     []IndexedIssue
	warnings []mcp.Issue
}

func (s *Service) planBatch(ctx context.Context, p mcp.Principal, changes []Change, reason string) (plannedBatch, error) {
	const op serrors.Op = "changes.Service.planBatch"
	if len(changes) == 0 {
		return plannedBatch{}, mcp.Fail(mcp.CodeInvalidInput, mcp.RecoveryFixInput, "the plan has no changes",
			mcp.Issue{Path: "/changes", Code: "minItems", Message: "at least one change is required"})
	}
	if len(changes) > s.cfg.MaxChanges {
		return plannedBatch{}, mcp.Fail(mcp.CodeLimitExceeded, mcp.RecoveryFixInput,
			fmt.Sprintf("a plan holds at most %d changes", s.cfg.MaxChanges))
	}

	var errs []IndexedIssue
	var warnings []mcp.Issue
	items := make([]PlanItem, 0, len(changes))
	evalItems := make([]PolicyEvalItem, 0, len(changes))
	legacyApproval := false

	for i, c := range changes {
		at := fmt.Sprintf("/changes/%d", i)
		k, ok := s.kind(c)
		if !ok {
			errs = append(errs, IndexedIssue{Index: i, Path: at, Code: "unknown_kind",
				Message: "no change kind " + kindKey(c.Entity, c.Op)})
			continue
		}
		if k.Existing() && (c.ID == "" || c.ExpectedRevision == "") {
			errs = append(errs, IndexedIssue{Index: i, Path: at + "/expected_revision", Code: "required",
				Message: "changes to existing objects need id and expected_revision"})
			continue
		}
		authCtx, err := s.cfg.Authorizer.Authorize(ctx, p, k.Policy())
		if err != nil {
			return plannedBatch{}, err
		}
		var planned Planned
		var facts RiskFacts
		if fk, ok := k.(FactsKind); ok {
			planned, facts, err = fk.PlanWithFacts(authCtx, c)
		} else {
			planned, err = k.Plan(authCtx, c)
		}
		if err != nil {
			if code := serrors.CodeOf(err); code == serrors.NotFound || code == serrors.Invalid {
				f := mcp.FailureFrom(err)
				errs = append(errs, IndexedIssue{Index: i, Path: at, Code: string(f.Code), Message: f.Message})
				continue
			}
			return plannedBatch{}, serrors.Wrap(op, err)
		}
		for _, iss := range planned.Errors {
			errs = append(errs, IndexedIssue{Index: i, Path: at + iss.Path, Code: iss.Code, Message: iss.Message})
		}
		if k.Existing() && planned.Revision != c.ExpectedRevision {
			errs = append(errs, IndexedIssue{Index: i, Path: at + "/expected_revision", Code: "revision_mismatch",
				Message: "current revision is " + planned.Revision + "; re-read the object and prepare again"})
		}
		for _, w := range planned.Warnings {
			warnings = append(warnings, mcp.Issue{Path: at + w.Path, Code: w.Code, Message: w.Message})
		}
		diff := planned.Diff
		if diff == nil {
			diff = []fielddiff.Diff{}
		}
		var itemURL string
		if uk, ok := k.(URLKind); ok && c.ID != "" {
			itemURL = uk.RecordURL(c.ID)
		}
		items = append(items, PlanItem{
			Index:            i,
			Op:               c.Op,
			Entity:           c.Entity,
			ID:               c.ID,
			Ref:              c.Ref,
			ExpectedRevision: c.ExpectedRevision,
			Diff:             diff,
			URL:              itemURL,
		})
		var profile RiskProfile
		if rk, ok := k.(RiskKind); ok {
			profile = rk.RiskProfile()
		}
		evalItems = append(evalItems, PolicyEvalItem{
			Index:   i,
			Change:  c,
			Profile: profile,
			Facts:   facts,
			Planned: planned,
		})
		legacyApproval = legacyApproval || planned.NeedsApproval
	}
	if len(errs) > 0 {
		return plannedBatch{errs: errs, warnings: warnings}, nil
	}

	now := s.cfg.Now().UTC()
	var decision PolicyDecision
	if s.cfg.PolicyEngine != nil {
		rules, err := s.cfg.Store.ListPolicyRules(ctx, p.TenantID.String())
		if err != nil {
			return plannedBatch{}, serrors.Wrap(op, err)
		}
		grants, err := s.cfg.Store.ListPolicyGrants(ctx, p.TenantID.String(), true, now)
		if err != nil {
			return plannedBatch{}, serrors.Wrap(op, err)
		}
		decision = s.cfg.PolicyEngine.Evaluate(p, evalItems, rules, grants, now)
	} else {
		if legacyApproval {
			decision = PolicyDecision{
				Mode:            ModeApprove,
				RequireApproval: true,
				Reasons:         []string{"change requires approval"},
			}
		} else {
			decision = PolicyDecision{
				Mode:            ModeAuto,
				RequireApproval: false,
			}
		}
	}

	status := PlanStatusApproved
	if decision.RequireApproval {
		status = PlanStatusPendingApproval
	}

	plan := Plan{
		ID:               uuid.NewString(),
		TenantID:         p.TenantID.String(),
		Subject:          p.Subject(),
		ClientID:         p.ClientID,
		Reason:           strings.TrimSpace(reason),
		Changes:          changes,
		Items:            items,
		Warnings:         warnings,
		ApprovalRequired: decision.RequireApproval,
		Status:           status,
		ExecutionMode:    decision.Mode,
		PolicyReasons:    decision.Reasons,
		ExpiresAt:        now.Add(s.cfg.PlanTTL).Truncate(time.Second),
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	var err error
	if plan.Hash, err = hashPlan(plan); err != nil {
		return plannedBatch{}, serrors.Wrap(op, err)
	}
	return plannedBatch{plan: plan, warnings: warnings}, nil
}

// Prepare validates the changes and stores an immutable plan. Nothing in the
// business data is written; an invalid batch yields no applicable plan.
func (s *Service) Prepare(ctx context.Context, changes []Change, reason string) (Prepared, error) {
	const op serrors.Op = "changes.Service.Prepare"
	p, err := principal(ctx)
	if err != nil {
		return Prepared{}, err
	}
	batch, err := s.planBatch(ctx, p, changes, reason)
	if err != nil {
		return Prepared{}, err
	}
	if len(batch.errs) > 0 {
		return Prepared{Status: StatusInvalid, Errors: batch.errs, Warnings: batch.warnings}, nil
	}
	plan := batch.plan
	if err := s.cfg.Store.SavePlan(ctx, plan); err != nil {
		return Prepared{}, serrors.Wrap(op, err)
	}
	out := Prepared{
		Status:        StatusReady,
		PlanID:        plan.ID,
		PlanHash:      plan.Hash,
		ExpiresAt:     plan.ExpiresAt,
		Items:         plan.Items,
		Warnings:      plan.Warnings,
		Approval:      ApprovalState{Required: plan.ApprovalRequired},
		ExecutionMode: plan.ExecutionMode,
		PolicyReasons: plan.PolicyReasons,
	}
	if plan.ApprovalRequired {
		out.Approval.URL = s.cfg.ApprovalURL(plan.ID)
	}
	return out, nil
}

// ApplyDirect validates, evaluates autonomy policy, and either previews
// (dryRun), commits immediately in one transaction (auto/draft/auto_guarded),
// or persists a pending_approval plan and returns approval_required with a
// Next hint pointing to plans_wait and the approval URL.
func (s *Service) ApplyDirect(ctx context.Context, in ApplyDirectInput) (ApplyDirectResult, error) {
	const op serrors.Op = "changes.Service.ApplyDirect"
	p, err := principal(ctx)
	if err != nil {
		return ApplyDirectResult{}, err
	}
	tenant, subject := p.TenantID.String(), p.Subject()
	key := strings.TrimSpace(in.IdempotencyKey)

	// Replay idempotency key when provided on a non-dry-run call.
	if !in.DryRun && key != "" {
		existing, err := s.cfg.Store.OperationByKey(ctx, tenant, subject, key)
		switch {
		case err == nil:
			if existing.Status != OperationPending || existing.Receipt != nil {
				s.deliverAudit(ctx, existing.ID)
				vis := s.visible(ctx, p, s.withRetry(existing))
				return directResultFromOperation(vis, ExecutionMode(""), nil), nil
			}
			plan, perr := s.cfg.Store.Plan(ctx, tenant, existing.PlanID)
			if perr != nil {
				return ApplyDirectResult{}, serrors.Wrap(op, perr)
			}
			opRes, err := s.execute(ctx, p, plan, existing)
			if err != nil {
				return ApplyDirectResult{}, err
			}
			if opRes.Status == OperationFailed && opRes.Error != nil {
				return ApplyDirectResult{}, opRes.Error
			}
			return directResultFromOperation(opRes, plan.ExecutionMode, plan.Warnings), nil
		case serrors.CodeOf(err) != serrors.NotFound:
			return ApplyDirectResult{}, serrors.Wrap(op, err)
		}
	}

	batch, err := s.planBatch(ctx, p, in.Changes, in.Reason)
	if err != nil {
		return ApplyDirectResult{}, err
	}
	if len(batch.errs) > 0 {
		return ApplyDirectResult{
			Status:   StatusInvalid,
			Errors:   batch.errs,
			Warnings: batch.warnings,
		}, nil
	}
	plan := batch.plan
	plan.IdempotencyKey = key

	if in.DryRun {
		if err := s.cfg.Store.SavePlan(ctx, plan); err != nil {
			return ApplyDirectResult{}, serrors.Wrap(op, err)
		}
		res := ApplyDirectResult{
			Status:        DirectStatusPreview,
			ExecutionMode: plan.ExecutionMode,
			PlanID:        plan.ID,
			PlanHash:      plan.Hash,
			PolicyReasons: plan.PolicyReasons,
			ExpiresAt:     plan.ExpiresAt.UTC().Format(time.RFC3339),
			Items:         plan.Items,
			Warnings:      plan.Warnings,
		}
		if plan.ApprovalRequired {
			res.ApprovalURL = s.cfg.ApprovalURL(plan.ID)
		}
		return res, nil
	}

	if plan.ApprovalRequired {
		plan.Status = PlanStatusPendingApproval
		if err := s.cfg.Store.SavePlan(ctx, plan); err != nil {
			return ApplyDirectResult{}, serrors.Wrap(op, err)
		}
		approvalURL := s.cfg.ApprovalURL(plan.ID)
		return ApplyDirectResult{
			Status:        DirectStatusApprovalRequired,
			ExecutionMode: plan.ExecutionMode,
			PlanID:        plan.ID,
			PlanHash:      plan.Hash,
			ApprovalURL:   approvalURL,
			PolicyReasons: plan.PolicyReasons,
			ExpiresAt:     plan.ExpiresAt.UTC().Format(time.RFC3339),
			Items:         plan.Items,
			Warnings:      plan.Warnings,
			Next: fmt.Sprintf("Ask the user to review and approve at %s, then call plans_wait with plan_id=%q to wait for the decision.",
				approvalURL, plan.ID),
		}, nil
	}

	if key == "" {
		key = uuid.NewString()
		plan.IdempotencyKey = key
	}
	plan.Status = PlanStatusApplying
	if err := s.cfg.Store.SavePlan(ctx, plan); err != nil {
		return ApplyDirectResult{}, serrors.Wrap(op, err)
	}
	claimed, err := s.cfg.Store.ClaimOperation(ctx, Operation{
		ID:             uuid.NewString(),
		TenantID:       tenant,
		Subject:        subject,
		ClientID:       p.ClientID,
		Reason:         plan.Reason,
		IdempotencyKey: key,
		PlanID:         plan.ID,
		PlanHash:       plan.Hash,
	})
	if err != nil {
		return ApplyDirectResult{}, serrors.Wrap(op, err)
	}
	if claimed.PlanID != plan.ID || claimed.PlanHash != plan.Hash {
		return ApplyDirectResult{}, keyReused(claimed.ID)
	}
	opRes, err := s.execute(ctx, p, plan, claimed)
	if err != nil {
		return ApplyDirectResult{}, err
	}
	if opRes.Status == OperationFailed && opRes.Error != nil {
		return ApplyDirectResult{}, opRes.Error
	}
	return directResultFromOperation(opRes, plan.ExecutionMode, plan.Warnings), nil
}

func directResultFromOperation(op Operation, mode ExecutionMode, warnings []mcp.Issue) ApplyDirectResult {
	status := DirectStatusApplied
	if op.Status == OperationPending && op.Receipt == nil {
		status = OperationPending
	}
	undoable := op.Undoable || (op.Receipt != nil && op.Receipt.Undoable)
	return ApplyDirectResult{
		Status:          status,
		ExecutionMode:   mode,
		OperationID:     op.ID,
		ExternalEffects: op.ExternalEffects,
		Receipt:         op.Receipt,
		Undoable:        undoable,
		PlanID:          op.PlanID,
		PlanHash:        op.PlanHash,
		Warnings:        warnings,
		RetryAfterMS:    op.RetryAfterMS,
	}
}

// hashPlan binds the whole effect, the base revisions, the subject and the
// expiry, so any difference produces another hash.
func hashPlan(p Plan) (string, error) {
	raw, err := json.Marshal(struct {
		TenantID  string     `json:"tenant_id"`
		Subject   string     `json:"subject"`
		ClientID  string     `json:"client_id"`
		Changes   []Change   `json:"changes"`
		Items     []PlanItem `json:"items"`
		ExpiresAt string     `json:"expires_at"`
	}{p.TenantID, p.Subject, p.ClientID, p.Changes, p.Items, p.ExpiresAt.UTC().Format(time.RFC3339)})
	if err != nil {
		return "", err
	}
	canonical, err := canonicalJSON(raw)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}

func canonicalJSON(raw []byte) ([]byte, error) {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return json.Marshal(v)
}

type ApplyInput struct {
	PlanID         string `json:"plan_id"`
	PlanHash       string `json:"plan_hash"`
	IdempotencyKey string `json:"idempotency_key"`
	ApprovalRef    string `json:"approval_ref,omitempty"`
}

// Apply executes a prepared plan at most once per idempotency key. A pending
// result means the outcome is not settled yet and must be checked again with
// the same key, never re-prepared blindly.
func (s *Service) Apply(ctx context.Context, in ApplyInput) (Operation, error) {
	const op serrors.Op = "changes.Service.Apply"
	p, err := principal(ctx)
	if err != nil {
		return Operation{}, err
	}
	tenant, subject := p.TenantID.String(), p.Subject()
	key := strings.TrimSpace(in.IdempotencyKey)
	if key == "" {
		return Operation{}, mcp.Fail(mcp.CodeInvalidInput, mcp.RecoveryFixInput, "idempotency_key is required")
	}

	existing, err := s.cfg.Store.OperationByKey(ctx, tenant, subject, key)
	switch {
	case err == nil:
		if existing.PlanID != in.PlanID || existing.PlanHash != in.PlanHash {
			return Operation{}, keyReused(existing.ID)
		}
		if existing.Status != OperationPending || existing.Receipt != nil {
			s.deliverAudit(ctx, existing.ID)
			return s.visible(ctx, p, s.withRetry(existing)), nil
		}
	case serrors.CodeOf(err) != serrors.NotFound:
		return Operation{}, serrors.Wrap(op, err)
	}

	plan, err := s.cfg.Store.Plan(ctx, tenant, in.PlanID)
	if serrors.CodeOf(err) == serrors.NotFound || (err == nil && plan.Subject != subject) {
		return Operation{}, mcp.Fail(mcp.CodeNotFound, mcp.RecoveryReadThenPrepare, "unknown plan "+in.PlanID)
	}
	if err != nil {
		return Operation{}, serrors.Wrap(op, err)
	}
	if plan.Status == PlanStatusRejected {
		return Operation{}, mcp.Fail(mcp.CodePlanRejected, mcp.RecoveryReadThenPrepare, rejectionMessage(plan))
	}
	if plan.Hash != in.PlanHash {
		return Operation{}, mcp.Fail(mcp.CodeConflict, mcp.RecoveryReadThenPrepare,
			"plan_hash does not match the prepared plan")
	}
	if existing.ID == "" {
		if !s.cfg.Now().Before(plan.ExpiresAt) {
			return Operation{}, mcp.Fail(mcp.CodePlanExpired, mcp.RecoveryReadThenPrepare,
				"the plan expired; read the data again and prepare a new plan")
		}
		if plan.ApprovalRequired {
			if err := s.checkApproval(ctx, plan, subject, in.ApprovalRef); err != nil {
				return Operation{}, err
			}
		}
		existing, err = s.cfg.Store.ClaimOperation(ctx, Operation{
			ID:             uuid.NewString(),
			TenantID:       tenant,
			Subject:        subject,
			ClientID:       p.ClientID,
			Reason:         plan.Reason,
			IdempotencyKey: key,
			PlanID:         plan.ID,
			PlanHash:       plan.Hash,
		})
		if err != nil {
			return Operation{}, serrors.Wrap(op, err)
		}
		if existing.PlanID != plan.ID || existing.PlanHash != plan.Hash {
			return Operation{}, keyReused(existing.ID)
		}
	}
	return s.execute(ctx, p, plan, existing)
}

func rejectionMessage(plan Plan) string {
	if note := strings.TrimSpace(plan.RejectionNote); note != "" {
		return "the plan was rejected: " + note
	}
	return "the plan was rejected by a reviewer"
}

func keyReused(operationID string) *mcp.Failure {
	return mcp.Fail(mcp.CodeConflict, mcp.RecoveryFixInput,
		"the idempotency key was already used for another plan").WithOperation(operationID)
}

func (s *Service) checkApproval(ctx context.Context, plan Plan, subject, ref string) error {
	now := s.cfg.Now()
	var a Approval
	var err error
	if ref != "" {
		sum := sha256.Sum256([]byte(ref))
		a, err = s.cfg.Store.Approval(ctx, plan.TenantID, hex.EncodeToString(sum[:]))
	} else {
		a, err = s.cfg.Store.PlanApproval(ctx, plan.TenantID, plan.ID, plan.Hash, subject, now)
	}
	if err != nil && serrors.CodeOf(err) != serrors.NotFound {
		return err
	}
	if err != nil || a.PlanID != plan.ID || a.PlanHash != plan.Hash || a.Subject != subject || !now.Before(a.ExpiresAt) {
		return mcp.Fail(mcp.CodeApprovalRequired, mcp.RecoveryOpenApproval,
			"a person must review and approve this plan at "+s.cfg.ApprovalURL(plan.ID))
	}
	return nil
}

var errTransient = errors.New("transient apply failure")

func (s *Service) execute(ctx context.Context, p mcp.Principal, plan Plan, operation Operation) (Operation, error) {
	const op serrors.Op = "changes.Service.execute"
	var settled *Operation
	committed := false
	err := s.cfg.Store.InTx(ctx, func(txCtx context.Context) error {
		locked, err := s.cfg.Store.LockOperation(txCtx, operation.ID)
		if err != nil {
			return err
		}
		if locked.Status != OperationPending || locked.Receipt != nil {
			settled = &locked
			return nil
		}
		receipt := Receipt{OperationID: operation.ID, PlanID: plan.ID, PlanHash: plan.Hash, Items: []ReceiptItem{}}
		var effects []Effect
		undoRecords := make([]undoItemRecord, 0, len(plan.Changes))
		allUndoable := len(plan.Changes) > 0

		for i, c := range plan.Changes {
			applied, undoRaw, err := s.applyOne(txCtx, p, operation.ID, i, c)
			if err != nil {
				return err
			}
			var itemURL string
			if k, ok := s.kind(c); ok {
				if uk, ok := k.(URLKind); ok && applied.ID != "" {
					itemURL = uk.RecordURL(applied.ID)
				}
			}
			receipt.Items = append(receipt.Items, ReceiptItem{
				Index:    i,
				Entity:   c.Entity,
				ID:       applied.ID,
				Revision: applied.Revision,
				Ref:      c.Ref,
				Result:   applied.Result,
				URL:      itemURL,
			})
			effects = append(effects, applied.Effects...)
			trimmedUndo := bytes.TrimSpace(undoRaw)
			if len(trimmedUndo) > 0 && !bytes.Equal(trimmedUndo, []byte("null")) {
				undoRecords = append(undoRecords, undoItemRecord{
					Index:   i,
					Entity:  c.Entity,
					Op:      c.Op,
					ID:      applied.ID,
					Payload: append(json.RawMessage(nil), trimmedUndo...),
				})
			} else {
				allUndoable = false
			}
		}

		now := s.cfg.Now().UTC()
		receipt.CommittedAt = now.Format(time.RFC3339)
		receipt.Undoable = allUndoable

		if err := s.cfg.Store.CompleteOperation(txCtx, operation.ID, receipt, effects); err != nil {
			return errors.Join(errTransient, err)
		}
		var undoPayload json.RawMessage
		if allUndoable {
			rawUndo, err := json.Marshal(undoRecords)
			if err != nil {
				return errors.Join(errTransient, err)
			}
			undoPayload = rawUndo
			if err := s.cfg.Store.SaveOperationUndo(txCtx, operation.ID, undoPayload, true); err != nil {
				return errors.Join(errTransient, err)
			}
		}

		// Transition plan to applied in the same transaction.
		updatedPlan := plan
		updatedPlan.Status = PlanStatusApplied
		updatedPlan.AppliedOperationID = operation.ID
		updatedPlan.UpdatedAt = now
		if err := s.cfg.Store.UpdatePlan(txCtx, updatedPlan); err != nil {
			return errors.Join(errTransient, err)
		}

		// The audit names who applied the plan: the principal and the client of this call (a plan prepared
		// by one client of a user may be applied by another).
		audit := make([]AuditRecord, 0, len(plan.Changes))
		for i, c := range plan.Changes {
			audit = append(audit, AuditRecord{
				OperationID: operation.ID,
				Item:        i,
				TenantID:    p.TenantID.String(),
				Subject:     p.Subject(),
				ClientID:    p.ClientID,
				RequestID:   mcp.RequestIDFrom(ctx),
				Tool:        "changes:" + kindKey(c.Entity, c.Op),
			})
		}
		if err := s.cfg.Store.SaveAudit(txCtx, audit); err != nil {
			return errors.Join(errTransient, err)
		}

		done := operation
		done.Receipt = &receipt
		done.Undoable = allUndoable
		done.UndoPayload = undoPayload
		done.Status, done.ExternalEffects = OperationSucceeded, EffectsNone
		if len(effects) > 0 {
			done.Status, done.ExternalEffects = OperationPending, EffectsPending
		}
		settled = &done
		committed = true
		return nil
	})
	if err == nil {
		if committed {
			s.notifier.Notify(plan.ID)
		}
		// The audit of the changes committed with the receipt; it is delivered now, or again later.
		s.deliverAudit(ctx, operation.ID)
		if committed {
			return s.withRetry(*settled), nil
		}
		return s.visible(ctx, p, s.withRetry(*settled)), nil
	}
	var f *mcp.Failure
	if errors.As(err, &f) && !errors.Is(err, errTransient) && !errors.Is(err, ErrOperationLocked) && isDefinite(f.Code) {
		f = f.WithOperation(operation.ID)
		if ferr := s.cfg.Store.FailOperation(ctx, operation.ID, nil, EffectsNone, f); ferr != nil {
			return Operation{}, serrors.Wrap(op, ferr)
		}
		failedPlan := plan
		failedPlan.Status = PlanStatusFailed
		failedPlan.AppliedOperationID = operation.ID
		failedPlan.UpdatedAt = s.cfg.Now().UTC()
		_ = s.cfg.Store.UpdatePlan(ctx, failedPlan)
		s.notifier.Notify(plan.ID)

		operation.Status, operation.ExternalEffects, operation.Error = OperationFailed, EffectsNone, f
		return operation, nil
	}
	if operation.Receipt != nil {
		// Another apply of the key committed: its receipt, as this caller may see it now.
		return s.visible(ctx, p, s.withRetry(operation)), nil
	}
	// The transaction either rolled back on a transient error or its commit
	// outcome is unknown; the operation stays pending and the same key resumes it.
	operation.Status, operation.ExternalEffects = OperationPending, EffectsNone
	return s.withRetry(operation), nil
}

func isDefinite(code mcp.Code) bool {
	switch code {
	case mcp.CodeInvalidInput, mcp.CodeNotFound, mcp.CodeForbidden, mcp.CodeConflict:
		return true
	case mcp.CodeApprovalRequired, mcp.CodePlanExpired, mcp.CodePlanRejected, mcp.CodeUndoConflict,
		mcp.CodeLimitExceeded, mcp.CodeBusy, mcp.CodeDependencyUnavailable:
		return false
	default:
		return false
	}
}

// applyOne re-authorizes against current account state and re-checks the
// planned revision inside the transaction: no last-write-wins.
func (s *Service) applyOne(ctx context.Context, p mcp.Principal, operationID string, i int, c Change) (Applied, json.RawMessage, error) {
	at := fmt.Sprintf("/changes/%d", i)
	k, ok := s.kind(c)
	if !ok {
		return Applied{}, nil, mcp.Fail(mcp.CodeConflict, mcp.RecoveryReadThenPrepare,
			"change kind "+kindKey(c.Entity, c.Op)+" is no longer available")
	}
	authCtx, err := s.cfg.Authorizer.Authorize(ctx, p, k.Policy())
	if err != nil {
		return Applied{}, nil, mcp.FailureFrom(err)
	}
	if k.Existing() {
		current, err := k.Revision(authCtx, c.ID)
		if err != nil {
			return Applied{}, nil, mcp.FailureFrom(err)
		}
		if current != c.ExpectedRevision {
			return Applied{}, nil, mcp.Fail(mcp.CodeConflict, mcp.RecoveryReadThenPrepare,
				"the object changed after the plan was prepared; re-read it and prepare again",
				mcp.Issue{Path: at + "/expected_revision", Code: "revision_mismatch", Message: "current revision is " + current})
		}
	}
	execCtx := withHistoryExecution(authCtx, p, operationID)
	if uk, ok := k.(UndoableKind); ok {
		applied, undoPayload, err := uk.ApplyWithUndo(execCtx, c)
		if err != nil {
			return Applied{}, nil, mcp.FailureFrom(err)
		}
		return applied, undoPayload, nil
	}
	applied, err := k.Apply(execCtx, c)
	if err != nil {
		return Applied{}, nil, mcp.FailureFrom(err)
	}
	return applied, nil, nil
}

func (s *Service) withRetry(o Operation) Operation {
	if o.Status == OperationPending {
		o.RetryAfterMS = pendingRetryAfter.Milliseconds()
	}
	return o
}

// OperationGet looks an operation up by exactly one selector. Not finding one
// does not prove that nothing was written.
func (s *Service) OperationGet(ctx context.Context, operationID, idempotencyKey string) (Operation, error) {
	const op serrors.Op = "changes.Service.OperationGet"
	p, err := principal(ctx)
	if err != nil {
		return Operation{}, err
	}
	if (operationID == "") == (idempotencyKey == "") {
		return Operation{}, mcp.Fail(mcp.CodeInvalidInput, mcp.RecoveryFixInput,
			"pass exactly one of operation_id and idempotency_key")
	}
	var o Operation
	if operationID != "" {
		o, err = s.cfg.Store.Operation(ctx, p.TenantID.String(), p.Subject(), operationID)
	} else {
		o, err = s.cfg.Store.OperationByKey(ctx, p.TenantID.String(), p.Subject(), idempotencyKey)
	}
	if serrors.CodeOf(err) == serrors.NotFound {
		return Operation{}, mcp.Fail(mcp.CodeNotFound, mcp.RecoveryCheckOperation,
			"no operation is recorded for this selector; this alone does not prove that nothing was written")
	}
	if err != nil {
		return Operation{}, serrors.Wrap(op, err)
	}
	s.deliverAudit(ctx, o.ID)
	return s.visible(ctx, p, s.withRetry(o)), nil
}

// ReviewPlan returns a stored plan for the trusted approval page.
func (s *Service) ReviewPlan(ctx context.Context, planID string) (Plan, error) {
	p, err := principal(ctx)
	if err != nil {
		return Plan{}, err
	}
	return s.cfg.Store.Plan(ctx, p.TenantID.String(), planID)
}

type Grant struct {
	Ref       string
	ExpiresAt time.Time
}

// Approve is called by the trusted UI after the person saw the plan's diff;
// it must never be reachable from a model-facing tool. The approver must be
// allowed to perform every change of the plan.
func (s *Service) Approve(ctx context.Context, planID, planHash string) (Grant, error) {
	const op serrors.Op = "changes.Service.Approve"
	p, err := principal(ctx)
	if err != nil {
		return Grant{}, err
	}
	plan, err := s.cfg.Store.Plan(ctx, p.TenantID.String(), planID)
	if err != nil {
		return Grant{}, serrors.Wrap(op, err)
	}
	if plan.Status == PlanStatusRejected {
		return Grant{}, mcp.Fail(mcp.CodePlanRejected, mcp.RecoveryReadThenPrepare, rejectionMessage(plan))
	}
	if plan.Hash != planHash {
		return Grant{}, mcp.Fail(mcp.CodeConflict, mcp.RecoveryReadThenPrepare, "the plan was replaced")
	}
	now := s.cfg.Now()
	if !now.Before(plan.ExpiresAt) {
		return Grant{}, mcp.Fail(mcp.CodePlanExpired, mcp.RecoveryReadThenPrepare, "the plan expired")
	}
	for _, c := range plan.Changes {
		k, ok := s.kind(c)
		if !ok {
			return Grant{}, mcp.Fail(mcp.CodeConflict, mcp.RecoveryReadThenPrepare, "the plan uses an unavailable change kind")
		}
		if _, err := s.cfg.Authorizer.Authorize(ctx, p, k.Policy()); err != nil {
			return Grant{}, err
		}
	}
	grant, err := s.issueApprovalGrant(ctx, p, plan, now)
	if err != nil {
		return Grant{}, serrors.Wrap(op, err)
	}
	return grant, nil
}

func (s *Service) issueApprovalGrant(ctx context.Context, approver mcp.Principal, plan Plan, now time.Time) (Grant, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return Grant{}, err
	}
	ref := base64.RawURLEncoding.EncodeToString(buf)
	sum := sha256.Sum256([]byte(ref))
	expires := now.Add(s.cfg.ApprovalTTL)
	if plan.ExpiresAt.Before(expires) {
		expires = plan.ExpiresAt
	}
	if err := s.cfg.Store.SaveApproval(ctx, Approval{
		RefHash:    hex.EncodeToString(sum[:]),
		TenantID:   plan.TenantID,
		PlanID:     plan.ID,
		PlanHash:   plan.Hash,
		Subject:    plan.Subject,
		ApprovedBy: approver.Subject(),
		ExpiresAt:  expires,
	}); err != nil {
		return Grant{}, err
	}
	return Grant{Ref: ref, ExpiresAt: expires}, nil
}

// ApproveAndApply approves a pending plan (optionally excluding selected items
// and/or creating a standing PolicyGrant) and immediately applies it in a
// single transaction, waking any WaitPlan listeners.
func (s *Service) ApproveAndApply(ctx context.Context, planID, planHash string, opts ApproveOptions) (Operation, error) {
	const op serrors.Op = "changes.Service.ApproveAndApply"
	p, err := principal(ctx)
	if err != nil {
		return Operation{}, err
	}
	plan, err := s.cfg.Store.Plan(ctx, p.TenantID.String(), planID)
	if serrors.CodeOf(err) == serrors.NotFound {
		return Operation{}, mcp.Fail(mcp.CodeNotFound, mcp.RecoveryReadThenPrepare, "unknown plan "+planID)
	}
	if err != nil {
		return Operation{}, serrors.Wrap(op, err)
	}
	if plan.Status == PlanStatusRejected {
		return Operation{}, mcp.Fail(mcp.CodePlanRejected, mcp.RecoveryReadThenPrepare, rejectionMessage(plan))
	}
	if plan.Status == PlanStatusApplied && plan.AppliedOperationID != "" {
		existing, err := s.cfg.Store.OperationByID(ctx, plan.TenantID, plan.AppliedOperationID)
		if err != nil {
			return Operation{}, serrors.Wrap(op, err)
		}
		return s.withRetry(existing), nil
	}
	if plan.Status == PlanStatusApplying {
		return Operation{}, mcp.Fail(mcp.CodeBusy, mcp.RecoveryRetryLater, "the plan is already being applied")
	}
	if plan.Hash != planHash {
		return Operation{}, mcp.Fail(mcp.CodeConflict, mcp.RecoveryReadThenPrepare, "the plan was replaced")
	}
	now := s.cfg.Now().UTC()
	if !now.Before(plan.ExpiresAt) {
		plan.Status = PlanStatusExpired
		plan.UpdatedAt = now
		_ = s.cfg.Store.UpdatePlan(ctx, plan)
		s.notifier.Notify(plan.ID)
		return Operation{}, mcp.Fail(mcp.CodePlanExpired, mcp.RecoveryReadThenPrepare, "the plan expired")
	}

	if len(opts.ExcludedIndices) > 0 {
		excludedSet := make(map[int]bool, len(opts.ExcludedIndices))
		var excluded []int
		for _, idx := range opts.ExcludedIndices {
			if idx < 0 || idx >= len(plan.Changes) {
				return Operation{}, mcp.Fail(mcp.CodeInvalidInput, mcp.RecoveryFixInput,
					fmt.Sprintf("excluded index %d is out of range [0, %d)", idx, len(plan.Changes)))
			}
			if !excludedSet[idx] {
				excludedSet[idx] = true
				excluded = append(excluded, idx)
			}
		}
		slices.Sort(excluded)
		keptChanges := make([]Change, 0, len(plan.Changes)-len(excluded))
		keptItems := make([]PlanItem, 0, len(plan.Items)-len(excluded))
		for i, c := range plan.Changes {
			if excludedSet[i] {
				continue
			}
			keptChanges = append(keptChanges, c)
			if i < len(plan.Items) {
				it := plan.Items[i]
				it.Index = len(keptItems)
				keptItems = append(keptItems, it)
			}
		}
		if len(keptChanges) == 0 {
			return Operation{}, mcp.Fail(mcp.CodeInvalidInput, mcp.RecoveryFixInput,
				"cannot exclude all items from a plan; reject the plan instead")
		}
		plan.Changes = keptChanges
		plan.Items = keptItems
		plan.ExcludedIndices = excluded
		if plan.Hash, err = hashPlan(plan); err != nil {
			return Operation{}, serrors.Wrap(op, err)
		}
	}

	// Authorize approver on every non-excluded item before persisting anything.
	for _, c := range plan.Changes {
		k, ok := s.kind(c)
		if !ok {
			return Operation{}, mcp.Fail(mcp.CodeConflict, mcp.RecoveryReadThenPrepare, "the plan uses an unavailable change kind")
		}
		if _, err := s.cfg.Authorizer.Authorize(ctx, p, k.Policy()); err != nil {
			return Operation{}, err
		}
	}

	if _, err := s.issueApprovalGrant(ctx, p, plan, now); err != nil {
		return Operation{}, serrors.Wrap(op, err)
	}

	if opts.RememberGrant != nil {
		g := PolicyGrant{
			ID:             uuid.NewString(),
			TenantID:       plan.TenantID,
			Subject:        plan.Subject,
			ClientID:       opts.RememberGrant.ClientID,
			Entity:         strings.TrimSpace(opts.RememberGrant.Entity),
			Op:             strings.TrimSpace(opts.RememberGrant.Op),
			MaxAmountMinor: opts.RememberGrant.MaxAmountMinor,
			Currency:       strings.ToUpper(strings.TrimSpace(opts.RememberGrant.Currency)),
			MaxBatch:       opts.RememberGrant.MaxBatch,
			CreatedBy:      p.Subject(),
			CreatedAt:      now,
		}
		if g.Entity == "" && len(plan.Changes) > 0 {
			g.Entity = plan.Changes[0].Entity
		}
		if g.Op == "" && len(plan.Changes) > 0 {
			g.Op = plan.Changes[0].Op
		}
		if g.MaxBatch <= 0 {
			g.MaxBatch = DefaultAutoGuardedMaxBatch
		}
		if opts.RememberGrant.ExpiresAt != nil {
			exp := opts.RememberGrant.ExpiresAt.UTC()
			g.ExpiresAt = &exp
		} else if opts.RememberGrant.TTL > 0 {
			exp := now.Add(opts.RememberGrant.TTL)
			g.ExpiresAt = &exp
		}
		if err := s.cfg.Store.CreatePolicyGrant(ctx, g); err != nil {
			return Operation{}, serrors.Wrap(op, err)
		}
	}

	plan.Status = PlanStatusApplying
	plan.UpdatedAt = now
	if err := s.cfg.Store.UpdatePlan(ctx, plan); err != nil {
		return Operation{}, serrors.Wrap(op, err)
	}

	key := strings.TrimSpace(plan.IdempotencyKey)
	if key == "" {
		key = "approve:" + plan.ID
	}
	claimed, err := s.cfg.Store.ClaimOperation(ctx, Operation{
		ID:             uuid.NewString(),
		TenantID:       plan.TenantID,
		Subject:        plan.Subject,
		ClientID:       p.ClientID,
		Reason:         plan.Reason,
		IdempotencyKey: key,
		PlanID:         plan.ID,
		PlanHash:       plan.Hash,
	})
	if err != nil {
		return Operation{}, serrors.Wrap(op, err)
	}
	return s.execute(ctx, p, plan, claimed)
}

// Reject marks a plan as rejected with an optional note (max 1000 runes) and
// immediately wakes any WaitPlan listeners.
func (s *Service) Reject(ctx context.Context, planID, note string) (Plan, error) {
	const op serrors.Op = "changes.Service.Reject"
	p, err := principal(ctx)
	if err != nil {
		return Plan{}, err
	}
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > maxRejectionNoteRunes {
		return Plan{}, mcp.Fail(mcp.CodeInvalidInput, mcp.RecoveryFixInput,
			fmt.Sprintf("rejection_note must be at most %d characters", maxRejectionNoteRunes))
	}
	plan, err := s.cfg.Store.Plan(ctx, p.TenantID.String(), planID)
	if serrors.CodeOf(err) == serrors.NotFound {
		return Plan{}, mcp.Fail(mcp.CodeNotFound, mcp.RecoveryFixInput, "unknown plan "+planID)
	}
	if err != nil {
		return Plan{}, serrors.Wrap(op, err)
	}
	if plan.Status == PlanStatusApplied {
		return Plan{}, mcp.Fail(mcp.CodeConflict, mcp.RecoveryNone, "cannot reject a plan that has already been applied")
	}
	if plan.Status == PlanStatusApplying {
		return Plan{}, mcp.Fail(mcp.CodeBusy, mcp.RecoveryRetryLater, "cannot reject a plan while it is being applied")
	}
	if plan.Status == PlanStatusRejected {
		return plan, nil
	}
	now := s.cfg.Now().UTC()
	plan.Status = PlanStatusRejected
	plan.RejectedBy = p.Subject()
	plan.RejectedAt = &now
	plan.RejectionNote = note
	plan.UpdatedAt = now
	if err := s.cfg.Store.UpdatePlan(ctx, plan); err != nil {
		return Plan{}, serrors.Wrap(op, err)
	}
	s.notifier.Notify(plan.ID)
	return plan, nil
}

// ListPlans lists plans for a tenant using filter criteria.
func (s *Service) ListPlans(ctx context.Context, tenantID string, filter PlanFilter) ([]Plan, error) {
	const op serrors.Op = "changes.Service.ListPlans"
	tid, err := resolveTenantID(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	plans, err := s.cfg.Store.ListPlans(ctx, tid, filter)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return plans, nil
}

// ListOperations lists operations for a tenant using filter criteria.
func (s *Service) ListOperations(ctx context.Context, tenantID string, filter OperationFilter) ([]Operation, error) {
	const op serrors.Op = "changes.Service.ListOperations"
	tid, err := resolveTenantID(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	ops, err := s.cfg.Store.ListOperations(ctx, tid, filter)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return ops, nil
}

// GetOperation loads a single operation by ID for a tenant.
func (s *Service) GetOperation(ctx context.Context, tenantID, operationID string) (Operation, error) {
	const op serrors.Op = "changes.Service.GetOperation"
	tid, err := resolveTenantID(ctx, tenantID)
	if err != nil {
		return Operation{}, err
	}
	o, err := s.cfg.Store.OperationByID(ctx, tid, operationID)
	if err != nil {
		return Operation{}, serrors.Wrap(op, err)
	}
	return o, nil
}

// ListPolicyRules lists all CEL policy rules for a tenant.
func (s *Service) ListPolicyRules(ctx context.Context, tenantID string) ([]PolicyRule, error) {
	const op serrors.Op = "changes.Service.ListPolicyRules"
	tid, err := resolveTenantID(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	rules, err := s.cfg.Store.ListPolicyRules(ctx, tid)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return rules, nil
}

// UpsertPolicyRule validates and persists a tenant policy rule.
func (s *Service) UpsertPolicyRule(ctx context.Context, rule PolicyRule) (PolicyRule, error) {
	const op serrors.Op = "changes.Service.UpsertPolicyRule"
	tid, err := resolveTenantID(ctx, rule.TenantID)
	if err != nil {
		return PolicyRule{}, err
	}
	rule.TenantID = tid
	if !rule.Mode.Valid() {
		return PolicyRule{}, mcp.Fail(mcp.CodeInvalidInput, mcp.RecoveryFixInput,
			"mode must be one of auto, auto_guarded, draft, approve")
	}
	if strings.TrimSpace(rule.ScopeType) == "" {
		rule.ScopeType = "tenant"
	}
	if strings.TrimSpace(rule.Entity) == "" {
		rule.Entity = "*"
	}
	if strings.TrimSpace(rule.Op) == "" {
		rule.Op = "*"
	}
	if strings.TrimSpace(rule.Expression) != "" {
		engine := s.cfg.PolicyEngine
		if engine == nil {
			engine, err = NewPolicyEngine()
			if err != nil {
				return PolicyRule{}, serrors.Wrap(op, err)
			}
		}
		if err := engine.ValidateExpression(rule.Expression); err != nil {
			return PolicyRule{}, mcp.Fail(mcp.CodeInvalidInput, mcp.RecoveryFixInput, err.Error())
		}
	}
	now := s.cfg.Now().UTC()
	if rule.ID == "" {
		rule.ID = uuid.NewString()
		rule.CreatedAt = now
	}
	if rule.CreatedBy == "" {
		if p, ok := mcp.PrincipalFrom(ctx); ok {
			rule.CreatedBy = p.Subject()
		}
	}
	rule.UpdatedAt = now
	if err := s.cfg.Store.UpsertPolicyRule(ctx, rule); err != nil {
		return PolicyRule{}, serrors.Wrap(op, err)
	}
	return rule, nil
}

// DeletePolicyRule removes a tenant policy rule.
func (s *Service) DeletePolicyRule(ctx context.Context, tenantID, ruleID string) error {
	const op serrors.Op = "changes.Service.DeletePolicyRule"
	tid, err := resolveTenantID(ctx, tenantID)
	if err != nil {
		return err
	}
	if err := s.cfg.Store.DeletePolicyRule(ctx, tid, ruleID); err != nil {
		return serrors.Wrap(op, err)
	}
	return nil
}

// ListPolicyGrants lists standing grants for a tenant.
func (s *Service) ListPolicyGrants(ctx context.Context, tenantID string, activeOnly bool) ([]PolicyGrant, error) {
	const op serrors.Op = "changes.Service.ListPolicyGrants"
	tid, err := resolveTenantID(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	grants, err := s.cfg.Store.ListPolicyGrants(ctx, tid, activeOnly, s.cfg.Now().UTC())
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return grants, nil
}

// CreatePolicyGrant persists a new standing policy grant.
func (s *Service) CreatePolicyGrant(ctx context.Context, grant PolicyGrant) (PolicyGrant, error) {
	const op serrors.Op = "changes.Service.CreatePolicyGrant"
	tid, err := resolveTenantID(ctx, grant.TenantID)
	if err != nil {
		return PolicyGrant{}, err
	}
	grant.TenantID = tid
	grant.Entity = strings.TrimSpace(grant.Entity)
	grant.Op = strings.TrimSpace(grant.Op)
	if grant.Entity == "" || grant.Op == "" {
		return PolicyGrant{}, mcp.Fail(mcp.CodeInvalidInput, mcp.RecoveryFixInput, "entity and op are required")
	}
	if grant.ID == "" {
		grant.ID = uuid.NewString()
	}
	if grant.MaxBatch <= 0 {
		grant.MaxBatch = DefaultAutoGuardedMaxBatch
	}
	grant.Currency = strings.ToUpper(strings.TrimSpace(grant.Currency))
	if grant.CreatedBy == "" {
		if p, ok := mcp.PrincipalFrom(ctx); ok {
			grant.CreatedBy = p.Subject()
		}
	}
	if grant.Subject == "" {
		if p, ok := mcp.PrincipalFrom(ctx); ok {
			grant.Subject = p.Subject()
		}
	}
	grant.CreatedAt = s.cfg.Now().UTC()
	if err := s.cfg.Store.CreatePolicyGrant(ctx, grant); err != nil {
		return PolicyGrant{}, serrors.Wrap(op, err)
	}
	return grant, nil
}

// RevokePolicyGrant revokes a standing policy grant.
func (s *Service) RevokePolicyGrant(ctx context.Context, tenantID, grantID string) error {
	const op serrors.Op = "changes.Service.RevokePolicyGrant"
	tid, err := resolveTenantID(ctx, tenantID)
	if err != nil {
		return err
	}
	if err := s.cfg.Store.RevokePolicyGrant(ctx, tid, grantID, s.cfg.Now().UTC()); err != nil {
		return serrors.Wrap(op, err)
	}
	return nil
}

func resolveTenantID(ctx context.Context, tenantID string) (string, error) {
	if tid := strings.TrimSpace(tenantID); tid != "" {
		return tid, nil
	}
	if p, ok := mcp.PrincipalFrom(ctx); ok {
		return p.TenantID.String(), nil
	}
	if tid, err := composables.UseTenantID(ctx); err == nil && tid != uuid.Nil {
		return tid.String(), nil
	}
	return "", mcp.Fail(mcp.CodeForbidden, mcp.RecoveryReauthenticate, "tenant context is required")
}

// DispatchEffects delivers committed external effects from the outbox, and the
// audit events left undelivered when Config.Auditor is set. Run it
// periodically; it is safe to run on several instances at once.
func (s *Service) DispatchEffects(ctx context.Context, limit int) (int, error) {
	const op serrors.Op = "changes.Service.DispatchEffects"
	// Audit events a lost commit response or a stopped process left undelivered.
	if s.cfg.Auditor != nil {
		s.deliverAudit(ctx, "")
	}
	delivered := 0
	err := s.cfg.Store.InTx(ctx, func(txCtx context.Context) error {
		pending, err := s.cfg.Store.PendingEffects(txCtx, limit)
		if err != nil {
			return err
		}
		for _, e := range pending {
			attempts := e.Attempts + 1
			var deliverErr error
			if h, ok := s.cfg.Effects[e.Effect.Kind]; ok {
				tenantID, perr := uuid.Parse(e.TenantID)
				if perr != nil {
					return perr
				}
				deliverErr = h(composables.WithTenantID(ctx, tenantID), e.ID, e.Effect)
			} else {
				deliverErr = errors.New("no handler for effect " + e.Effect.Kind)
				attempts = s.cfg.MaxEffectAttempts
			}
			lastError := ""
			if deliverErr != nil {
				lastError = deliverErr.Error()
			} else {
				delivered++
			}
			final := deliverErr != nil && attempts >= s.cfg.MaxEffectAttempts
			if err := s.cfg.Store.FinishEffect(txCtx, e.ID, deliverErr == nil, attempts, lastError, final); err != nil {
				return err
			}
			if err := s.cfg.Store.SettleEffects(txCtx, e.OperationID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, serrors.Wrap(op, err)
	}
	return delivered, nil
}

// maxAuditBatch bounds the audit events one delivery sends.
const maxAuditBatch = 200

// deliverAudit sends the undelivered audit events of an operation ("" any) to the auditor and marks
// them. An auditor that confirms its writes (mcp.ConfirmingAuditor) has an event marked only once it
// stored it; one that fails stays stored and is sent by a later delivery.
func (s *Service) deliverAudit(ctx context.Context, operationID string) {
	a := s.cfg.Auditor
	if a == nil {
		var ok bool
		if a, ok = mcp.AuditorFrom(ctx); !ok {
			return
		}
	}
	records, err := s.cfg.Store.UndeliveredAudit(ctx, operationID, maxAuditBatch)
	if err != nil {
		return
	}
	confirming, _ := a.(mcp.ConfirmingAuditor)
	for _, r := range records {
		item := r.Item
		// The request is the apply's, stored with the event, never the one delivering it.
		entry := mcp.AuditEntry{
			RequestID:   r.RequestID,
			Tool:        r.Tool,
			Subject:     r.Subject,
			TenantID:    r.TenantID,
			ClientID:    r.ClientID,
			OperationID: r.OperationID,
			Item:        &item,
		}
		if confirming != nil {
			if err := confirming.RecordConfirmed(ctx, entry); err != nil {
				// Kept for a later delivery after a backoff; the next events go on, whatever operation or
				// tenant they belong to.
				_ = s.cfg.Store.DeferAudit(ctx, r.OperationID, r.Item)
				continue
			}
		} else {
			a.Record(ctx, entry)
		}
		if err := s.cfg.Store.MarkAudited(ctx, r.OperationID, r.Item); err != nil {
			return
		}
	}
}

// visible is an operation as the caller may see it now: the results the kinds reported about the
// changes are shown only while the caller still passes every change's Kind policy (scopes and
// permissions are re-read); otherwise the receipt keeps only the status, ids and revisions.
func (s *Service) visible(ctx context.Context, p mcp.Principal, o Operation) Operation {
	if o.Receipt == nil {
		return o
	}
	hasResult := false
	for _, it := range o.Receipt.Items {
		hasResult = hasResult || len(it.Result) > 0
	}
	if !hasResult || s.mayReadResults(ctx, p, o) {
		return o
	}
	r := *o.Receipt
	r.Items = make([]ReceiptItem, len(o.Receipt.Items))
	for i, it := range o.Receipt.Items {
		it.Result = nil
		r.Items[i] = it
	}
	o.Receipt = &r
	return o
}

func (s *Service) mayReadResults(ctx context.Context, p mcp.Principal, o Operation) bool {
	plan, err := s.cfg.Store.Plan(ctx, p.TenantID.String(), o.PlanID)
	if err != nil || plan.Subject != p.Subject() {
		return false
	}
	for _, c := range plan.Changes {
		k, ok := s.kind(c)
		if !ok {
			return false
		}
		if _, err := s.cfg.Authorizer.Authorize(ctx, p, k.Policy()); err != nil {
			return false
		}
	}
	return true
}
