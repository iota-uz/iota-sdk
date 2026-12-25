package didox

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/automation/catalog"
	"github.com/iota-uz/iota-sdk/pkg/automation/connectors"
	"github.com/iota-uz/iota-sdk/pkg/automation/engine"
)

type memoryConnection struct {
	mu    sync.Mutex
	conn  connectors.Connection
	creds connectors.Credentials
}

type deadlineConnection struct {
	*memoryConnection
	deadline time.Time
}

func (m *deadlineConnection) UpdateCredentials(ctx context.Context, tenant, id uuid.UUID, fn func(connectors.Connection, connectors.Credentials) (*connectors.CredentialChange, error)) (connectors.Connection, connectors.Credentials, error) {
	m.deadline, _ = ctx.Deadline()
	return m.memoryConnection.UpdateCredentials(ctx, tenant, id, fn)
}

func TestReconciliationBoundsCredentialTransaction(t *testing.T) {
	c, store, session, now := setup(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	store.creds[userKey] = "cached"
	store.creds[expiresAt] = now.Add(tokenTTL).Format(time.RFC3339)
	observed := &deadlineConnection{memoryConnection: store}
	c.config.Connections = observed
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	deadline, _ := ctx.Deadline()

	_, err := c.token(context.WithValue(ctx, reconciliationContextKey{}, true), session.TenantID, session.ConnectionID, "", false)
	require.NoError(t, err)
	assert.Equal(t, deadline, observed.deadline)

	_, err = c.token(ctx, session.TenantID, session.ConnectionID, "", false)
	require.NoError(t, err)
	assert.True(t, observed.deadline.After(deadline))
}

func (m *memoryConnection) Get(_ context.Context, tenant, id uuid.UUID) (connectors.Connection, connectors.Credentials, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.conn.TenantID != tenant || m.conn.ID != id {
		return connectors.Connection{}, nil, connectors.ErrNotFound
	}
	return m.conn, maps.Clone(m.creds), nil
}

func (m *memoryConnection) UpdateCredentials(_ context.Context, tenant, id uuid.UUID, fn func(connectors.Connection, connectors.Credentials) (*connectors.CredentialChange, error)) (connectors.Connection, connectors.Credentials, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.conn.TenantID != tenant || m.conn.ID != id {
		return connectors.Connection{}, nil, connectors.ErrNotFound
	}
	change, err := fn(m.conn, maps.Clone(m.creds))
	if err != nil {
		return connectors.Connection{}, nil, err
	}
	if change != nil {
		m.conn.Version++
		if change.Status != "" {
			m.conn.Status, m.conn.StatusReason = change.Status, change.StatusReason
		}
		if change.Credentials != nil {
			m.creds = maps.Clone(change.Credentials)
		}
	}
	return m.conn, maps.Clone(m.creds), nil
}

const documentID = "11F092E3428D10C68F7B1E0008000075"

func setup(t *testing.T, h http.HandlerFunc) (*Connector, *memoryConnection, Session, *time.Time) {
	t.Helper()
	s := Session{uuid.New(), uuid.New()}
	m := &memoryConnection{conn: connectors.Connection{ID: s.ConnectionID, TenantID: s.TenantID, Kind: Kind, Version: 1, Status: connectors.StatusConnected},
		creds: connectors.Credentials{"tin": "302936161", "auth": "password", "password": "test-password", "locale": "ru"}}
	clock := time.Date(2026, 12, 7, 8, 0, 0, 0, time.UTC)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "partner-secret", r.Header.Get("Partner-Authorization"))
		h(w, r)
	}))
	t.Cleanup(server.Close)
	c := New(Config{Platform: PlatformConfig{BaseURL: server.URL, PartnerToken: "partner-secret"}, Connections: m, Now: func() time.Time { return clock }})
	return c, m, s, &clock
}

func TestPollRefusalStopsPasswordAttempts(t *testing.T) {
	for _, tc := range []struct {
		code   int
		status connectors.ConnectionStatus
		reason string
	}{
		{422, connectors.StatusNeedsReauth, "didox_reauth"},
		{423, connectors.StatusError, "account_locked"},
		{429, connectors.StatusError, "account_locked"},
	} {
		t.Run(fmt.Sprint(tc.code), func(t *testing.T) {
			var calls atomic.Int32
			c, store, s, _ := setup(t, func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "/v1/auth/302936161/password/ru", r.URL.Path)
				calls.Add(1)
				w.WriteHeader(tc.code)
				_, _ = io.WriteString(w, `{"message":"refused test-password partner-secret"}`)
			})
			ctx := t.Context()
			conn, creds, err := store.Get(ctx, s.TenantID, s.ConnectionID)
			require.NoError(t, err)
			prev := json.RawMessage(`{"day":"2026-12-07","company":"302936161"}`)
			var group sync.WaitGroup
			for range 8 {
				group.Add(1)
				go func() {
					defer group.Done()
					events, next, err := c.Poll(ctx, conn, creds, prev)
					assert.NoError(t, err)
					assert.Empty(t, events)
					assert.JSONEq(t, string(prev), string(next))
				}()
			}
			group.Wait()
			changed, _, err := store.Get(ctx, s.TenantID, s.ConnectionID)
			require.NoError(t, err)
			assert.Equal(t, tc.status, changed.Status)
			assert.Equal(t, tc.reason, changed.StatusReason)
			assert.Equal(t, int32(1), calls.Load())
			_, err = c.CheckSavedCredentials(ctx, s.TenantID, s.ConnectionID)
			require.ErrorIs(t, err, connectors.ErrNeedsReauth)
			assert.Equal(t, int32(1), calls.Load())
		})
	}
}

func TestCachedCompanyTokenIsRefreshedOnceAfter401(t *testing.T) {
	var logins, company, documents atomic.Int32
	c, store, s, clock := setup(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/auth/302936161/password/ru":
			logins.Add(1)
			_, _ = io.WriteString(w, `{"token":"personal-token","name":"Test Person"}`)
		case "/v1/auth/company/111111111/login/ru":
			company.Add(1)
			assert.Equal(t, "personal-token", r.Header.Get("User-Key"))
			_, _ = io.WriteString(w, `{"token":"company-token","name":"Test Company"}`)
		case "/v1/documents/" + documentID:
			documents.Add(1)
			if r.Header.Get("User-Key") == "expired-early" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			assert.Equal(t, "company-token", r.Header.Get("User-Key"))
			_, _ = fmt.Fprintf(w, `{"data":{"document":{"doc_id":%q,"doctype":"005","doc_status":2,"owner":0},"json":{"test":true,"password":"test-password","echo":"company-token and partner-secret"}}}`, documentID)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	store.creds["company_tin"] = "111111111"
	store.creds[userKey] = "expired-early"
	store.creds[expiresAt] = clock.Add(time.Hour).Format(time.RFC3339)
	doc, err := c.GetDocument(t.Context(), s, documentID)
	require.NoError(t, err)
	assert.JSONEq(t, `{"test":true,"echo":"*** and ***"}`, string(doc.Data))
	assert.Equal(t, int32(1), logins.Load())
	assert.Equal(t, int32(1), company.Load())
	assert.Equal(t, int32(2), documents.Load())
	_, err = c.GetDocument(t.Context(), s, documentID)
	require.NoError(t, err)
	assert.Equal(t, int32(1), logins.Load())
	_, err = c.GetDocument(t.Context(), Session{uuid.New(), s.ConnectionID}, documentID)
	require.ErrorIs(t, err, connectors.ErrNotFound)
	assert.Equal(t, int32(3), documents.Load())
}

func TestEimzoExpiryDoesNotAttemptBackgroundLogin(t *testing.T) {
	var calls atomic.Int32
	c, store, s, clock := setup(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	})
	store.creds["auth"] = "eimzo"
	store.creds[userKey] = "expired"
	store.creds[expiresAt] = clock.Format(time.RFC3339)
	_, err := c.GetDocument(t.Context(), s, documentID)
	require.Error(t, err)
	conn, _, err := store.Get(t.Context(), s.TenantID, s.ConnectionID)
	require.NoError(t, err)
	assert.Equal(t, connectors.StatusNeedsReauth, conn.Status)
	assert.Zero(t, calls.Load())
}

func TestPollBaselinesAndPublishesTransitionsOnce(t *testing.T) {
	var phase atomic.Int32
	c, store, s, clock := setup(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v2/documents", r.URL.Path)
		q := r.URL.Query()
		assert.Equal(t, "100", q.Get("limit"))
		assert.Equal(t, "2026-12-06", q.Get("dateFromUpdated"))
		assert.Equal(t, "000,002,005,007", q.Get("doctype"))
		owner := q.Get("owner")
		var items []string
		row := func(id, kind string, code int, updated int64) string {
			return fmt.Sprintf(`{"doc_id":%q,"doctype":%q,"doc_status":%d,"owner":%s,"updated_unix":%d}`, id, kind, code, owner, updated)
		}
		now := time.Date(2026, 12, 7, 8, 0, 0, 0, time.UTC).Unix()
		if owner == "0" {
			items = append(items, row("existing", "005", 2, now), row("cancel", "000", 2, now))
			if phase.Load() > 0 {
				items = append(items, row("new-incoming", "007", 2, now+1), row("outside-scope", "041", 2, now+1))
				items[1] = row("cancel", "000", 5, now+1)
			}
		} else {
			codes := []int{1, 1}
			if phase.Load() > 0 {
				codes = []int{3, 4}
			}
			items = append(items, row("signed", "002", codes[0], now+int64(phase.Load())), row("rejected", "005", codes[1], now+int64(phase.Load())))
			if phase.Load() > 0 {
				items = append(items, row("fast-signed", "005", 3, now+1), row("fast-rejected", "002", 4, now+1),
					row("fast-cancelled", "007", 5, now+1), row("historical", "005", 3, now-1))
			}
		}
		_, _ = fmt.Fprintf(w, `{"data":[%s],"total":%d}`, strings.Join(items, ","), len(items))
	})
	store.creds[userKey] = "cached"
	store.creds[expiresAt] = clock.Add(tokenTTL).Format(time.RFC3339)
	call := func(raw json.RawMessage) ([]engine.InboundEvent, json.RawMessage) {
		conn, creds, err := store.Get(t.Context(), s.TenantID, s.ConnectionID)
		require.NoError(t, err)
		events, next, err := c.Poll(t.Context(), conn, creds, raw)
		require.NoError(t, err)
		return events, next
	}
	first, cur := call(nil)
	require.Empty(t, first)
	phase.Add(1)
	next, cur := call(cur)
	require.Len(t, next, 7)
	want := map[string]string{
		"new-incoming": EventReceived, "signed": EventSigned, "rejected": EventRejected, "cancel": EventCancelled,
		"fast-signed": EventSigned, "fast-rejected": EventRejected, "fast-cancelled": EventCancelled,
	}
	for _, ev := range next {
		var payload DocumentEventPayload
		require.NoError(t, json.Unmarshal(ev.Payload, &payload))
		assert.Equal(t, want[payload.Document.ID], ev.Event)
		delete(want, payload.Document.ID)
		assert.Equal(t, s.ConnectionID.String()+":"+payload.Document.ID, ev.Subject.Key)
		assert.Equal(t, s.ConnectionID.String(), payload.Connection)
		assert.Equal(t, fmt.Sprintf("%s:%d:%d", payload.Document.ID, payload.Document.StatusCode, payload.Document.UpdatedAt.Unix()), ev.DedupKey)
		if ev.Event == EventReceived || strings.HasPrefix(payload.Document.ID, "fast-") {
			assert.Nil(t, payload.PrevStatus)
		} else {
			assert.NotNil(t, payload.PrevStatus)
		}
	}
	assert.Empty(t, want)
	repeated, _ := call(cur)
	assert.Empty(t, repeated)
}

func TestCreateDraftLostResponseIsNeverReplayed(t *testing.T) {
	var calls atomic.Int32
	c, store, s, clock := setup(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/documents/005/create/ru", r.URL.Path)
		calls.Add(1)
		conn, _, err := w.(http.Hijacker).Hijack()
		assert.NoError(t, err)
		if err == nil {
			_ = conn.Close()
		}
	})
	store.creds[userKey] = "cached"
	store.creds[expiresAt] = clock.Add(tokenTTL).Format(time.RFC3339)
	cn := catalog.ConnectionInfo{Kind: Kind, ID: s.ConnectionID.String()}
	node := c.Nodes()[0].(catalog.CallNode)
	assert.False(t, node.Idempotent())
	_, err := node.Execute(t.Context(), catalog.CallInput{TenantID: s.TenantID, Connection: &cn,
		Params: map[string]any{"doctype": "005", "payload": map[string]any{"ActDoc": map[string]any{"ActNo": "12"}}}})
	var callErr *catalog.CallError
	require.ErrorAs(t, err, &callErr)
	assert.Equal(t, catalog.CallOutcomeUnknown, callErr.Code)
	assert.Equal(t, int32(1), calls.Load())
}

func TestReferenceCatalogsAreCachedByLanguageForADay(t *testing.T) {
	var calls atomic.Int32
	c, store, s, clock := setup(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/banks/all", r.URL.Path)
		calls.Add(1)
		_, _ = io.WriteString(w, `[{"bankId":"00527","name":"Test"}]`)
	})
	store.creds[userKey] = "cached"
	store.creds[expiresAt] = clock.Add(72 * time.Hour).Format(time.RFC3339)
	data, err := c.ReferenceData(t.Context(), s, Banks)
	require.NoError(t, err)
	assert.JSONEq(t, `[{"bankId":"00527","name":"Test"}]`, string(data))
	data[0] = '!'
	*clock = clock.Add(23 * time.Hour)
	again, err := c.ReferenceData(t.Context(), s, Banks)
	require.NoError(t, err)
	assert.Equal(t, byte('['), again[0])
	assert.Equal(t, int32(1), calls.Load())
	*clock = clock.Add(time.Hour)
	_, err = c.ReferenceData(t.Context(), s, Banks)
	require.NoError(t, err)
	assert.Equal(t, int32(2), calls.Load())
}

type captureUploads struct {
	tenant uuid.UUID
	id     uuid.UUID
	body   []byte
}

func (u *captureUploads) SavePDF(_ context.Context, tenant uuid.UUID, _ string, data []byte) (uuid.UUID, error) {
	u.tenant, u.body = tenant, data
	return u.id, nil
}

func TestDraftNodesAndPDFUseDidoxWireFormat(t *testing.T) {
	var current atomic.Int32
	var updates atomic.Int32
	pdf := []byte("%PDF-1.4\n")
	c, store, session, now := setup(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "cached", r.Header.Get("User-Key"))
		switch r.URL.Path {
		case "/v1/documents/000/create/ru", "/v1/documents/" + documentID + "/update/000/ru":
			assert.Equal(t, http.MethodPost, r.Method)
			raw, err := io.ReadAll(r.Body)
			if !assert.NoError(t, err) {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			assert.JSONEq(t, `{"data":{"BuyerTin":"111111111","Document":{"DocumentName":"Transfer","DocumentNo":"25"}},"document":"data:application/pdf;base64,JVBERi0xLjQK"}`, string(raw))
			if strings.Contains(r.URL.Path, "/update/") {
				updates.Add(1)
				_, _ = fmt.Fprintf(w, `{"data":{"_id":%q,"created_date":"2026-12-07 09:15:00","pending_document":{"document_json":{"document":{"documentno":"25"},"buyertin":"111111111"}}}}`, documentID)
				return
			}
			_, _ = fmt.Fprintf(w, `{"_id":%q,"created_date":"2026-12-07 09:15:00","pending_document":{"document_json":{"document":{"documentno":"25"},"buyertin":"111111111"}}}`, documentID)
		case "/v1/documents/" + documentID:
			if owner := r.URL.Query().Get("owner"); owner != "" {
				assert.Equal(t, "1", owner)
			}
			_, _ = fmt.Fprintf(w, `{"data":{"document":{"doc_id":%q,"doctype":"000","doc_status":%d,"owner":1},"json":{"code":9007199254740993}}}`, documentID, current.Load())
		case "/v1/documents/view/" + documentID + "/pdf/uz":
			_, _ = w.Write(pdf)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	store.creds[userKey] = "cached"
	store.creds[expiresAt] = now.Add(tokenTTL).Format(time.RFC3339)
	uploads := &captureUploads{id: uuid.New()}
	c.config.Uploads = uploads
	conn := &catalog.ConnectionInfo{Kind: Kind, ID: session.ConnectionID.String()}
	call := func(index int, params map[string]any) (catalog.CallResult, error) {
		return c.Nodes()[index].(catalog.CallNode).Execute(t.Context(), catalog.CallInput{
			TenantID: session.TenantID, Connection: conn, Params: params,
		})
	}
	fields := map[string]any{"doctype": "000", "payload": map[string]any{
		"name": "Transfer", "partner_tin": "111111111", "number": "25", "pdf_base64": "JVBERi0xLjQK",
	}}
	created, err := call(0, fields)
	require.NoError(t, err)
	require.Equal(t, "done", created.Outcome)
	assert.Equal(t, documentID, created.Output["document"].(map[string]any)["id"])
	fetched, err := call(2, map[string]any{"document_id": documentID})
	require.NoError(t, err)
	assert.Equal(t, json.Number("9007199254740993"), fetched.Output["data"].(map[string]any)["code"])
	fields["document_id"] = documentID
	updated, err := call(1, fields)
	require.NoError(t, err)
	assert.Equal(t, created, updated)
	current.Store(1)
	_, err = call(1, fields)
	var failure *catalog.CallError
	require.ErrorAs(t, err, &failure)
	assert.Equal(t, catalog.CallInvalidRequest, failure.Code)
	assert.Equal(t, int32(1), updates.Load())
	output, err := call(3, map[string]any{"document_id": documentID, "locale": "uz"})
	require.NoError(t, err)
	assert.Equal(t, uploads.id.String(), output.Output["upload_id"])
	assert.Equal(t, json.Number(strconv.Itoa(len(pdf))), output.Output["size"])
	assert.Equal(t, session.TenantID, uploads.tenant)
	assert.Equal(t, pdf, uploads.body)
}

func TestSubmitRequiresCurrentRevisionToRecordCompletedDecision(t *testing.T) {
	c, store, session, now := setup(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/documents/"+documentID, r.URL.Path)
		assert.Equal(t, http.MethodGet, r.Method)
		_, _ = fmt.Fprintf(w, `{"data":{"document":{"doc_id":%q,"doctype":"005","doc_status":3,"owner":0},"json":{"amount":20}}}`, documentID)
	})
	store.creds[userKey] = "cached"
	store.creds[expiresAt] = now.Add(tokenTTL).Format(time.RFC3339)
	_, err := c.submitSignature(t.Context(), session, documentID, SignatureInput{Action: "accept", Revision: "old"})
	var failure *catalog.CallError
	require.ErrorAs(t, err, &failure)
	assert.Equal(t, DocumentChangedMessage, failure.Message)

	doc, err := c.requestDocument(t.Context(), session, documentID, 0)
	require.NoError(t, err)
	out, err := c.submitSignature(t.Context(), session, documentID, SignatureInput{Action: "accept", Revision: doc.Revision(), Reconcile: true})
	require.NoError(t, err)
	assert.True(t, out.Reconciled)
	assert.Equal(t, StatusSigned, out.Document.Status)
}

func TestPollRetainsAwaitingPartnerAcrossDays(t *testing.T) {
	var signed atomic.Bool
	when := time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)
	c, store, s, clock := setup(t, func(w http.ResponseWriter, r *http.Request) {
		if signed.Load() && r.URL.Query().Get("owner") == "1" {
			_, _ = fmt.Fprintf(w, `{"data":[{"doc_id":"pending","doctype":"005","doc_status":3,"owner":1,"updated_unix":%d}]}`, when.Unix())
			return
		}
		_, _ = io.WriteString(w, `{"data":[]}`)
	})
	*clock = when
	store.creds[userKey] = "cached"
	store.creds[expiresAt] = when.Add(time.Hour).Format(time.RFC3339)
	conn, creds, err := store.Get(t.Context(), s.TenantID, s.ConnectionID)
	require.NoError(t, err)
	old, err := json.Marshal(cursor{Day: "2026-12-10", Company: creds["tin"], Documents: map[string]observation{
		"pending": {Code: 1, Updated: when.AddDate(0, 0, -4).Unix()},
	}})
	require.NoError(t, err)
	events, next, err := c.Poll(t.Context(), conn, creds, old)
	require.NoError(t, err)
	require.Empty(t, events)
	signed.Store(true)
	events, next, err = c.Poll(t.Context(), conn, creds, next)
	require.NoError(t, err)
	require.Len(t, events, 1)
	assert.Equal(t, EventSigned, events[0].Event)
	events, _, err = c.Poll(t.Context(), conn, creds, next)
	require.NoError(t, err)
	assert.Empty(t, events)
}

func TestPDFDraftPreservesLargeJSONNumbers(t *testing.T) {
	data, err := draftBody("000", json.RawMessage(`{"pdf_base64":"JVBERi0xLjQK","name":"Act","partner_tin":"111111111","data":{"nested":{"code":9007199254740993}}}`))
	require.NoError(t, err)
	raw, err := json.Marshal(data)
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"code":9007199254740993`)
}

func TestBERBudgetCountsConstructedChildren(t *testing.T) {
	sequence := []byte{0x30, 0x06, 0x02, 0x01, 1, 0x02, 0x01, 2}
	budget := berBudget{elements: 3}
	size, ok := berElement(sequence, 0, &budget)
	assert.True(t, ok)
	assert.Len(t, sequence, size)
	assert.Zero(t, budget.elements)
	budget.elements = 2
	_, ok = berElement(sequence, 0, &budget)
	assert.False(t, ok)
}

func TestBERBudgetLimitsIndefiniteLengthScanning(t *testing.T) {
	sequence := []byte{0x30, 0x80, 0x02, 0x01, 1, 0x02, 0x01, 2, 0x00, 0x00}
	require.True(t, boundedBER(sequence))
	budget := berBudget{elements: 3, scanBytes: 6}
	_, ok := berElement(sequence, 0, &budget)
	assert.False(t, ok)
}

func TestCheckDisabledConnectionVerifiesCachedToken(t *testing.T) {
	c, store, s, clock := setup(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v2/documents/statistics/all", r.URL.Path)
		assert.Equal(t, "cached", r.Header.Get("User-Key"))
		_, _ = io.WriteString(w, `{"data":[]}`)
	})
	store.conn.Status = connectors.StatusDisabled
	store.creds[userKey] = "cached"
	store.creds[expiresAt] = clock.Add(time.Hour).Format(time.RFC3339)
	_, err := c.CheckSavedCredentials(t.Context(), s.TenantID, s.ConnectionID)
	require.NoError(t, err)
	assert.Equal(t, connectors.StatusDisabled, store.conn.Status)
	_, err = c.GetDocument(t.Context(), s, documentID)
	require.Error(t, err)
}
