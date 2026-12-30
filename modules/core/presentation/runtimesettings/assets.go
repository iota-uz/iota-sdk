package runtimesettings

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/iota-uz/iota-sdk/pkg/clienthost/bundle"
	"github.com/iota-uz/iota-sdk/pkg/sdkidentity"
)

// AssetsPath is where the page serves its own bundle: <AssetsPath>/<release>/assets/<file>.
const AssetsPath = "/assets/runtime-settings"

// AssetsDirEnv points the page at a freshly built dist directory (development).
const AssetsDirEnv = "RUNTIME_SETTINGS_ASSETS_DIR"

// dist is the screen's bundle, built by web/scripts/build-bundle.mjs and committed, so an application
// that lists the core module serves the page without merging the feature into its own client bundle.
//
//go:embed all:dist
var embedded embed.FS

// Bundle is the page's own client bundle: the host manifest that renders the screen and the handler that
// serves its files under AssetsPath.
type Bundle = bundle.Bundle

// DefaultBundle is the embedded bundle (or the one at RUNTIME_SETTINGS_ASSETS_DIR), for this binary's
// SDK release.
func DefaultBundle() (Bundle, error) {
	files, err := bundleFiles()
	if err != nil {
		return Bundle{}, err
	}
	b, err := bundleFor(files, sdkidentity.ReleaseVersion)
	if err != nil {
		return Bundle{}, err
	}
	if err := b.Manifest.Validate(); err != nil {
		return Bundle{}, fmt.Errorf("runtime settings bundle: %w", err)
	}
	return b, nil
}

func bundleFiles() (fs.FS, error) {
	if dir := strings.TrimSpace(os.Getenv(AssetsDirEnv)); dir != "" {
		return os.DirFS(dir), nil
	}
	return fs.Sub(embedded, "dist")
}

// bundleFor is the bundle served as SDK release (bundle.Load).
func bundleFor(files fs.FS, release string) (Bundle, error) {
	return bundle.Load(files, AssetsPath, "@iota-uz/sdk/runtime-settings", release)
}
