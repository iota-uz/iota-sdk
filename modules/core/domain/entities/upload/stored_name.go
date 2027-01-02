package upload

import (
	"context"

	"github.com/google/uuid"
)

// maxStoredExt bounds the extension of a stored file: a longer one is not an
// extension but the end of a sentence with a dot, and the file name, with the
// tenant and a slug of up to 128 bytes, must stay within 255 bytes.
const maxStoredExt = 64

// StoredFileName is the base name a new upload is stored under. It starts with
// the tenant, so uploads of two tenants never have the same path.
func StoredFileName(tenantID uuid.UUID, slug, ext string) string {
	if len(ext) > maxStoredExt {
		ext = ""
	}
	if tenantID == uuid.Nil {
		return slug + ext
	}
	return tenantID.String() + "-" + slug + ext
}

// PathUsageRepository reports whether an upload of any tenant, other than the
// excepted ones, is stored under one of the paths. The upload service asks it
// before it writes, renames or removes a stored file. Without it the service
// keeps the old file and writes to a path of the tenant instead.
type PathUsageRepository interface {
	PathInUse(ctx context.Context, paths []string, except ...uint) (bool, error)
}
