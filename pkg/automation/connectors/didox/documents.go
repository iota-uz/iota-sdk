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
	"github.com/shopspring/decimal"

	"github.com/iota-uz/iota-sdk/pkg/automation/catalog"
	"github.com/iota-uz/iota-sdk/pkg/automation/code"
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
	Signature   json.RawMessage `json:"signature"`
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

type documentSigner struct {
	TIN   string `json:"taxId"`
	PINFL string `json:"pinfl"`
	Name  string `json:"fullName"`
}

type Document struct {
	signers  []documentSigner
	Ref      DocumentRef
	Data     json.RawMessage
	Amount   string
	Locale   string
	toSign   json.RawMessage
	original json.RawMessage
}

type Session struct {
	TenantID     uuid.UUID `json:"TenantID"`
	ConnectionID uuid.UUID `json:"ConnectionID"`
}

var errOwnerRequired = errors.New("missing document direction from Didox")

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
	if owner < 0 && envelope.Data.Document.Owner == nil && envelope.Data.Document.DocType != "" {
		return Document{}, errOwnerRequired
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
	signatures := envelope.Data.Document.Signature
	var encoded string
	if json.Unmarshal(signatures, &encoded) == nil && encoded != "" {
		signatures = json.RawMessage(encoded)
	}
	var signers []documentSigner
	_ = json.Unmarshal(signatures, &signers)
	for i := range signers {
		signers[i].Name = c.mask(signers[i].Name, secrets...)
	}
	return Document{signers: signers, Ref: c.safeRef(ref, secrets...), Data: c.safeJSON(data, secrets...), Amount: c.mask(amount, secrets...), Locale: p.Locale,
		toSign: envelope.Data.ToSign, original: data}, nil
}

func (c *Connector) GetDocument(ctx context.Context, s Session, id string) (Document, error) {
	doc, err := c.requestDocument(ctx, s, id, -1)
	if !errors.Is(err, errOwnerRequired) {
		return doc, err
	}
	doc, err = c.requestDocument(ctx, s, id, 0)
	var failure *catalog.CallError
	if errors.As(err, &failure) && failure.Code == catalog.CallInvalidRequest {
		return c.requestDocument(ctx, s, id, 1)
	}
	return doc, err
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
	for _, section := range []map[string]json.RawMessage{doc, details} {
		if amount, ok := amountOf(section, "totaldeliverysumwithvat", "totaldeliverysum", "totalsum", "contract_total_sum", "contractsum"); ok {
			return amount.String()
		}
	}
	return productTotal(doc)
}

func amountOf(obj map[string]json.RawMessage, keys ...string) (decimal.Decimal, bool) {
	for _, key := range keys {
		raw := strings.Trim(string(obj[key]), `"`)
		// Do not expand arbitrary exponents from a provider into display strings.
		if len(raw) <= 32 && !strings.ContainsAny(raw, "eE") {
			if value, err := decimal.NewFromString(raw); err == nil {
				return value, true
			}
		}
	}
	return decimal.Zero, false
}

func productTotal(doc map[string]json.RawMessage) string {
	for _, key := range []string{"productlist", "products"} {
		raw := doc[key]
		var lines []json.RawMessage
		if json.Unmarshal(raw, &lines) != nil {
			_ = json.Unmarshal(lowerObject(raw)["products"], &lines)
		}
		if len(lines) == 0 {
			continue
		}
		total := decimal.Zero
		for _, raw := range lines {
			line := lowerObject(raw)
			amount, ok := amountOf(line, "deliverysumwithvat", "totalsum", "deliverysum")
			if !ok {
				return ""
			}
			total = total.Add(amount)
		}
		return total.String()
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
	safe, err := json.Marshal(c.safeValue(value, c.masker(secrets...)))
	if err != nil {
		return nil
	}
	return safe
}

func (c *Connector) safeValue(value any, masker code.Masker) any {
	switch v := value.(type) {
	case string:
		return masker.Mask(v)
	case json.Number:
		if value := masker.Mask(v.String()); value != v.String() {
			return value
		}
	case []any:
		for i, item := range v {
			v[i] = c.safeValue(item, masker)
		}
	case map[string]any:
		safe := make(map[string]any, len(v))
		for key, item := range v {
			switch strings.NewReplacer("-", "", "_", "").Replace(strings.ToLower(key)) {
			case "partnerauthorization", "partnertoken", "userkey", "userkeyexpiresat", "password":
				continue
			}
			safe[masker.Mask(key)] = c.safeValue(item, masker)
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
		method: http.MethodPost, path: path, body: body, mutation: id == "", retry: true,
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
	res, creds, err := c.authorized(ctx, s.TenantID, s.ConnectionID, request{method: http.MethodGet, path: "/v1/documents/view/" + id + "/" + format + "/" + locale, retry: true})
	if err != nil {
		return nil, err
	}
	if format == "pdf" && !bytes.HasPrefix(res.body, []byte("%PDF-")) {
		return nil, callError(catalog.CallUnavailable, "Didox did not return a PDF")
	}
	if raw := string(res.body); c.mask(raw, creds["password"], creds[userKey], creds[expiresAt]) != raw {
		return nil, callError(catalog.CallUnavailable, "Could not show the Didox print form")
	}
	return res.body, nil
}

func refused(err error) bool {
	var failure *catalog.CallError
	return errors.As(err, &failure) && failure.Code == catalog.CallUnauthorized
}
