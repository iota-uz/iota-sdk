package changes

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	validator "github.com/santhosh-tekuri/jsonschema/v6"
	"golang.org/x/text/language"
	"golang.org/x/text/message"

	"github.com/iota-uz/iota-sdk/pkg/mcp"
)

const (
	ToolPrepare       = "prepare_changes"
	ToolApply         = "apply_changes"
	ToolOperationGet  = "operation_get"
	ToolPlansWait     = "plans_wait"
	ToolUndoOperation = "undo_operation"
)

var schemaIssuePrinter = message.NewPrinter(language.English)

// Tools exposes the service through the shared registry with compact input
// schemas and per-kind field validation.
func (s *Service) Tools() []mcp.Tool {
	return []mcp.Tool{
		&tool{spec: mcp.Spec{
			Name: ToolPrepare,
			Description: "Validate a batch of typed changes without writing anything and store an immutable plan. " +
				"Returns plan_id and plan_hash to pass to apply_changes, or the per-change errors.",
			Input:  s.prepareSchema(),
			Policy: s.cfg.ToolPolicy,
		}, call: s.callPrepare},
		&tool{spec: mcp.Spec{
			Name: ToolApply,
			Description: "Apply changes in one step ({changes, reason?, idempotency_key?, dry_run?}) under the tenant autonomy policy, " +
				"or apply a previously prepared plan ({plan_id, plan_hash, idempotency_key, approval_ref?}). " +
				"Returns status='applied' with a receipt, status='preview' for dry_run, or status='approval_required' with plan_id and approval_url.",
			Input:       s.applySchema(),
			Annotations: mcp.Annotations{Destructive: true, Idempotent: true},
			Policy:      s.cfg.ToolPolicy,
		}, call: s.callApply},
		&tool{spec: mcp.Spec{
			Name:        ToolOperationGet,
			Description: "Read the state and receipt of an apply by exactly one of operation_id or idempotency_key.",
			Input: &jsonschema.Schema{
				Type:                 "object",
				AdditionalProperties: falseSchema(),
				Properties: map[string]*jsonschema.Schema{
					"operation_id":    {Type: "string", MinLength: jsonschema.Ptr(1)},
					"idempotency_key": {Type: "string", MinLength: jsonschema.Ptr(1)},
				},
				OneOf: []*jsonschema.Schema{{Required: []string{"operation_id"}}, {Required: []string{"idempotency_key"}}},
			},
			Annotations: mcp.Annotations{ReadOnly: true, Idempotent: true},
			Policy:      s.cfg.ToolPolicy,
		}, call: s.callOperationGet},
		&tool{spec: mcp.Spec{
			Name: ToolPlansWait,
			Description: "Wait up to wait_ms (max 30000) for a pending approval plan to reach a terminal state " +
				"(applied, rejected, failed, or expired). Returns immediately once decided.",
			Input: &jsonschema.Schema{
				Type:                 "object",
				AdditionalProperties: falseSchema(),
				Required:             []string{"plan_id"},
				Properties: map[string]*jsonschema.Schema{
					"plan_id": {Type: "string", MinLength: jsonschema.Ptr(1)},
					"wait_ms": {
						Type:        "integer",
						Minimum:     jsonschema.Ptr(0.0),
						Maximum:     jsonschema.Ptr(float64(maxPlanWaitMS)),
						Description: "Maximum milliseconds to wait before returning current state (default 25000, max 30000).",
					},
				},
			},
			Annotations: mcp.Annotations{ReadOnly: true, Idempotent: true},
			Policy:      s.cfg.ToolPolicy,
		}, call: s.callPlansWait},
		&tool{spec: mcp.Spec{
			Name: ToolUndoOperation,
			Description: "Reverse an undoable applied operation in a single transaction. " +
				"Fails with undo_conflict if any affected record was modified afterwards.",
			Input: &jsonschema.Schema{
				Type:                 "object",
				AdditionalProperties: falseSchema(),
				Required:             []string{"operation_id"},
				Properties: map[string]*jsonschema.Schema{
					"operation_id": {Type: "string", MinLength: jsonschema.Ptr(1)},
				},
			},
			Annotations: mcp.Annotations{Destructive: true},
			Policy:      s.cfg.ToolPolicy,
		}, call: s.callUndoOperation},
	}
}

func (s *Service) changeItemSchema() *jsonschema.Schema {
	ops := map[string]bool{}
	entities := map[string]bool{}
	for _, k := range s.kinds {
		ops[k.Op()] = true
		entities[k.Entity()] = true
	}
	opProp := &jsonschema.Schema{Type: "string", MinLength: jsonschema.Ptr(1)}
	if len(ops) > 0 {
		opProp.Enum = enum(ops)
	}
	entityProp := &jsonschema.Schema{Type: "string", MinLength: jsonschema.Ptr(1)}
	if len(entities) > 0 {
		entityProp.Enum = enum(entities)
	}
	return &jsonschema.Schema{
		Type:                 "object",
		AdditionalProperties: falseSchema(),
		Required:             []string{"op", "entity"},
		Properties: map[string]*jsonschema.Schema{
			"op":                opProp,
			"entity":            entityProp,
			"id":                {Type: "string", MinLength: jsonschema.Ptr(1)},
			"ref":               {Type: "string", Description: "Caller label echoed in the receipt."},
			"expected_revision": {Type: "string", MinLength: jsonschema.Ptr(1)},
			"fields":            {Type: "object"},
		},
	}
}

func (s *Service) prepareSchema() *jsonschema.Schema {
	return &jsonschema.Schema{
		Type:                 "object",
		AdditionalProperties: falseSchema(),
		Required:             []string{"changes"},
		Properties: map[string]*jsonschema.Schema{
			"changes": {
				Type:     "array",
				MinItems: jsonschema.Ptr(1),
				MaxItems: jsonschema.Ptr(s.cfg.MaxChanges),
				Items:    s.changeItemSchema(),
			},
			"reason": {Type: "string", MaxLength: jsonschema.Ptr(2000)},
		},
	}
}

func (s *Service) applySchema() *jsonschema.Schema {
	return &jsonschema.Schema{
		Type:                 "object",
		AdditionalProperties: falseSchema(),
		Properties: map[string]*jsonschema.Schema{
			"plan_id":         {Type: "string", MinLength: jsonschema.Ptr(1)},
			"plan_hash":       {Type: "string", MinLength: jsonschema.Ptr(1)},
			"idempotency_key": {Type: "string", MinLength: jsonschema.Ptr(1), MaxLength: jsonschema.Ptr(255)},
			"approval_ref":    {Type: "string", Description: "Reference issued by the approval page after a person approved the plan."},
			"changes": {
				Type:     "array",
				MinItems: jsonschema.Ptr(1),
				MaxItems: jsonschema.Ptr(s.cfg.MaxChanges),
				Items:    s.changeItemSchema(),
			},
			"reason":  {Type: "string", MaxLength: jsonschema.Ptr(2000)},
			"dry_run": {Type: "boolean", Description: "When true, validates and previews changes without writing business data."},
		},
		OneOf: []*jsonschema.Schema{
			{
				Required: []string{"plan_id", "plan_hash", "idempotency_key"},
				Not:      &jsonschema.Schema{Required: []string{"changes"}},
			},
			{
				Required: []string{"changes"},
				Not: &jsonschema.Schema{
					AnyOf: []*jsonschema.Schema{
						{Required: []string{"plan_id"}},
						{Required: []string{"plan_hash"}},
					},
				},
			},
		},
	}
}

type tool struct {
	spec mcp.Spec
	call func(context.Context, json.RawMessage) (any, error)
}

func (t *tool) Spec() mcp.Spec { return t.spec }

func (t *tool) Call(ctx context.Context, input json.RawMessage) (any, error) {
	return t.call(ctx, input)
}

func (s *Service) callPrepare(ctx context.Context, input json.RawMessage) (any, error) {
	var in struct {
		Changes []Change `json:"changes"`
		Reason  string   `json:"reason"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return nil, mcp.Fail(mcp.CodeInvalidInput, mcp.RecoveryFixInput, "input does not match the tool schema")
	}
	if issues := s.validateChangesInput(in.Changes); len(issues) > 0 {
		return nil, mcp.Fail(mcp.CodeInvalidInput, mcp.RecoveryFixInput, "input does not match the tool schema", issues...)
	}
	return s.Prepare(ctx, in.Changes, in.Reason)
}

func (s *Service) callApply(ctx context.Context, input json.RawMessage) (any, error) {
	var in struct {
		PlanID         string   `json:"plan_id"`
		PlanHash       string   `json:"plan_hash"`
		IdempotencyKey string   `json:"idempotency_key"`
		ApprovalRef    string   `json:"approval_ref"`
		Changes        []Change `json:"changes"`
		Reason         string   `json:"reason"`
		DryRun         bool     `json:"dry_run"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return nil, mcp.Fail(mcp.CodeInvalidInput, mcp.RecoveryFixInput, "input does not match the tool schema")
	}
	if len(in.Changes) > 0 {
		if issues := s.validateChangesInput(in.Changes); len(issues) > 0 {
			return nil, mcp.Fail(mcp.CodeInvalidInput, mcp.RecoveryFixInput, "input does not match the tool schema", issues...)
		}
		return s.ApplyDirect(ctx, ApplyDirectInput{
			Changes:        in.Changes,
			Reason:         in.Reason,
			IdempotencyKey: in.IdempotencyKey,
			DryRun:         in.DryRun,
		})
	}
	return s.Apply(ctx, ApplyInput{
		PlanID:         in.PlanID,
		PlanHash:       in.PlanHash,
		IdempotencyKey: in.IdempotencyKey,
		ApprovalRef:    in.ApprovalRef,
	})
}

func (s *Service) callOperationGet(ctx context.Context, input json.RawMessage) (any, error) {
	var in struct {
		OperationID    string `json:"operation_id"`
		IdempotencyKey string `json:"idempotency_key"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return nil, mcp.Fail(mcp.CodeInvalidInput, mcp.RecoveryFixInput, "input does not match the tool schema")
	}
	return s.OperationGet(ctx, strings.TrimSpace(in.OperationID), strings.TrimSpace(in.IdempotencyKey))
}

func (s *Service) callPlansWait(ctx context.Context, input json.RawMessage) (any, error) {
	var in struct {
		PlanID string `json:"plan_id"`
		WaitMS *int   `json:"wait_ms"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return nil, mcp.Fail(mcp.CodeInvalidInput, mcp.RecoveryFixInput, "input does not match the tool schema")
	}
	waitMS := defaultPlanWaitMS
	if in.WaitMS != nil {
		waitMS = *in.WaitMS
	}
	return s.WaitPlan(ctx, in.PlanID, waitMS)
}

func (s *Service) callUndoOperation(ctx context.Context, input json.RawMessage) (any, error) {
	var in struct {
		OperationID string `json:"operation_id"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return nil, mcp.Fail(mcp.CodeInvalidInput, mcp.RecoveryFixInput, "input does not match the tool schema")
	}
	return s.Undo(ctx, strings.TrimSpace(in.OperationID))
}

func (s *Service) validateChangesInput(changes []Change) []mcp.Issue {
	var issues []mcp.Issue
	for i, c := range changes {
		base := fmt.Sprintf("/changes/%d", i)
		key := kindKey(c.Entity, c.Op)
		k, ok := s.kinds[key]
		if !ok {
			issues = append(issues, mcp.Issue{
				Path:    base,
				Code:    "unknown_kind",
				Message: "no change kind " + key,
			})
			continue
		}
		if k.Existing() {
			if c.ID == "" {
				issues = append(issues, mcp.Issue{
					Path:    base + "/id",
					Code:    "required",
					Message: "id is required for " + key,
				})
			}
			if c.ExpectedRevision == "" {
				issues = append(issues, mcp.Issue{
					Path:    base + "/expected_revision",
					Code:    "required",
					Message: "expected_revision is required for " + key,
				})
			}
		} else {
			if c.ID != "" {
				issues = append(issues, mcp.Issue{
					Path:    base + "/id",
					Code:    "additionalProperties",
					Message: "id is not accepted for " + key,
				})
			}
			if c.ExpectedRevision != "" {
				issues = append(issues, mcp.Issue{
					Path:    base + "/expected_revision",
					Code:    "additionalProperties",
					Message: "expected_revision is not accepted for " + key,
				})
			}
		}
		if compiled, hasFields := s.fieldSchemas[key]; hasFields {
			trimmed := bytes.TrimSpace(c.Fields)
			if len(trimmed) == 0 {
				issues = append(issues, mcp.Issue{
					Path:    base + "/fields",
					Code:    "required",
					Message: "fields is required for " + key,
				})
				continue
			}
			inst, err := validator.UnmarshalJSON(bytes.NewReader(trimmed))
			if err != nil {
				issues = append(issues, mcp.Issue{
					Path:    base + "/fields",
					Code:    "json",
					Message: "fields is not valid JSON",
				})
				continue
			}
			if err := compiled.Validate(inst); err != nil {
				var verr *validator.ValidationError
				if errors.As(err, &verr) {
					collectFieldIssues(base+"/fields", verr, &issues)
				} else {
					issues = append(issues, mcp.Issue{
						Path:    base + "/fields",
						Code:    "schema",
						Message: err.Error(),
					})
				}
			}
		}
	}
	return issues
}

func compileKindFieldsSchema(key string, s *jsonschema.Schema) (*validator.Schema, error) {
	raw, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	doc, err := validator.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	c := validator.NewCompiler()
	c.DefaultDraft(validator.Draft2020)
	uri := "urn:iota:mcp:changes:" + key
	if err := c.AddResource(uri, doc); err != nil {
		return nil, err
	}
	return c.Compile(uri)
}

func collectFieldIssues(prefix string, e *validator.ValidationError, out *[]mcp.Issue) {
	if len(e.Causes) > 0 {
		for _, cause := range e.Causes {
			collectFieldIssues(prefix, cause, out)
		}
		return
	}
	code := "schema"
	if kw := e.ErrorKind.KeywordPath(); len(kw) > 0 {
		code = kw[len(kw)-1]
	}
	path := prefix
	if len(e.InstanceLocation) > 0 {
		escaped := make([]string, len(e.InstanceLocation))
		for i, tok := range e.InstanceLocation {
			escaped[i] = strings.ReplaceAll(strings.ReplaceAll(tok, "~", "~0"), "/", "~1")
		}
		path = prefix + "/" + strings.Join(escaped, "/")
	}
	*out = append(*out, mcp.Issue{
		Path:    path,
		Code:    code,
		Message: e.ErrorKind.LocalizedString(schemaIssuePrinter),
	})
}

func falseSchema() *jsonschema.Schema { return &jsonschema.Schema{Not: &jsonschema.Schema{}} }

func enum(set map[string]bool) []any {
	values := make([]string, 0, len(set))
	for v := range set {
		values = append(values, v)
	}
	slices.Sort(values)
	out := make([]any, len(values))
	for i, v := range values {
		out[i] = v
	}
	return out
}
