package controllers

import (
	"bufio"
	"mime"
	"net"
	"net/http"
	"path"
	"strings"
)

// Policies of files served from the public uploads root. The files are
// user-supplied, so whatever a browser could execute (HTML, SVG, XML, JS) is
// downloaded instead of rendered, every response but a PDF runs in a sandbox
// with no origin of its own, and only pages of the same origin may frame one.
const (
	UploadsMediaCSP    = "sandbox; default-src 'none'; img-src 'self'; media-src 'self'; style-src 'unsafe-inline'; frame-ancestors 'self'"
	UploadsDownloadCSP = "sandbox; default-src 'none'; frame-ancestors 'self'"
	// UploadsPDFCSP carries no sandbox: browsers refuse to render a sandboxed
	// PDF.
	UploadsPDFCSP = "frame-ancestors 'self'"
)

// uploadsInlineMedia are the image types a browser renders without running
// code. SVG is absent: opened as a document it executes scripts.
var uploadsInlineMedia = map[string]bool{
	"image/png":                true,
	"image/apng":               true,
	"image/jpeg":               true,
	"image/gif":                true,
	"image/webp":               true,
	"image/avif":               true,
	"image/bmp":                true,
	"image/x-icon":             true,
	"image/vnd.microsoft.icon": true,
}

// publicUploadHeaders hardens the public uploads file server. Only GET and
// HEAD reach it; http.FileServer ignores the method, so any other method
// would be served the file too, outside these headers. They answer 405.
// Headers are decided at WriteHeader from the Content-Type the file server
// chose:
//
//   - raster images, video, audio: inline with UploadsMediaCSP;
//   - application/pdf: inline with UploadsPDFCSP, since browsers refuse to
//     render a PDF under a CSP sandbox and their viewers run outside the
//     document's origin;
//   - everything else: Content-Disposition: attachment and UploadsDownloadCSP.
//
// Every GET or HEAD response also carries nosniff and X-Frame-Options:
// SAMEORIGIN; other methods get a plain-text 405 with Allow and nosniff. The
// handler is the innermost writer, so its policy replaces a page policy an
// outer middleware set.
func publicUploadHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		name := path.Base(r.URL.Path)
		if mime.TypeByExtension(path.Ext(name)) == "" {
			// Without a known extension the type comes only from sniffing the
			// body, which a 304 or a multi-range answer does not carry: serve
			// those in full so the policy follows the detected type. A single
			// range keeps its 206, since ServeContent sniffs the file's start
			// before slicing.
			r = r.Clone(r.Context())
			r.Header.Del("If-Modified-Since")
			r.Header.Del("If-None-Match")
			if strings.Contains(r.Header.Get("Range"), ",") {
				r.Header.Del("Range")
				r.Header.Del("If-Range")
			}
		}
		next.ServeHTTP(&uploadsHeadersWriter{ResponseWriter: w, name: name, wroteHeader: false}, r)
	})
}

type uploadsHeadersWriter struct {
	http.ResponseWriter
	name        string
	wroteHeader bool
}

func (u *uploadsHeadersWriter) WriteHeader(status int) {
	if !u.wroteHeader {
		u.wroteHeader = true
		applyUploadsHeaders(u.Header(), status, u.name)
	}
	u.ResponseWriter.WriteHeader(status)
}

func (u *uploadsHeadersWriter) Write(b []byte) (int, error) {
	if !u.wroteHeader {
		if u.Header().Get("Content-Type") == "" {
			// net/http would sniff the type at this point; the policy has to
			// see the type the browser will receive.
			u.Header().Set("Content-Type", http.DetectContentType(b))
		}
		u.WriteHeader(http.StatusOK)
	}
	return u.ResponseWriter.Write(b)
}

func (u *uploadsHeadersWriter) Flush() {
	if f, ok := u.ResponseWriter.(http.Flusher); ok {
		if !u.wroteHeader {
			u.WriteHeader(http.StatusOK)
		}
		f.Flush()
	}
}

func (u *uploadsHeadersWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return http.NewResponseController(u.ResponseWriter).Hijack()
}

func (u *uploadsHeadersWriter) Unwrap() http.ResponseWriter { return u.ResponseWriter }

func applyUploadsHeaders(h http.Header, status int, name string) {
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "SAMEORIGIN")
	// A page policy never belongs on a raw file.
	h.Del("Content-Security-Policy")
	h.Del("Content-Security-Policy-Report-Only")
	h.Del("Reporting-Endpoints")
	mediaType := uploadMediaType(h.Get("Content-Type"))
	if status == http.StatusNotModified || mediaType == "multipart/byteranges" {
		// Neither carries the file's own type: a 304 has no Content-Type and a
		// multi-range answer names its envelope. Classify by the extension, as
		// http.FileServer chose the type of the full response. A 304 carries
		// the protections too: caches update the stored response from it.
		mediaType = uploadMediaType(mime.TypeByExtension(path.Ext(name)))
	}
	success := (status >= 200 && status < 300) || status == http.StatusNotModified
	switch {
	case uploadsInlineMedia[mediaType] || strings.HasPrefix(mediaType, "video/") || strings.HasPrefix(mediaType, "audio/"):
		h.Set("Content-Security-Policy", UploadsMediaCSP)
	case mediaType == "application/pdf":
		h.Set("Content-Security-Policy", UploadsPDFCSP)
	default:
		if success {
			h.Set("Content-Disposition", attachmentDisposition(name))
		}
		h.Set("Content-Security-Policy", UploadsDownloadCSP)
	}
}

func uploadMediaType(contentType string) string {
	mediaType, _, _ := mime.ParseMediaType(contentType)
	return strings.ToLower(mediaType)
}

func attachmentDisposition(name string) string {
	if name == "" || name == "/" || name == "." {
		return "attachment"
	}
	if v := mime.FormatMediaType("attachment", map[string]string{"filename": name}); v != "" {
		return v
	}
	return "attachment"
}
