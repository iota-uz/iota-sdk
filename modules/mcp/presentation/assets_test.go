package presentation

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestDefaultBundleServesEmbeddedEntry(t *testing.T) {
	t.Parallel()
	b, err := DefaultBundle()
	if err != nil {
		t.Fatalf("DefaultBundle: %v", err)
	}
	if b.Element != "iota-mcp-app" || !strings.HasPrefix(b.Script, AssetsPath+"/assets/") || len(b.Styles) == 0 {
		t.Fatalf("unexpected bundle: %+v", b)
	}
	rec := httptest.NewRecorder()
	b.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, b.Script, nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "javascript") {
		t.Fatalf("entry: status %d, type %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if !strings.Contains(string(b.HeadTags()), `<script type="module" src="`+b.Script+`">`) {
		t.Fatalf("head tags: %s", b.HeadTags())
	}
}

func TestAssetHandlerRefusesPathsOutsideAssets(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{
		"bundle.json": {Data: []byte(`{"version":"v","element":"iota-mcp-app","entry":"assets/a.js","styles":[]}`)},
		"assets/a.js": {Data: []byte("x")},
		"secret.txt":  {Data: []byte("no")},
	}
	b, err := LoadBundle(files, "/assets/mcp")
	if err != nil {
		t.Fatalf("LoadBundle: %v", err)
	}
	for _, p := range []string{"/assets/mcp/bundle.json", "/assets/mcp/assets/../secret.txt", "/assets/mcp/assets/missing.js", "/other/assets/a.js"} {
		rec := httptest.NewRecorder()
		b.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", p, rec.Code)
		}
	}
}

func TestLoadBundleRequiresBundleJSON(t *testing.T) {
	t.Parallel()
	if _, err := LoadBundle(fstest.MapFS{}, AssetsPath); err == nil {
		t.Fatal("want an error without bundle.json")
	}
}
