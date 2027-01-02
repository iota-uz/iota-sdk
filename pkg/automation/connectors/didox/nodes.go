package didox

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"

	"github.com/iota-uz/iota-sdk/pkg/automation/catalog"
	"github.com/iota-uz/iota-sdk/pkg/automation/engine"
	"github.com/iota-uz/iota-sdk/pkg/automation/expr"
	"github.com/iota-uz/iota-sdk/pkg/automation/graph"
)

const (
	NodeCreateDraft = "didox.create_draft"
	NodeUpdateDraft = "didox.update_draft"
	NodeGetDocument = "didox.get_document"
	NodeGetPDF      = "didox.get_pdf"
)

const (
	idParam      = `"document_id":{"type":"string","minLength":1,"maxLength":1024}`
	typeParam    = `"doctype":{"enum":["000","002","005","007"]}`
	payloadParam = `"payload":{"type":"string","minLength":1,"description":"CEL expression returning the Didox document object"}`
)

func (c *Connector) Nodes() []catalog.NodeType {
	return []catalog.NodeType{
		callNode{c, NodeCreateDraft, "Create Didox draft", typeParam + "," + payloadParam, `"doctype","payload"`},
		callNode{c, NodeUpdateDraft, "Update Didox draft", idParam + "," + typeParam + "," + payloadParam, `"document_id","doctype","payload"`},
		callNode{c, NodeGetDocument, "Get Didox document", idParam, `"document_id"`},
		callNode{c, NodeGetPDF, "Get Didox PDF", idParam + `,"locale":{"enum":["ru","uz"]}`, `"document_id"`},
		signNode{},
	}
}

type callNode struct {
	c                           *Connector
	key, title, props, required string
}

func (n callNode) Requires() []catalog.ConnectorKind { return []catalog.ConnectorKind{Kind} }
func (n callNode) Idempotent() bool                  { return n.key != NodeCreateDraft }

func (n callNode) Spec() graph.NodeSpec {
	spec := graph.NodeSpec{
		Type: n.key, Title: n.title, Group: "Didox", Behavior: graph.BehaviorCall, DryRun: graph.DryRunCapture,
		Params:   graph.MustSchemaParams(`{"type":"object","properties":{` + n.props + `},"required":[` + n.required + `],"additionalProperties":false}`),
		Outcomes: []string{"done", "failed"}, DoneOutcome: "done", FailedOutcome: "failed",
		Output: expr.Fields{{Name: "document", Field: expr.ObjectOf(documentFields)}},
	}
	if n.key != NodeCreateDraft {
		spec.Templates = []string{"document_id"}
	}
	switch n.key {
	case NodeCreateDraft, NodeUpdateDraft:
		spec.Values = []string{"payload"}
	case NodeGetDocument:
		spec.Output = append(spec.Output, expr.Prop{Name: "data", Field: expr.OptionalOf(expr.DynField)})
	case NodeGetPDF:
		spec.Output = expr.Fields{{Name: "upload_id", Field: expr.StringField}, {Name: "size", Field: expr.IntField}}
	}
	return spec
}

func (n callNode) Execute(ctx context.Context, in catalog.CallInput) (catalog.CallResult, error) {
	if in.Connection == nil || in.Connection.Kind != Kind || in.Connection.Platform {
		return catalog.CallResult{}, callError(catalog.CallUnauthorized, "Choose a Didox company connection")
	}
	connection, err := uuid.Parse(in.Connection.ID)
	if err != nil {
		return catalog.CallResult{}, callError(catalog.CallUnauthorized, "Invalid Didox company connection")
	}
	session := Session{in.TenantID, connection}
	id, _ := in.Params["document_id"].(string)
	if n.key != NodeCreateDraft && !ValidDocumentID(id) {
		return catalog.CallResult{}, callError(catalog.CallInvalidRequest, "Invalid Didox document ID")
	}
	var result any
	switch n.key {
	case NodeCreateDraft, NodeUpdateDraft:
		kind, _ := in.Params["doctype"].(string)
		payload, err := json.Marshal(in.Params["payload"])
		if err != nil {
			return catalog.CallResult{}, callError(catalog.CallInvalidRequest, "Invalid Didox document payload")
		}
		doc, err := n.c.saveDraft(ctx, session, kind, id, payload)
		if err != nil {
			return catalog.CallResult{}, err
		}
		result = DocumentOutput{Document: doc}
	case NodeGetDocument:
		doc, err := n.c.GetDocument(ctx, session, id)
		if err != nil {
			return catalog.CallResult{}, err
		}
		result = DocumentOutput{Document: doc.Ref, Data: doc.Data}
	case NodeGetPDF:
		if n.c.config.Uploads == nil {
			return catalog.CallResult{}, callError(catalog.CallUnavailable, "Private PDF storage is unavailable")
		}
		locale, _ := in.Params["locale"].(string)
		if locale == "" {
			doc, err := n.c.GetDocument(ctx, session, id)
			if err != nil {
				return catalog.CallResult{}, err
			}
			locale = doc.Locale
		}
		file, err := n.c.Print(ctx, session, id, locale, "pdf")
		if err != nil {
			return catalog.CallResult{}, err
		}
		upload, err := n.c.config.Uploads.SavePDF(ctx, session.TenantID, id+".pdf", file)
		if err != nil {
			var providerErr *catalog.CallError
			if errors.As(err, &providerErr) && providerErr.Code == catalog.CallRejected {
				return catalog.CallResult{}, providerErr
			}
			return catalog.CallResult{}, callError(catalog.CallUnavailable, "Could not save the Didox PDF")
		}
		result = PDFOutput{UploadID: upload, Size: int64(len(file))}
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return catalog.CallResult{}, err
	}
	var output map[string]any
	err = expr.UnmarshalJSON(encoded, &output)
	return catalog.CallResult{Outcome: "done", Output: output}, err
}

type signNode struct{}

func (signNode) Requires() []catalog.ConnectorKind { return []catalog.ConnectorKind{Kind} }
func (signNode) Human() bool                       { return true }

const signFormSchema = `{"type":"object","x-iota-form":"didox.sign"}`

func (signNode) Spec() graph.NodeSpec {
	spec := engine.NewHumanNode().Spec()
	spec.Type = SignKind
	spec.Title = "Sign in Didox"
	spec.Description = "An assigned person signs the document in their browser with E-IMZO."
	spec.Group = "Didox"
	spec.Params = graph.MustSchemaParams(`{
		"type":"object","additionalProperties":false,
		"properties":{` + idParam + `,
			"actions":{"type":"array","minItems":1,"maxItems":3,"uniqueItems":true,"items":{"enum":["send","accept","reject"]}},
			"assignees":{"type":"array","minItems":1,"maxItems":20,"items":{"type":"object","additionalProperties":false,
				"properties":{"kind":{"enum":["user","role","group","permission"]},"user_id":{"type":"integer","minimum":1},"ref":{"type":"string","minLength":1,"maxLength":200}},
				"required":["kind"]}},
			"due_in":{"type":"string","pattern":"^[1-9][0-9]{0,5}(s|m|h|d)$"}
		},"required":["document_id","actions","assignees"]
	}`)
	spec.OutcomesFrom = &graph.ParamRef{Param: "actions", Map: actionOutcomes}
	spec.Outcomes = nil
	spec.Optional = &graph.OptionalOutcome{Param: "due_in", Outcome: engine.CodeTimeout}
	spec.Templates = []string{"document_id"}
	spec.Values = nil
	return spec
}

var actionOutcomes = map[string]string{"send": "sent", "accept": "accepted", "reject": "rejected"}

func Outcome(action string) string { return actionOutcomes[action] }

func (signNode) WaitSubject(params map[string]any) (engine.SubjectRef, bool) {
	conn, _ := params["connection"].(string)
	id, _ := params["document_id"].(string)
	if _, err := uuid.Parse(conn); err != nil || !ValidDocumentID(id) {
		return engine.SubjectRef{}, false
	}
	return DocumentSubject(conn, id), true
}

func (signNode) HumanTaskInput(input map[string]any) (map[string]any, error) {
	body, err := json.Marshal(input["actions"])
	if err != nil {
		return nil, err
	}
	var actions []string
	if json.Unmarshal(body, &actions) != nil || len(actions) == 0 {
		return nil, callError(catalog.CallInvalidRequest, "Choose a Didox signing action")
	}
	buttons := make([]map[string]any, 0, len(actions))
	for _, a := range actions {
		outcome := Outcome(a)
		if outcome == "" {
			return nil, callError(catalog.CallInvalidRequest, "Unknown Didox signing action")
		}
		label := map[string]string{"send": "Отправить", "accept": "Принять", "reject": "Отклонить"}[a]
		button := map[string]any{"outcome": outcome, "label": label}
		if a == "reject" {
			button["style"] = "danger"
		}
		buttons = append(buttons, button)
	}
	human := map[string]any{"title": "Подписать в Didox", "buttons": buttons, "assignees": input["assignees"], "form": json.RawMessage(signFormSchema)}
	if due, ok := input["due_in"].(string); ok && due != "" {
		human["timeout"] = due
	}
	return human, nil
}

var (
	_ catalog.CallNode      = callNode{}
	_ engine.HumanNode      = signNode{}
	_ engine.HumanTaskInput = signNode{}
	_ engine.WaitKeyer      = signNode{}
)
