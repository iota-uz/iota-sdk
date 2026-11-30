package problems

import (
	"context"
	"encoding/json"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/iota-uz/iota-sdk/pkg/mcp"
)

// ToolName is the registered MCP tool name for agent problem reporting.
const ToolName = "report_problem"

// ReportInput is the input contract of the report_problem MCP tool.
type ReportInput struct {
	Summary     string         `json:"summary"`
	Attempted   string         `json:"attempted"`
	Observed    string         `json:"observed,omitempty"`
	Details     map[string]any `json:"details,omitempty"`
	Kind        string         `json:"kind,omitempty"`
	Method      string         `json:"method,omitempty"`
	ErrorCode   string         `json:"error_code,omitempty"`
	OperationID string         `json:"operation_id,omitempty"`
}

// ReportOutput is returned to the caller after recording a problem.
type ReportOutput struct {
	ProblemID   string `json:"problem_id"`
	DedupKey    string `json:"dedup_key"`
	Origin      string `json:"origin"`
	Occurrences int    `json:"occurrences"`
	Recorded    bool   `json:"recorded"`
}

// ReportTool returns the report_problem MCP entry-point tool wired to j.
func ReportTool(j *Journal) mcp.Tool {
	return &reportTool{
		journal: j,
		spec: mcp.Spec{
			Name: ToolName,
			Description: "Report an unexpected tool error, schema mismatch, missing capability, or slow behavior " +
				"so platform engineers can inspect it together with your session's recent tool calls.",
			Input: &jsonschema.Schema{
				Type:                 "object",
				AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}},
				Required:             []string{"summary", "attempted"},
				Properties: map[string]*jsonschema.Schema{
					"summary":      {Type: "string", MinLength: jsonschema.Ptr(1), MaxLength: jsonschema.Ptr(500)},
					"attempted":    {Type: "string", MinLength: jsonschema.Ptr(1), MaxLength: jsonschema.Ptr(2000)},
					"observed":     {Type: "string", MaxLength: jsonschema.Ptr(2000)},
					"details":      {Type: "object"},
					"kind":         {Type: "string", Enum: []any{KindError, KindSlow, KindUnexpected, KindMissing, KindBug}},
					"method":       {Type: "string", MaxLength: jsonschema.Ptr(128)},
					"error_code":   {Type: "string", MaxLength: jsonschema.Ptr(64)},
					"operation_id": {Type: "string", MaxLength: jsonschema.Ptr(128)},
				},
			},
			Annotations: mcp.Annotations{
				Title:      "Report a tool problem",
				Idempotent: true,
			},
			HostOnly:   true,
			EntryPoint: true,
		},
	}
}

type reportTool struct {
	journal *Journal
	spec    mcp.Spec
}

func (t *reportTool) Spec() mcp.Spec { return t.spec }

func (t *reportTool) Call(ctx context.Context, raw json.RawMessage) (any, error) {
	if t.journal == nil {
		return nil, mcp.Fail(mcp.CodeDependencyUnavailable, mcp.RecoveryRetryLater, "problem journal is not configured")
	}
	p, ok := mcp.PrincipalFrom(ctx)
	if !ok {
		return nil, mcp.Fail(mcp.CodeForbidden, mcp.RecoveryReauthenticate, "the caller is not authenticated")
	}
	var in ReportInput
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, mcp.Fail(mcp.CodeInvalidInput, mcp.RecoveryFixInput, "input does not match the tool schema")
	}
	prob, err := t.journal.Report(ctx, p, in)
	if err != nil {
		return nil, err
	}
	return ReportOutput{
		ProblemID:   prob.ID.String(),
		DedupKey:    prob.DedupKey,
		Origin:      prob.Origin,
		Occurrences: prob.Occurrences,
		Recorded:    true,
	}, nil
}
