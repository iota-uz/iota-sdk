package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/iota-uz/iota-sdk/pkg/automation/catalog"
	"github.com/iota-uz/iota-sdk/pkg/automation/connectors"
	"github.com/iota-uz/iota-sdk/pkg/automation/expr"
	"github.com/iota-uz/iota-sdk/pkg/automation/graph"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/events"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

const opInbound = serrors.Op("automation.engine.inbound")

// Inbound publishes connector-originated events into the outbox of #1320 in tx: the engine's consumer
// starts triggers and wakes waits on them as on any native event.
type Inbound interface {
	Publish(ctx context.Context, tx pgx.Tx, ev InboundEvent) (published bool, err error) // false: duplicate DedupKey
	// Correlation finds the tenant of an open Await by token (platform credentials); false → closed or unknown.
	Correlation(ctx context.Context, token string) (tenantID uuid.UUID, ok bool, err error)
}

// InboundEvent is one event a connector received.
type InboundEvent struct {
	TenantID     uuid.UUID       // for a platform credential: resolved by the connector (correlation, own rules)
	ConnectionID string          // UUID or "platform:<kind>" (catalog.ConnectionInfo.ID of #1330)
	Event        string          // key of graph.EventSpec from the connector's TriggerSource.Events() (#1330)
	DedupKey     string          // provider id: update_id, Message-ID, wamid…; unique per (connection, event)
	Correlation  string          // optional: token of an open Await
	Subject      SubjectRef      // usually {Entity: "conversation", Key: "<connection_id>:<chat>"}
	Payload      json.RawMessage // validated against the event payload schema; ≤ Limits.PayloadBytes
	OccurredAt   time.Time
	// BySelf marks a message the connector sent itself (its own bot, its own mailbox): event.by_self.
	// Triggers do not start on it unless include_self.
	BySelf bool
}

// Errors of Inbound.Publish.
var (
	ErrInboundInvalid = errors.New("automation: inbound event is invalid")
)

// ErrWebhookRetry is what a WebhookReceiver's Handle wraps a failure in that the provider should repeat
// (a lookup that failed, a handler that may succeed next time): the answer is 503, not 400, so the
// provider redelivers the update.
var ErrWebhookRetry = errors.New("automation: the webhook update is to be redelivered")

// Inbound is the engine's Inbound.
func (r *Runtime) Inbound() Inbound { return &inbound{r: r, specs: map[string]*graph.JSONValidator{}} }

type inbound struct {
	r     *Runtime
	mu    sync.Mutex
	specs map[string]*graph.JSONValidator // event key → its payload validator
}

func (in *inbound) connector(ev InboundEvent) string {
	if kind, ok := strings.CutPrefix(ev.ConnectionID, catalog.PlatformPrefix); ok {
		return kind
	}
	if k, _, ok := strings.Cut(ev.Event, "."); ok {
		return k
	}
	return "unknown"
}

// validator is the payload schema of an event, compiled once.
func (in *inbound) validator(spec graph.EventSpec) (*graph.JSONValidator, error) {
	in.mu.Lock()
	defer in.mu.Unlock()
	if p, ok := in.specs[spec.Key]; ok {
		return p, nil
	}
	p, err := graph.NewJSONValidator(spec.Payload.JSONSchema())
	if err != nil {
		return nil, err
	}
	in.specs[spec.Key] = p
	return p, nil
}

// Publish counts a published event when the transaction commits: under the engine's own webhook handler
// and poller, and inside an outbox delivery (events.AfterCommit). In any other caller's transaction the
// engine cannot see the commit, so it counts the staged insert at once; a caller that needs committed
// counts publishes through InboundHandler or the poller.
func (in *inbound) Publish(ctx context.Context, tx pgx.Tx, ev InboundEvent) (bool, error) {
	published, err := in.publish(ctx, tx, ev)
	switch {
	case err != nil:
		in.r.metrics.inboundEvent(ctx, in.connector(ev), "rejected")
	case published:
		connector := in.connector(ev)
		count := func(ctx context.Context) { in.r.metrics.inboundEvent(ctx, connector, "published") }
		if hooks, ok := ctx.Value(commitHooksKey{}).(*commitHooks); ok {
			hooks.fns = append(hooks.fns, count)
		} else if !events.AfterCommit(ctx, count) {
			count(ctx)
		}
	default:
		in.r.metrics.inboundEvent(ctx, in.connector(ev), "duplicate")
	}
	return published, err
}

// commitHooks run after the engine's own publishing transaction commits.
type commitHooks struct{ fns []func(context.Context) }

type commitHooksKey struct{}

// publishInTx runs fn in a transaction whose published events are counted after it commits.
func publishInTx(ctx context.Context, db *pgxpool.Pool, fn func(ctx context.Context, tx pgx.Tx) error) error {
	hooks := &commitHooks{}
	hctx := context.WithValue(ctx, commitHooksKey{}, hooks)
	if err := pgx.BeginFunc(hctx, db, func(tx pgx.Tx) error { return fn(hctx, tx) }); err != nil {
		return err
	}
	for _, f := range hooks.fns {
		f(ctx)
	}
	return nil
}

func (in *inbound) publish(ctx context.Context, tx pgx.Tx, ev InboundEvent) (bool, error) {
	switch {
	case ev.TenantID == uuid.Nil:
		return false, fmt.Errorf("%w: no tenant", ErrInboundInvalid)
	case ev.ConnectionID == "" || ev.Event == "" || ev.DedupKey == "":
		return false, fmt.Errorf("%w: connection, event and dedup key are required", ErrInboundInvalid)
	case len(ev.Payload) > in.r.cfg.Limits.PayloadBytes:
		return false, fmt.Errorf("%w: the payload has %d bytes, at most %d", ErrInboundInvalid, len(ev.Payload), in.r.cfg.Limits.PayloadBytes)
	}
	view, err := in.r.cfg.Catalog.ForTenant(ctx, ev.TenantID)
	if err != nil {
		return false, serrors.Wrap(opInbound, err)
	}
	spec, ok := view.Catalog.Events[ev.Event]
	if !ok || len(view.EventRequires[ev.Event]) == 0 {
		return false, fmt.Errorf("%w: %s is not an inbound event of the tenant's catalog", ErrInboundInvalid, ev.Event)
	}
	payload := map[string]any{}
	if len(ev.Payload) > 0 {
		if err := expr.UnmarshalJSON(ev.Payload, &payload); err != nil || payload == nil {
			return false, fmt.Errorf("%w: the payload is not a JSON object", ErrInboundInvalid)
		}
	}
	delete(payload, catalog.BySelfField) // the engine's own field: set from BySelf
	// The payload is checked as it is written to the outbox: nothing is dropped or defaulted.
	body, err := json.Marshal(payload)
	if err != nil {
		return false, err
	}
	p, err := in.validator(spec)
	if err != nil {
		return false, serrors.Wrap(opInbound, err)
	}
	checked := body
	if len(spec.Rename) > 0 {
		if checked, err = json.Marshal(spec.Exposed(payload)); err != nil {
			return false, err
		}
	}
	if err := p.Validate(checked); err != nil {
		return false, fmt.Errorf("%w: payload of %s: %s", ErrInboundInvalid, ev.Event, err.Error())
	}
	subject := normSubject(ev.Subject)
	if spec.Subject != graph.SubjectNone && subject.Entity != spec.Subject {
		return false, fmt.Errorf("%w: %s is about a %s, not a %s", ErrInboundInvalid, ev.Event, spec.Subject, subject.Entity)
	}
	tag, err := tx.Exec(ctx, `
		INSERT INTO automation.inbound_dedup (tenant_id, connection_id, event, dedup_key) VALUES ($1, $2, $3, $4)
		ON CONFLICT DO NOTHING`, ev.TenantID, ev.ConnectionID, ev.Event, ev.DedupKey)
	if err != nil {
		return false, serrors.FromDB(opInbound, err)
	}
	if tag.RowsAffected() == 0 {
		return false, nil
	}
	if ev.Correlation != "" {
		if err := in.takeCorrelation(ctx, tx, ev.TenantID, ev.Correlation, ev.Event); err != nil {
			return false, err
		}
	}
	cause, err := json.Marshal(cause{Inbound: &inboundCause{ConnectionID: ev.ConnectionID, Correlation: ev.Correlation, BySelf: ev.BySelf}})
	if err != nil {
		return false, err
	}
	var entity, key any
	if subject.Entity != graph.SubjectNone {
		entity, key = subject.Entity, subject.Key
	}
	occurred := ev.OccurredAt
	if occurred.IsZero() {
		occurred = time.Now()
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO extruntime.outbox_events (id, tenant_id, event, subject_entity, subject_key, payload, occurred_at, cause)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		uuid.New(), ev.TenantID, ev.Event, entity, key, body, occurred, cause); err != nil {
		return false, serrors.FromDB(opInbound, err)
	}
	if _, err := tx.Exec(ctx, `SELECT pg_notify($1, '')`, events.NotifyChannel); err != nil {
		return false, serrors.FromDB(opInbound, err)
	}
	return true, nil
}

// takeCorrelation checks that the token names an open wait of the tenant. Only the answer event the
// ask named when the token was issued (AnswerEventer) takes it; an event of another key with the token
// passes through and closes nothing. A single answer is spent by its first delivery, before or after
// the wait opened, so a second one is ErrCorrelationClosed.
func (in *inbound) takeCorrelation(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, token, event string) error {
	if !validToken(token) {
		return ErrCorrelationClosed
	}
	var single, spent bool
	var answer string
	err := tx.QueryRow(ctx, `SELECT single, event, spent FROM automation.correlations
		WHERE token = $1 AND tenant_id = $2 AND expires_at > now() FOR UPDATE`, token, tenant).Scan(&single, &answer, &spent)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrCorrelationClosed
	}
	if err != nil {
		return serrors.FromDB(opInbound, err)
	}
	switch {
	case answer != event:
		return nil // not the answer: it does not touch the wait's token
	case spent:
		return ErrCorrelationClosed // a single answer came already
	case single:
		// Spent, not deleted: the wait (open or about to open) keeps its token until it closes.
		if _, err := tx.Exec(ctx, `UPDATE automation.correlations SET spent = true WHERE token = $1`, token); err != nil {
			return serrors.FromDB(opInbound, err)
		}
	}
	return nil
}

func (in *inbound) Correlation(ctx context.Context, token string) (uuid.UUID, bool, error) {
	if !validToken(token) {
		return uuid.Nil, false, nil
	}
	var tenant uuid.UUID
	err := in.r.cfg.DB.QueryRow(ctx, `SELECT tenant_id FROM automation.correlations WHERE token = $1 AND expires_at > now() AND NOT spent`, token).Scan(&tenant)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, serrors.FromDB(opInbound, err)
	}
	return tenant, true, nil
}

// WebhookReceiver is an optional interface of connectors.Connector.
type WebhookReceiver interface {
	// Verify checks the request authenticity (HMAC, secret header) with the connection credentials.
	Verify(r *http.Request, body []byte, c connectors.Connection, creds connectors.Credentials) error
	// Handle parses the body into events; it may answer the provider synchronously (challenge, ack).
	Handle(ctx context.Context, w http.ResponseWriter, body []byte, c connectors.Connection, creds connectors.Credentials) ([]InboundEvent, error)
}

// ClosedAnswerer is an optional interface of a WebhookReceiver: the answer to the provider for an event
// whose correlation closed meanwhile (a second press of a button: "already answered").
type ClosedAnswerer interface {
	// An error says the answer to the provider could not be completed: the provider is answered 503 and
	// redelivers the update.
	AnswerClosed(ctx context.Context, ev InboundEvent, c connectors.Connection, creds connectors.Credentials) error
}

// PublishedAnswerer is an optional interface of a WebhookReceiver: the follow-up to the provider for an
// event the engine published (new, not a duplicate and not closed) once its transaction committed: the
// first press of a button is acknowledged and its keyboard removed only now, when the answer is the one
// that counts.
type PublishedAnswerer interface {
	// An error says the follow-up could not be completed: the provider is answered 503 and redelivers the
	// update (the event itself is a duplicate then, and is published no more).
	AnswerPublished(ctx context.Context, ev InboundEvent, c connectors.Connection, creds connectors.Credentials) error
}

// Poller is an optional interface of connectors.Connector for providers without push.
type Poller interface {
	Interval(c connectors.Connection) time.Duration // ≥ 30s
	Poll(ctx context.Context, c connectors.Connection, creds connectors.Credentials, cursor json.RawMessage) (events []InboundEvent, next json.RawMessage, err error)
}

// Baseliner is an optional interface of a Poller: where a connection's cursor stands now, without reading
// or publishing anything. The poller keeps the cursor of a connected connection that no enabled graph
// uses up to date with it, so a graph enabled later (a wait for a reply, an inbound trigger) starts from a
// cursor at most one interval old: mail that arrived before the graph existed is never published, and mail
// that arrives after it is never skipped.
type Baseliner interface {
	Baseline(ctx context.Context, c connectors.Connection, creds connectors.Credentials) (json.RawMessage, error)
}

// InboundConfig wires InboundHandler.
type InboundConfig struct {
	Connections connectors.ConnectionStore
	Registry    catalog.Registry
	Inbound     Inbound
	MaxBody     int64 // default 1 MiB
	// DB resolves the tenant of a connection and runs the publishing transaction.
	DB *pgxpool.Pool
	// Connectors finds the connector of a connection's kind.
	Connectors connectors.Directory
	// Platform holds the platform credentials of /automations/hooks/platform/{kind}.
	Platform connectors.PlatformCredentials
	// TenantOf, when set, is the tenant of the request's host: a connection of another tenant is 404.
	TenantOf func(r *http.Request) (uuid.UUID, bool)
}

// InboundHandler serves POST/GET /automations/hooks/{connection_id} and /automations/hooks/platform/{kind};
// mounted by modules/automations. For platform routes Verify/Handle get the platform Connection and
// credentials. An unknown connection, a connection of another tenant and a failed Verify are 404 without
// a body; a body over MaxBody is 413; the provider gets 200 after the outbox commit, 5xx on a failure
// of the database so it repeats.
func InboundHandler(cfg InboundConfig) http.Handler {
	if cfg.MaxBody <= 0 {
		cfg.MaxBody = 1 << 20
	}
	return &inboundHandler{cfg: cfg}
}

type inboundHandler struct{ cfg InboundConfig }

func notFound(w http.ResponseWriter) { w.WriteHeader(http.StatusNotFound) }

// hookTarget reads the connection or the platform kind from the path: …/hooks/{id} or
// …/hooks/platform/{kind}.
func hookTarget(path string) (string, string, bool) {
	i := strings.LastIndex(path, "/hooks/")
	if i < 0 {
		return "", "", false
	}
	rest := strings.Trim(path[i+len("/hooks/"):], "/")
	if kind, found := strings.CutPrefix(rest, "platform/"); found {
		return "", kind, kind != "" && !strings.Contains(kind, "/")
	}
	return rest, "", rest != "" && !strings.Contains(rest, "/")
}

func (h *inboundHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	id, kind, ok := hookTarget(r.URL.Path)
	if !ok || h.cfg.Connectors == nil {
		notFound(w)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, h.cfg.MaxBody+1))
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if int64(len(body)) > h.cfg.MaxBody {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		return
	}
	ctx := r.Context()
	var (
		conn     connectors.Connection
		creds    connectors.Credentials
		connID   string
		tenantOf uuid.UUID
	)
	if kind != "" {
		if h.cfg.Platform == nil {
			notFound(w)
			return
		}
		pc, _, has := h.cfg.Platform.Platform(catalog.ConnectorKind(kind))
		if !has {
			h.stray(w, r, body, catalog.ConnectorKind(kind))
			return
		}
		conn = connectors.Connection{Kind: catalog.ConnectorKind(kind), Name: "platform", Status: connectors.StatusConnected}
		creds, connID = pc, catalog.PlatformConnectionID(catalog.ConnectorKind(kind))
	} else {
		cid, err := uuid.Parse(id)
		if err != nil || h.cfg.DB == nil || h.cfg.Connections == nil {
			notFound(w)
			return
		}
		err = h.cfg.DB.QueryRow(ctx, `SELECT tenant_id FROM automation.connections WHERE id = $1`, cid).Scan(&tenantOf)
		if errors.Is(err, pgx.ErrNoRows) {
			notFound(w)
			return
		}
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if h.cfg.TenantOf != nil {
			if host, ok := h.cfg.TenantOf(r); ok && host != tenantOf {
				notFound(w)
				return
			}
		}
		conn, creds, err = h.cfg.Connections.Get(ctx, tenantOf, cid)
		if errors.Is(err, connectors.ErrNotFound) || (err == nil && conn.Status != connectors.StatusConnected) {
			notFound(w)
			return
		}
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		connID = cid.String()
	}
	cn, found := h.cfg.Connectors.Get(conn.Kind)
	recv, isReceiver := cn.(WebhookReceiver)
	if !found || !isReceiver {
		notFound(w)
		return
	}
	if err := recv.Verify(r, body, conn, creds); err != nil {
		if kind != "" {
			h.stray(w, r, body, conn.Kind)
			return
		}
		notFound(w)
		return
	}
	buf := &bufferedResponse{header: http.Header{}}
	evs, err := recv.Handle(ctx, buf, body, conn, creds)
	if errors.Is(err, ErrWebhookRetry) {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	closed, published, err := h.publish(ctx, evs, connID, tenantOf, kind != "")
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	redeliver := false
	if ca, ok := recv.(ClosedAnswerer); ok {
		for _, ev := range closed {
			if err := ca.AnswerClosed(ctx, ev, conn, creds); err != nil {
				redeliver = true
			}
		}
	}
	if pa, ok := recv.(PublishedAnswerer); ok {
		for _, ev := range published {
			if err := pa.AnswerPublished(ctx, ev, conn, creds); err != nil {
				redeliver = true
			}
		}
	}
	if redeliver {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	buf.flush(w)
}

// PlatformStrayReceiver is an optional interface of a WebhookReceiver whose accounts are exclusive (a Telegram bot,
// one webhook): a request on the platform route that the platform credential does not verify may belong to an account
// that was the platform's and that a tenant's connection took since (connectors.RetiredPlatformHolders) — a platform
// setWebhook the provider applied late, from an instance that crashed during the call, points it back to the platform
// route. VerifyStray tells whether the request is that account's platform webhook (verified with the connection's
// credentials). Reclaim reads what pointing the account's webhook back to the connection needs (its stored secret)
// and returns the step that does it, which touches no database: the handler runs it under the account's lock, once the
// connection is found unchanged (same version). The request is then answered 503, so the provider delivers it again,
// to the connection.
//
// StrayKey is the stray key of the request (connectors.StrayKeyOf its secret header; "" without one): the account is
// found by it, by an index, before any credentials are read.
type PlatformStrayReceiver interface {
	StrayKey(r *http.Request) string
	VerifyStray(r *http.Request, body []byte, c connectors.Connection, creds connectors.Credentials) bool
	Reclaim(ctx context.Context, c connectors.Connection, creds connectors.Credentials) (func(ctx context.Context) error, error)
}

// latestReader is the part of connectors.Store that runs a step under the lock of a connection's exclusive account,
// with the connection as it is committed then.
type latestReader interface {
	WithLatest(ctx context.Context, kind catalog.ConnectorKind, tenantID, id uuid.UUID, external string, fn func(found bool, c connectors.Connection, creds connectors.Credentials) error) error
}

func (h *inboundHandler) latest() latestReader {
	lr, _ := h.cfg.Connections.(latestReader)
	return lr
}

// stray answers a platform-route request the platform credential did not verify: a stray update of an account a
// tenant's connection took (PlatformStrayReceiver) has its webhook pointed back to the connection and is answered 503
// (delivered again, there); anything else is 404.
func (h *inboundHandler) stray(w http.ResponseWriter, r *http.Request, body []byte, kind catalog.ConnectorKind) {
	cn, found := h.cfg.Connectors.Get(kind)
	sr, ok := cn.(PlatformStrayReceiver)
	if !found || !ok || h.cfg.DB == nil || h.cfg.Connections == nil {
		notFound(w)
		return
	}
	key := sr.StrayKey(r)
	if key == "" {
		notFound(w)
		return
	}
	ctx := r.Context()
	hd, held, err := connectors.RetiredPlatformHolder(ctx, h.cfg.DB, kind, key)
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	if !held {
		notFound(w)
		return
	}
	conn, creds, err := h.cfg.Connections.Get(ctx, hd.TenantID, hd.ConnectionID)
	if err == nil && conn.Status == connectors.StatusConnected && sr.VerifyStray(r, body, conn, creds) {
		// What the step needs is read first, outside the lock: the lock holds a database connection, and a pool of
		// one would have none left for the read.
		step, err := sr.Reclaim(ctx, conn, creds)
		switch {
		case err != nil:
		case h.latest() != nil:
			// Under the account's lock, and only while the connection is as it was read: a save or a delete of the
			// connection meanwhile (which sets or removes its webhook itself) is not undone.
			_ = h.latest().WithLatest(ctx, kind, hd.TenantID, hd.ConnectionID, hd.External, func(found bool, c connectors.Connection, _ connectors.Credentials) error {
				if !found || c.Status != connectors.StatusConnected || c.Version != conn.Version {
					return nil
				}
				return step(ctx)
			})
		default:
			_ = step(ctx)
		}
		// Delivered again: to the connection once its webhook is back, or here, to try once more.
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	notFound(w)
}

// publish writes the events of one request in one transaction; an event of another tenant than the
// connection's is dropped. closed are the events whose correlation closed meanwhile; published are the
// events that were new.
func (h *inboundHandler) publish(ctx context.Context, evs []InboundEvent, connID string, tenant uuid.UUID, platform bool) ([]InboundEvent, []InboundEvent, error) {
	if len(evs) == 0 {
		return nil, nil, nil
	}
	if h.cfg.DB == nil || h.cfg.Inbound == nil {
		return nil, nil, errors.New("automation inbound: no database")
	}
	var closed, published []InboundEvent
	err := publishInTx(ctx, h.cfg.DB, func(ctx context.Context, tx pgx.Tx) error {
		closed, published = closed[:0], published[:0]
		for _, ev := range evs {
			ev.ConnectionID = connID
			switch {
			case platform && ev.TenantID == uuid.Nil:
				continue // the connector found no tenant (an unknown correlation)
			case platform:
				// The tenant's grant of the platform credential is checked, always: a store that cannot
				// check it publishes nothing for a platform route.
				src, ok := h.cfg.Connections.(connectors.CredentialSource)
				if !ok {
					return errors.New("automation inbound: the connection store cannot check platform grants")
				}
				_, _, err := src.Open(ctx, ev.TenantID, connID)
				switch {
				case errors.Is(err, connectors.ErrNotFound), errors.Is(err, connectors.ErrNotConnected), errors.Is(err, connectors.ErrNeedsReauth):
					continue // the platform credential is not the tenant's
				case err != nil:
					return err // a failure of the lookup: the provider repeats the update
				}
			case ev.TenantID == uuid.Nil:
				ev.TenantID = tenant
			case ev.TenantID != tenant:
				continue
			}
			sp, err := tx.Begin(ctx)
			if err != nil {
				return err
			}
			isNew, err := h.cfg.Inbound.Publish(ctx, sp, ev)
			switch {
			case errors.Is(err, ErrCorrelationClosed):
				_ = sp.Rollback(ctx)
				closed = append(closed, ev)
				continue
			case errors.Is(err, ErrInboundInvalid):
				_ = sp.Rollback(ctx)
				continue
			case err != nil:
				_ = sp.Rollback(ctx)
				return err
			}
			if err := sp.Commit(ctx); err != nil {
				return err
			}
			if isNew {
				published = append(published, ev)
			}
		}
		return nil
	})
	return closed, published, err
}

// bufferedResponse holds what a connector answers the provider until the events are committed.
type bufferedResponse struct {
	header http.Header
	status int // the final status: the first WriteHeader, or 200 on the first Write before one
	body   bytes.Buffer
}

func (b *bufferedResponse) Header() http.Header { return b.header }
func (b *bufferedResponse) Write(p []byte) (int, error) {
	if b.status == 0 {
		b.status = http.StatusOK // as an http.ResponseWriter commits 200 on the first write
	}
	return b.body.Write(p)
}

// WriteHeader keeps the first final status, as an http.ResponseWriter does; informational ones pass.
func (b *bufferedResponse) WriteHeader(status int) {
	if b.status == 0 && status >= 200 {
		b.status = status
	}
}

func (b *bufferedResponse) flush(w http.ResponseWriter) {
	for k, v := range b.header {
		w.Header()[k] = v
	}
	status := b.status
	if status == 0 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	_, _ = w.Write(b.body.Bytes())
}
