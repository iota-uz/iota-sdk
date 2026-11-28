// Package uploadsconfig provides typed configuration for file upload settings.
// It is a stdconfig package intended to be registered via config.Register[uploadsconfig.Config].
package uploadsconfig

import "path/filepath"

const PrivateDirectory = ".private"

// Config holds file upload path and size constraints and the acceptance
// policy defaults of the upload service (see docs/upload-policy.md).
//
// Env prefix: "uploads" (e.g. UPLOADS_PATH → uploads.path,
// MAX_UPLOAD_SIZE → uploads.maxsize, MAX_UPLOAD_MEMORY → uploads.maxmemory,
// UPLOADS_ALLOWEDEXTENSIONS → uploads.allowedextensions).
//
// AllowedExtensions, when set, turns generic uploads into a strict allowlist
// of final extensions. DeniedExtensions are refused everywhere on top of the
// built-in executable list. PermittedExtensions are removed from the built-in
// executable and markup lists. PrivateRefusesMarkup makes the private
// namespace refuse HTML, SVG and XML as the public root does. Lists are comma-separated, extensions without the dot.
type Config struct {
	Path                 string   `koanf:"path"      default:"static"`
	MaxSize              int64    `koanf:"maxsize"   default:"33554432"`
	MaxMemory            int64    `koanf:"maxmemory" default:"33554432"`
	AllowedExtensions    []string `koanf:"allowedextensions"`
	DeniedExtensions     []string `koanf:"deniedextensions"`
	PermittedExtensions  []string `koanf:"permittedextensions"`
	PrivateRefusesMarkup bool     `koanf:"privaterefusesmarkup"`
}

// ConfigPrefix returns the koanf prefix for uploadsconfig ("uploads").
func (Config) ConfigPrefix() string { return "uploads" }

// PrivatePath returns the non-public namespace inside the configured storage root.
func (c Config) PrivatePath() string {
	root := c.Path
	if root == "" {
		root = "static"
	}
	return filepath.Join(root, PrivateDirectory)
}
