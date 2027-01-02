package resumableupload_test

import (
	"bytes"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	"github.com/iota-uz/iota-sdk/modules/core/resumableupload"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/uploadsconfig"
)

// A resumable upload passes the same acceptance policy as every other upload
// once its bytes are complete, whatever name the handler gave it, and the bytes
// it staged are in the private directory until then and gone after a refusal.
func TestResumableUpload_RefusedByTheUploadPolicy(t *testing.T) {
	t.Parallel()
	content := append([]byte("\x7fELF\x02\x01\x01\x00\x00\x00\x00\x00\x00\x00\x00\x00\x02\x00\x3e\x00"), bytes.Repeat([]byte{0}, 256)...)
	h := &fakeHandler{purpose: "kasko_inspection", tenantID: uuid.New()}
	_, router, root := newTestTusServer(t, h)
	send := func(method, target, authorization string, body []byte, header map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, bytes.NewReader(body))
		req.Header.Set("Tus-Resumable", "1.0.0")
		req.Header.Set("Authorization", authorization)
		for name, value := range header {
			req.Header.Set(name, value)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	files := func() []string {
		var found []string
		require.NoError(t, filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err == nil && !entry.IsDir() {
				if stored, readErr := os.ReadFile(path); readErr == nil && bytes.Contains(stored, content[:20]) {
					found = append(found, path)
				}
			}
			return err
		}))
		return found
	}

	created := send(http.MethodPost, "/api/uploads/tus", "Session buyer-1", nil, map[string]string{
		"Upload-Length": strconv.Itoa(len(content)),
		"Upload-Metadata": encodeMeta(map[string]string{
			"purpose": "kasko_inspection", "application_id": "app-1", "recording_id": "r-1",
		}),
	})
	require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
	patch := func(offset int, chunk []byte) *httptest.ResponseRecorder {
		return send(http.MethodPatch, "/api/uploads/tus/rec-buyer-1-r-1", "Upload "+created.Header().Get(resumableupload.HeaderUploadToken), chunk, map[string]string{
			"Upload-Offset": strconv.Itoa(offset),
			"Content-Type":  "application/offset+octet-stream",
		})
	}

	require.Equal(t, http.StatusNoContent, patch(0, content[:100]).Code)
	staged := files()
	require.Len(t, staged, 1)
	private := filepath.Join(root, uploadsconfig.PrivateDirectory)
	rel, err := filepath.Rel(private, staged[0])
	require.NoError(t, err)
	assert.True(t, filepath.IsLocal(rel), "%s is staged outside the private directory", staged[0])
	for _, dir := range []string{private, filepath.Dir(staged[0])} {
		info, err := os.Stat(dir)
		require.NoError(t, err)
		assert.Equal(t, fs.FileMode(0o700), info.Mode().Perm(), dir)
	}

	refused := patch(100, content[100:])
	assert.Equal(t, http.StatusUnprocessableEntity, refused.Code, refused.Body.String())
	assert.Contains(t, refused.Body.String(), string(upload.RejectExecutableContent))
	assert.Zero(t, h.completeCalls.Load(), "the handler never gets a refused file")
	assert.Empty(t, files(), "nothing of it is kept")
}
