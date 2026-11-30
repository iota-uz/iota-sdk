// Package services implements MCP control-plane services: personal/contractor tokens,
// OAuth connection management, and tenant-scoped SSE event fan-out.
package services

import (
	"encoding/json"
	"sync"

	"github.com/google/uuid"
)

const (
	EventPlanUpdated      = "plan_updated"
	EventOperationApplied = "operation_applied"
	EventOperationUndone  = "operation_undone"

	defaultSSEBuffer = 32
)

// SSEEvent is one server-sent event emitted by the MCP control plane.
type SSEEvent struct {
	Type string
	Data json.RawMessage
}

// SSEHub fans out tenant-scoped JSON events to live browser EventSource clients.
type SSEHub struct {
	bufSize int

	mu   sync.RWMutex
	subs map[uuid.UUID]map[chan SSEEvent]struct{}
}

// NewSSEHub creates a tenant-scoped SSE fan-out hub.
func NewSSEHub() *SSEHub {
	return &SSEHub{
		bufSize: defaultSSEBuffer,
		subs:    make(map[uuid.UUID]map[chan SSEEvent]struct{}),
	}
}

// Subscribe registers a listener for tenantID and returns the event channel
// together with an idempotent unsubscribe callback.
func (h *SSEHub) Subscribe(tenantID uuid.UUID) (<-chan SSEEvent, func()) {
	if h == nil || tenantID == uuid.Nil {
		ch := make(chan SSEEvent)
		close(ch)
		return ch, func() {}
	}
	ch := make(chan SSEEvent, h.bufSize)
	h.mu.Lock()
	if h.subs[tenantID] == nil {
		h.subs[tenantID] = make(map[chan SSEEvent]struct{})
	}
	h.subs[tenantID][ch] = struct{}{}
	h.mu.Unlock()

	var once sync.Once
	return ch, func() {
		once.Do(func() {
			h.mu.Lock()
			if m := h.subs[tenantID]; m != nil {
				delete(m, ch)
				if len(m) == 0 {
					delete(h.subs, tenantID)
				}
			}
			h.mu.Unlock()
			close(ch)
		})
	}
}

// Publish serializes payload as JSON and delivers it non-blockingly to every
// active subscriber of tenantID. Slow subscribers drop events rather than
// stalling writers.
func (h *SSEHub) Publish(tenantID uuid.UUID, eventName string, payload any) {
	if h == nil || tenantID == uuid.Nil || eventName == "" {
		return
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	ev := SSEEvent{Type: eventName, Data: raw}

	h.mu.RLock()
	defer h.mu.RUnlock()
	for ch := range h.subs[tenantID] {
		select {
		case ch <- ev:
		default:
		}
	}
}

// SubscriberCount reports the current number of active listeners for tenantID.
func (h *SSEHub) SubscriberCount(tenantID uuid.UUID) int {
	if h == nil {
		return 0
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.subs[tenantID])
}
