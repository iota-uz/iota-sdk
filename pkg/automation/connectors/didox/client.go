package didox

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/iota-uz/iota-sdk/pkg/automation/catalog"
	"github.com/iota-uz/iota-sdk/pkg/automation/connectors"
)

const maxResponse = 32 << 20

type ConnectionState interface {
	connectors.CredentialLocker
	Get(context.Context, uuid.UUID, uuid.UUID) (connectors.Connection, connectors.Credentials, error)
}

type Uploads interface {
	SavePDF(context.Context, uuid.UUID, string, []byte) (uuid.UUID, error)
}

type Config struct {
	Platform          PlatformConfig
	Connections       ConnectionState
	DocumentLocks     DocumentLocker
	Sealer            connectors.Sealer
	AuthorizationPath string
	Development       bool
	Uploads           Uploads
	Transport         http.RoundTripper
	Now               func() time.Time
}

type Connector struct {
	config Config
	http   *http.Client
	mu     sync.Mutex
	slots  map[uuid.UUID]*requestSlots
}

type requestSlots struct {
	permits chan struct{}
	users   int
}

func New(cfg Config) *Connector {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Connector{
		config: cfg,
		http: &http.Client{
			Transport:     cfg.Transport,
			Timeout:       20 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		slots: make(map[uuid.UUID]*requestSlots),
	}
}

func (c *Connector) acquire(ctx context.Context, id uuid.UUID) (func(), error) {
	c.mu.Lock()
	slot := c.slots[id]
	if slot == nil {
		slot = &requestSlots{permits: make(chan struct{}, 2)}
		c.slots[id] = slot
	}
	slot.users++
	c.mu.Unlock()
	release := func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		slot.users--
		if slot.users == 0 {
			delete(c.slots, id)
		}
	}
	select {
	case slot.permits <- struct{}{}:
		return func() { <-slot.permits; release() }, nil
	case <-ctx.Done():
		release()
		return nil, ctx.Err()
	}
}

type request struct {
	method, path string
	query        url.Values
	body         any
	retry        bool
	// An interrupted mutation can have succeeded at Didox.
	mutation bool
}

type response struct {
	status     int
	body       []byte
	retryAfter time.Duration
}

func (c *Connector) raw(ctx context.Context, id uuid.UUID, key, locale string, in request) (response, error) {
	var body []byte
	if in.body != nil {
		var err error
		body, err = json.Marshal(in.body)
		if err != nil {
			return response{}, callError(catalog.CallInvalidRequest, "invalid Didox request payload")
		}
	}
	u := strings.TrimRight(c.config.Platform.BaseURL, "/") + in.path
	if query := in.query.Encode(); query != "" {
		u += "?" + query
	}
	for attempt := 0; ; attempt++ {
		out, err := c.exchange(ctx, id, key, locale, in, u, body)
		if err != nil || !in.retry || attempt == 2 || (out.status != 429 && out.status != 503) {
			return out, err
		}
		delay := max(out.retryAfter, time.Duration(1<<attempt)*250*time.Millisecond)
		// The graph scheduler can honor longer provider delays without holding a worker.
		if delay > 5*time.Second {
			return out, nil
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return response{}, ctx.Err()
		case <-timer.C:
		}
	}
}

func (c *Connector) exchange(ctx context.Context, id uuid.UUID, key, locale string, in request, u string, body []byte) (response, error) {
	release, err := c.acquire(ctx, id)
	if err != nil {
		return response{}, err
	}
	defer release()
	var sent atomic.Bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		WroteHeaders: func() { sent.Store(true) },
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			if info.Err == nil {
				sent.Store(true)
			}
		},
	})
	req, err := http.NewRequestWithContext(ctx, in.method, u, bytes.NewReader(body))
	if err != nil {
		return response{}, callError(catalog.CallUnavailable, "invalid Didox endpoint")
	}
	req.Header.Set("Partner-Authorization", c.config.Platform.PartnerToken)
	req.Header.Set("Accept-Language", locale)
	if key != "" {
		req.Header.Set("user-key", key)
	}
	if in.body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		if in.mutation && sent.Load() {
			return response{}, callError(catalog.CallOutcomeUnknown, "Didox did not confirm the operation")
		}
		return response{}, &catalog.CallError{Code: catalog.CallUnavailable, Message: "Could not reach Didox", Retryable: true}
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
	if err != nil || len(b) > maxResponse {
		if in.mutation && res.StatusCode/100 == 2 {
			return response{}, callError(catalog.CallOutcomeUnknown, "Didox did not confirm the operation")
		}
		return response{}, callError(catalog.CallUnavailable, "Could not read the Didox response")
	}
	return response{status: res.StatusCode, body: b, retryAfter: retryAfter(res.Header.Get("Retry-After"), c.config.Now())}, nil
}

func retryAfter(value string, now time.Time) time.Duration {
	if n, err := strconv.ParseInt(value, 10, 32); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(value); err == nil && t.After(now) {
		return t.Sub(now)
	}
	return 0
}

func callError(code, message string) *catalog.CallError {
	return &catalog.CallError{Code: code, Message: message}
}

func (r response) err() error {
	switch {
	case r.status/100 == 2:
		return nil
	case r.status == http.StatusUnauthorized:
		return callError(catalog.CallUnauthorized, "Reconnect the Didox company")
	case r.status == http.StatusTooManyRequests:
		return &catalog.CallError{Code: catalog.CallRateLimited, Message: "Didox request limit reached", Retryable: true, RetryAfter: r.retryAfter}
	case r.status == http.StatusServiceUnavailable:
		return &catalog.CallError{Code: catalog.CallUnavailable, Message: "The tax service or roaming provider is unavailable", Retryable: true, RetryAfter: r.retryAfter}
	case r.status >= 500 || r.status/100 == 3:
		return &catalog.CallError{Code: catalog.CallUnavailable, Message: "Didox is unavailable", Retryable: true, RetryAfter: r.retryAfter}
	case r.status == 422 && offerRequired(r.body):
		return callError(catalog.CallRejected, "Sign the offer in Didox and try again")
	case r.status == http.StatusNotFound:
		return callError(catalog.CallInvalidRequest, "Document not found in Didox")
	default:
		return callError(catalog.CallInvalidRequest, "Didox refused the request. Check the document fields")
	}
}

func offerRequired(body []byte) bool {
	s := strings.ToLower(string(body))
	return strings.Contains(s, "оферта не подписана") || strings.Contains(s, "offer is not signed")
}
