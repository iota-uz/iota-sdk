package didox

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/iota-uz/iota-sdk/pkg/automation/catalog"
	"github.com/iota-uz/iota-sdk/pkg/automation/connectors"
	"github.com/iota-uz/iota-sdk/pkg/automation/engine"
	"github.com/iota-uz/iota-sdk/pkg/automation/expr"
	"github.com/iota-uz/iota-sdk/pkg/automation/graph"
)

const (
	EventReceived  = "didox.document_received"
	EventSigned    = "didox.document_signed"
	EventRejected  = "didox.document_rejected"
	EventCancelled = "didox.document_cancelled"
)

var documentFields = expr.Fields{
	{Name: "id", Field: expr.StringField}, {Name: "doctype", Field: expr.StringField},
	{Name: "direction", Field: expr.StringField}, {Name: "status", Field: expr.StringField},
	{Name: "status_code", Field: expr.IntField}, {Name: "number", Field: expr.StringField},
	{Name: "date", Field: expr.StringField}, {Name: "partner_tin", Field: expr.StringField},
	{Name: "partner_name", Field: expr.StringField}, {Name: "updated_at", Field: expr.StringField},
}

type triggerSource struct{}

func (triggerSource) Requires() []catalog.ConnectorKind { return []catalog.ConnectorKind{Kind} }

func (triggerSource) Events() []graph.EventSpec {
	payload := expr.Fields{
		{Name: "connection", Field: expr.StringField},
		{Name: "document", Field: expr.ObjectOf(documentFields)},
		{Name: "prev_status", Field: expr.OptionalOf(expr.StringField)},
	}
	return []graph.EventSpec{
		{Key: EventReceived, Title: "Didox document received", Subject: SubjectEntity, Group: "Didox", Payload: payload},
		{Key: EventSigned, Title: "Didox document signed by partner", Subject: SubjectEntity, Group: "Didox", Payload: payload},
		{Key: EventRejected, Title: "Didox document rejected", Subject: SubjectEntity, Group: "Didox", Payload: payload},
		{Key: EventCancelled, Title: "Didox document cancelled", Subject: SubjectEntity, Group: "Didox", Payload: payload},
	}
}

func (c *Connector) Triggers() []catalog.TriggerSource {
	return []catalog.TriggerSource{triggerSource{}}
}

func (c *Connector) Interval(connectors.Connection) time.Duration {
	if c.config.Platform.PollInterval <= 0 {
		return 2 * time.Minute
	}
	return max(time.Minute, c.config.Platform.PollInterval)
}

type cursor struct {
	Day       string                 `json:"day"`
	Company   string                 `json:"company"`
	Baseline  int64                  `json:"baseline"`
	Documents map[string]observation `json:"documents"`
}

type observation struct {
	Code    int   `json:"s"`
	Updated int64 `json:"t"`
}

func (c *Connector) Poll(ctx context.Context, conn connectors.Connection, creds connectors.Credentials, raw json.RawMessage) ([]engine.InboundEvent, json.RawMessage, error) {
	if conn.Status != connectors.StatusConnected {
		return nil, raw, nil
	}
	p, err := parseCredentials(creds)
	if err != nil {
		return nil, raw, err
	}
	var prev cursor
	if len(raw) != 0 {
		if err := json.Unmarshal(raw, &prev); err != nil {
			return nil, raw, err
		}
	}
	day := c.config.Now().In(didoxTime)
	start := day
	initial := prev.Day == "" || prev.Company != p.company()
	baseline := day.Unix()
	if !initial {
		start, err = time.ParseInLocation(time.DateOnly, prev.Day, didoxTime)
		if err != nil {
			return nil, raw, err
		}
		baseline = prev.Baseline
		if baseline == 0 {
			baseline = start.Unix()
		}
	}
	from := start.AddDate(0, 0, -1).Format(time.DateOnly)
	next := cursor{Day: day.Format(time.DateOnly), Company: p.company(), Baseline: baseline, Documents: make(map[string]observation)}
	keepFrom := parseDidoxTime(day.AddDate(0, 0, -1).Format(time.DateOnly)).Unix()
	for id, seen := range prev.Documents {
		if !initial && (seen.Updated >= keepFrom || pendingObservation(seen.Code)) {
			next.Documents[id] = seen
		}
	}
	var events []engine.InboundEvent
	for _, owner := range []int{0, 1} {
		docs, err := c.list(ctx, Session{conn.TenantID, conn.ID}, owner, from)
		if err != nil {
			if refused(err) {
				return nil, raw, nil
			}
			return nil, raw, err
		}
		for _, doc := range docs {
			seen, known := prev.Documents[doc.ID]
			unix := doc.UpdatedAt.Unix()
			if known && seen.Updated > unix && !initial {
				continue
			}
			if unix >= keepFrom || pendingObservation(doc.StatusCode) {
				next.Documents[doc.ID] = observation{Code: doc.StatusCode, Updated: unix}
			} else {
				delete(next.Documents, doc.ID)
			}
			if initial || (!known && unix < baseline) {
				continue
			}
			key, prior := transition(doc, seen, known)
			if key == "" {
				continue
			}
			payload, err := json.Marshal(DocumentEventPayload{Connection: conn.ID.String(), Document: doc, PrevStatus: prior})
			if err != nil {
				return nil, raw, err
			}
			events = append(events, engine.InboundEvent{TenantID: conn.TenantID, ConnectionID: conn.ID.String(), Event: key,
				DedupKey: fmt.Sprintf("%s:%d:%d", doc.ID, doc.StatusCode, unix),
				Subject:  DocumentSubject(conn.ID.String(), doc.ID), Payload: payload, OccurredAt: doc.UpdatedAt})
		}
	}
	state, err := json.Marshal(next)
	if len(state) > connectors.MaxInboundBytes {
		return nil, raw, callError(catalog.CallUnavailable, "Didox polling cursor exceeded its storage limit")
	}
	return events, state, err
}

func pendingObservation(code int) bool {
	return code == 0 || code == 1 || code == 2
}

func DocumentSubject(connection, id string) engine.SubjectRef {
	return engine.SubjectRef{Entity: SubjectEntity, Key: connection + ":" + id}
}

func transition(doc DocumentRef, seen observation, known bool) (string, *Status) {
	if !known && doc.Direction == "incoming" && doc.Status == StatusAwaitingUs {
		return EventReceived, nil
	}
	var prior *Status
	if known {
		status := normalizeStatus(doc.DocType, seen.Code)
		if status == doc.Status {
			return "", nil
		}
		prior = &status
	}
	switch {
	case doc.Status == StatusCancelled:
		return EventCancelled, prior
	case doc.Direction == "outgoing" && doc.Status == StatusSigned:
		return EventSigned, prior
	case doc.Direction == "outgoing" && doc.Status == StatusRejected:
		return EventRejected, prior
	default:
		return "", nil
	}
}

func (c *Connector) list(ctx context.Context, s Session, owner int, from string) ([]DocumentRef, error) {
	const limit = 100
	latest := make(map[string]DocumentRef)
	var order []string
	for page := 1; ; page++ {
		res, creds, err := c.authorized(ctx, s.TenantID, s.ConnectionID, request{method: http.MethodGet, path: "/v2/documents", retry: true,
			query: url.Values{"page": {strconv.Itoa(page)}, "limit": {"100"}, "owner": {strconv.Itoa(owner)},
				"doctype": {"000,002,005,007"}, "dateFromUpdated": {from}}})
		if err != nil {
			return nil, err
		}
		var batch struct {
			Data  []wireDocument `json:"data"`
			Next  *string        `json:"next_page_url"`
			Total int            `json:"total"`
		}
		if json.Unmarshal(res.body, &batch) != nil || batch.Data == nil {
			return nil, callError(catalog.CallUnavailable, "Invalid Didox documents response")
		}
		for _, record := range batch.Data {
			if !supportedType(record.DocType) {
				continue
			}
			doc, ok := record.ref(owner)
			if !ok || record.Updated <= 0 {
				return nil, callError(catalog.CallUnavailable, "A Didox document has no status or update timestamp")
			}
			previous, exists := latest[doc.ID]
			if !exists {
				order = append(order, doc.ID)
			}
			if !exists || !previous.UpdatedAt.After(doc.UpdatedAt) {
				latest[doc.ID] = c.safeRef(doc, creds["password"], creds[userKey], creds[expiresAt])
			}
		}
		if len(batch.Data) == 0 || (batch.Next == nil && (len(batch.Data) < limit || batch.Total > 0 && page*limit >= batch.Total)) {
			break
		}
	}
	docs := make([]DocumentRef, 0, len(order))
	for _, id := range order {
		docs = append(docs, latest[id])
	}
	return docs, nil
}

var _ engine.Poller = (*Connector)(nil)
