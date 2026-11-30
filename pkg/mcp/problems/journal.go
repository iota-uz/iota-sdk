package problems

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	lru "github.com/hashicorp/golang-lru/v2"

	"github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

const (
	// DefaultSlowThreshold marks successful calls taking at least 2 seconds as slow.
	DefaultSlowThreshold = 2000 * time.Millisecond
	// DefaultQueueSize is the bounded async buffer for automatic problem recording.
	DefaultQueueSize = 256
	// DefaultSessionCapacity bounds the number of tracked per-session ring buffers.
	DefaultSessionCapacity = 1024
	// RecentCallsWindow is the number of recent calls kept per session.
	RecentCallsWindow = 20
)

// JournalOption configures NewJournal.
type JournalOption func(*journalOptions)

type journalOptions struct {
	slowThreshold   time.Duration
	queueSize       int
	sessionCapacity int
	now             func() time.Time
}

// WithSlowThreshold sets the duration at or above which successful calls are
// automatically recorded as slow problems (default 2000ms).
func WithSlowThreshold(d time.Duration) JournalOption {
	return func(o *journalOptions) {
		if d > 0 {
			o.slowThreshold = d
		}
	}
}

// WithQueueSize sets the bounded channel capacity for async problem writes.
func WithQueueSize(n int) JournalOption {
	return func(o *journalOptions) {
		if n > 0 {
			o.queueSize = n
		}
	}
}

// WithSessionCapacity sets the maximum number of session ring buffers kept in memory.
func WithSessionCapacity(n int) JournalOption {
	return func(o *journalOptions) {
		if n > 0 {
			o.sessionCapacity = n
		}
	}
}

// WithClock overrides time.Now for deterministic testing.
func WithClock(fn func() time.Time) JournalOption {
	return func(o *journalOptions) {
		if fn != nil {
			o.now = fn
		}
	}
}

type queueItem struct {
	record *RecordInput
	flush  chan struct{}
}

type sessionRing struct {
	calls []RecentCall
}

func (r *sessionRing) push(c RecentCall) {
	if len(r.calls) >= RecentCallsWindow {
		copy(r.calls, r.calls[1:])
		r.calls[len(r.calls)-1] = c
		return
	}
	r.calls = append(r.calls, c)
}

func (r *sessionRing) snapshot() []RecentCall {
	out := make([]RecentCall, len(r.calls))
	copy(out, r.calls)
	return out
}

// Journal observes MCP calls, maintains a per-session ring buffer of the last
// 20 calls, and asynchronously records errors and slow calls into Store.
type Journal struct {
	store         Store
	slowThreshold time.Duration
	now           func() time.Time

	sessMu   sync.Mutex
	sessions *lru.Cache[string, *sessionRing]

	queue   chan queueItem
	dropped atomic.Int64

	stopOnce sync.Once
	closed   atomic.Bool
	done     chan struct{}
}

// NewJournal creates a Journal backed by store and starts its background writer.
func NewJournal(store Store, opts ...JournalOption) *Journal {
	if store == nil {
		store = NewMemoryStore()
	}
	o := journalOptions{
		slowThreshold:   DefaultSlowThreshold,
		queueSize:       DefaultQueueSize,
		sessionCapacity: DefaultSessionCapacity,
		now:             func() time.Time { return time.Now().UTC() },
	}
	for _, opt := range opts {
		opt(&o)
	}
	sessions, _ := lru.New[string, *sessionRing](o.sessionCapacity)
	j := &Journal{
		store:         store,
		slowThreshold: o.slowThreshold,
		now:           o.now,
		sessions:      sessions,
		queue:         make(chan queueItem, o.queueSize),
		done:          make(chan struct{}),
	}
	go j.worker()
	return j
}

func (j *Journal) worker() {
	defer close(j.done)
	for item := range j.queue {
		if item.flush != nil {
			close(item.flush)
			continue
		}
		if item.record != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_, _ = j.store.Upsert(ctx, *item.record)
			cancel()
		}
	}
}

// Dropped returns the number of automatic problem records dropped because the
// bounded async queue was full.
func (j *Journal) Dropped() int64 { return j.dropped.Load() }

// Flush waits until all items queued before Flush was called have been written
// to Store, or until ctx is cancelled.
func (j *Journal) Flush(ctx context.Context) error {
	if j.closed.Load() {
		select {
		case <-j.done:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	ch := make(chan struct{})
	select {
	case j.queue <- queueItem{flush: ch}:
	case <-j.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-ch:
		return nil
	case <-j.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Close flushes pending items and stops the background worker.
func (j *Journal) Close(ctx context.Context) error {
	j.stopOnce.Do(func() {
		j.closed.Store(true)
		close(j.queue)
	})
	select {
	case <-j.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func sessionKey(tenantID uuid.UUID, subject, clientID string) string {
	return tenantID.String() + "|" + subject + "|" + clientID
}

// Observe implements mcp.CallObserver. It never blocks the caller.
func (j *Journal) Observe(_ context.Context, ev mcp.CallEvent) {
	if ev.TenantID == uuid.Nil {
		return
	}
	now := j.now()
	call := RecentCall{
		At:         now,
		Tool:       ev.Tool,
		Nested:     ev.Nested,
		DurationMS: ev.Duration.Milliseconds(),
		OK:         ev.OK,
		Code:       string(ev.ErrorCode),
	}

	skey := sessionKey(ev.TenantID, ev.Subject, ev.ClientID)
	j.sessMu.Lock()
	ring, ok := j.sessions.Get(skey)
	if !ok {
		ring = &sessionRing{}
		j.sessions.Add(skey, ring)
	}
	ring.push(call)
	recent := ring.snapshot()
	j.sessMu.Unlock()

	if ev.Tool == ToolName && ev.OK {
		return
	}

	var kind, code, summary string
	switch {
	case !ev.OK:
		kind = KindError
		code = string(ev.ErrorCode)
		summary = MaskSecrets(ev.ErrorMsg)
		if summary == "" {
			summary = "tool call failed: " + ev.Tool
		}
	case ev.Duration >= j.slowThreshold:
		kind = KindSlow
		code = "slow_call"
		summary = "slow tool call: " + ev.Tool
	default:
		return
	}

	detailsObj := map[string]any{
		"request_id":   ev.RequestID,
		"channel":      ev.Channel,
		"nested":       ev.Nested,
		"operation_id": ev.OperationID,
		"duration_ms":  ev.Duration.Milliseconds(),
	}
	if len(ev.Input) > 0 {
		var parsed any
		if err := json.Unmarshal(MaskJSON(ev.Input), &parsed); err == nil {
			detailsObj["args"] = parsed
		}
	}
	detailsRaw, err := json.Marshal(detailsObj)
	if err != nil {
		detailsRaw = json.RawMessage("{}")
	}

	rec := RecordInput{
		TenantID:    ev.TenantID,
		Subject:     ev.Subject,
		ClientID:    ev.ClientID,
		DedupKey:    DedupKey(ev.TenantID, ev.Subject, ev.Tool, code, summary),
		Origin:      OriginAuto,
		Kind:        kind,
		Method:      ev.Tool,
		ErrorCode:   code,
		Summary:     summary,
		Details:     MaskJSON(detailsRaw),
		RecentCalls: recent,
		DurationMS:  ev.Duration.Milliseconds(),
		SeenAt:      now,
	}

	j.enqueue(rec)
}

func (j *Journal) enqueue(rec RecordInput) {
	if j.closed.Load() {
		j.dropped.Add(1)
		return
	}
	select {
	case j.queue <- queueItem{record: &rec}:
	default:
		j.dropped.Add(1)
	}
}

// RecentCalls returns a copy of the last up to 20 calls observed for the session.
func (j *Journal) RecentCalls(tenantID uuid.UUID, subject, clientID string) []RecentCall {
	skey := sessionKey(tenantID, subject, clientID)
	j.sessMu.Lock()
	defer j.sessMu.Unlock()
	ring, ok := j.sessions.Get(skey)
	if !ok {
		return []RecentCall{}
	}
	return ring.snapshot()
}

// Report records an explicit problem report submitted by an agent, attaching
// the session's recent call buffer and merging with any matching auto record.
func (j *Journal) Report(ctx context.Context, p mcp.Principal, in ReportInput) (Problem, error) {
	const op serrors.Op = "problems.Journal.Report"
	if !p.Valid() {
		return Problem{}, serrors.New(serrors.Unauthenticated, "valid principal is required").WithOp(op)
	}
	kind := strings.TrimSpace(in.Kind)
	if kind == "" {
		kind = KindUnexpected
	}
	method := strings.TrimSpace(in.Method)
	errorCode := strings.TrimSpace(in.ErrorCode)
	summary := MaskSecrets(strings.TrimSpace(in.Summary))

	detailsObj := map[string]any{
		"attempted": MaskSecrets(strings.TrimSpace(in.Attempted)),
	}
	if obs := strings.TrimSpace(in.Observed); obs != "" {
		detailsObj["observed"] = MaskSecrets(obs)
	}
	if opID := strings.TrimSpace(in.OperationID); opID != "" {
		detailsObj["operation_id"] = opID
	}
	if len(in.Details) > 0 {
		raw, err := json.Marshal(in.Details)
		if err == nil {
			var masked any
			if json.Unmarshal(MaskJSON(raw), &masked) == nil {
				detailsObj["details"] = masked
			}
		}
	}
	detailsRaw, err := json.Marshal(detailsObj)
	if err != nil {
		return Problem{}, serrors.Wrap(op, err)
	}

	recent := j.RecentCalls(p.TenantID, p.Subject(), p.ClientID)
	rec := RecordInput{
		TenantID:    p.TenantID,
		Subject:     p.Subject(),
		ClientID:    p.ClientID,
		DedupKey:    DedupKey(p.TenantID, p.Subject(), method, errorCode, summary),
		Origin:      OriginAgent,
		Kind:        kind,
		Method:      method,
		ErrorCode:   errorCode,
		Summary:     summary,
		Details:     MaskJSON(detailsRaw),
		RecentCalls: recent,
		SeenAt:      j.now(),
	}
	prob, err := j.store.Upsert(ctx, rec)
	if err != nil {
		return Problem{}, serrors.Wrap(op, err)
	}
	return prob, nil
}

// List returns problems for tenantID matching filter.
func (j *Journal) List(ctx context.Context, tenantID uuid.UUID, filter ListFilter) ([]Problem, error) {
	return j.store.List(ctx, tenantID, filter)
}

// Resolve marks a problem resolved for tenantID.
func (j *Journal) Resolve(ctx context.Context, tenantID, id uuid.UUID) error {
	return j.store.Resolve(ctx, tenantID, id)
}

var (
	uuidPattern      = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)
	isoTimePattern   = regexp.MustCompile(`\b\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:?\d{2})?\b`)
	longHexPattern   = regexp.MustCompile(`(?i)\b[0-9a-f]{16,}\b`)
	numberPattern    = regexp.MustCompile(`\b\d+(?:\.\d+)?\b`)
	whitespaceRe     = regexp.MustCompile(`\s+`)
	bearerSecretRe   = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]+`)
	iotaSecretRe     = regexp.MustCompile(`\biota_[A-Za-z0-9_-]+`)
	skSecretRe       = regexp.MustCompile(`\bsk[-_][A-Za-z0-9_-]+`)
	passwordAssignRe = regexp.MustCompile(`(?i)(password|passwd|secret|api_key|apikey|token)\s*([:=])\s*("[^"]*"|'[^']*'|[^\s,;]+)`)
)

// NormalizeMessage strips volatile identifiers (UUIDs, ISO timestamps, long hex
// hashes, and numbers) so repeated occurrences of the same root issue share one
// dedup key.
func NormalizeMessage(msg string) string {
	s := uuidPattern.ReplaceAllString(msg, "<uuid>")
	s = isoTimePattern.ReplaceAllString(s, "<timestamp>")
	s = longHexPattern.ReplaceAllString(s, "<hex>")
	s = numberPattern.ReplaceAllString(s, "<num>")
	s = whitespaceRe.ReplaceAllString(strings.TrimSpace(s), " ")
	return strings.ToLower(s)
}

// DedupKey computes sha256(tenant_id | subject | tool | code | normalize(message)).
func DedupKey(tenantID uuid.UUID, subject, tool, code, message string) string {
	payload := strings.Join([]string{
		tenantID.String(),
		subject,
		tool,
		code,
		NormalizeMessage(message),
	}, "|")
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

// MaskSecrets redacts Bearer tokens, iota_* tokens, sk-* keys, and inline
// password/secret assignments from free-form text.
func MaskSecrets(s string) string {
	if s == "" {
		return ""
	}
	s = bearerSecretRe.ReplaceAllString(s, "Bearer ***")
	s = iotaSecretRe.ReplaceAllString(s, "iota_***")
	s = skSecretRe.ReplaceAllString(s, "sk-***")
	s = passwordAssignRe.ReplaceAllString(s, "$1$2***")
	return s
}

// MaskJSON recursively masks sensitive keys and inline tokens in JSON payloads.
func MaskJSON(raw json.RawMessage) json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return json.RawMessage("{}")
	}
	var v any
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		b, mErr := json.Marshal(MaskSecrets(string(trimmed)))
		if mErr != nil {
			return json.RawMessage("{}")
		}
		return b
	}
	out, err := json.Marshal(maskJSONValue(v))
	if err != nil {
		return json.RawMessage("{}")
	}
	return out
}

func maskJSONValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			if isSensitiveField(k) {
				out[k] = "***"
			} else {
				out[k] = maskJSONValue(val)
			}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, elem := range x {
			out[i] = maskJSONValue(elem)
		}
		return out
	case string:
		return MaskSecrets(x)
	default:
		return x
	}
}

func isSensitiveField(k string) bool {
	lk := strings.ToLower(strings.TrimSpace(k))
	switch lk {
	case "password", "passwd", "secret", "token", "api_key", "apikey", "authorization",
		"access_token", "refresh_token", "private_key", "client_secret":
		return true
	}
	return strings.Contains(lk, "password") || strings.Contains(lk, "secret") || strings.HasSuffix(lk, "_token")
}
