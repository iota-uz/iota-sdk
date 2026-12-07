package didox

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/iota-uz/iota-sdk/pkg/automation/catalog"
)

var documentIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func ValidDocumentID(id string) bool { return documentIDPattern.MatchString(id) }

func supportedType(kind string) bool {
	switch kind {
	case "000", "002", "005", "007":
		return true
	default:
		return false
	}
}

func normalizeStatus(kind string, code int) Status {
	switch code {
	case 0:
		return StatusDraft
	case 1:
		return StatusAwaitingPartner
	case 2:
		return StatusAwaitingUs
	case 3:
		return StatusSigned
	case 4:
		return StatusRejected
	case 5:
		return StatusCancelled
	case 40, 50:
		if kind == "002" {
			return StatusInvalid
		}
	case 55:
		return StatusDraftDeleted
	}
	return StatusOther
}

type wireDocument struct {
	ID          string          `json:"doc_id"`
	AltID       string          `json:"_id"`
	DocType     string          `json:"doctype"`
	Owner       *int            `json:"owner"`
	Code        *int            `json:"doc_status"`
	AltCode     *int            `json:"status"`
	Number      string          `json:"name"`
	Date        string          `json:"doc_date"`
	PartnerTIN  string          `json:"partnerTin"`
	PartnerName string          `json:"partnerCompany"`
	Updated     int64           `json:"updated_unix"`
	UpdatedText string          `json:"updated"`
	Amount      json.RawMessage `json:"total_delivery_sum_with_vat"`
}

func (w wireDocument) ref(owner int) (DocumentRef, bool) {
	id := w.ID
	if id == "" {
		id = w.AltID
	}
	code := w.Code
	if code == nil {
		code = w.AltCode
	}
	if !ValidDocumentID(id) || code == nil || w.DocType == "" {
		return DocumentRef{}, false
	}
	if w.Owner != nil {
		owner = *w.Owner
	}
	dir := "incoming"
	if owner == 1 {
		dir = "outgoing"
	} else if owner != 0 {
		return DocumentRef{}, false
	}
	var updated time.Time
	if w.Updated > 0 {
		updated = time.Unix(w.Updated, 0).UTC()
	} else if w.UpdatedText != "" {
		updated = parseDidoxTime(w.UpdatedText)
	}
	return DocumentRef{ID: id, DocType: w.DocType, Direction: dir, Status: normalizeStatus(w.DocType, *code), StatusCode: *code,
		Number: w.Number, Date: w.Date, PartnerTIN: w.PartnerTIN, PartnerName: w.PartnerName, UpdatedAt: updated}, true
}

var didoxTime = time.FixedZone("Asia/Tashkent", 5*60*60)

func parseDidoxTime(value string) time.Time {
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02T15:04:05", time.DateOnly} {
		if t, err := time.ParseInLocation(layout, value, didoxTime); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

type Document struct {
	Ref      DocumentRef
	Data     json.RawMessage
	Amount   string
	Locale   string
	toSign   json.RawMessage
	original json.RawMessage
}

type Session struct {
	TenantID, ConnectionID uuid.UUID
}

func (c *Connector) requestDocument(ctx context.Context, s Session, id string, owner int) (Document, error) {
	if !ValidDocumentID(id) {
		return Document{}, callError(catalog.CallInvalidRequest, "Invalid Didox document ID")
	}
	var query url.Values
	if owner >= 0 {
		query = url.Values{"owner": {strconv.Itoa(owner)}}
	}
	res, creds, err := c.authorized(ctx, s.TenantID, s.ConnectionID, request{
		method: http.MethodGet, path: "/v1/documents/" + id, query: query, retry: true,
	})
	if err != nil {
		return Document{}, err
	}
	var envelope struct {
		Data struct {
			Document wireDocument    `json:"document"`
			JSON     json.RawMessage `json:"json"`
			ToSign   json.RawMessage `json:"toSign"`
		} `json:"data"`
	}
	if json.Unmarshal(res.body, &envelope) != nil {
		return Document{}, callError(catalog.CallUnavailable, "Invalid Didox document response")
	}
	ref, ok := envelope.Data.Document.ref(owner)
	if !ok || !strings.EqualFold(ref.ID, id) {
		return Document{}, callError(catalog.CallUnavailable, "Didox did not return the requested document or its direction")
	}
	ref.ID = id
	data := envelope.Data.JSON
	projectedAmount := enrich(&ref, data)
	amount := strings.Trim(string(envelope.Data.Document.Amount), `"`)
	if amount == "" || amount == "null" {
		amount = projectedAmount
	}
	secrets := []string{creds["password"], creds[userKey], creds[expiresAt]}
	p, _ := parseCredentials(creds)
	return Document{Ref: c.safeRef(ref, secrets...), Data: c.safeJSON(data, secrets...), Amount: c.mask(amount, secrets...), Locale: p.Locale,
		toSign: envelope.Data.ToSign, original: data}, nil
}

func (c *Connector) GetDocument(ctx context.Context, s Session, id string) (Document, error) {
	return c.requestDocument(ctx, s, id, -1)
}

func lowerObject(raw json.RawMessage) map[string]json.RawMessage {
	var object map[string]json.RawMessage
	_ = json.Unmarshal(raw, &object)
	out := make(map[string]json.RawMessage, len(object))
	for k, v := range object {
		out[strings.ToLower(k)] = v
	}
	return out
}

func field(object map[string]json.RawMessage, names ...string) string {
	for _, name := range names {
		var value string
		if json.Unmarshal(object[name], &value) == nil && value != "" {
			return value
		}
	}
	return ""
}

func enrich(ref *DocumentRef, data json.RawMessage) string {
	doc := lowerObject(data)
	key, no, date := "document", "documentno", "documentdate"
	switch ref.DocType {
	case "002":
		key, no, date = "facturadoc", "facturano", "facturadate"
	case "005":
		key, no, date = "actdoc", "actno", "actdate"
	case "007":
		key, no, date = "contractdoc", "contractno", "contractdate"
	}
	details := lowerObject(doc[key])
	if number := field(details, no); number != "" {
		ref.Number = number
	}
	if value := field(details, date); value != "" {
		ref.Date = value
	}
	side := "seller"
	if ref.Direction == "outgoing" {
		side = "buyer"
	}
	party := lowerObject(doc[side])
	if ref.PartnerTIN == "" {
		ref.PartnerTIN = field(doc, side+"tin", "partnertin")
	}
	if ref.PartnerName == "" {
		ref.PartnerName = field(party, "name")
	}
	for _, name := range []string{"totaldeliverysumwithvat", "totaldeliverysum", "totalsum", "contract_total_sum", "contractsum"} {
		if amount := strings.Trim(string(doc[name]), `"`); amount != "" && amount != "null" {
			return amount
		}
	}
	return ""
}

func (c *Connector) safeRef(ref DocumentRef, secrets ...string) DocumentRef {
	ref.Number = c.mask(ref.Number, secrets...)
	ref.PartnerName = c.mask(ref.PartnerName, secrets...)
	ref.PartnerTIN = c.mask(ref.PartnerTIN, secrets...)
	ref.Date = c.mask(ref.Date, secrets...)
	return ref
}

func (c *Connector) safeJSON(raw json.RawMessage, secrets ...string) json.RawMessage {
	var value any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&value) != nil {
		return nil
	}
	safe, _ := json.Marshal(c.safeValue(value, secrets))
	return safe
}

func (c *Connector) safeValue(value any, secrets []string) any {
	switch v := value.(type) {
	case string:
		return c.mask(v, secrets...)
	case []any:
		for i, item := range v {
			v[i] = c.safeValue(item, secrets)
		}
	case map[string]any:
		safe := make(map[string]any, len(v))
		for key, item := range v {
			switch strings.NewReplacer("-", "", "_", "").Replace(strings.ToLower(key)) {
			case "partnerauthorization", "partnertoken", "userkey", "userkeyexpiresat", "password":
				continue
			}
			safe[c.mask(key, secrets...)] = c.safeValue(item, secrets)
		}
		return safe
	}
	return value
}

func draftBody(kind string, payload json.RawMessage) (any, error) {
	if !supportedType(kind) {
		return nil, callError(catalog.CallInvalidRequest, "Unsupported Didox document type")
	}
	var props map[string]json.RawMessage
	if json.Unmarshal(payload, &props) != nil || len(props) == 0 {
		return nil, callError(catalog.CallInvalidRequest, "Provide a Didox document object")
	}
	if kind != "000" {
		return payload, nil
	}
	pdf, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(field(props, "pdf_base64"), "data:application/pdf;base64,"))
	if err != nil || len(pdf) > 10<<20 || !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		return nil, callError(catalog.CallInvalidRequest, "Provide a base64 PDF up to 10 MiB")
	}
	name, partner := field(props, "name"), field(props, "partner_tin")
	if strings.TrimSpace(name) == "" || !tinPattern.MatchString(partner) {
		return nil, callError(catalog.CallInvalidRequest, "Specify the document name and partner TIN or PINFL")
	}
	var data map[string]any
	if raw := props["data"]; len(raw) != 0 && json.Unmarshal(raw, &data) != nil {
		return nil, callError(catalog.CallInvalidRequest, "Provide an object in the PDF document data field")
	}
	if data == nil {
		data = make(map[string]any)
	}
	var doc map[string]any
	if existing, ok := data["Document"].(map[string]any); ok {
		doc = existing
	} else {
		doc = make(map[string]any)
	}
	doc["DocumentName"] = name
	if no := field(props, "number"); no != "" {
		doc["DocumentNo"] = no
	}
	if date := field(props, "date"); date != "" {
		doc["DocumentDate"] = date
	}
	data["Document"] = doc
	data["BuyerTin"] = partner
	return map[string]any{"document": "data:application/pdf;base64," + base64.StdEncoding.EncodeToString(pdf), "data": data}, nil
}

func (c *Connector) saveDraft(ctx context.Context, s Session, kind, id string, payload json.RawMessage) (DocumentRef, error) {
	body, err := draftBody(kind, payload)
	if err != nil {
		return DocumentRef{}, err
	}
	var locale string
	if id == "" {
		if c.config.Connections == nil {
			return DocumentRef{}, callError(catalog.CallUnavailable, "Didox connection storage is unavailable")
		}
		conn, creds, err := c.config.Connections.Get(ctx, s.TenantID, s.ConnectionID)
		if err != nil || conn.Kind != Kind {
			return DocumentRef{}, callError(catalog.CallUnauthorized, "Reconnect the Didox company in Integrations")
		}
		p, err := parseCredentials(creds)
		if err != nil {
			return DocumentRef{}, err
		}
		locale = p.Locale
	} else {
		doc, err := c.requestDocument(ctx, s, id, 1)
		if err != nil {
			return DocumentRef{}, err
		}
		if doc.Ref.Direction != "outgoing" || doc.Ref.Status != StatusDraft || doc.Ref.DocType != kind {
			return DocumentRef{}, callError(catalog.CallInvalidRequest, "Only an outgoing draft of the same type can be updated")
		}
		locale = doc.Locale
	}
	path := "/v1/documents/" + kind + "/create/" + locale
	if id != "" {
		path = "/v1/documents/" + id + "/update/" + kind + "/" + locale
	}
	res, creds, err := c.authorized(ctx, s.TenantID, s.ConnectionID, request{
		method: http.MethodPost, path: path, body: body, mutation: id == "", retry: id != "",
	})
	if err != nil {
		return DocumentRef{}, err
	}
	type draft struct {
		ID      string `json:"_id"`
		Created string `json:"created_date"`
		Pending struct {
			JSON json.RawMessage `json:"document_json"`
		} `json:"pending_document"`
	}
	var reply struct {
		draft
		Data draft `json:"data"`
	}
	if json.Unmarshal(res.body, &reply) != nil {
		return DocumentRef{}, callError(catalog.CallOutcomeUnknown, "Didox did not confirm the draft")
	}
	saved := reply.draft
	if saved.ID == "" {
		saved = reply.Data
	}
	if !ValidDocumentID(saved.ID) || (id != "" && !strings.EqualFold(id, saved.ID)) {
		return DocumentRef{}, callError(catalog.CallOutcomeUnknown, "Didox did not confirm the draft ID")
	}
	ref := DocumentRef{ID: saved.ID, DocType: kind, Direction: "outgoing", Status: StatusDraft, UpdatedAt: parseDidoxTime(saved.Created)}
	enrich(&ref, saved.Pending.JSON)
	return c.safeRef(ref, creds["password"], creds[userKey], creds[expiresAt]), nil
}

func (c *Connector) Print(ctx context.Context, s Session, id, locale, format string) ([]byte, error) {
	if !ValidDocumentID(id) || (format != "pdf" && format != "html") || (locale != "ru" && locale != "uz") {
		return nil, callError(catalog.CallInvalidRequest, "Invalid Didox print request")
	}
	res, _, err := c.authorized(ctx, s.TenantID, s.ConnectionID, request{method: http.MethodGet, path: "/v1/documents/view/" + id + "/" + format + "/" + locale, retry: true})
	if err != nil {
		return nil, err
	}
	if format == "pdf" && !bytes.HasPrefix(res.body, []byte("%PDF-")) {
		return nil, callError(catalog.CallUnavailable, "Didox did not return a PDF")
	}
	return res.body, nil
}

func refused(err error) bool {
	var failure *catalog.CallError
	return errors.As(err, &failure) && failure.Code == catalog.CallUnauthorized
}
