package controllers_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/presentation/controllers"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/uploadsconfig"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
)

const (
	uploadsMediaCSP    = "sandbox; default-src 'none'; img-src 'self'; media-src 'self'; style-src 'unsafe-inline'; frame-ancestors 'self'"
	uploadsDownloadCSP = "sandbox; default-src 'none'; frame-ancestors 'self'"
	uploadsPDFCSP      = "frame-ancestors 'self'"
	pagePolicy         = "default-src 'self'; script-src 'nonce-abc'"
)

// publicUploads serves real files through the upload controller's own public
// file handler, behind a middleware that sets a page policy the way a page
// security-headers middleware does before the handler runs.
func publicUploads(t *testing.T) (http.Handler, string) {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"page.html": "<html><script>alert(document.cookie)</script></html>",
		"logo.svg":  `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`,
		"photo.png": "\x89PNG\r\n\x1a\n0000000000000000",
		"doc.pdf":   "%PDF-1.4\n%%EOF\n",
		"noext":     "<!DOCTYPE html><html><body>x</body></html>",
		"pdfnoext":  "%PDF-1.4\n0123456789\n%%EOF\n",
		"clip.mp4":  "\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom",
	}
	for name, body := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600))
	}
	router := mux.NewRouter()
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Security-Policy", pagePolicy)
			w.Header().Set("Content-Security-Policy-Report-Only", pagePolicy)
			next.ServeHTTP(w, r)
		})
	})
	controllers.NewUploadController(nil, &uploadsconfig.Config{Path: dir}).Register(router)
	return router, filepath.ToSlash(filepath.Clean(dir)) + "/"
}

func fetch(t *testing.T, h http.Handler, method, target string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestPublicUploads_ActiveTypesAreSandboxedAttachments(t *testing.T) {
	t.Parallel()
	h, prefix := publicUploads(t)
	for _, name := range []string{"page.html", "logo.svg", "noext"} {
		t.Run(name, func(t *testing.T) {
			rec := fetch(t, h, http.MethodGet, prefix+name, nil)
			require.Equal(t, http.StatusOK, rec.Code)
			assert.Equal(t, "attachment; filename="+name, rec.Header().Get("Content-Disposition"))
			assert.Equal(t, "nosniff", rec.Header().Get("X-Content-Type-Options"))
			assert.Equal(t, uploadsDownloadCSP, rec.Header().Get("Content-Security-Policy"), "the page policy is replaced")
			assert.Empty(t, rec.Header().Get("Content-Security-Policy-Report-Only"))
		})
	}
}

func TestPublicUploads_MediaAndPDFStayInline(t *testing.T) {
	t.Parallel()
	h, prefix := publicUploads(t)

	png := fetch(t, h, http.MethodGet, prefix+"photo.png", nil)
	require.Equal(t, http.StatusOK, png.Code)
	assert.Equal(t, "image/png", png.Header().Get("Content-Type"))
	assert.Empty(t, png.Header().Get("Content-Disposition"))
	assert.Equal(t, uploadsMediaCSP, png.Header().Get("Content-Security-Policy"))
	assert.Equal(t, "nosniff", png.Header().Get("X-Content-Type-Options"))

	video := fetch(t, h, http.MethodGet, prefix+"clip.mp4", nil)
	require.Equal(t, http.StatusOK, video.Code)
	assert.Empty(t, video.Header().Get("Content-Disposition"))
	assert.Equal(t, uploadsMediaCSP, video.Header().Get("Content-Security-Policy"))

	pdf := fetch(t, h, http.MethodGet, prefix+"doc.pdf", nil)
	require.Equal(t, http.StatusOK, pdf.Code)
	assert.Empty(t, pdf.Header().Get("Content-Disposition"))
	assert.Equal(t, uploadsPDFCSP, pdf.Header().Get("Content-Security-Policy"), "browsers refuse to render a sandboxed PDF")
	assert.Equal(t, "nosniff", pdf.Header().Get("X-Content-Type-Options"))
}

func TestPublicUploads_RangeHeadAndNotModified(t *testing.T) {
	t.Parallel()
	h, prefix := publicUploads(t)

	ranged := fetch(t, h, http.MethodGet, prefix+"page.html", map[string]string{"Range": "bytes=0-5"})
	assert.Equal(t, http.StatusPartialContent, ranged.Code)
	assert.Equal(t, "<html>", ranged.Body.String())
	assert.Contains(t, ranged.Header().Get("Content-Disposition"), "attachment")

	head := fetch(t, h, http.MethodHead, prefix+"logo.svg", nil)
	assert.Equal(t, http.StatusOK, head.Code)
	assert.Empty(t, head.Body.String())
	assert.Contains(t, head.Header().Get("Content-Disposition"), "attachment")

	first := fetch(t, h, http.MethodGet, prefix+"photo.png", nil)
	lastModified := first.Header().Get("Last-Modified")
	require.NotEmpty(t, lastModified)
	cached := fetch(t, h, http.MethodGet, prefix+"photo.png", map[string]string{"If-Modified-Since": lastModified})
	assert.Equal(t, http.StatusNotModified, cached.Code)
	assert.Empty(t, cached.Header().Get("Content-Disposition"))
	assert.Equal(t, "nosniff", cached.Header().Get("X-Content-Type-Options"))
}

// A browser that cached an HTML upload before this policy revalidates it and
// gets 304; caches update the stored response from it, so the 304 carries the
// protections too.
func TestPublicUploads_NotModifiedHTMLCarriesProtections(t *testing.T) {
	t.Parallel()
	h, prefix := publicUploads(t)
	first := fetch(t, h, http.MethodGet, prefix+"page.html", nil)
	cached := fetch(t, h, http.MethodGet, prefix+"page.html", map[string]string{"If-Modified-Since": first.Header().Get("Last-Modified")})
	require.Equal(t, http.StatusNotModified, cached.Code)
	assert.Contains(t, cached.Header().Get("Content-Disposition"), "attachment")
	assert.Equal(t, uploadsDownloadCSP, cached.Header().Get("Content-Security-Policy"))
	assert.Equal(t, "nosniff", cached.Header().Get("X-Content-Type-Options"))
}

func TestPublicUploads_MultiRangeKeepsFilePolicy(t *testing.T) {
	t.Parallel()
	h, prefix := publicUploads(t)

	pdf := fetch(t, h, http.MethodGet, prefix+"doc.pdf", map[string]string{"Range": "bytes=0-0,3-3"})
	require.Equal(t, http.StatusPartialContent, pdf.Code)
	require.Contains(t, pdf.Header().Get("Content-Type"), "multipart/byteranges")
	assert.Empty(t, pdf.Header().Get("Content-Disposition"))
	assert.Equal(t, uploadsPDFCSP, pdf.Header().Get("Content-Security-Policy"))

	page := fetch(t, h, http.MethodGet, prefix+"page.html", map[string]string{"Range": "bytes=0-0,3-3"})
	require.Equal(t, http.StatusPartialContent, page.Code)
	assert.Contains(t, page.Header().Get("Content-Disposition"), "attachment")
}

func TestPublicUploads_ExtensionlessFilesFollowTheSniffedType(t *testing.T) {
	t.Parallel()
	h, prefix := publicUploads(t)

	first := fetch(t, h, http.MethodGet, prefix+"pdfnoext", nil)
	require.Equal(t, http.StatusOK, first.Code)
	require.Equal(t, "application/pdf", first.Header().Get("Content-Type"))
	assert.Empty(t, first.Header().Get("Content-Disposition"))

	revalidated := fetch(t, h, http.MethodGet, prefix+"pdfnoext", map[string]string{"If-Modified-Since": first.Header().Get("Last-Modified")})
	require.Equal(t, http.StatusOK, revalidated.Code)
	assert.Equal(t, "application/pdf", revalidated.Header().Get("Content-Type"))
	assert.Empty(t, revalidated.Header().Get("Content-Disposition"))

	ranged := fetch(t, h, http.MethodGet, prefix+"pdfnoext", map[string]string{"Range": "bytes=0-0,3-3"})
	require.Equal(t, http.StatusOK, ranged.Code)
	assert.Empty(t, ranged.Header().Get("Content-Disposition"))

	html := fetch(t, h, http.MethodGet, prefix+"noext", map[string]string{"Range": "bytes=0-0,3-3"})
	require.Equal(t, http.StatusOK, html.Code)
	assert.Contains(t, html.Header().Get("Content-Disposition"), "attachment")

	single := fetch(t, h, http.MethodGet, prefix+"pdfnoext", map[string]string{"Range": "bytes=0-4"})
	require.Equal(t, http.StatusPartialContent, single.Code)
	assert.Equal(t, "%PDF-", single.Body.String())
	assert.Equal(t, "application/pdf", single.Header().Get("Content-Type"))
	assert.Empty(t, single.Header().Get("Content-Disposition"))
}

func TestPublicUploads_PrivateNamespaceStaysHidden(t *testing.T) {
	t.Parallel()
	h, prefix := publicUploads(t)
	rec := fetch(t, h, http.MethodGet, prefix+uploadsconfig.PrivateDirectory+"/x.pdf", nil)
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestPublicUploads_OnlyGetAndHeadReachFiles(t *testing.T) {
	t.Parallel()
	h, prefix := publicUploads(t)
	methods := []string{
		http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete,
		http.MethodOptions, http.MethodTrace, http.MethodConnect, "PROPFIND",
	}
	for _, method := range methods {
		for _, name := range []string{"page.html", "photo.png", "doc.pdf", "missing.html"} {
			t.Run(method+" "+name, func(t *testing.T) {
				rec := fetch(t, h, method, prefix+name, nil)
				assert.Equal(t, http.StatusMethodNotAllowed, rec.Code)
				assert.Equal(t, "GET, HEAD", rec.Header().Get("Allow"))
				assert.NotContains(t, rec.Body.String(), "<script>")
				assert.NotContains(t, rec.Header().Get("Content-Type"), "text/html")
				assert.Equal(t, "nosniff", rec.Header().Get("X-Content-Type-Options"))
			})
		}
	}
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		rec := fetch(t, h, method, prefix+"photo.png", nil)
		assert.Equal(t, http.StatusOK, rec.Code, method)
	}
}

func TestPublicUploads_CORSPreflightStillAnswered(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "photo.png"), []byte("\x89PNG\r\n\x1a\n0000"), 0o600))
	router := mux.NewRouter()
	router.Use(middleware.Cors("https://app.example"))
	controllers.NewUploadController(nil, &uploadsconfig.Config{Path: dir}).Register(router)
	prefix := filepath.ToSlash(filepath.Clean(dir)) + "/"

	rec := fetch(t, router, http.MethodOptions, prefix+"photo.png", map[string]string{
		"Origin":                        "https://app.example",
		"Access-Control-Request-Method": http.MethodGet,
	})
	assert.Equal(t, http.StatusNoContent, rec.Code)
	assert.Equal(t, "https://app.example", rec.Header().Get("Access-Control-Allow-Origin"))
}

func TestPublicUploads_FramedOnlyBySameOrigin(t *testing.T) {
	t.Parallel()
	h, prefix := publicUploads(t)
	cases := map[string]string{
		"page.html": uploadsDownloadCSP,
		"photo.png": uploadsMediaCSP,
		"clip.mp4":  uploadsMediaCSP,
		"doc.pdf":   uploadsPDFCSP,
		"pdfnoext":  uploadsPDFCSP,
	}
	for name, csp := range cases {
		t.Run(name, func(t *testing.T) {
			for _, method := range []string{http.MethodGet, http.MethodHead} {
				rec := fetch(t, h, method, prefix+name, nil)
				require.Equal(t, http.StatusOK, rec.Code)
				assert.Equal(t, "SAMEORIGIN", rec.Header().Get("X-Frame-Options"), method)
				assert.Equal(t, csp, rec.Header().Get("Content-Security-Policy"), method)
			}
		})
	}
	missing := fetch(t, h, http.MethodGet, prefix+"missing.pdf", nil)
	assert.Equal(t, http.StatusNotFound, missing.Code)
	assert.Equal(t, "SAMEORIGIN", missing.Header().Get("X-Frame-Options"))
}
