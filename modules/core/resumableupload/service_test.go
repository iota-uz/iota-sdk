package resumableupload_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/controllers"
	"github.com/iota-uz/iota-sdk/modules/core/resumableupload"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/uploadsconfig"
	"github.com/iota-uz/iota-sdk/pkg/eventbus"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

type stubRepo struct {
	byID   map[uint]upload.Upload
	byHash map[string]upload.Upload
	bySlug map[string]upload.Upload
	nextID uint
}

func newStubRepo() *stubRepo {
	return &stubRepo{byID: map[uint]upload.Upload{}, byHash: map[string]upload.Upload{}, bySlug: map[string]upload.Upload{}, nextID: 1}
}

func (r *stubRepo) GetAll(context.Context) ([]upload.Upload, error) { return nil, nil }
func (r *stubRepo) Count(context.Context) (int64, error)            { return int64(len(r.byID)), nil }
func (r *stubRepo) GetPaginated(context.Context, *upload.FindParams) ([]upload.Upload, error) {
	return nil, nil
}
func (r *stubRepo) GetByIDs(context.Context, []uint) ([]upload.Upload, error) { return nil, nil }
func (r *stubRepo) Exists(_ context.Context, id uint) (bool, error) {
	_, ok := r.byID[id]
	return ok, nil
}
func (r *stubRepo) Update(_ context.Context, u upload.Upload) error { r.byID[u.ID()] = u; return nil }
func (r *stubRepo) Delete(_ context.Context, id uint) error         { delete(r.byID, id); return nil }
func (r *stubRepo) GetByID(_ context.Context, id uint) (upload.Upload, error) {
	u, ok := r.byID[id]
	if !ok {
		return nil, persistence.ErrUploadNotFound
	}
	return u, nil
}
func (r *stubRepo) GetByHash(_ context.Context, hash string) (upload.Upload, error) {
	u, ok := r.byHash[hash]
	if !ok {
		return nil, persistence.ErrUploadNotFound
	}
	return u, nil
}
func (r *stubRepo) GetBySlug(_ context.Context, slug string) (upload.Upload, error) {
	u, ok := r.bySlug[slug]
	if !ok {
		return nil, persistence.ErrUploadNotFound
	}
	return u, nil
}
func (r *stubRepo) GetByLayoutPath(context.Context, string) (upload.Upload, error) {
	return nil, persistence.ErrUploadNotFound
}
func (r *stubRepo) Create(_ context.Context, u upload.Upload) (upload.Upload, error) {
	id := r.nextID
	r.nextID++
	u.SetID(id)
	r.byID[id] = u
	r.byHash[u.Hash()] = u
	r.bySlug[u.Slug()] = u
	return u, nil
}

type fakeHandler struct {
	purpose       string
	tenantID      uuid.UUID
	completeCalls atomic.Int32
	onComplete    func(ctx context.Context, completed resumableupload.CompletedUpload) (resumableupload.CompleteResult, error)
	lastUpload    atomic.Pointer[string]
}

func (h *fakeHandler) Purpose() string { return h.purpose }

func (h *fakeHandler) PreCreate(_ context.Context, r *http.Request, req resumableupload.CreateRequest) (resumableupload.CreateDecision, error) {
	user := strings.TrimPrefix(r.Header.Get("Authorization"), "Session ")
	if user == "" || user == r.Header.Get("Authorization") {
		return resumableupload.CreateDecision{}, serrors.New(serrors.Unauthenticated, "session required").WithReason("session_required")
	}
	recID := req.Metadata["recording_id"]
	appID := req.Metadata["application_id"]
	if recID == "" || appID == "" {
		return resumableupload.CreateDecision{}, serrors.New(serrors.Invalid, "missing metadata").WithReason("invalid_metadata")
	}
	return resumableupload.CreateDecision{
		ID:       "rec-" + user + "-" + recID,
		TenantID: h.tenantID,
		FileName: "video-" + appID + ".mp4",
		Metadata: map[string]string{
			"user_id":        user,
			"application_id": appID,
			"recording_id":   recID,
		},
		ValidateResume: func(existing resumableupload.Info) error {
			if existing.Size != req.Size || existing.Metadata["application_id"] != appID {
				return serrors.New(serrors.Conflict, "recording reused for another file").WithReason("recording_reused")
			}
			return nil
		},
		SupersedeMatch: func(existing resumableupload.Info) bool {
			return existing.Metadata["user_id"] == user && existing.Metadata["application_id"] == appID
		},
	}, nil
}

func (h *fakeHandler) AuthorizeAccess(_ context.Context, r *http.Request, info resumableupload.Info) error {
	user := strings.TrimPrefix(r.Header.Get("Authorization"), "Session ")
	if user == "" || user == r.Header.Get("Authorization") || info.Metadata["user_id"] != user {
		return serrors.New(serrors.NotFound, "not found")
	}
	return nil
}

func (h *fakeHandler) OnComplete(ctx context.Context, completed resumableupload.CompletedUpload) (resumableupload.CompleteResult, error) {
	h.completeCalls.Add(1)
	if completed.Upload != nil {
		p := completed.Upload.Path()
		h.lastUpload.Store(&p)
	}
	if h.onComplete != nil {
		return h.onComplete(ctx, completed)
	}
	return resumableupload.CompleteResult{
		Header: http.Header{"X-Domain-State": []string{"attached"}},
	}, nil
}

func encodeMeta(m map[string]string) string {
	parts := make([]string, 0, len(m))
	for k, v := range m {
		parts = append(parts, k+" "+base64.StdEncoding.EncodeToString([]byte(v)))
	}
	return strings.Join(parts, ",")
}

func newTestTusServer(t *testing.T, h *fakeHandler) (*resumableupload.Service, http.Handler, string) {
	t.Helper()
	root := t.TempDir()
	cfg := &uploadsconfig.Config{Path: root}
	fsStorage, err := persistence.NewFSStorage(cfg)
	require.NoError(t, err)
	uploadSvc := services.NewConfiguredUploadService(newStubRepo(), fsStorage, eventbus.NewEventPublisher(logrus.New()), cfg)

	reg := resumableupload.NewRegistry()
	reg.Register(h)
	svc, err := resumableupload.NewService(reg, uploadSvc, cfg, nil)
	require.NoError(t, err)

	r := mux.NewRouter()
	controllers.NewUploadTusController(svc).Register(r)
	return svc, r, root
}

// TestResumableUpload_ChunkedResumeAndIdempotentCompletion exercises the mounted
// tus HTTP endpoints end-to-end: POST creation with session, chunked PATCH with
// per-upload bearer token (no session), HEAD progress without leaking internal
// metadata, deterministic POST resume & conflict, superseding old takes,
// transient completion retry via Sweep, permanent failure, and DELETE semantics.
// What would make this falsely green: bypassing tusd/controller routing or mocking
// file adoption instead of moving real bytes into FSStorage.
func TestResumableUpload_ChunkedResumeAndIdempotentCompletion(t *testing.T) {
	t.Parallel()
	video := append([]byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'}, bytes.Repeat([]byte("V"), 2048)...)
	chunk1 := video[:900]
	chunk2 := video[900:]

	t.Run("chunked upload with token auth, HEAD resume, completion, idempotency and no metadata leak", func(t *testing.T) {
		t.Parallel()
		h := &fakeHandler{purpose: "kasko_inspection", tenantID: uuid.New()}
		_, router, root := newTestTusServer(t, h)

		// 0. OPTIONS advertises only supported extensions (no concatenation or creation-defer-length).
		optReq := httptest.NewRequest(http.MethodOptions, "/api/uploads/tus", nil)
		optRec := httptest.NewRecorder()
		router.ServeHTTP(optRec, optReq)
		require.Equal(t, http.StatusOK, optRec.Code)
		tusExts := optRec.Header().Get("Tus-Extension")
		assert.Contains(t, tusExts, "creation")
		assert.Contains(t, tusExts, "termination")
		assert.NotContains(t, tusExts, "concatenation")
		assert.NotContains(t, tusExts, "creation-defer-length")

		// 1. POST create with buyer session.
		createReq := httptest.NewRequest(http.MethodPost, "/api/uploads/tus", nil)
		createReq.Header.Set("Tus-Resumable", "1.0.0")
		createReq.Header.Set("Upload-Length", strconv.Itoa(len(video)))
		createReq.Header.Set("Authorization", "Session buyer-1")
		createReq.Header.Set("Upload-Metadata", encodeMeta(map[string]string{
			"purpose":        "kasko_inspection",
			"application_id": "app-1",
			"recording_id":   "r-1",
			"_token_hash":    "attacker-injected",
		}))
		createRec := httptest.NewRecorder()
		router.ServeHTTP(createRec, createReq)
		require.Equal(t, http.StatusCreated, createRec.Code, createRec.Body.String())

		loc := createRec.Header().Get("Location")
		require.Contains(t, loc, "/api/uploads/tus/rec-buyer-1-r-1")
		token := createRec.Header().Get(resumableupload.HeaderUploadToken)
		require.NotEmpty(t, token)
		assert.Equal(t, resumableupload.StatusUploading, createRec.Header().Get(resumableupload.HeaderUploadStatus))

		uploadPath := "/api/uploads/tus/rec-buyer-1-r-1"

		// 2. PATCH with wrong token is rejected with 404 (no existence leak).
		badReq := httptest.NewRequest(http.MethodPatch, uploadPath, bytes.NewReader(chunk1))
		badReq.Header.Set("Tus-Resumable", "1.0.0")
		badReq.Header.Set("Upload-Offset", "0")
		badReq.Header.Set("Content-Type", "application/offset+octet-stream")
		badReq.Header.Set("Authorization", "Upload wrong-token")
		badRec := httptest.NewRecorder()
		router.ServeHTTP(badRec, badReq)
		assert.Equal(t, http.StatusNotFound, badRec.Code)

		// 3. PATCH chunk 1 using Upload token only (no session).
		p1Req := httptest.NewRequest(http.MethodPatch, uploadPath, bytes.NewReader(chunk1))
		p1Req.Header.Set("Tus-Resumable", "1.0.0")
		p1Req.Header.Set("Upload-Offset", "0")
		p1Req.Header.Set("Content-Type", "application/offset+octet-stream")
		p1Req.Header.Set("Authorization", "Upload "+token)
		p1Rec := httptest.NewRecorder()
		router.ServeHTTP(p1Rec, p1Req)
		require.Equal(t, http.StatusNoContent, p1Rec.Code, p1Rec.Body.String())
		assert.Equal(t, strconv.Itoa(len(chunk1)), p1Rec.Header().Get("Upload-Offset"))

		// 4. HEAD via buyer session sees offset and does not leak internal "_" metadata.
		headReq := httptest.NewRequest(http.MethodHead, uploadPath, nil)
		headReq.Header.Set("Tus-Resumable", "1.0.0")
		headReq.Header.Set("Authorization", "Session buyer-1")
		headRec := httptest.NewRecorder()
		router.ServeHTTP(headRec, headReq)
		require.Equal(t, http.StatusOK, headRec.Code)
		assert.Equal(t, strconv.Itoa(len(chunk1)), headRec.Header().Get("Upload-Offset"))
		assert.Equal(t, resumableupload.StatusUploading, headRec.Header().Get(resumableupload.HeaderUploadStatus))
		assert.NotContains(t, headRec.Header().Get("Upload-Metadata"), "_token_hash")
		assert.NotContains(t, headRec.Header().Get("Upload-Metadata"), "_tenant_id")

		// Another user's session gets 404.
		otherHead := httptest.NewRequest(http.MethodHead, uploadPath, nil)
		otherHead.Header.Set("Tus-Resumable", "1.0.0")
		otherHead.Header.Set("Authorization", "Session buyer-2")
		otherRec := httptest.NewRecorder()
		router.ServeHTTP(otherRec, otherHead)
		assert.Equal(t, http.StatusNotFound, otherRec.Code)

		// 5. Re-POSTing same recording_id with different size returns 409 Conflict.
		conflictReq := httptest.NewRequest(http.MethodPost, "/api/uploads/tus", nil)
		conflictReq.Header.Set("Tus-Resumable", "1.0.0")
		conflictReq.Header.Set("Upload-Length", strconv.Itoa(len(video)+10))
		conflictReq.Header.Set("Authorization", "Session buyer-1")
		conflictReq.Header.Set("Upload-Metadata", encodeMeta(map[string]string{
			"purpose": "kasko_inspection", "application_id": "app-1", "recording_id": "r-1",
		}))
		conflictRec := httptest.NewRecorder()
		router.ServeHTTP(conflictRec, conflictReq)
		assert.Equal(t, http.StatusConflict, conflictRec.Code)

		// 6. Re-POSTing identical recording_id resumes with existing offset and rotates token.
		resumeReq := httptest.NewRequest(http.MethodPost, "/api/uploads/tus", nil)
		resumeReq.Header.Set("Tus-Resumable", "1.0.0")
		resumeReq.Header.Set("Upload-Length", strconv.Itoa(len(video)))
		resumeReq.Header.Set("Authorization", "Session buyer-1")
		resumeReq.Header.Set("Upload-Metadata", encodeMeta(map[string]string{
			"purpose": "kasko_inspection", "application_id": "app-1", "recording_id": "r-1",
		}))
		resumeRec := httptest.NewRecorder()
		router.ServeHTTP(resumeRec, resumeReq)
		require.Equal(t, http.StatusCreated, resumeRec.Code)
		assert.Equal(t, strconv.Itoa(len(chunk1)), resumeRec.Header().Get("Upload-Offset"))
		newToken := resumeRec.Header().Get(resumableupload.HeaderUploadToken)
		require.NotEmpty(t, newToken)
		assert.NotEqual(t, token, newToken)

		// 7. PATCH chunk 2 via POST + X-HTTP-Method-Override: PATCH (Android HttpURLConnection path)
		// completes the upload and triggers OnComplete synchronously.
		p2Req := httptest.NewRequest(http.MethodPost, uploadPath, bytes.NewReader(chunk2))
		p2Req.Header.Set("X-Http-Method-Override", http.MethodPatch)
		p2Req.Header.Set("Tus-Resumable", "1.0.0")
		p2Req.Header.Set("Upload-Offset", strconv.Itoa(len(chunk1)))
		p2Req.Header.Set("Content-Type", "application/offset+octet-stream")
		p2Req.Header.Set("Authorization", "Upload "+newToken)
		p2Rec := httptest.NewRecorder()
		router.ServeHTTP(p2Rec, p2Req)
		require.Equal(t, http.StatusNoContent, p2Rec.Code, p2Rec.Body.String())
		assert.Equal(t, resumableupload.StatusCompleted, p2Rec.Header().Get(resumableupload.HeaderUploadStatus))
		assert.Equal(t, "1", p2Rec.Header().Get(resumableupload.HeaderUploadID))
		assert.Equal(t, "attached", p2Rec.Header().Get("X-Domain-State"))
		assert.Equal(t, int32(1), h.completeCalls.Load())

		// Staging binary file lives under .private/.tus (blocked from public serving)
		// and was moved into root with exact original bytes intact.
		_, tusBinErr := os.Stat(filepath.Join(root, ".private", ".tus", "rec-buyer-1-r-1"))
		assert.True(t, os.IsNotExist(tusBinErr))
		storedPath := h.lastUpload.Load()
		require.NotNil(t, storedPath)
		storedBytes, readErr := os.ReadFile(*storedPath)
		require.NoError(t, readErr)
		assert.Equal(t, video, storedBytes)

		// 8. HEAD (via both session and X-Upload-Token) & PATCH after completion are idempotent.
		doneHead := httptest.NewRequest(http.MethodHead, uploadPath, nil)
		doneHead.Header.Set("Tus-Resumable", "1.0.0")
		doneHead.Header.Set(resumableupload.HeaderUploadToken, newToken)
		doneHeadRec := httptest.NewRecorder()
		router.ServeHTTP(doneHeadRec, doneHead)
		require.Equal(t, http.StatusOK, doneHeadRec.Code)
		assert.Equal(t, resumableupload.StatusCompleted, doneHeadRec.Header().Get(resumableupload.HeaderUploadStatus))
		assert.Equal(t, "1", doneHeadRec.Header().Get(resumableupload.HeaderUploadID))

		// Stale-offset PATCH after completion returns 409 Conflict with final offset and status.
		stalePatch := httptest.NewRequest(http.MethodPatch, uploadPath, bytes.NewReader(chunk2))
		stalePatch.Header.Set("Tus-Resumable", "1.0.0")
		stalePatch.Header.Set("Upload-Offset", strconv.Itoa(len(chunk1)))
		stalePatch.Header.Set("Authorization", "Upload "+newToken)
		stalePatchRec := httptest.NewRecorder()
		router.ServeHTTP(stalePatchRec, stalePatch)
		assert.Equal(t, http.StatusConflict, stalePatchRec.Code)
		assert.Equal(t, strconv.Itoa(len(video)), stalePatchRec.Header().Get("Upload-Offset"))
		assert.Equal(t, resumableupload.StatusCompleted, stalePatchRec.Header().Get(resumableupload.HeaderUploadStatus))

		// Current-offset PATCH after completion returns 204 without re-running OnComplete.
		retryPatch := httptest.NewRequest(http.MethodPatch, uploadPath, nil)
		retryPatch.Header.Set("Tus-Resumable", "1.0.0")
		retryPatch.Header.Set("Upload-Offset", strconv.Itoa(len(video)))
		retryPatch.Header.Set("Authorization", "Upload "+newToken)
		retryPatchRec := httptest.NewRecorder()
		router.ServeHTTP(retryPatchRec, retryPatch)
		assert.Equal(t, http.StatusNoContent, retryPatchRec.Code)
		assert.Equal(t, int32(1), h.completeCalls.Load())

		// 9. DELETE on completed upload is refused with 412 Precondition Failed.
		delReq := httptest.NewRequest(http.MethodDelete, uploadPath, nil)
		delReq.Header.Set("Tus-Resumable", "1.0.0")
		delReq.Header.Set("Authorization", "Session buyer-1")
		delRec := httptest.NewRecorder()
		router.ServeHTTP(delRec, delReq)
		assert.Equal(t, http.StatusPreconditionFailed, delRec.Code)
	})

	t.Run("new recording supersedes prior in-flight upload for the same application", func(t *testing.T) {
		t.Parallel()
		h := &fakeHandler{purpose: "kasko_inspection", tenantID: uuid.New()}
		_, router, _ := newTestTusServer(t, h)

		start := func(recID string) (string, string) {
			req := httptest.NewRequest(http.MethodPost, "/api/uploads/tus", nil)
			req.Header.Set("Tus-Resumable", "1.0.0")
			req.Header.Set("Upload-Length", strconv.Itoa(len(video)))
			req.Header.Set("Authorization", "Session buyer-1")
			req.Header.Set("Upload-Metadata", encodeMeta(map[string]string{
				"purpose": "kasko_inspection", "application_id": "app-9", "recording_id": recID,
			}))
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			require.Equal(t, http.StatusCreated, rec.Code)
			return "/api/uploads/tus/rec-buyer-1-" + recID, rec.Header().Get(resumableupload.HeaderUploadToken)
		}

		oldPath, oldToken := start("take-1")
		_, _ = start("take-2")

		// Old take was terminated by SupersedeMatch and can no longer receive bytes.
		oldPatch := httptest.NewRequest(http.MethodPatch, oldPath, bytes.NewReader(chunk1))
		oldPatch.Header.Set("Tus-Resumable", "1.0.0")
		oldPatch.Header.Set("Upload-Offset", "0")
		oldPatch.Header.Set("Content-Type", "application/offset+octet-stream")
		oldPatch.Header.Set("Authorization", "Upload "+oldToken)
		oldRec := httptest.NewRecorder()
		router.ServeHTTP(oldRec, oldPatch)
		assert.Equal(t, http.StatusNotFound, oldRec.Code)
	})

	t.Run("transient completion error retries via Sweep without re-uploading bytes", func(t *testing.T) {
		t.Parallel()
		var failOnce atomic.Bool
		failOnce.Store(true)
		h := &fakeHandler{
			purpose:  "kasko_inspection",
			tenantID: uuid.New(),
			onComplete: func(_ context.Context, _ resumableupload.CompletedUpload) (resumableupload.CompleteResult, error) {
				if failOnce.Swap(false) {
					return resumableupload.CompleteResult{}, errors.New("db hiccup")
				}
				return resumableupload.CompleteResult{}, nil
			},
		}
		svc, router, _ := newTestTusServer(t, h)

		req := httptest.NewRequest(http.MethodPost, "/api/uploads/tus", nil)
		req.Header.Set("Tus-Resumable", "1.0.0")
		req.Header.Set("Upload-Length", strconv.Itoa(len(video)))
		req.Header.Set("Authorization", "Session buyer-1")
		req.Header.Set("Upload-Metadata", encodeMeta(map[string]string{
			"purpose": "kasko_inspection", "application_id": "app-retry", "recording_id": "r-retry",
		}))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		require.Equal(t, http.StatusCreated, rec.Code)
		token := rec.Header().Get(resumableupload.HeaderUploadToken)
		uploadPath := "/api/uploads/tus/rec-buyer-1-r-retry"

		patchReq := httptest.NewRequest(http.MethodPatch, uploadPath, bytes.NewReader(video))
		patchReq.Header.Set("Tus-Resumable", "1.0.0")
		patchReq.Header.Set("Upload-Offset", "0")
		patchReq.Header.Set("Content-Type", "application/offset+octet-stream")
		patchReq.Header.Set("Authorization", "Upload "+token)
		patchRec := httptest.NewRecorder()
		router.ServeHTTP(patchRec, patchReq)
		assert.Equal(t, http.StatusServiceUnavailable, patchRec.Code)

		// Sweep retries OnComplete with the already-adopted SDK upload.
		require.NoError(t, svc.Sweep(context.Background()))
		assert.Equal(t, int32(2), h.completeCalls.Load())

		headReq := httptest.NewRequest(http.MethodHead, uploadPath, nil)
		headReq.Header.Set("Tus-Resumable", "1.0.0")
		headReq.Header.Set("Authorization", "Session buyer-1")
		headRec := httptest.NewRecorder()
		router.ServeHTTP(headRec, headReq)
		require.Equal(t, http.StatusOK, headRec.Code)
		assert.Equal(t, resumableupload.StatusCompleted, headRec.Header().Get(resumableupload.HeaderUploadStatus))
	})

	t.Run("permanent completion failure marks upload failed and cleans up binary", func(t *testing.T) {
		t.Parallel()
		h := &fakeHandler{
			purpose:  "kasko_inspection",
			tenantID: uuid.New(),
			onComplete: func(_ context.Context, _ resumableupload.CompletedUpload) (resumableupload.CompleteResult, error) {
				return resumableupload.CompleteResult{}, &resumableupload.PermanentFailureError{
					StatusCode: http.StatusUnprocessableEntity,
					Reason:     "not_video",
					Message:    "file is not an MP4 video",
				}
			},
		}
		_, router, root := newTestTusServer(t, h)

		req := httptest.NewRequest(http.MethodPost, "/api/uploads/tus", nil)
		req.Header.Set("Tus-Resumable", "1.0.0")
		req.Header.Set("Upload-Length", strconv.Itoa(len(video)))
		req.Header.Set("Authorization", "Session buyer-1")
		req.Header.Set("Upload-Metadata", encodeMeta(map[string]string{
			"purpose": "kasko_inspection", "application_id": "app-bad", "recording_id": "r-bad",
		}))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		require.Equal(t, http.StatusCreated, rec.Code)
		token := rec.Header().Get(resumableupload.HeaderUploadToken)
		uploadPath := "/api/uploads/tus/rec-buyer-1-r-bad"

		patchReq := httptest.NewRequest(http.MethodPatch, uploadPath, bytes.NewReader(video))
		patchReq.Header.Set("Tus-Resumable", "1.0.0")
		patchReq.Header.Set("Upload-Offset", "0")
		patchReq.Header.Set("Content-Type", "application/offset+octet-stream")
		patchReq.Header.Set("Authorization", "Upload "+token)
		patchRec := httptest.NewRecorder()
		router.ServeHTTP(patchRec, patchReq)
		assert.Equal(t, http.StatusUnprocessableEntity, patchRec.Code)
		assert.Equal(t, "not_video", patchRec.Header().Get(resumableupload.HeaderUploadFailureReason))

		_, binErr := os.Stat(filepath.Join(root, ".private", ".tus", "rec-buyer-1-r-bad"))
		assert.True(t, os.IsNotExist(binErr))

		headReq := httptest.NewRequest(http.MethodHead, uploadPath, nil)
		headReq.Header.Set("Tus-Resumable", "1.0.0")
		headReq.Header.Set("Authorization", "Session buyer-1")
		headRec := httptest.NewRecorder()
		router.ServeHTTP(headRec, headReq)
		require.Equal(t, http.StatusOK, headRec.Code)
		assert.Equal(t, resumableupload.StatusFailed, headRec.Header().Get(resumableupload.HeaderUploadStatus))
		assert.Equal(t, "not_video", headRec.Header().Get(resumableupload.HeaderUploadFailureReason))
	})

	t.Run("Sweep removes expired incomplete uploads", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		cfg := &uploadsconfig.Config{Path: root}
		fsStorage, err := persistence.NewFSStorage(cfg)
		require.NoError(t, err)
		uploadSvc := services.NewConfiguredUploadService(newStubRepo(), fsStorage, eventbus.NewEventPublisher(logrus.New()), cfg)

		reg := resumableupload.NewRegistry()
		reg.Register(&fakeHandler{purpose: "kasko_inspection", tenantID: uuid.New()})
		svc, err := resumableupload.NewService(reg, uploadSvc, cfg, nil, resumableupload.Options{
			IdleTTL: 20 * time.Millisecond,
		})
		require.NoError(t, err)

		r := mux.NewRouter()
		controllers.NewUploadTusController(svc).Register(r)

		req := httptest.NewRequest(http.MethodPost, "/api/uploads/tus", nil)
		req.Header.Set("Tus-Resumable", "1.0.0")
		req.Header.Set("Upload-Length", strconv.Itoa(len(video)))
		req.Header.Set("Authorization", "Session buyer-1")
		req.Header.Set("Upload-Metadata", encodeMeta(map[string]string{
			"purpose": "kasko_inspection", "application_id": "app-exp", "recording_id": "r-exp",
		}))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		require.Equal(t, http.StatusCreated, rec.Code)

		time.Sleep(40 * time.Millisecond)
		require.NoError(t, svc.Sweep(context.Background()))

		_, infoErr := os.Stat(filepath.Join(root, ".private", ".tus", "rec-buyer-1-r-exp.info"))
		assert.True(t, os.IsNotExist(infoErr))
		_, binErr := os.Stat(filepath.Join(root, ".private", ".tus", "rec-buyer-1-r-exp"))
		assert.True(t, os.IsNotExist(binErr))
	})
}
