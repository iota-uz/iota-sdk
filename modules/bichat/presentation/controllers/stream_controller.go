// Package controllers provides this package.
package controllers

import (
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
	"github.com/gorilla/mux"
	icons "github.com/iota-uz/icons/phosphor"
	"github.com/iota-uz/iota-sdk/modules/bichat/infrastructure/persistence"
	bichatmodsvcs "github.com/iota-uz/iota-sdk/modules/bichat/services"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/bichat/domain"
	bichatservices "github.com/iota-uz/iota-sdk/pkg/bichat/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/httpdto"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	"github.com/sirupsen/logrus"
)

// StreamController handles Server-Sent Events (SSE) for streaming chat responses.
type StreamController struct {
	streamService     bichatservices.StreamCommands
	sessionService    bichatservices.SessionQueries
	attachmentService bichatservices.AttachmentService
	opts              ControllerOptions
	logger            *logrus.Logger
}

const maxStreamRequestBodyBytes int64 = 32 << 20 // 32 MiB
const streamHeartbeatInterval = 15 * time.Second

// NewStreamController creates a new stream controller.
func NewStreamController(
	streamService bichatservices.StreamCommands,
	sessionService bichatservices.SessionQueries,
	attachmentService bichatservices.AttachmentService,
	opts ...ControllerOption,
) *StreamController {
	o := applyControllerOptions(opts...)
	return &StreamController{
		streamService:     streamService,
		sessionService:    sessionService,
		attachmentService: attachmentService,
		opts:              o,
		logger:            o.Logger,
	}
}

func (c *StreamController) Descriptor() application.ControllerDescriptor {
	return application.Descriptor("bichat.stream", 0,
		application.BaseRoute(http.MethodPost, c.opts.BasePath, "/stream"),
		application.BaseRoute(http.MethodPost, c.opts.BasePath, "/stream/stop"),
		application.BaseRoute(http.MethodGet, c.opts.BasePath, "/stream/status"),
		application.BaseRoute(http.MethodPost, c.opts.BasePath, "/stream/resume"),
		application.BaseRoute(http.MethodGet, c.opts.BasePath, "/stream/events"),
		application.BaseRoute(http.MethodGet, c.opts.BasePath, "/stream/active-runs"),
	).
		WithNav(application.NavNode{
			ID:       "bichat.stream",
			TitleKey: "NavigationLinks.BiChat",
			Path:     c.opts.BasePath,
			Icon:     icons.ChatCircle(icons.Props{Size: "20"}),
			IsBeta:   true,
		})
}

// Register registers HTTP routes for SSE streaming.
func (c *StreamController) Register(r *mux.Router) {
	commonMiddleware := []mux.MiddlewareFunc{
		middleware.Authorize(),
		middleware.RedirectNotAuthenticated(),
		middleware.ProvideUser(),
		middleware.ProvideDynamicLogo(),
		middleware.NavItems(),
		middleware.WithPageContext(),
	}

	subRouter := r.PathPrefix(c.opts.BasePath).Subrouter()
	subRouter.Use(commonMiddleware...)

	// Stream route
	subRouter.HandleFunc("/stream", c.StreamMessage).Methods("POST")
	subRouter.HandleFunc("/stream/stop", c.StopStream).Methods("POST")
	subRouter.HandleFunc("/stream/status", c.StreamStatus).Methods("GET")
	subRouter.HandleFunc("/stream/resume", c.ResumeStream).Methods("POST")
	// GET /stream/events is the cursor-based tail endpoint: EventSource
	// connects here after a POST /stream kicks off a run. Native
	// EventSource reconnect sends Last-Event-ID, which we forward to
	// the event log so the browser never sees a dropped event across
	// network blips / tab sleep.
	subRouter.HandleFunc("/stream/events", c.TailEvents).Methods("GET")
	// GET /stream/active-runs is the per-tenant sidebar fan-out. Used by
	// the React chat list to render a status dot next to each session
	// card without polling /stream/status per session.
	subRouter.HandleFunc("/stream/active-runs", c.TailActiveRuns).Methods("GET")
}

// StreamMessage handles SSE streaming for a message.
//
// Request Body:
//
//	{
//	  "sessionId": "uuid",
//	  "content": "Show me revenue for Q1",
//	  "attachments": []
//	}
//
// Response: Server-Sent Events stream
func (c *StreamController) StreamMessage(w http.ResponseWriter, r *http.Request) {
	const op serrors.Op = "StreamController.StreamMessage"

	// 1. Check for Flusher support
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming not supported", http.StatusInternalServerError)
		return
	}

	// 2. Get user
	user, err := composables.UseUser(r.Context())
	if err != nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	// 2b. Require access permission (so 403 is returned before body validation)
	if c.opts.RequireAccessPermission != nil {
		if err := composables.CanUser(r.Context(), c.opts.RequireAccessPermission); err != nil {
			http.Error(w, "Access denied", http.StatusForbidden)
			return
		}
	}

	// 3. Parse request
	type streamRequest struct {
		SessionID       uuid.UUID             `json:"sessionId"`
		Content         string                `json:"content"`
		Attachments     []AttachmentUploadDTO `json:"attachments"`
		DebugMode       bool                  `json:"debugMode"`
		ReplaceFrom     *uuid.UUID            `json:"replaceFromMessageId,omitempty"`
		ReasoningEffort *string               `json:"reasoningEffort,omitempty"`
		Model           *string               `json:"model,omitempty"`
		// RequestID is the client idempotency key. Duplicate sends with
		// the same RequestID within ~30 min converge on the same run.
		RequestID *uuid.UUID `json:"requestId,omitempty"`
	}

	var req streamRequest
	r.Body = http.MaxBytesReader(w, r.Body, maxStreamRequestBodyBytes)
	defer func() { _ = r.Body.Close() }()
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			http.Error(w, "Request too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	if req.SessionID == uuid.Nil {
		http.Error(w, "sessionId is required and must be a valid UUID", http.StatusBadRequest)
		return
	}

	domainAttachments, err := convertAttachmentDTOs(r.Context(), req.Attachments)
	if err != nil {
		message := "Invalid attachments"
		errorText := err.Error()
		if strings.Contains(errorText, "uploadId is required") || strings.Contains(errorText, "uploadId not found") {
			message = "Invalid attachments; upload artifacts first"
		}
		http.Error(w, message, http.StatusBadRequest)
		return
	}

	// 5. Validate write access
	if !c.requireStreamSessionAuth(w, r, req.SessionID, true) {
		return
	}

	// 6. Set SSE headers
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no") // Disable nginx buffering
	c.sendSSEComment(w, flusher, "stream-open")

	// 7. Stream chunks
	ctx := r.Context()
	var writeMu sync.Mutex
	sendEvent := func(event string, payload interface{}) {
		writeMu.Lock()
		defer writeMu.Unlock()
		c.sendSSEEvent(w, flusher, event, payload)
	}
	heartbeatStop := make(chan struct{})
	defer close(heartbeatStop)
	go func() {
		ticker := time.NewTicker(streamHeartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-heartbeatStop:
				return
			case <-ticker.C:
				sendEvent("ping", httpdto.StreamChunkPayload{
					Type:      string(bichatservices.ChunkTypePing),
					Timestamp: time.Now().UnixMilli(),
				})
			}
		}
	}()
	debugMode := c.debugModeAllowed(ctx, req.DebugMode)
	streamCtx := bichatservices.WithDebugMode(ctx, debugMode)

	err = c.streamService.SendMessageStream(streamCtx, bichatservices.SendMessageRequest{
		SessionID:            req.SessionID,
		UserID:               int64(user.ID()),
		Content:              req.Content,
		Attachments:          domainAttachments,
		DebugMode:            debugMode,
		ReplaceFromMessageID: req.ReplaceFrom,
		ReasoningEffort:      req.ReasoningEffort,
		Model:                req.Model,
		RequestID:            req.RequestID,
	}, func(chunk bichatservices.StreamChunk) {
		// Handle context cancellation
		select {
		case <-r.Context().Done():
			return
		default:
		}

		eventName, payload, _ := bichatmodsvcs.BuildPayload(chunk)
		// Post-encode error sanitisation: BuildPayload stores the raw error
		// string from the chunk, but browsers must only see safe messages.
		if chunk.Error != nil {
			payload.Error = c.streamClientErrorMessage(chunk.Error, chunk.Type)
		}
		sendEvent(string(eventName), payload)
	})

	if err != nil {
		// Log actual error server-side
		if c.logger != nil {
			c.logger.WithError(serrors.Wrap(op, err)).Error("Stream error")
		}

		// Send sanitized error to client
		sendEvent("error", httpdto.StreamChunkPayload{
			Type:      "error",
			Error:     c.streamClientErrorMessage(err, bichatservices.ChunkTypeError),
			Timestamp: time.Now().UnixMilli(),
		})
		return
	}

	// Send done event
	sendEvent("done", httpdto.StreamChunkPayload{
		Type:      "done",
		Timestamp: time.Now().UnixMilli(),
	})
}

// debugModeAllowed is the only place a client request can turn debug mode
// on. The result overwrites both carriers (request field and context) so the
// async run queue and the agent see the same decision.
func (c *StreamController) debugModeAllowed(ctx context.Context, requested bool) bool {
	if !requested || c.opts.DebugModeAuthorizer == nil {
		return false
	}
	return c.opts.DebugModeAuthorizer(ctx)
}

// StopStream handles POST /stream/stop to cancel active generation for a session.
// Request body: { "sessionId": "uuid" }. No partial assistant message is persisted.
func (c *StreamController) StopStream(w http.ResponseWriter, r *http.Request) {
	const op serrors.Op = "StreamController.StopStream"
	type stopRequest struct {
		SessionID uuid.UUID `json:"sessionId"`
	}
	var req stopRequest
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	defer func() { _ = r.Body.Close() }()
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	if req.SessionID == uuid.Nil {
		http.Error(w, "sessionId is required and must be a valid UUID", http.StatusBadRequest)
		return
	}
	if !c.requireStreamSessionAuth(w, r, req.SessionID, true) {
		return
	}

	if err := c.streamService.StopGeneration(r.Context(), req.SessionID); err != nil {
		wrapped := serrors.Wrap(op, err)
		if errors.Is(err, domain.ErrNoActiveRun) || errors.Is(err, bichatservices.ErrRunNotFoundOrFinished) {
			// Known condition: stop called when session is no longer streaming.
			// Preserve idempotent API behavior and just log for observability.
			if c.logger != nil {
				c.logger.WithError(wrapped).Info("StopGeneration called for non-streaming session")
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		if c.logger != nil {
			c.logger.WithError(wrapped).Error("StopGeneration failed")
		}
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// requireStreamSessionAuth ensures the user is authenticated, has stream access, and has the required capability.
// On failure it writes the appropriate HTTP error to w and returns false. On success it returns true.
func (c *StreamController) requireStreamSessionAuth(w http.ResponseWriter, r *http.Request, sessionID uuid.UUID, requireWrite bool) bool {
	user, err := composables.UseUser(r.Context())
	if err != nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return false
	}
	if c.opts.RequireAccessPermission != nil {
		if err := composables.CanUser(r.Context(), c.opts.RequireAccessPermission); err != nil {
			http.Error(w, "Access denied", http.StatusForbidden)
			return false
		}
	}
	readAll := false
	if c.opts.ReadAllPermission != nil {
		readAll = composables.CanUser(r.Context(), c.opts.ReadAllPermission) == nil
	}
	access, err := c.sessionService.ResolveSessionAccess(r.Context(), sessionID, int64(user.ID()), readAll)
	if err != nil {
		if errors.Is(err, persistence.ErrSessionNotFound) {
			http.Error(w, "Session not found", http.StatusNotFound)
		} else {
			http.Error(w, "Internal server error", http.StatusInternalServerError)
		}
		return false
	}
	if err := access.Require(requireWrite, false); err != nil {
		http.Error(w, "Access denied", http.StatusForbidden)
		return false
	}
	return true
}

// StreamStatus handles GET /stream/status?sessionId=uuid for refresh-safe resume.
// Returns JSON: { "active": bool, "runId": "uuid"?, "snapshot": { "partialContent", "partialMetadata" }?, "startedAt": "ISO8601"? }.
func (c *StreamController) StreamStatus(w http.ResponseWriter, r *http.Request) {
	sessionIDStr := r.URL.Query().Get("sessionId")
	if sessionIDStr == "" {
		http.Error(w, "sessionId is required", http.StatusBadRequest)
		return
	}
	sessionID, err := uuid.Parse(sessionIDStr)
	if err != nil || sessionID == uuid.Nil {
		http.Error(w, "sessionId must be a valid UUID", http.StatusBadRequest)
		return
	}
	if !c.requireStreamSessionAuth(w, r, sessionID, false) {
		return
	}

	status, err := c.streamService.GetStreamStatus(r.Context(), sessionID)
	if err != nil {
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	type statusPayload struct {
		Active    bool                           `json:"active"`
		RunID     string                         `json:"runId,omitempty"`
		Snapshot  *httpdto.StreamSnapshotPayload `json:"snapshot,omitempty"`
		StartedAt int64                          `json:"startedAt,omitempty"`
	}
	payload := statusPayload{Active: status.Active}
	if status.Active {
		payload.RunID = status.RunID.String()
		payload.Snapshot = &httpdto.StreamSnapshotPayload{
			PartialContent:  status.Snapshot.PartialContent,
			PartialMetadata: status.Snapshot.PartialMetadata,
		}
		payload.StartedAt = status.StartedAt.UnixMilli()
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		http.Error(w, "failed to encode response", http.StatusInternalServerError)
	}
}

// ResumeStream handles POST /stream/resume for reconnecting to an active run.
// Request body: { "sessionId": "uuid", "runId": "uuid" }. Response: SSE stream (snapshot event then content/done/error).
func (c *StreamController) ResumeStream(w http.ResponseWriter, r *http.Request) {
	const op serrors.Op = "StreamController.ResumeStream"

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming not supported", http.StatusInternalServerError)
		return
	}

	type resumeRequest struct {
		SessionID uuid.UUID `json:"sessionId"`
		RunID     uuid.UUID `json:"runId"`
	}
	var req resumeRequest
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	defer func() { _ = r.Body.Close() }()
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	if req.SessionID == uuid.Nil || req.RunID == uuid.Nil {
		http.Error(w, "sessionId and runId are required", http.StatusBadRequest)
		return
	}
	if !c.requireStreamSessionAuth(w, r, req.SessionID, false) {
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	c.sendSSEComment(w, flusher, "stream-open")

	var writeMu sync.Mutex
	sendEvent := func(event string, payload interface{}) {
		writeMu.Lock()
		defer writeMu.Unlock()
		c.sendSSEEvent(w, flusher, event, payload)
	}
	heartbeatStop := make(chan struct{})
	defer close(heartbeatStop)
	go func() {
		ticker := time.NewTicker(streamHeartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case <-heartbeatStop:
				return
			case <-ticker.C:
				sendEvent("ping", httpdto.StreamChunkPayload{
					Type:      string(bichatservices.ChunkTypePing),
					Timestamp: time.Now().UnixMilli(),
				})
			}
		}
	}()

	err := c.streamService.ResumeStream(r.Context(), req.SessionID, req.RunID, func(chunk bichatservices.StreamChunk) {
		eventName, payload, _ := bichatmodsvcs.BuildPayload(chunk)
		// Post-encode error sanitisation: BuildPayload stores the raw error
		// string from the chunk, but browsers must only see safe messages.
		if chunk.Error != nil {
			payload.Error = c.streamClientErrorMessage(chunk.Error, chunk.Type)
		}
		sendEvent(string(eventName), payload)
	})
	if err != nil {
		if errors.Is(err, bichatservices.ErrRunNotFoundOrFinished) {
			http.Error(w, "Run not found or already finished", http.StatusNotFound)
			return
		}
		if c.logger != nil {
			c.logger.WithError(serrors.Wrap(op, err)).Error("Resume stream error")
		}
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	sendEvent("done", httpdto.StreamChunkPayload{
		Type:      "done",
		Timestamp: time.Now().UnixMilli(),
	})
}

// TailEvents handles GET /stream/events?sessionId=...&runId=... — a pure
// SSE reader over the durable per-run Redis event log. The browser's
// native EventSource auto-reconnect sends Last-Event-ID on every resumed
// connection; we forward it to RunEventLog so replay is always cursor-
// exact.
//
// For malformed input, the handler responds with HTTP 400 before starting
// the stream. For valid SSE requests, the handler establishes an HTTP 200
// event stream and reports runtime conditions such as an unavailable event
// log or an unknown/finished run via an SSE `error` event payload so
// clients can handle them without switching transports.
func (c *StreamController) TailEvents(w http.ResponseWriter, r *http.Request) {
	const op serrors.Op = "StreamController.TailEvents"

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming not supported", http.StatusInternalServerError)
		return
	}

	sessionIDStr := r.URL.Query().Get("sessionId")
	runIDStr := r.URL.Query().Get("runId")
	if sessionIDStr == "" || runIDStr == "" {
		http.Error(w, "sessionId and runId are required", http.StatusBadRequest)
		return
	}
	sessionID, err := uuid.Parse(sessionIDStr)
	if err != nil || sessionID == uuid.Nil {
		http.Error(w, "sessionId must be a valid UUID", http.StatusBadRequest)
		return
	}
	runID, err := uuid.Parse(runIDStr)
	if err != nil || runID == uuid.Nil {
		http.Error(w, "runId must be a valid UUID", http.StatusBadRequest)
		return
	}
	if !c.requireStreamSessionAuth(w, r, sessionID, false) {
		return
	}

	// Native EventSource reconnect ships this header; if it's empty the
	// client wants a full replay from the beginning.
	lastEventID := strings.TrimSpace(r.Header.Get("Last-Event-ID"))

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	c.sendSSEComment(w, flusher, "stream-open")

	var writeMu sync.Mutex
	heartbeatStop := make(chan struct{})
	defer close(heartbeatStop)
	go func() {
		ticker := time.NewTicker(streamHeartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case <-heartbeatStop:
				return
			case <-ticker.C:
				writeMu.Lock()
				c.sendSSEComment(w, flusher, "ping")
				writeMu.Unlock()
			}
		}
	}()

	err = c.streamService.TailRunEvents(r.Context(), sessionID, runID, lastEventID, func(evt bichatservices.RunEventDelivery) {
		writeMu.Lock()
		defer writeMu.Unlock()
		eventName := evt.Type
		if eventName == "" {
			eventName = string(httpdto.StreamEventChunk)
		}
		// Emit SSE triple with id: + event: + data:. The id: line is
		// what EventSource stores in the browser's internal Last-Event-ID
		// state so a reconnect targets the right cursor.
		_, _ = fmt.Fprintf(w, "id: %s\n", evt.StreamID)
		_, _ = fmt.Fprintf(w, "event: %s\n", eventName)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", evt.Payload)
		flusher.Flush()
	})
	if err != nil {
		if errors.Is(err, bichatservices.ErrRunEventLogUnavailable) {
			if c.logger != nil {
				c.logger.WithError(serrors.Wrap(op, err)).Warn("TailEvents: run event log unavailable")
			}
			writeMu.Lock()
			defer writeMu.Unlock()
			c.sendSSEEvent(w, flusher, "error", httpdto.StreamChunkPayload{
				Type:      "error",
				Error:     "run event log unavailable",
				Timestamp: time.Now().UnixMilli(),
			})
			return
		}
		if errors.Is(err, bichatservices.ErrRunNotFoundOrFinished) {
			if c.logger != nil {
				c.logger.WithError(serrors.Wrap(op, err)).Warn("TailEvents: run not found or already finished")
			}
			writeMu.Lock()
			defer writeMu.Unlock()
			c.sendSSEEvent(w, flusher, "error", httpdto.StreamChunkPayload{
				Type:      "error",
				Error:     "run not found or already finished",
				Timestamp: time.Now().UnixMilli(),
			})
			return
		}
		if c.logger != nil {
			c.logger.WithError(serrors.Wrap(op, err)).
				WithField("session_id", sessionID.String()).
				WithField("run_id", runID.String()).
				WithField("stage", "event_log_tail").Error("TailEvents failed")
		}
		if r.Context().Err() == nil {
			writeMu.Lock()
			defer writeMu.Unlock()
			c.sendSSEEvent(w, flusher, "error", httpdto.StreamChunkPayload{
				Type: "error", Error: "run event stream interrupted", Timestamp: time.Now().UnixMilli(),
			})
		}
	}
}

// TailActiveRuns handles GET /stream/active-runs — the per-tenant
// sidebar fan-out used by the chat list to render a status dot per
// session. A connect sends one `snapshot` event per currently-running
// session, then live `update` events per status transition
// (streaming / completed / cancelled / failed / queued).
//
// Tenant scope is taken from the authenticated request context; the
// handler has no query parameters. If the active-run index is not
// configured or otherwise unavailable, the stream emits an SSE `error`
// event instead of returning a 503 response.
func (c *StreamController) TailActiveRuns(w http.ResponseWriter, r *http.Request) {
	const op serrors.Op = "StreamController.TailActiveRuns"

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming not supported", http.StatusInternalServerError)
		return
	}
	if _, err := composables.UseUser(r.Context()); err != nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	if c.opts.RequireAccessPermission != nil {
		if err := composables.CanUser(r.Context(), c.opts.RequireAccessPermission); err != nil {
			http.Error(w, "Access denied", http.StatusForbidden)
			return
		}
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	c.sendSSEComment(w, flusher, "stream-open")

	var writeMu sync.Mutex
	heartbeatStop := make(chan struct{})
	defer close(heartbeatStop)
	go func() {
		ticker := time.NewTicker(streamHeartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case <-heartbeatStop:
				return
			case <-ticker.C:
				writeMu.Lock()
				c.sendSSEComment(w, flusher, "ping")
				writeMu.Unlock()
			}
		}
	}()

	err := c.streamService.TailActiveRuns(r.Context(), func(evt bichatservices.ActiveRunDelivery) {
		writeMu.Lock()
		defer writeMu.Unlock()
		payload := struct {
			SessionID string `json:"sessionId"`
			RunID     string `json:"runId"`
			Status    string `json:"status"`
			UpdatedAt int64  `json:"updatedAt"`
		}{
			SessionID: evt.SessionID.String(),
			RunID:     evt.RunID.String(),
			Status:    evt.Status,
			UpdatedAt: evt.UpdatedAt,
		}
		c.sendSSEEvent(w, flusher, evt.Event, payload)
	})
	if err != nil {
		if errors.Is(err, bichatservices.ErrActiveRunIndexUnavailable) || errors.Is(err, bichatservices.ErrRunEventLogUnavailable) {
			if c.logger != nil {
				c.logger.WithError(serrors.Wrap(op, err)).Warn("TailActiveRuns: active-run index unavailable")
			}
			writeMu.Lock()
			defer writeMu.Unlock()
			c.sendSSEEvent(w, flusher, "error", map[string]string{
				"error": "active-run index unavailable",
			})
			return
		}
		if c.logger != nil {
			c.logger.WithError(serrors.Wrap(op, err)).Error("TailActiveRuns failed")
		}
	}
}

// Helper methods

// sendSSEEvent sends an SSE event with the given name and data
func (c *StreamController) sendSSEEvent(w http.ResponseWriter, flusher http.Flusher, event string, data interface{}) {
	jsonData, err := json.Marshal(data)
	if err != nil {
		// If we can't marshal, send a plain error
		_, _ = fmt.Fprintf(w, "event: error\n")
		_, _ = fmt.Fprintf(w, "data: {\"type\":\"error\",\"error\":\"Failed to serialize data\"}\n\n")
		flusher.Flush()
		return
	}

	_, _ = fmt.Fprintf(w, "event: %s\n", event)
	_, _ = fmt.Fprintf(w, "data: %s\n\n", jsonData)
	flusher.Flush()
}

func (c *StreamController) sendSSEComment(w http.ResponseWriter, flusher http.Flusher, comment string) {
	if strings.TrimSpace(comment) == "" {
		comment = "stream-open"
	}
	_, _ = fmt.Fprintf(w, ": %s\n\n", comment)
	flusher.Flush()
}

func (c *StreamController) streamClientErrorMessage(err error, chunkType bichatservices.ChunkType) string {
	if err == nil {
		return ""
	}
	if chunkType != bichatservices.ChunkTypeError {
		return sanitizeErrorString(err)
	}

	code, _, _ := bichatmodsvcs.ParseProviderStreamError(err.Error())
	if normalized := bichatmodsvcs.NormalizeProviderError(code, err.Error()); normalized != "" {
		return normalized
	}
	return bichatmodsvcs.StreamFailedError
}

func sanitizeErrorString(err error) string {
	if err == nil {
		return ""
	}
	return "internal error"
}
