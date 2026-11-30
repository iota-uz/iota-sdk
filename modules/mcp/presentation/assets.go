// Package presentation serves the MCP control-plane screens: a standalone Solid bundle (built by
// web/scripts/build-bundle.mjs into dist and committed) that registers the <iota-mcp-app> and
// <iota-mcp-ref> custom elements and talks to the module's JSON/SSE API under its base path.
package presentation

import (
	"embed"
	"encoding/json"
	"errors"
	"html/template"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"strings"

	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

// AssetsPath is where the bundle is served: <AssetsPath>/assets/<file>. It matches the Vite base of
// web/vite.bundle.config.ts.
const AssetsPath = "/assets/mcp"

// AssetsDirEnv points the module at a freshly built dist directory (development).
const AssetsDirEnv = "MCP_ASSETS_DIR"

//go:embed all:dist
var embedded embed.FS

// Bundle is the built screens bundle: the URLs a page loads and the handler that serves them.
type Bundle struct {
	// Version is the content hash of the build.
	Version string
	// Element is the custom element the screens mount in.
	Element string
	// Script is the URL of the module script that registers the elements.
	Script string
	// Styles are the URLs of the bundle's stylesheets (scoped to the elements).
	Styles []string
	// Handler serves AssetsPath/assets/*; names carry content hashes and are cached for good.
	Handler http.Handler
}

type bundleFile struct {
	Version string   `json:"version"`
	Element string   `json:"element"`
	Entry   string   `json:"entry"`
	Styles  []string `json:"styles"`
}

// DefaultBundle is the embedded bundle, or the one at MCP_ASSETS_DIR.
func DefaultBundle() (Bundle, error) {
	const op serrors.Op = "mcp.presentation.DefaultBundle"
	files, err := bundleFiles()
	if err != nil {
		return Bundle{}, serrors.Wrap(op, err)
	}
	b, err := LoadBundle(files, AssetsPath)
	if err != nil {
		return Bundle{}, serrors.Wrap(op, err)
	}
	return b, nil
}

func bundleFiles() (fs.FS, error) {
	if dir := strings.TrimSpace(os.Getenv(AssetsDirEnv)); dir != "" {
		return os.DirFS(dir), nil
	}
	return fs.Sub(embedded, "dist")
}

// LoadBundle reads a dist directory (bundle.json + assets/) served under assetsPath.
func LoadBundle(files fs.FS, assetsPath string) (Bundle, error) {
	const op serrors.Op = "mcp.presentation.LoadBundle"
	raw, err := fs.ReadFile(files, "bundle.json")
	if err != nil {
		return Bundle{}, serrors.Wrap(op, errors.Join(errors.New("mcp bundle is missing: run `pnpm build:bundle` in modules/mcp/presentation/web"), err))
	}
	var bf bundleFile
	if err := json.Unmarshal(raw, &bf); err != nil {
		return Bundle{}, serrors.Wrap(op, err)
	}
	if bf.Entry == "" {
		return Bundle{}, serrors.Wrap(op, errors.New("mcp bundle.json has no entry: rebuild it"))
	}
	if _, err := fs.Stat(files, bf.Entry); err != nil {
		return Bundle{}, serrors.Wrap(op, err)
	}
	base := strings.TrimRight(assetsPath, "/")
	b := Bundle{
		Version: bf.Version,
		Element: bf.Element,
		Script:  path.Join(base, bf.Entry),
		Handler: &assetHandler{files: files, prefix: base + "/"},
	}
	for _, s := range bf.Styles {
		b.Styles = append(b.Styles, path.Join(base, s))
	}
	return b, nil
}

// HeadTags is the markup a page puts in its <head> to load the bundle.
func (b Bundle) HeadTags() template.HTML {
	var sb strings.Builder
	for _, s := range b.Styles {
		sb.WriteString(`<link rel="stylesheet" href="` + template.HTMLEscapeString(s) + `">`)
	}
	sb.WriteString(`<script type="module" src="` + template.HTMLEscapeString(b.Script) + `"></script>`)
	return template.HTML(sb.String()) //nolint:gosec // built only from escaped bundle URLs
}

type assetHandler struct {
	files  fs.FS
	prefix string
}

func (h *assetHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rest, ok := strings.CutPrefix(r.URL.Path, h.prefix)
	if !ok || !strings.HasPrefix(rest, "assets/") || strings.Contains(rest, "..") || !fs.ValidPath(rest) {
		http.NotFound(w, r)
		return
	}
	body, err := fs.ReadFile(h.files, rest)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if ct := mime.TypeByExtension(path.Ext(rest)); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(body)
}
