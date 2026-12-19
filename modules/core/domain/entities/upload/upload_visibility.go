package upload

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"sync"
)

// Visibility decides who may read an upload. Private uploads are served only
// after the access check; public uploads live in the public bucket and are
// served anonymously by their stable public URL.
type Visibility string

const (
	VisibilityPrivate Visibility = "private"
	VisibilityPublic  Visibility = "public"
)

// Valid reports whether v is a known visibility.
func (v Visibility) Valid() bool {
	return v == VisibilityPrivate || v == VisibilityPublic
}

var (
	ErrPublicationNotConfigured = errors.New("public upload bucket is not configured")
	ErrInvalidVisibility        = errors.New("invalid upload visibility")
	ErrVisibilityConflict       = errors.New("upload of the same content has another visibility")
	ErrHashMismatch             = errors.New("stored upload content does not match its hash")
	ErrSourceMissing            = errors.New("upload source file is missing")
)

// AccessDecision is an owning module's answer to whether a user may read an upload.
type AccessDecision int

const (
	// AccessAbstain means the upload is not owned by the policy.
	AccessAbstain AccessDecision = iota
	AccessAllow
	AccessDeny
)

// VisibilityLocatingStorage reports the S3 location ("s3://<bucket>") that
// holds uploads of a visibility, or "" when that location is not configured.
type VisibilityLocatingStorage interface {
	VisibilityLocation(v Visibility) string
}

// CopyingStorage copies an object inside the storage without streaming it
// through the application.
type CopyingStorage interface {
	Copy(ctx context.Context, sourcePath, targetPath string) error
}

var publicBuckets sync.Map // bucket name -> base URL

// RegisterPublicBucket makes URL return "<baseURL>/<key>" for objects of the
// public bucket. Storage construction calls it once per process.
func RegisterPublicBucket(bucket, baseURL string) {
	bucket = strings.TrimSpace(bucket)
	if bucket == "" {
		return
	}
	publicBuckets.Store(bucket, strings.TrimRight(strings.TrimSpace(baseURL), "/"))
}

// PublicURL returns the stable public URL of an object stored in a registered
// public bucket.
func PublicURL(storedPath string) (*url.URL, bool) {
	bucket, key, err := ParseS3Path(storedPath)
	if err != nil {
		return nil, false
	}
	base, ok := publicBuckets.Load(bucket)
	if !ok || base.(string) == "" {
		return nil, false
	}
	parsed, err := url.Parse(base.(string) + "/" + (&url.URL{Path: key}).EscapedPath())
	if err != nil {
		return nil, false
	}
	return parsed, true
}
