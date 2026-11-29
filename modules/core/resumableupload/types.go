// Package resumableupload provides tus 1.0.0 resumable uploads backed by tusd/v2.
// Modules register purpose-scoped handlers in Registry to authenticate creation,
// authorize status/cancellation, and react to finished uploads without owning
// chunk tables or transfer state machines.
package resumableupload

import (
	"context"
	"errors"
	"net/http"
	"sync"

	"github.com/google/uuid"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
)

const (
	// DefaultBasePath is the URL prefix mounted by UploadTusController.
	DefaultBasePath = "/api/uploads/tus"

	// HeaderUploadToken returns the per-upload bearer token on POST 201 Created.
	// Background transfer agents send it as "Authorization: Upload <token>".
	HeaderUploadToken = "X-Upload-Token"
	// HeaderUploadStatus reports the server-side processing state on POST/HEAD/PATCH:
	// "uploading", "finalizing", "completed", or "failed".
	HeaderUploadStatus = "X-Upload-Status"
	// HeaderUploadID reports the registered SDK upload ID once status is "completed".
	HeaderUploadID = "X-Upload-Id"
	// HeaderUploadFailureReason reports the stable failure reason when status is "failed".
	HeaderUploadFailureReason = "X-Upload-Failure-Reason"

	StatusUploading  = "uploading"
	StatusFinalizing = "finalizing"
	StatusCompleted  = "completed"
	StatusFailed     = "failed"
)

// UploadStore is the narrow upload-service contract required to adopt finished
// tus files into SDK uploads. *services.UploadService implements it.
type UploadStore interface {
	AdoptLocalFile(ctx context.Context, localPath string, data *upload.CreateDTO) (upload.Upload, error)
	AdoptLocalFilePrivate(ctx context.Context, localPath string, data *upload.CreateDTO, privatePath string) (upload.Upload, error)
	GetByID(ctx context.Context, id uint) (upload.Upload, error)
}

// CreateRequest carries client-declared upload parameters from a tus POST request.
// Client-supplied metadata keys starting with "_" are stripped before reaching handlers.
type CreateRequest struct {
	Size     int64
	Metadata map[string]string
}

// Info describes a stored resumable upload. Metadata contains only non-internal keys.
type Info struct {
	ID       string
	Purpose  string
	Size     int64
	Offset   int64
	Status   string
	UploadID uint
	Metadata map[string]string
}

// CreateDecision controls how the tus upload is created or resumed.
type CreateDecision struct {
	// ID optionally chooses a deterministic upload ID (must match ^[A-Za-z0-9_-]{1,128}$).
	// When an upload with this ID already exists, POST validates it with ValidateResume
	// and resumes it idempotently (rotating its upload token) rather than duplicating it.
	ID          string
	TenantID    uuid.UUID
	FileName    string
	Profile     upload.Profile
	PrivatePath string
	GeoPoint    *upload.GeoPoint
	// Metadata holds server-verified keys persisted alongside the upload (must not start with "_").
	Metadata map[string]string
	// Header adds extra headers to the POST response.
	Header http.Header
	// ValidateResume verifies an existing upload with the same deterministic ID matches
	// this request; returning an error aborts the POST (e.g. 409 Conflict).
	ValidateResume func(existing Info) error
	// SupersedeMatch terminates any other active (in-progress) uploads whose non-internal
	// metadata matches the predicate when this upload starts or resumes.
	SupersedeMatch func(existing Info) bool
}

// CompletedUpload is passed to Handler.OnComplete once all bytes have been
// received and registered as an SDK upload.
type CompletedUpload struct {
	ID       string
	TenantID uuid.UUID
	Size     int64
	Upload   upload.Upload
	Metadata map[string]string
}

// CompleteResult carries optional headers added to the final PATCH and subsequent HEAD responses.
type CompleteResult struct {
	Header http.Header
}

// PermanentFailureError signals that completion failed permanently for this file
// (for example corrupt container or target entity no longer accepts uploads).
// The tus upload is marked failed, its raw bytes are removed, and clients stop retrying.
// Any other error from OnComplete is treated as transient so the upload can be retried.
type PermanentFailureError struct {
	StatusCode int
	Reason     string
	Message    string
}

func (e *PermanentFailureError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return e.Reason
}

// AsPermanentFailure extracts *PermanentFailureError from err if present.
func AsPermanentFailure(err error) (*PermanentFailureError, bool) {
	var pf *PermanentFailureError
	if errors.As(err, &pf) {
		return pf, true
	}
	return nil, false
}

// Handler owns authorization and post-upload domain work for one upload purpose.
type Handler interface {
	// Purpose returns the value of the "purpose" tus Upload-Metadata key owned by this handler.
	Purpose() string
	// PreCreate authenticates and validates upload creation before any bytes are accepted.
	PreCreate(ctx context.Context, r *http.Request, req CreateRequest) (CreateDecision, error)
	// AuthorizeAccess authorizes non-token requests (HEAD/DELETE with a user session) for an upload.
	AuthorizeAccess(ctx context.Context, r *http.Request, info Info) error
	// OnComplete runs after all bytes have landed and been registered as an SDK upload.
	OnComplete(ctx context.Context, completed CompletedUpload) (CompleteResult, error)
}

// Registry maps upload purposes to their domain handlers.
type Registry struct {
	mu       sync.RWMutex
	handlers map[string]Handler
}

// NewRegistry creates an empty handler registry.
func NewRegistry() *Registry {
	return &Registry{handlers: make(map[string]Handler)}
}

// Register installs a handler for its Purpose(). Registering the same purpose
// again replaces the previous handler.
func (r *Registry) Register(h Handler) {
	if h == nil || h.Purpose() == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.handlers[h.Purpose()] = h
}

// Get returns the handler registered for purpose.
func (r *Registry) Get(purpose string) (Handler, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	h, ok := r.handlers[purpose]
	return h, ok
}
