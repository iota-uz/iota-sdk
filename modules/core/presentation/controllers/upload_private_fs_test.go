package controllers_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/presentation/controllers"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/uploadsconfig"
)

const privateSecret = "\x89PNG\r\n\x1a\nprivate-secret-bytes"

// uploadsWithPrivateFile serves dir through the upload controller with one
// file in the private directory and one public file.
func uploadsWithPrivateFile(t *testing.T) (http.Handler, string, string) {
	t.Helper()
	dir := t.TempDir()
	private := filepath.Join(dir, uploadsconfig.PrivateDirectory)
	require.NoError(t, os.MkdirAll(filepath.Join(private, "sub"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(private, "secret.png"), []byte(privateSecret), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(private, "sub", "secret.png"), []byte(privateSecret), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "public.png"), []byte("\x89PNG\r\n\x1a\npublic"), 0o600))
	router := mux.NewRouter()
	controllers.NewUploadController(nil, &uploadsconfig.Config{Path: dir}).Register(router)
	return router, filepath.ToSlash(filepath.Clean(dir)) + "/", dir
}

func caseInsensitive(t *testing.T, dir string) bool {
	t.Helper()
	probe := filepath.Join(dir, "case-probe")
	require.NoError(t, os.WriteFile(probe, nil, 0o600))
	defer func() { _ = os.Remove(probe) }()
	_, err := os.Stat(filepath.Join(dir, "CASE-PROBE"))
	return err == nil
}

func requireHidden(t *testing.T, h http.Handler, target string) {
	t.Helper()
	rec := fetch(t, h, http.MethodGet, target, nil)
	assert.NotContains(t, rec.Body.String(), "private-secret-bytes", target)
	assert.NotEqual(t, http.StatusOK, rec.Code, target)
	if loc := rec.Header().Get("Location"); loc != "" {
		next := fetch(t, h, http.MethodGet, loc, nil)
		assert.NotContains(t, next.Body.String(), "private-secret-bytes", loc)
	}
}

func TestPublicUploads_PrivateDirectoryHiddenOnCaseInsensitiveFilesystems(t *testing.T) {
	t.Parallel()
	h, prefix, dir := uploadsWithPrivateFile(t)
	if !caseInsensitive(t, dir) {
		t.Skip("the temporary directory is on a case-sensitive filesystem")
	}
	for _, name := range []string{".PRIVATE", ".Private", ".pRiVaTe"} {
		requireHidden(t, h, prefix+name+"/secret.png")
		requireHidden(t, h, prefix+name+"/sub/secret.png")
	}
	assert.Equal(t, http.StatusOK, fetch(t, h, http.MethodGet, prefix+"PUBLIC.PNG", nil).Code)
}

func TestPublicUploads_PrivateDirectoryHiddenWhateverTheSpelling(t *testing.T) {
	t.Parallel()
	h, prefix, _ := uploadsWithPrivateFile(t)
	for _, target := range []string{
		prefix + ".private/secret.png",
		prefix + ".private./secret.png",
		prefix + ".private.//secret.png",
		prefix + ".private%20/secret.png",
		prefix + ".private.%20./secret.png",
		prefix + ".private::$INDEX_ALLOCATION/secret.png",
		prefix + "x/../.private/secret.png",
		prefix + "./.private/sub/../secret.png",
		prefix + "%2Eprivate/secret.png",
		prefix + ".PRIVATE/secret.png",
	} {
		requireHidden(t, h, target)
	}
	assert.Equal(t, http.StatusOK, fetch(t, h, http.MethodGet, prefix+"public.png", nil).Code)
}

func TestPublicUploads_PrivateDirectoryHiddenBehindASymlink(t *testing.T) {
	t.Parallel()
	h, prefix, dir := uploadsWithPrivateFile(t)
	private := filepath.Join(dir, uploadsconfig.PrivateDirectory)
	if err := os.Symlink(private, filepath.Join(dir, "linked")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	require.NoError(t, os.Symlink(filepath.Join(private, "secret.png"), filepath.Join(dir, "file-link.png")))
	require.NoError(t, os.Symlink("."+strings.ToUpper(uploadsconfig.PrivateDirectory[1:])+"/secret.png", filepath.Join(dir, "relative-link.png")))
	requireHidden(t, h, prefix+"linked/secret.png")
	requireHidden(t, h, prefix+"linked/sub/secret.png")
	requireHidden(t, h, prefix+"file-link.png")
	requireHidden(t, h, prefix+"relative-link.png")
}
