// Package accessrequesttest provides an in-memory accessrequest.Handler for
// tests of SDK screens and host integrations.
package accessrequesttest

import (
	"context"
	"errors"
	"strconv"
	"sync"

	"github.com/iota-uz/iota-sdk/pkg/accessrequest"
)

// ErrUnavailable is returned by a Handler set to fail.
var ErrUnavailable = errors.New("accessrequesttest: unavailable")

// Handler keeps one request per Target. Only Targets passed to Allow can be
// requested; Request on a pending Target returns it without a new request.
type Handler struct {
	mu           sync.Mutex
	requestable  map[accessrequest.Target]bool
	states       map[accessrequest.Target]accessrequest.State
	submissions  map[accessrequest.Target]int
	revision     int
	stateCalls   int
	requestCalls int
	fail         bool
	failRequests bool
}

// New returns an empty Handler.
func New() *Handler {
	return &Handler{
		requestable: map[accessrequest.Target]bool{},
		states:      map[accessrequest.Target]accessrequest.State{},
		submissions: map[accessrequest.Target]int{},
	}
}

// Allow makes targets requestable.
func (h *Handler) Allow(targets ...accessrequest.Target) *Handler {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, target := range targets {
		h.requestable[target] = true
	}
	return h
}

// Decide records a decision for target with a new Revision.
func (h *Handler) Decide(target accessrequest.Target, status accessrequest.Status, note string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.states[target] = accessrequest.State{Status: status, Note: note, Revision: h.nextRevision()}
}

func (h *Handler) nextRevision() string {
	h.revision++
	return strconv.Itoa(h.revision)
}

// SetFail makes every call fail with ErrUnavailable.
func (h *Handler) SetFail(fail bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.fail = fail
}

// SetFailRequests makes Request fail with ErrUnavailable while State answers.
func (h *Handler) SetFailRequests(fail bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.failRequests = fail
}

// RequestCalls returns how many times Request was called.
func (h *Handler) RequestCalls() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.requestCalls
}

// Submissions returns how many requests were created for target.
func (h *Handler) Submissions(target accessrequest.Target) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.submissions[target]
}

// StateCalls returns how many times State or States answered.
func (h *Handler) StateCalls() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.stateCalls
}

func (h *Handler) state(target accessrequest.Target) accessrequest.State {
	state := h.states[target]
	state.Requestable = h.requestable[target] && state.Status != accessrequest.StatusPending && state.Status != accessrequest.StatusApproved
	return state
}

// State implements accessrequest.Handler.
func (h *Handler) State(_ context.Context, target accessrequest.Target) (accessrequest.State, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.fail {
		return accessrequest.State{}, ErrUnavailable
	}
	h.stateCalls++
	return h.state(target), nil
}

// States implements accessrequest.BatchHandler.
func (h *Handler) States(_ context.Context, targets []accessrequest.Target) ([]accessrequest.State, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.fail {
		return nil, ErrUnavailable
	}
	h.stateCalls++
	states := make([]accessrequest.State, len(targets))
	for i, target := range targets {
		states[i] = h.state(target)
	}
	return states, nil
}

// Request implements accessrequest.Handler.
func (h *Handler) Request(_ context.Context, target accessrequest.Target) (accessrequest.State, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.requestCalls++
	if h.fail || h.failRequests {
		return accessrequest.State{}, ErrUnavailable
	}
	if !h.requestable[target] {
		return h.state(target), nil
	}
	if h.states[target].Status != accessrequest.StatusPending {
		h.submissions[target]++
		h.states[target] = accessrequest.State{Status: accessrequest.StatusPending, Revision: h.nextRevision()}
	}
	return h.state(target), nil
}

// RequestSeen implements accessrequest.SeenRequester: it submits only while
// the current State has Seen seen.
func (h *Handler) RequestSeen(ctx context.Context, target accessrequest.Target, seen string) (accessrequest.State, error) {
	h.mu.Lock()
	stale := !h.fail && !h.failRequests && h.state(target).Seen() != seen
	if stale {
		h.requestCalls++
		state := h.state(target)
		h.mu.Unlock()
		return state, nil
	}
	h.mu.Unlock()
	return h.Request(ctx, target)
}

// ReasonHandler is a Handler of a host that asks for a reason.
type ReasonHandler struct {
	*Handler
	reasons []string
}

// NewWithReason returns an empty ReasonHandler.
func NewWithReason() *ReasonHandler { return &ReasonHandler{Handler: New()} }

// RequestWithReason implements accessrequest.ReasonRequester.
func (h *ReasonHandler) RequestWithReason(ctx context.Context, target accessrequest.Target, seen, reason string) (accessrequest.State, error) {
	h.mu.Lock()
	h.reasons = append(h.reasons, reason)
	h.mu.Unlock()
	return h.RequestSeen(ctx, target, seen)
}

// Reasons returns the reasons the host was given, in order.
func (h *ReasonHandler) Reasons() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.reasons...)
}

var (
	_ accessrequest.ReasonRequester = (*ReasonHandler)(nil)
	_ accessrequest.BatchHandler    = (*Handler)(nil)
	_ accessrequest.SeenRequester   = (*Handler)(nil)
)
