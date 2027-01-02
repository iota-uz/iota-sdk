package reports

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	validator "github.com/santhosh-tekuri/jsonschema/v6"
	"golang.org/x/text/language"
	"golang.org/x/text/message"

	"github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

const (
	ToolList  = "reports_list"
	ToolRun   = "reports_run"
	ToolDrill = "reports_drill"
)

var schemaIssuePrinter = message.NewPrinter(language.English)

// ToolsOption customizes the generated MCP report tools.
type ToolsOption func(*toolsConfig)

type toolsConfig struct {
	policy     mcp.Policy
	authorizer mcp.Authorizer
	localizer  func(ctx context.Context, key string) string
}

// WithPolicy sets the baseline policy required to call reports_list/run/drill.
func WithPolicy(policy mcp.Policy) ToolsOption {
	return func(c *toolsConfig) { c.policy = policy }
}

// WithAuthorizer enforces each report's individual Policy() on list, run, and drill.
func WithAuthorizer(authz mcp.Authorizer) ToolsOption {
	return func(c *toolsConfig) { c.authorizer = authz }
}

// WithLocalizer translates TitleKey and NavKey in reports_list output.
func WithLocalizer(fn func(ctx context.Context, key string) string) ToolsOption {
	return func(c *toolsConfig) { c.localizer = fn }
}

type listInput struct {
	Query string `json:"query,omitempty"`
}

type reportSummary struct {
	ID           string             `json:"id"`
	Title        string             `json:"title,omitempty"`
	TitleKey     string             `json:"title_key,omitempty"`
	NavPath      string             `json:"nav_path,omitempty"`
	NavKey       string             `json:"nav_key,omitempty"`
	Aliases      []string           `json:"aliases,omitempty"`
	ParamsSchema *jsonschema.Schema `json:"params_schema,omitempty"`
}

type listOutput struct {
	Reports []reportSummary `json:"reports"`
}

type runInput struct {
	ReportID string          `json:"report_id"`
	Params   json.RawMessage `json:"params,omitempty"`
}

type drillInput struct {
	ReportID string `json:"report_id"`
	Token    string `json:"token"`
}

func resolveReportID(reportID string) (string, error) {
	id := strings.TrimSpace(reportID)
	if id == "" {
		return "", mcp.Fail(mcp.CodeInvalidInput, mcp.RecoveryFixInput,
			`report_id is required (use "report_id", not "report")`,
			mcp.Issue{Path: "/report_id", Code: "required", Message: `missing required property "report_id"`})
	}
	return id, nil
}

// Tools builds the 3 read-only MCP tools (reports_list, reports_run, reports_drill)
// backed by reg.
func Tools(reg *Registry, opts ...ToolsOption) ([]mcp.Tool, error) {
	const op serrors.Op = "reports.Tools"
	if reg == nil {
		return nil, serrors.New(serrors.Invalid, "report registry is required").WithOp(op)
	}
	var cfg toolsConfig
	for _, o := range opts {
		if o != nil {
			o(&cfg)
		}
	}

	listTool, err := mcp.New(mcp.Spec{
		Name:        ToolList,
		Description: "List available built-in reports, their localized labels, aliases, and parameter schemas.",
		Input: &jsonschema.Schema{
			Type:                 "object",
			AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}},
			Properties: map[string]*jsonschema.Schema{
				"query": {Type: "string", Description: "optional filter matching report ID, label, or alias"},
			},
		},
		Output: &jsonschema.Schema{
			Type:     "object",
			Required: []string{"reports"},
			Properties: map[string]*jsonschema.Schema{
				"reports": {
					Type: "array",
					Items: &jsonschema.Schema{
						Type:     "object",
						Required: []string{"id"},
						Properties: map[string]*jsonschema.Schema{
							"id":            {Type: "string"},
							"title":         {Type: "string"},
							"title_key":     {Type: "string"},
							"nav_path":      {Type: "string"},
							"nav_key":       {Type: "string"},
							"aliases":       {Type: "array", Items: &jsonschema.Schema{Type: "string"}},
							"params_schema": {Type: "object"},
						},
					},
				},
			},
		},
		Annotations: mcp.Annotations{Title: "List Reports", ReadOnly: true, Idempotent: true},
		Policy:      cfg.policy,
		Meta:        map[string]any{"module": "reports"},
	}, func(ctx context.Context, in listInput) (listOutput, error) {
		q := strings.ToLower(strings.TrimSpace(in.Query))
		out := make([]reportSummary, 0)
		for _, spec := range reg.List() {
			if !allowed(ctx, cfg.authorizer, spec.Policy()) {
				continue
			}
			title := localizeOrKey(ctx, cfg.localizer, spec.TitleKey())
			nav := localizeOrKey(ctx, cfg.localizer, spec.NavKey())
			if q != "" && !matchesReport(spec, title, nav, q) {
				continue
			}
			out = append(out, reportSummary{
				ID:           spec.ID(),
				Title:        title,
				TitleKey:     spec.TitleKey(),
				NavPath:      nav,
				NavKey:       spec.NavKey(),
				Aliases:      spec.Aliases(),
				ParamsSchema: spec.ParamsSchema(),
			})
		}
		return listOutput{Reports: out}, nil
	})
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}

	runTool, err := mcp.New(mcp.Spec{
		Name:        ToolRun,
		Description: "Run a built-in report and return its canonical document (basis, cards, matrix, and drill tokens) matching the UI screen.",
		Input: &jsonschema.Schema{
			Type:                 "object",
			Required:             []string{"report_id"},
			AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}},
			Properties: map[string]*jsonschema.Schema{
				"report_id": {Type: "string", MinLength: jsonschema.Ptr(1), Description: "report ID from reports_list"},
				"params":    {Type: "object", Description: "report parameters matching the report's params_schema"},
			},
		},
		Annotations: mcp.Annotations{Title: "Run Report", ReadOnly: true, Idempotent: true},
		Policy:      cfg.policy,
		Meta:        map[string]any{"module": "reports"},
	}, func(ctx context.Context, in runInput) (*ReportDocument, error) {
		reportID, err := resolveReportID(in.ReportID)
		if err != nil {
			return nil, err
		}
		spec, ok := reg.Find(reportID)
		if !ok {
			return nil, mcp.Fail(mcp.CodeNotFound, mcp.RecoveryFixInput,
				"unknown report "+reportID,
				mcp.Issue{Path: "/report_id", Code: "not_found", Message: "report not found"}).
				WithNext(`call reports_list({}) to see available reports`)
		}
		authCtx, err := authorizeReport(ctx, cfg.authorizer, spec.Policy())
		if err != nil {
			return nil, err
		}
		params := in.Params
		if len(bytes.TrimSpace(params)) == 0 {
			params = json.RawMessage("{}")
		}
		if schema := spec.ParamsSchema(); schema != nil {
			if issues := validateParams(schema, params); len(issues) > 0 {
				return nil, mcp.Fail(mcp.CodeInvalidInput, mcp.RecoveryFixInput,
					"report params do not match schema", issues...)
			}
		}
		doc, err := spec.Compute(authCtx, params)
		if err != nil {
			return nil, err
		}
		if doc != nil {
			if doc.ReportID == "" {
				doc.ReportID = spec.ID()
			}
			if doc.ScreenURL == "" {
				doc.ScreenURL = spec.ScreenURL(params)
			}
		}
		return doc, nil
	})
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}

	drillTool, err := mcp.New(mcp.Spec{
		Name:        ToolDrill,
		Description: "Drill down into a Cell's opaque drill token from reports_run to inspect the underlying source rows.",
		Input: &jsonschema.Schema{
			Type:                 "object",
			Required:             []string{"report_id", "token"},
			AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}},
			Properties: map[string]*jsonschema.Schema{
				"report_id": {Type: "string", MinLength: jsonschema.Ptr(1), Description: "report ID that produced the drill token"},
				"token":     {Type: "string", MinLength: jsonschema.Ptr(1), Description: "opaque drill token from a report cell"},
			},
		},
		Annotations: mcp.Annotations{Title: "Drill Report", ReadOnly: true, Idempotent: true},
		Policy:      cfg.policy,
		Meta:        map[string]any{"module": "reports"},
	}, func(ctx context.Context, in drillInput) (*DrillResult, error) {
		reportID, err := resolveReportID(in.ReportID)
		if err != nil {
			return nil, err
		}
		spec, ok := reg.Find(reportID)
		if !ok {
			return nil, mcp.Fail(mcp.CodeNotFound, mcp.RecoveryFixInput,
				"unknown report "+reportID,
				mcp.Issue{Path: "/report_id", Code: "not_found", Message: "report not found"}).
				WithNext(`call reports_list({}) to see available reports`)
		}
		authCtx, err := authorizeReport(ctx, cfg.authorizer, spec.Policy())
		if err != nil {
			return nil, err
		}
		res, err := spec.Drill(authCtx, in.Token)
		if err != nil {
			return nil, err
		}
		if res != nil && res.ReportID == "" {
			res.ReportID = spec.ID()
		}
		return res, nil
	})
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}

	return []mcp.Tool{listTool, runTool, drillTool}, nil
}

func allowed(ctx context.Context, authz mcp.Authorizer, policy mcp.Policy) bool {
	if authz == nil || (len(policy.Scopes) == 0 && len(policy.Permissions) == 0) {
		return true
	}
	p, ok := mcp.PrincipalFrom(ctx)
	if !ok {
		return false
	}
	_, err := authz.Authorize(ctx, p, policy)
	return err == nil
}

func authorizeReport(ctx context.Context, authz mcp.Authorizer, policy mcp.Policy) (context.Context, error) {
	if authz == nil || (len(policy.Scopes) == 0 && len(policy.Permissions) == 0) {
		return ctx, nil
	}
	p, ok := mcp.PrincipalFrom(ctx)
	if !ok {
		return nil, mcp.Fail(mcp.CodeForbidden, mcp.RecoveryReauthenticate, "the caller is not authenticated")
	}
	return authz.Authorize(ctx, p, policy)
}

func localizeOrKey(ctx context.Context, fn func(context.Context, string) string, key string) string {
	if key != "" && fn != nil {
		if v := strings.TrimSpace(fn(ctx, key)); v != "" {
			return v
		}
	}
	return key
}

func matchesReport(spec Spec, title, nav, q string) bool {
	if strings.Contains(strings.ToLower(spec.ID()), q) ||
		strings.Contains(strings.ToLower(title), q) ||
		strings.Contains(strings.ToLower(nav), q) {
		return true
	}
	for _, a := range spec.Aliases() {
		if strings.Contains(strings.ToLower(a), q) {
			return true
		}
	}
	return false
}

func validateParams(schema *jsonschema.Schema, raw json.RawMessage) []mcp.Issue {
	compiled, err := compileParamsSchema(schema)
	if err != nil {
		return []mcp.Issue{{Path: "/params", Code: "schema", Message: err.Error()}}
	}
	inst, err := validator.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return []mcp.Issue{{Path: "/params", Code: "json", Message: "params is not valid JSON"}}
	}
	err = compiled.Validate(inst)
	if err == nil {
		return nil
	}
	var verr *validator.ValidationError
	if !errors.As(err, &verr) {
		return []mcp.Issue{{Path: "/params", Code: "schema", Message: err.Error()}}
	}
	var out []mcp.Issue
	collectParamIssues(verr, &out)
	return out
}

func compileParamsSchema(s *jsonschema.Schema) (*validator.Schema, error) {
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
	if err := c.AddResource("urn:iota:mcp:report-params", doc); err != nil {
		return nil, err
	}
	return c.Compile("urn:iota:mcp:report-params")
}

func collectParamIssues(e *validator.ValidationError, out *[]mcp.Issue) {
	if len(e.Causes) > 0 {
		for _, c := range e.Causes {
			collectParamIssues(c, out)
		}
		return
	}
	code := "schema"
	if kw := e.ErrorKind.KeywordPath(); len(kw) > 0 {
		code = kw[len(kw)-1]
	}
	path := "/params"
	if len(e.InstanceLocation) > 0 {
		path += "/" + strings.Join(e.InstanceLocation, "/")
	}
	*out = append(*out, mcp.Issue{
		Path:    path,
		Code:    code,
		Message: e.ErrorKind.LocalizedString(schemaIssuePrinter),
	})
}
