package resumableupload

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sirupsen/logrus"
	"github.com/tus/lockfile"
	"github.com/tus/tusd/v2/pkg/filelocker"
	"github.com/tus/tusd/v2/pkg/filestore"
	"github.com/tus/tusd/v2/pkg/handler"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/uploadsconfig"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	"github.com/iota-uz/iota-sdk/pkg/serrors/serrorhttp"
)

const (
	tusSubdir             = ".tus"
	defaultIdleTTL        = 24 * time.Hour
	defaultDoneTTL        = 24 * time.Hour
	defaultMaxUploadSize  = 2 << 30 // 2 GiB
	defaultSweepInterval  = 5 * time.Minute
	finalizeTimeout       = 60 * time.Second
	tusVersion            = "1.0.0"
	metaKeyPurpose        = "_purpose"
	metaKeyTokenHash      = "_token_hash"
	metaKeyTenantID       = "_tenant_id"
	metaKeyFileName       = "_filename"
	metaKeyProfile        = "_profile"
	metaKeyPrivatePath    = "_private_path"
	metaKeyLat            = "_lat"
	metaKeyLng            = "_lng"
	metaKeySDKUploadID    = "_sdk_upload_id"
	metaKeyExpiresAt      = "_expires_at"
	authUploadTokenPrefix = "Upload "
)

var validUploadID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

type pendingCreateContextKey struct{}

type pendingCreate struct {
	id         string
	token      string
	tokenHash  string
	purpose    string
	decision   CreateDecision
	expiresAt  time.Time
	extraMeta  map[string]string
	respHeader http.Header
}

type doneRecord struct {
	ID            string            `json:"id"`
	Purpose       string            `json:"purpose"`
	TenantID      string            `json:"tenant_id"`
	Size          int64             `json:"size"`
	Status        string            `json:"status"`
	UploadID      uint              `json:"upload_id,omitempty"`
	FailureStatus int               `json:"failure_status,omitempty"`
	FailureReason string            `json:"failure_reason,omitempty"`
	TokenHash     string            `json:"token_hash"`
	Metadata      map[string]string `json:"metadata,omitempty"`
	Headers       map[string]string `json:"headers,omitempty"`
	ExpiresAt     time.Time         `json:"expires_at"`
}

// Options tunes the resumable upload service. Zero values use safe defaults.
type Options struct {
	BasePath      string
	Directory     string
	MaxSize       int64
	IdleTTL       time.Duration
	DoneTTL       time.Duration
	SweepInterval time.Duration
	Logger        *logrus.Logger
}

// Service serves tus 1.0.0 resumable uploads backed by tusd/v2 filestore and filelocker.
type Service struct {
	registry      *Registry
	uploads       UploadStore
	pool          *pgxpool.Pool
	logger        *logrus.Logger
	dir           string
	basePath      string
	maxSize       int64
	idleTTL       time.Duration
	doneTTL       time.Duration
	sweepInterval time.Duration
	store         filestore.FileStore
	locker        filelocker.FileLocker
	tus           *handler.UnroutedHandler
	now           func() time.Time
}

// NewService constructs a resumable upload service rooted at <uploadsCfg.PrivatePath()>/.tus
// so staging files stay inside the uploads filesystem root (allowing O(1) atomic rename on fs)
// while remaining blocked from public static file serving.
func NewService(
	registry *Registry,
	uploads UploadStore,
	uploadsCfg *uploadsconfig.Config,
	pool *pgxpool.Pool,
	opts ...Options,
) (*Service, error) {
	const op serrors.Op = "resumableupload.NewService"
	var cfg Options
	if len(opts) > 0 {
		cfg = opts[0]
	}
	if registry == nil {
		registry = NewRegistry()
	}
	basePath := strings.TrimSpace(cfg.BasePath)
	if basePath == "" {
		basePath = DefaultBasePath
	}
	basePath = "/" + strings.Trim(basePath, "/")

	dir := strings.TrimSpace(cfg.Directory)
	if dir == "" {
		if uploadsCfg != nil {
			dir = filepath.Join(uploadsCfg.PrivatePath(), tusSubdir)
		} else {
			dir = filepath.Join("static", uploadsconfig.PrivateDirectory, tusSubdir)
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, serrors.Wrap(op, err)
	}

	maxSize := cfg.MaxSize
	if maxSize <= 0 {
		maxSize = defaultMaxUploadSize
	}
	idleTTL := cfg.IdleTTL
	if idleTTL <= 0 {
		idleTTL = defaultIdleTTL
	}
	doneTTL := cfg.DoneTTL
	if doneTTL <= 0 {
		doneTTL = defaultDoneTTL
	}
	sweepInterval := cfg.SweepInterval
	if sweepInterval <= 0 {
		sweepInterval = defaultSweepInterval
	}
	logger := cfg.Logger
	if logger == nil {
		logger = logrus.StandardLogger()
	}

	store := filestore.New(dir)
	locker := filelocker.New(dir)
	composer := handler.NewStoreComposer()
	// Register only core + termination + locking so unsupported creation-defer-length
	// and unauthenticated concatenation extensions are disabled and never advertised.
	composer.UseCore(store)
	composer.UseTerminater(store)
	locker.UseIn(composer)

	svc := &Service{
		registry:      registry,
		uploads:       uploads,
		pool:          pool,
		logger:        logger,
		dir:           dir,
		basePath:      basePath,
		maxSize:       maxSize,
		idleTTL:       idleTTL,
		doneTTL:       doneTTL,
		sweepInterval: sweepInterval,
		store:         store,
		locker:        locker,
		now:           time.Now,
	}

	corsCfg := handler.DefaultCorsConfig
	corsCfg.AllowHeaders = corsCfg.AllowHeaders + ", Upload-Checksum, " + HeaderUploadToken
	corsCfg.ExposeHeaders = corsCfg.ExposeHeaders + ", " + strings.Join([]string{
		HeaderUploadToken,
		HeaderUploadStatus,
		HeaderUploadID,
		HeaderUploadFailureReason,
	}, ", ")

	tusHandler, err := handler.NewUnroutedHandler(handler.Config{
		BasePath:                         basePath + "/",
		StoreComposer:                    composer,
		MaxSize:                          maxSize,
		DisableDownload:                  true,
		RespectForwardedHeaders:          true,
		Cors:                             &corsCfg,
		GracefulRequestCompletionTimeout: finalizeTimeout,
		PreUploadCreateCallback:          svc.preUploadCreate,
		PreFinishResponseCallback:        svc.preFinishResponse,
	})
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	svc.tus = tusHandler
	return svc, nil
}

// BasePath returns the configured URL prefix without a trailing slash (e.g. "/api/uploads/tus").
func (s *Service) BasePath() string {
	return s.basePath
}

// Registry returns the purpose handler registry attached to this service.
func (s *Service) Registry() *Registry {
	return s.registry
}

// StartCleaner starts a periodic background Sweep loop until the returned stop function is called.
func (s *Service) StartCleaner(ctx context.Context) func(context.Context) error {
	cleanCtx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(s.sweepInterval)
		defer ticker.Stop()
		for {
			select {
			case <-cleanCtx.Done():
				return
			case <-ticker.C:
				if err := s.Sweep(cleanCtx); err != nil {
					s.logger.WithError(err).Warn("resumableupload sweep failed")
				}
			}
		}
	}()
	return func(stopCtx context.Context) error {
		cancel()
		select {
		case <-done:
			return nil
		case <-stopCtx.Done():
			return stopCtx.Err()
		}
	}
}

// ServeHTTP dispatches tus protocol requests (OPTIONS, POST, HEAD, PATCH, DELETE).
func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.pool != nil {
		if _, err := composables.UsePool(r.Context()); err != nil {
			r = r.WithContext(composables.WithPool(r.Context(), s.pool))
		}
	}

	// Wrap HEAD responses before tusd.Middleware caches w in its httpContext so
	// internal "_" metadata keys are always stripped before headers hit the wire.
	if r.Method == http.MethodHead || (r.Method == http.MethodPost && strings.EqualFold(r.Header.Get("X-Http-Method-Override"), http.MethodHead)) {
		w = &headSanitizingWriter{ResponseWriter: w}
	}

	// Let tusd handle CORS headers and OPTIONS preflight uniformly.
	s.tus.Middleware(http.HandlerFunc(s.route)).ServeHTTP(w, r)
}

func (s *Service) route(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(r.URL.Path, s.basePath)
	rel = strings.Trim(rel, "/")

	if rel == "" {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST, OPTIONS")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		s.handlePost(w, r)
		return
	}

	if !validUploadID.MatchString(rel) {
		writeError(w, serrors.New(serrors.NotFound, "upload not found").WithReason("upload_not_found"))
		return
	}

	switch r.Method {
	case http.MethodHead, http.MethodPatch, http.MethodDelete:
		s.handleUploadResource(w, r, rel)
	default:
		w.Header().Set("Allow", "HEAD, PATCH, DELETE, OPTIONS")
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (s *Service) handlePost(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Tus-Resumable") != tusVersion {
		w.Header().Set("Tus-Version", tusVersion)
		w.WriteHeader(http.StatusPreconditionFailed)
		return
	}

	sizeStr := strings.TrimSpace(r.Header.Get("Upload-Length"))
	size, err := strconv.ParseInt(sizeStr, 10, 64)
	if err != nil || size <= 0 || size > s.maxSize {
		writeError(w, serrors.New(serrors.Invalid, "invalid upload length").WithReason("upload_length_invalid"))
		return
	}

	rawMeta, err := parseMetadataHeader(r.Header.Get("Upload-Metadata"))
	if err != nil {
		writeError(w, serrors.New(serrors.Invalid, "invalid upload metadata").WithReason("upload_metadata_invalid"))
		return
	}
	clientMeta := stripInternalMetadata(rawMeta)
	purpose := strings.TrimSpace(clientMeta["purpose"])
	h, ok := s.registry.Get(purpose)
	if !ok {
		writeError(w, serrors.New(serrors.Invalid, "unsupported upload purpose").WithReason("upload_purpose_unsupported"))
		return
	}

	decision, err := h.PreCreate(r.Context(), r, CreateRequest{
		Size:     size,
		Metadata: clientMeta,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	if decision.ID != "" && !validUploadID.MatchString(decision.ID) {
		writeError(w, serrors.New(serrors.Internal, "invalid upload identifier"))
		return
	}
	if decision.TenantID == uuid.Nil {
		if tenantID, err := composables.UseTenantID(r.Context()); err == nil {
			decision.TenantID = tenantID
		}
	}
	if decision.TenantID == uuid.Nil {
		writeError(w, serrors.New(serrors.Internal, "upload tenant is required"))
		return
	}

	token, tokenHash, err := newUploadToken()
	if err != nil {
		writeError(w, serrors.New(serrors.Internal, "failed to allocate upload token"))
		return
	}
	expiresAt := s.now().Add(s.idleTTL)

	// Deterministic ID resume: if an upload with decision.ID already exists,
	// validate and resume/report it idempotently instead of overwriting it.
	if decision.ID != "" {
		handled, shouldSupersede := s.tryResumeDeterministic(w, r, h, decision, size, token, tokenHash, expiresAt)
		if handled {
			// Supersede after tryResumeDeterministic has released decision.ID's lock
			// so concurrent resumes never form a lock-acquisition cycle.
			if shouldSupersede && decision.SupersedeMatch != nil {
				s.supersedeActive(r.Context(), purpose, decision.ID, decision.SupersedeMatch)
			}
			return
		}
	}

	extraMeta := buildPersistedMetadata(purpose, decision, clientMeta, tokenHash, expiresAt)
	pending := &pendingCreate{
		id:         decision.ID,
		token:      token,
		tokenHash:  tokenHash,
		purpose:    purpose,
		decision:   decision,
		expiresAt:  expiresAt,
		extraMeta:  extraMeta,
		respHeader: decision.Header,
	}

	cloned := r.Clone(context.WithValue(r.Context(), pendingCreateContextKey{}, pending))
	cloned.URL.Path = "/"
	cw := &statusCapturingWriter{ResponseWriter: w}
	s.tus.PostFile(cw, cloned)

	// Supersede older in-flight uploads only after the replacement exists so a
	// failed POST never destroys an otherwise healthy transfer.
	if decision.SupersedeMatch != nil && cw.statusCode == http.StatusCreated {
		keepID := decision.ID
		if keepID == "" {
			if loc := cw.Header().Get("Location"); loc != "" {
				if idx := strings.LastIndex(loc, "/"); idx >= 0 {
					keepID = loc[idx+1:]
				}
			}
		}
		s.supersedeActive(r.Context(), purpose, keepID, decision.SupersedeMatch)
	}
}

func (s *Service) tryResumeDeterministic(
	w http.ResponseWriter,
	r *http.Request,
	h Handler,
	decision CreateDecision,
	size int64,
	token, tokenHash string,
	expiresAt time.Time,
) (bool, bool) {
	id := decision.ID
	lock, err := s.locker.NewLock(id)
	if err != nil {
		writeError(w, serrors.New(serrors.Internal, "failed to prepare upload lock"))
		return true, false
	}
	if err := lock.Lock(r.Context(), func() {}); err != nil {
		writeError(w, serrors.New(serrors.Internal, "upload is currently busy"))
		return true, false
	}
	defer func() { _ = lock.Unlock() }()

	if done, ok, err := s.readDone(id); err != nil {
		writeError(w, serrors.New(serrors.Internal, "failed to read completed upload"))
		return true, false
	} else if ok {
		if done.Purpose != h.Purpose() || done.TenantID != decision.TenantID.String() {
			writeError(w, serrors.New(serrors.Conflict, "upload id belongs to another scope").WithReason("upload_id_conflict"))
			return true, false
		}
		if done.Status == StatusFailed {
			// Failed transfers can be started fresh with the same recording ID.
			_ = os.Remove(s.donePath(id))
			return false, false
		}
		if decision.ValidateResume != nil {
			info := Info{
				ID:       done.ID,
				Purpose:  done.Purpose,
				Size:     done.Size,
				Offset:   done.Size,
				Status:   done.Status,
				UploadID: done.UploadID,
				Metadata: cloneMap(done.Metadata),
			}
			if err := decision.ValidateResume(info); err != nil {
				writeError(w, err)
				return true, false
			}
		}
		if size != done.Size {
			writeError(w, serrors.New(serrors.Conflict, "upload size does not match existing upload").WithReason("upload_size_mismatch"))
			return true, false
		}
		done.TokenHash = tokenHash
		done.ExpiresAt = s.now().Add(s.doneTTL)
		if err := s.writeDone(done); err != nil {
			writeError(w, serrors.New(serrors.Internal, "failed to persist upload resume token"))
			return true, false
		}
		s.writeResumePostResponse(w, r, id, done.Size, done.Size, token, done.Status, done.UploadID, done.FailureReason, done.Headers, decision.Header)
		return true, false
	}

	fileInfo, ok, err := s.readRawInfo(id)
	if err != nil {
		writeError(w, serrors.New(serrors.Internal, "failed to read upload info"))
		return true, false
	}
	if !ok {
		return false, false
	}

	if fileInfo.MetaData[metaKeyPurpose] != h.Purpose() || fileInfo.MetaData[metaKeyTenantID] != decision.TenantID.String() {
		writeError(w, serrors.New(serrors.Conflict, "upload id belongs to another scope").WithReason("upload_id_conflict"))
		return true, false
	}

	binStat, statErr := os.Stat(s.binPath(id))
	var offset int64
	if statErr == nil {
		offset = binStat.Size()
	} else if fileInfo.MetaData[metaKeySDKUploadID] != "" {
		offset = fileInfo.Size
	} else {
		// Orphaned .info without binary file or adopted SDK upload; clean up and create fresh.
		_ = os.Remove(s.infoPath(id))
		return false, false
	}

	if decision.ValidateResume != nil {
		info := publicInfoFromFileInfo(fileInfo, offset)
		if err := decision.ValidateResume(info); err != nil {
			writeError(w, err)
			return true, false
		}
	}
	if size != fileInfo.Size {
		writeError(w, serrors.New(serrors.Conflict, "upload size does not match existing upload").WithReason("upload_size_mismatch"))
		return true, false
	}

	// If expired while incomplete, restart cleanly so stale partial bytes are discarded.
	if s.isUploadExpired(id, fileInfo.MetaData, s.now()) && offset < fileInfo.Size && fileInfo.MetaData[metaKeySDKUploadID] == "" {
		_ = os.Remove(s.binPath(id))
		_ = os.Remove(s.infoPath(id))
		return false, false
	}

	fileInfo.Offset = offset
	fileInfo.MetaData[metaKeyTokenHash] = tokenHash
	fileInfo.MetaData[metaKeyExpiresAt] = expiresAt.UTC().Format(time.RFC3339)
	if err := s.writeRawInfo(fileInfo); err != nil {
		writeError(w, serrors.New(serrors.Internal, "failed to refresh upload info"))
		return true, false
	}

	// If every byte already landed (e.g. previous finish crashed), finalize now.
	if offset == fileInfo.Size {
		done, finalizeErr := s.finalizeLocked(r.Context(), fileInfo)
		if finalizeErr == nil && done != nil {
			s.writeResumePostResponse(w, r, id, done.Size, done.Size, token, done.Status, done.UploadID, done.FailureReason, done.Headers, decision.Header)
			return true, true
		}
		// Transient failure: client can poll HEAD or retry later; bytes are safe.
		s.writeResumePostResponse(w, r, id, fileInfo.Size, offset, token, StatusFinalizing, 0, "", nil, decision.Header)
		return true, true
	}

	s.writeResumePostResponse(w, r, id, fileInfo.Size, offset, token, StatusUploading, 0, "", nil, decision.Header)
	return true, true
}

func (s *Service) writeResumePostResponse(
	w http.ResponseWriter,
	r *http.Request,
	id string,
	size, offset int64,
	token, status string,
	uploadID uint,
	failureReason string,
	doneHeaders map[string]string,
	extraHeaders http.Header,
) {
	copyHeaders(w.Header(), extraHeaders)
	for k, v := range doneHeaders {
		w.Header().Set(k, v)
	}
	w.Header().Set("Tus-Resumable", tusVersion)
	w.Header().Set("Location", s.locationURL(r, id))
	w.Header().Set("Upload-Offset", strconv.FormatInt(offset, 10))
	w.Header().Set("Upload-Length", strconv.FormatInt(size, 10))
	w.Header().Set(HeaderUploadToken, token)
	w.Header().Set(HeaderUploadStatus, status)
	if uploadID > 0 {
		w.Header().Set(HeaderUploadID, strconv.FormatUint(uint64(uploadID), 10))
	}
	if failureReason != "" {
		w.Header().Set(HeaderUploadFailureReason, failureReason)
	}
	w.WriteHeader(http.StatusCreated)
}

func (s *Service) preUploadCreate(hook handler.HookEvent) (handler.HTTPResponse, handler.FileInfoChanges, error) {
	pending, ok := hook.Context.Value(pendingCreateContextKey{}).(*pendingCreate)
	if !ok || pending == nil {
		return handler.HTTPResponse{}, handler.FileInfoChanges{}, handler.NewError("upload_not_initialized", "upload creation not initialized", http.StatusInternalServerError)
	}
	headers := handler.HTTPHeader{
		HeaderUploadToken:  pending.token,
		HeaderUploadStatus: StatusUploading,
	}
	for k, vals := range pending.respHeader {
		if len(vals) > 0 {
			headers[k] = vals[0]
		}
	}
	return handler.HTTPResponse{Header: headers}, handler.FileInfoChanges{
		ID:       pending.id,
		MetaData: handler.MetaData(pending.extraMeta),
	}, nil
}

func (s *Service) handleUploadResource(w http.ResponseWriter, r *http.Request, id string) {
	// 1. Check completed/failed sidecar first.
	if done, ok, err := s.readDone(id); err != nil {
		writeError(w, serrors.New(serrors.Internal, "failed to read upload status"))
		return
	} else if ok {
		if !s.authorizeRequest(r, done.Purpose, done.TokenHash, Info{
			ID:       done.ID,
			Purpose:  done.Purpose,
			Size:     done.Size,
			Offset:   done.Size,
			Status:   done.Status,
			UploadID: done.UploadID,
			Metadata: cloneMap(done.Metadata),
		}) {
			writeError(w, serrors.New(serrors.NotFound, "upload not found").WithReason("upload_not_found"))
			return
		}
		s.serveDoneResource(w, r, done)
		return
	}

	// 2. Check active tus .info file.
	fileInfo, ok, err := s.readRawInfo(id)
	if err != nil {
		writeError(w, serrors.New(serrors.Internal, "failed to read upload info"))
		return
	}
	if !ok {
		writeError(w, serrors.New(serrors.NotFound, "upload not found").WithReason("upload_not_found"))
		return
	}

	var offset int64
	if stat, err := os.Stat(s.binPath(id)); err == nil {
		offset = stat.Size()
	} else if fileInfo.MetaData[metaKeySDKUploadID] != "" {
		offset = fileInfo.Size
	}

	purpose := fileInfo.MetaData[metaKeyPurpose]
	tokenHash := fileInfo.MetaData[metaKeyTokenHash]
	if !s.authorizeRequest(r, purpose, tokenHash, publicInfoFromFileInfo(fileInfo, offset)) {
		writeError(w, serrors.New(serrors.NotFound, "upload not found").WithReason("upload_not_found"))
		return
	}

	// 3. Handle expiry for incomplete uploads.
	if s.isUploadExpired(id, fileInfo.MetaData, s.now()) && offset < fileInfo.Size && fileInfo.MetaData[metaKeySDKUploadID] == "" {
		s.terminateLocked(r.Context(), id)
		writeError(w, serrors.New(serrors.NotFound, "upload expired").WithReason("upload_expired"))
		return
	}

	// 4. If all bytes are already on disk (or already adopted as SDK upload) and only
	// completion is pending, handle HEAD/PATCH/DELETE directly so a transient failure
	// retries cleanly without re-uploading bytes.
	if offset == fileInfo.Size || fileInfo.MetaData[metaKeySDKUploadID] != "" {
		s.handlePendingFinalization(w, r, id)
		return
	}

	// 5. Delegate to tusd with BasePath stripped.
	cloned := r.Clone(r.Context())
	cloned.URL.Path = "/" + id
	switch r.Method {
	case http.MethodHead:
		s.tus.HeadFile(w, cloned)
	case http.MethodPatch:
		s.tus.PatchFile(w, cloned)
	case http.MethodDelete:
		s.tus.DelFile(w, cloned)
	}
}

func (s *Service) serveDoneResource(w http.ResponseWriter, r *http.Request, done *doneRecord) {
	w.Header().Set("Tus-Resumable", tusVersion)
	w.Header().Set("Cache-Control", "no-store")
	for k, v := range done.Headers {
		if !strings.HasPrefix(k, "_") {
			w.Header().Set(k, v)
		}
	}
	w.Header().Set(HeaderUploadStatus, done.Status)
	if done.UploadID > 0 {
		w.Header().Set(HeaderUploadID, strconv.FormatUint(uint64(done.UploadID), 10))
	}
	if done.FailureReason != "" {
		w.Header().Set(HeaderUploadFailureReason, done.FailureReason)
	}

	switch r.Method {
	case http.MethodHead:
		w.Header().Set("Upload-Offset", strconv.FormatInt(done.Size, 10))
		w.Header().Set("Upload-Length", strconv.FormatInt(done.Size, 10))
		w.WriteHeader(http.StatusOK)
	case http.MethodPatch:
		if rawOffset := strings.TrimSpace(r.Header.Get("Upload-Offset")); rawOffset != "" {
			reqOffset, convErr := strconv.ParseInt(rawOffset, 10, 64)
			if convErr != nil || reqOffset != done.Size {
				w.Header().Set("Upload-Offset", strconv.FormatInt(done.Size, 10))
				writeJSONFailure(w, http.StatusConflict, "upload_offset_mismatch", "upload offset does not match stored offset")
				return
			}
		}
		if done.Status == StatusCompleted {
			w.Header().Set("Upload-Offset", strconv.FormatInt(done.Size, 10))
			w.WriteHeader(http.StatusNoContent)
			return
		}
		statusCode := done.FailureStatus
		if statusCode < 400 || statusCode >= 600 {
			statusCode = http.StatusUnprocessableEntity
		}
		writeJSONFailure(w, statusCode, done.FailureReason, "upload failed")
	case http.MethodDelete:
		if done.Status == StatusCompleted {
			writeJSONFailure(w, http.StatusPreconditionFailed, "upload_already_completed", "upload already completed")
			return
		}
		_ = os.Remove(s.donePath(done.ID))
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Service) handlePendingFinalization(w http.ResponseWriter, r *http.Request, id string) {
	lock, err := s.locker.NewLock(id)
	if err != nil {
		writeError(w, serrors.New(serrors.Internal, "failed to prepare upload lock"))
		return
	}
	if err := lock.Lock(r.Context(), func() {}); err != nil {
		writeError(w, serrors.New(serrors.Internal, "upload is currently busy"))
		return
	}
	defer func() { _ = lock.Unlock() }()

	if done, ok, err := s.readDone(id); err == nil && ok {
		s.serveDoneResource(w, r, done)
		return
	}

	if r.Method == http.MethodDelete {
		_ = os.Remove(s.binPath(id))
		_ = os.Remove(s.infoPath(id))
		w.Header().Set("Tus-Resumable", tusVersion)
		w.WriteHeader(http.StatusNoContent)
		return
	}

	fileInfo, ok, err := s.readRawInfo(id)
	if err != nil || !ok {
		writeError(w, serrors.New(serrors.NotFound, "upload not found").WithReason("upload_not_found"))
		return
	}

	if r.Method == http.MethodPatch {
		if rawOffset := strings.TrimSpace(r.Header.Get("Upload-Offset")); rawOffset != "" {
			reqOffset, convErr := strconv.ParseInt(rawOffset, 10, 64)
			if convErr != nil || reqOffset != fileInfo.Size {
				w.Header().Set("Tus-Resumable", tusVersion)
				w.Header().Set("Upload-Offset", strconv.FormatInt(fileInfo.Size, 10))
				writeJSONFailure(w, http.StatusConflict, "upload_offset_mismatch", "upload offset does not match stored offset")
				return
			}
		}
	}

	done, finalizeErr := s.finalizeLocked(r.Context(), fileInfo)
	if finalizeErr == nil && done != nil {
		s.serveDoneResource(w, r, done)
		return
	}

	w.Header().Set("Tus-Resumable", tusVersion)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Upload-Offset", strconv.FormatInt(fileInfo.Size, 10))
	w.Header().Set("Upload-Length", strconv.FormatInt(fileInfo.Size, 10))
	w.Header().Set(HeaderUploadStatus, StatusFinalizing)
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	writeJSONFailure(w, http.StatusServiceUnavailable, "upload_finalization_pending", "upload finalization will be retried")
}

// preFinishResponse runs inside tusd's PatchFile while tusd holds the upload lock.
func (s *Service) preFinishResponse(hook handler.HookEvent) (handler.HTTPResponse, error) {
	done, err := s.finalizeLocked(hook.Context, hook.Upload)
	if err != nil {
		return handler.HTTPResponse{}, handler.Error{
			ErrorCode: "upload_finalization_failed",
			Message:   "upload finalization failed",
			HTTPResponse: handler.HTTPResponse{
				StatusCode: http.StatusServiceUnavailable,
				Body:       `{"error":"upload finalization failed","reason":"upload_finalization_pending"}`,
				Header: handler.HTTPHeader{
					"Content-Type":     "application/json",
					HeaderUploadStatus: StatusFinalizing,
				},
			},
		}
	}

	if done.Status == StatusFailed {
		statusCode := done.FailureStatus
		if statusCode < 400 || statusCode >= 600 {
			statusCode = http.StatusUnprocessableEntity
		}
		payload, marshalErr := json.Marshal(map[string]string{
			"error":  done.FailureReason,
			"reason": done.FailureReason,
		})
		if marshalErr != nil {
			payload = []byte(`{"error":"upload_failed","reason":"upload_failed"}`)
		}
		return handler.HTTPResponse{}, handler.Error{
			ErrorCode: done.FailureReason,
			Message:   done.FailureReason,
			HTTPResponse: handler.HTTPResponse{
				StatusCode: statusCode,
				Body:       string(payload),
				Header: handler.HTTPHeader{
					"Content-Type":            "application/json",
					HeaderUploadStatus:        StatusFailed,
					HeaderUploadFailureReason: done.FailureReason,
				},
			},
		}
	}

	respHeaders := handler.HTTPHeader{
		HeaderUploadStatus: StatusCompleted,
		HeaderUploadID:     strconv.FormatUint(uint64(done.UploadID), 10),
	}
	for k, v := range done.Headers {
		respHeaders[k] = v
	}
	return handler.HTTPResponse{Header: respHeaders}, nil
}

// finalizeLocked adopts the completed tus file into UploadService and invokes Handler.OnComplete.
// Caller MUST hold the upload lock for info.ID.
func (s *Service) finalizeLocked(parentCtx context.Context, info handler.FileInfo) (*doneRecord, error) {
	if existing, ok, err := s.readDone(info.ID); err == nil && ok {
		return existing, nil
	}

	purpose := info.MetaData[metaKeyPurpose]
	h, ok := s.registry.Get(purpose)
	if !ok {
		return nil, serrors.New(serrors.Internal, "upload handler not registered for purpose "+purpose)
	}

	tenantID, err := uuid.Parse(info.MetaData[metaKeyTenantID])
	if err != nil || tenantID == uuid.Nil {
		return nil, serrors.New(serrors.Internal, "missing tenant_id in upload metadata")
	}

	// Decouple from client cancellation so a socket drop after the final byte does
	// not abort registration, domain attachment, or notification dispatch.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parentCtx), finalizeTimeout)
	defer cancel()
	if s.pool != nil {
		if _, err := composables.UsePool(ctx); err != nil {
			ctx = composables.WithPool(ctx, s.pool)
		}
	}
	ctx = composables.WithTenantID(ctx, tenantID)

	var sdkUpload upload.Upload
	if rawID := info.MetaData[metaKeySDKUploadID]; rawID != "" {
		parsedID, parseErr := strconv.ParseUint(rawID, 10, 64)
		if parseErr != nil || parsedID == 0 {
			return nil, serrors.New(serrors.Internal, "invalid stored sdk_upload_id")
		}
		sdkUpload, err = s.uploads.GetByID(ctx, uint(parsedID))
		if err != nil {
			return nil, err
		}
	} else {
		binPath := s.binPath(info.ID)
		if info.Storage != nil && info.Storage["Path"] != "" {
			binPath = info.Storage["Path"]
		}
		dto := buildAdoptDTO(info)
		privatePath := info.MetaData[metaKeyPrivatePath]
		// AdoptLocalFile performs a single repository insert; running it directly on
		// the pool (without an outer transaction) lets fs rename stay O(1) while
		// UploadService's Create-error rollback covers every DB failure cleanly.
		adoptCtx := composables.WithoutTx(ctx)
		if privatePath != "" {
			sdkUpload, err = s.uploads.AdoptLocalFilePrivate(adoptCtx, binPath, dto, privatePath)
		} else {
			sdkUpload, err = s.uploads.AdoptLocalFile(adoptCtx, binPath, dto)
		}
		if err != nil {
			if rejection, isRej := upload.AsRejection(err); isRej {
				return s.recordPermanentFailure(info, http.StatusUnprocessableEntity, string(rejection.Reason))
			}
			return nil, err
		}

		// Persist _sdk_upload_id before invoking OnComplete so a transient OnComplete
		// failure never loses the already-adopted SDK upload.
		info.MetaData[metaKeySDKUploadID] = strconv.FormatUint(uint64(sdkUpload.ID()), 10)
		if writeErr := s.writeRawInfo(info); writeErr != nil {
			s.logger.WithError(writeErr).WithField("upload_id", info.ID).Warn("failed to persist sdk_upload_id into tus info")
		}
	}

	result, err := h.OnComplete(ctx, CompletedUpload{
		ID:       info.ID,
		TenantID: tenantID,
		Size:     info.Size,
		Upload:   sdkUpload,
		Metadata: stripInternalMetadata(info.MetaData),
	})
	if err != nil {
		if pf, isPerm := AsPermanentFailure(err); isPerm {
			statusCode := pf.StatusCode
			if statusCode < 400 || statusCode >= 600 {
				statusCode = http.StatusUnprocessableEntity
			}
			return s.recordPermanentFailure(info, statusCode, pf.Reason)
		}
		return nil, err
	}

	headers := make(map[string]string, len(result.Header))
	for k, vals := range result.Header {
		if len(vals) > 0 {
			headers[k] = vals[0]
		}
	}
	done := &doneRecord{
		ID:        info.ID,
		Purpose:   purpose,
		TenantID:  tenantID.String(),
		Size:      info.Size,
		Status:    StatusCompleted,
		UploadID:  sdkUpload.ID(),
		TokenHash: info.MetaData[metaKeyTokenHash],
		Metadata:  stripInternalMetadata(info.MetaData),
		Headers:   headers,
		ExpiresAt: s.now().Add(s.doneTTL),
	}
	if err := s.writeDone(done); err != nil {
		return nil, err
	}
	_ = os.Remove(s.binPath(info.ID))
	_ = os.Remove(s.infoPath(info.ID))
	return done, nil
}

func (s *Service) recordPermanentFailure(info handler.FileInfo, statusCode int, reason string) (*doneRecord, error) {
	if reason == "" {
		reason = "upload_failed"
	}
	done := &doneRecord{
		ID:            info.ID,
		Purpose:       info.MetaData[metaKeyPurpose],
		TenantID:      info.MetaData[metaKeyTenantID],
		Size:          info.Size,
		Status:        StatusFailed,
		FailureStatus: statusCode,
		FailureReason: reason,
		TokenHash:     info.MetaData[metaKeyTokenHash],
		Metadata:      stripInternalMetadata(info.MetaData),
		ExpiresAt:     s.now().Add(s.doneTTL),
	}
	if err := s.writeDone(done); err != nil {
		return nil, err
	}
	_ = os.Remove(s.binPath(info.ID))
	_ = os.Remove(s.infoPath(info.ID))
	return done, nil
}

// Sweep retries any uploads whose bytes finished landing before a crash or transient error,
// and removes expired incomplete uploads and expired completion markers.
func (s *Service) Sweep(ctx context.Context) error {
	const op serrors.Op = "resumableupload.Sweep"
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return serrors.Wrap(op, err)
	}

	now := s.now()
	var errs []error
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		switch {
		case strings.HasSuffix(name, ".done"):
			id := strings.TrimSuffix(name, ".done")
			if !validUploadID.MatchString(id) {
				continue
			}
			s.sweepDone(id, now)
		case strings.HasSuffix(name, ".info"):
			id := strings.TrimSuffix(name, ".info")
			if !validUploadID.MatchString(id) {
				continue
			}
			if err := s.sweepInfo(ctx, id, now); err != nil {
				errs = append(errs, err)
			}
		}
	}
	if len(errs) > 0 {
		return serrors.Wrap(op, errors.Join(errs...))
	}
	return nil
}

// tryLockNonDisruptive acquires the same per-upload lockfile used by tusd's
// filelocker without writing a .stop file, so background sweeps never interrupt
// active PATCH writers.
func (s *Service) tryLockNonDisruptive(id string) (func(), bool) {
	lockPath, err := filepath.Abs(filepath.Join(s.dir, id+".lock"))
	if err != nil {
		return nil, false
	}
	lf := lockfile.Lockfile(lockPath)
	if err := lf.TryLock(); err != nil {
		return nil, false
	}
	return func() { _ = lf.Unlock() }, true
}

func (s *Service) sweepDone(id string, now time.Time) {
	done, ok, readErr := s.readDone(id)
	if readErr != nil || !ok || done.ExpiresAt.IsZero() || !now.After(done.ExpiresAt) {
		return
	}
	unlock, locked := s.tryLockNonDisruptive(id)
	if !locked {
		return
	}
	defer unlock()

	// Recheck expiry under lock in case a concurrent resume extended ExpiresAt.
	fresh, ok, readErr := s.readDone(id)
	if readErr != nil || !ok || fresh.ExpiresAt.IsZero() || !now.After(fresh.ExpiresAt) {
		return
	}
	_ = os.Remove(s.donePath(id))
}

func (s *Service) sweepInfo(ctx context.Context, id string, now time.Time) error {
	unlock, locked := s.tryLockNonDisruptive(id)
	if !locked {
		// Actively being written by a live request; skip without interrupting it.
		return nil
	}
	defer unlock()

	info, ok, err := s.readRawInfo(id)
	if err != nil || !ok {
		return err
	}

	var offset int64
	binExists := false
	if stat, statErr := os.Stat(s.binPath(id)); statErr == nil {
		offset = stat.Size()
		binExists = true
	}

	// Retry completion if all bytes landed or SDK upload was already adopted.
	if (binExists && offset == info.Size) || info.MetaData[metaKeySDKUploadID] != "" {
		info.Offset = info.Size
		_, finalizeErr := s.finalizeLocked(ctx, info)
		return finalizeErr
	}

	if s.isUploadExpired(id, info.MetaData, now) || !binExists {
		_ = os.Remove(s.binPath(id))
		_ = os.Remove(s.infoPath(id))
	}
	return nil
}

func (s *Service) supersedeActive(ctx context.Context, purpose, keepID string, match func(Info) bool) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".info") {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".info")
		if id == keepID || !validUploadID.MatchString(id) {
			continue
		}
		info, ok, err := s.readRawInfo(id)
		if err != nil || !ok || info.MetaData[metaKeyPurpose] != purpose {
			continue
		}
		if info.MetaData[metaKeySDKUploadID] != "" {
			continue
		}
		var offset int64
		if stat, err := os.Stat(s.binPath(id)); err == nil {
			offset = stat.Size()
		}
		if offset >= info.Size {
			continue
		}
		if !match(publicInfoFromFileInfo(info, offset)) {
			continue
		}
		s.terminateIncompleteLocked(ctx, id, purpose, match)
	}
}

func (s *Service) terminateIncompleteLocked(ctx context.Context, id, purpose string, match func(Info) bool) {
	lock, err := s.locker.NewLock(id)
	if err != nil {
		return
	}
	if err := lock.Lock(ctx, func() {}); err != nil {
		return
	}
	defer func() { _ = lock.Unlock() }()

	// Recheck under lock so uploads that finished receiving bytes or already
	// adopted an SDK upload are never discarded while awaiting finalization.
	info, ok, err := s.readRawInfo(id)
	if err != nil || !ok || info.MetaData[metaKeyPurpose] != purpose || info.MetaData[metaKeySDKUploadID] != "" {
		return
	}
	var offset int64
	if stat, statErr := os.Stat(s.binPath(id)); statErr == nil {
		offset = stat.Size()
		if offset >= info.Size {
			return
		}
	}
	if !match(publicInfoFromFileInfo(info, offset)) {
		return
	}
	_ = os.Remove(s.binPath(id))
	_ = os.Remove(s.infoPath(id))
}

func (s *Service) terminateLocked(ctx context.Context, id string) {
	lock, err := s.locker.NewLock(id)
	if err != nil {
		return
	}
	if err := lock.Lock(ctx, func() {}); err != nil {
		return
	}
	defer func() { _ = lock.Unlock() }()
	_ = os.Remove(s.binPath(id))
	_ = os.Remove(s.infoPath(id))
}

func (s *Service) authorizeRequest(r *http.Request, purpose, tokenHash string, info Info) bool {
	// Precedence: explicit "Authorization: Upload <token>" first, then X-Upload-Token.
	if token, ok := strings.CutPrefix(r.Header.Get("Authorization"), authUploadTokenPrefix); ok {
		return tokenMatches(strings.TrimSpace(token), tokenHash)
	}
	if token := strings.TrimSpace(r.Header.Get(HeaderUploadToken)); token != "" {
		return tokenMatches(token, tokenHash)
	}
	h, ok := s.registry.Get(purpose)
	if !ok {
		return false
	}
	return h.AuthorizeAccess(r.Context(), r, info) == nil
}

func (s *Service) binPath(id string) string  { return filepath.Join(s.dir, id) }
func (s *Service) infoPath(id string) string { return filepath.Join(s.dir, id+".info") }
func (s *Service) donePath(id string) string { return filepath.Join(s.dir, id+".done") }

func (s *Service) readRawInfo(id string) (handler.FileInfo, bool, error) {
	data, err := os.ReadFile(s.infoPath(id))
	if err != nil {
		if os.IsNotExist(err) {
			return handler.FileInfo{}, false, nil
		}
		return handler.FileInfo{}, false, err
	}
	var info handler.FileInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return handler.FileInfo{}, false, err
	}
	if info.MetaData == nil {
		info.MetaData = handler.MetaData{}
	}
	return info, true, nil
}

func (s *Service) writeRawInfo(info handler.FileInfo) error {
	data, err := json.Marshal(info)
	if err != nil {
		return err
	}
	return atomicWriteFile(s.infoPath(info.ID), data, 0o600)
}

func (s *Service) readDone(id string) (*doneRecord, bool, error) {
	data, err := os.ReadFile(s.donePath(id))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return nil, false, err
	}
	var rec doneRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		return nil, false, err
	}
	return &rec, true, nil
}

func (s *Service) writeDone(rec *doneRecord) error {
	data, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	return atomicWriteFile(s.donePath(rec.ID), data, 0o600)
}

func (s *Service) locationURL(r *http.Request, id string) string {
	proto := "http"
	if r.TLS != nil {
		proto = "https"
	}
	host := r.Host

	// Match tusd's RespectForwardedHeaders: honor RFC 7239 Forwarded first,
	// falling back to X-Forwarded-Proto and X-Forwarded-Host.
	if fwd := strings.TrimSpace(r.Header.Get("Forwarded")); fwd != "" {
		first := strings.Split(fwd, ",")[0]
		for _, part := range strings.Split(first, ";") {
			k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
			if !ok {
				continue
			}
			v = strings.Trim(strings.TrimSpace(v), `"`)
			switch strings.ToLower(strings.TrimSpace(k)) {
			case "proto":
				if v != "" {
					proto = v
				}
			case "host":
				if v != "" {
					host = v
				}
			}
		}
	} else {
		if fp := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); fp != "" {
			proto = strings.TrimSpace(strings.Split(fp, ",")[0])
		}
		if fh := strings.TrimSpace(r.Header.Get("X-Forwarded-Host")); fh != "" {
			host = strings.TrimSpace(strings.Split(fh, ",")[0])
		}
	}
	return proto + "://" + host + s.basePath + "/" + id
}

func buildPersistedMetadata(purpose string, d CreateDecision, clientMeta map[string]string, tokenHash string, expiresAt time.Time) map[string]string {
	merged := make(map[string]string, len(clientMeta)+len(d.Metadata)+10)
	for k, v := range clientMeta {
		if !strings.HasPrefix(k, "_") {
			merged[k] = v
		}
	}
	for k, v := range d.Metadata {
		if !strings.HasPrefix(k, "_") {
			merged[k] = v
		}
	}
	merged["purpose"] = purpose
	merged[metaKeyPurpose] = purpose
	merged[metaKeyTokenHash] = tokenHash
	merged[metaKeyTenantID] = d.TenantID.String()
	merged[metaKeyFileName] = d.FileName
	if d.Profile != "" {
		merged[metaKeyProfile] = string(d.Profile)
	}
	if d.PrivatePath != "" {
		merged[metaKeyPrivatePath] = d.PrivatePath
	}
	if d.GeoPoint != nil {
		merged[metaKeyLat] = strconv.FormatFloat(d.GeoPoint.Lat, 'f', -1, 64)
		merged[metaKeyLng] = strconv.FormatFloat(d.GeoPoint.Lng, 'f', -1, 64)
	}
	merged[metaKeyExpiresAt] = expiresAt.UTC().Format(time.RFC3339)
	return merged
}

func buildAdoptDTO(info handler.FileInfo) *upload.CreateDTO {
	name := strings.TrimSpace(info.MetaData[metaKeyFileName])
	if name == "" {
		name = strings.TrimSpace(info.MetaData["filename"])
	}
	if name == "" {
		name = "upload-" + info.ID
	}
	dto := &upload.CreateDTO{
		Name: name,
		Size: int(info.Size),
	}
	if p, ok := upload.ParseProfile(info.MetaData[metaKeyProfile]); ok {
		dto.Profile = p
	}
	if latStr, lngStr := info.MetaData[metaKeyLat], info.MetaData[metaKeyLng]; latStr != "" && lngStr != "" {
		if lat, err1 := strconv.ParseFloat(latStr, 64); err1 == nil {
			if lng, err2 := strconv.ParseFloat(lngStr, 64); err2 == nil {
				dto.GeoPoint = &upload.GeoPoint{Lat: lat, Lng: lng}
			}
		}
	}
	return dto
}

func publicInfoFromFileInfo(info handler.FileInfo, offset int64) Info {
	status := StatusUploading
	if offset == info.Size || info.MetaData[metaKeySDKUploadID] != "" {
		status = StatusFinalizing
	}
	return Info{
		ID:       info.ID,
		Purpose:  info.MetaData[metaKeyPurpose],
		Size:     info.Size,
		Offset:   offset,
		Status:   status,
		Metadata: stripInternalMetadata(info.MetaData),
	}
}

func stripInternalMetadata(meta map[string]string) map[string]string {
	out := make(map[string]string, len(meta))
	for k, v := range meta {
		if !strings.HasPrefix(k, "_") {
			out[k] = v
		}
	}
	return out
}

func parseMetadataHeader(header string) (map[string]string, error) {
	result := map[string]string{}
	if strings.TrimSpace(header) == "" {
		return result, nil
	}
	for _, pair := range strings.Split(header, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		parts := strings.SplitN(pair, " ", 2)
		key := strings.TrimSpace(parts[0])
		if key == "" {
			return nil, fmt.Errorf("empty metadata key")
		}
		if len(parts) == 1 {
			result[key] = ""
			continue
		}
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(parts[1]))
		if err != nil {
			return nil, err
		}
		result[key] = string(decoded)
	}
	return result, nil
}

func filterMetadataHeader(header string) string {
	if strings.TrimSpace(header) == "" {
		return ""
	}
	pairs := strings.Split(header, ",")
	kept := make([]string, 0, len(pairs))
	for _, pair := range pairs {
		trimmed := strings.TrimSpace(pair)
		if trimmed == "" {
			continue
		}
		key, _, _ := strings.Cut(trimmed, " ")
		if strings.HasPrefix(key, "_") {
			continue
		}
		kept = append(kept, trimmed)
	}
	return strings.Join(kept, ",")
}

// isUploadExpired reports whether an incomplete upload has exceeded its idle TTL,
// using the most recent activity between the binary file's mtime and the recorded
// deadline so active PATCH streams stay alive without rewriting .info on every chunk.
func (s *Service) isUploadExpired(id string, meta map[string]string, now time.Time) bool {
	var deadline time.Time
	if stat, err := os.Stat(s.binPath(id)); err == nil {
		deadline = stat.ModTime().Add(s.idleTTL)
	}
	if raw := meta[metaKeyExpiresAt]; raw != "" {
		if exp, err := time.Parse(time.RFC3339, raw); err == nil && exp.After(deadline) {
			deadline = exp
		}
	}
	if deadline.IsZero() {
		return false
	}
	return now.After(deadline)
}

func newUploadToken() (string, string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", "", err
	}
	token := hex.EncodeToString(raw)
	sum := sha256.Sum256([]byte(token))
	return token, hex.EncodeToString(sum[:]), nil
}

func tokenMatches(token, hash string) bool {
	if token == "" || hash == "" {
		return false
	}
	sum := sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare([]byte(hex.EncodeToString(sum[:])), []byte(hash)) == 1
}

func atomicWriteFile(path string, data []byte, perm os.FileMode) error {
	tmp := path + ".tmp-" + uuid.NewString()
	if err := os.WriteFile(tmp, data, perm); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

type statusCapturingWriter struct {
	http.ResponseWriter
	statusCode int
}

func (w *statusCapturingWriter) WriteHeader(code int) {
	if w.statusCode == 0 {
		w.statusCode = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusCapturingWriter) Write(p []byte) (int, error) {
	if w.statusCode == 0 {
		w.statusCode = http.StatusOK
	}
	return w.ResponseWriter.Write(p)
}

func (w *statusCapturingWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func cloneMap(src map[string]string) map[string]string {
	dst := make(map[string]string, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func copyHeaders(dst, src http.Header) {
	for k, vals := range src {
		for _, v := range vals {
			dst.Set(k, v)
		}
	}
}

func writeError(w http.ResponseWriter, err error) {
	_ = serrorhttp.Write(w, err, nil, serrorhttp.Profile{})
}

func writeJSONFailure(w http.ResponseWriter, statusCode int, reason, message string) {
	payload, err := json.Marshal(map[string]string{
		"error":  message,
		"reason": reason,
	})
	if err != nil {
		payload = []byte(`{"error":"upload_failed","reason":"upload_failed"}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	_, _ = w.Write(payload)
}

// headSanitizingWriter strips internal "_" Upload-Metadata keys and stamps
// X-Upload-Status: uploading on HEAD responses from tusd.
type headSanitizingWriter struct {
	http.ResponseWriter
	wroteHeader bool
}

func (w *headSanitizingWriter) WriteHeader(statusCode int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true
	if raw := w.Header().Get("Upload-Metadata"); raw != "" {
		filtered := filterMetadataHeader(raw)
		if filtered == "" {
			w.Header().Del("Upload-Metadata")
		} else {
			w.Header().Set("Upload-Metadata", filtered)
		}
	}
	if statusCode >= 200 && statusCode < 300 && w.Header().Get(HeaderUploadStatus) == "" {
		w.Header().Set(HeaderUploadStatus, StatusUploading)
	}
	w.ResponseWriter.WriteHeader(statusCode)
}

func (w *headSanitizingWriter) Write(p []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(p)
}
