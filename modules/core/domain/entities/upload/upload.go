package upload

import (
	"fmt"
	"net/url"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gabriel-vasile/mimetype"
	"github.com/google/uuid"

	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/geopoint"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/assets"
)

// ---- Upload config options ----

// Option is a functional option for upload entity construction.
type Option func(*upload)

// WithUploadsPath sets the uploads base directory path.
// Used by SetSlug to derive the stored file path.
func WithUploadsPath(path string) Option {
	return func(u *upload) {
		u.uploadsPath = path
	}
}

// WithDomain sets the HTTP domain used for URL generation. Without it URL
// returns a host-relative path, which resolves against whichever origin
// serves the page.
func WithDomain(domain string) Option {
	return func(u *upload) {
		u.domain = domain
	}
}

// WithVisibility sets the upload visibility; the default is VisibilityPrivate.
func WithVisibility(v Visibility) Option {
	return func(u *upload) {
		u.visibility = v
	}
}

// WithUploadedBy records the user who stored the upload.
func WithUploadedBy(userID uint) Option {
	return func(u *upload) {
		u.uploadedBy = userID
	}
}

// WithScheme sets the HTTP scheme ("http" or "https") for URL generation.
func WithScheme(scheme string) Option {
	return func(u *upload) {
		u.scheme = scheme
	}
}

// ---- Value Objects ----

type UploadType string

func (t UploadType) String() string {
	return string(t)
}

const (
	UploadTypeImage    UploadType = "image"
	UploadTypeDocument UploadType = "document"
)

// ---- Interfaces ----

type Size interface {
	String() string
	Bytes() int
	Kilobytes() int
	Megabytes() int
	Gigabytes() int
}

type Upload interface {
	ID() uint
	TenantID() uuid.UUID
	Type() UploadType
	Hash() string
	Slug() string
	Path() string
	Name() string
	Size() Size
	IsImage() bool
	PreviewURL() string
	URL() *url.URL
	Mimetype() *mimetype.MIME
	GeoPoint() geopoint.GeoPoint
	Visibility() Visibility
	// UploadedBy returns the user who stored the upload, when known.
	UploadedBy() (uint, bool)
	CreatedAt() time.Time
	UpdatedAt() time.Time

	SetHash(hash string)
	SetSlug(slug string)
	SetName(name string)
	SetSize(size Size)
	SetGeoPoint(point geopoint.GeoPoint)
	SetID(id uint)
	SetUploadedBy(userID uint)
}

// ---- Upload Implementation ----

func New(
	hash, path, name, slug string,
	size int,
	mime *mimetype.MIME,
	opts ...Option,
) Upload {
	var t UploadType
	if mime != nil && strings.HasPrefix(mime.String(), "image") {
		t = UploadTypeImage
	} else {
		t = UploadTypeDocument
	}
	if slug == "" {
		slug = hash
	}
	u := &upload{
		id:          0,
		tenantID:    uuid.Nil,
		hash:        hash,
		slug:        slug,
		path:        path,
		name:        name,
		size:        NewSize(size),
		geoPoint:    nil,
		mimetype:    mime,
		_type:       t,
		createdAt:   time.Now(),
		updatedAt:   time.Now(),
		uploadsPath: "static",
		domain:      "",
		scheme:      "",
		visibility:  VisibilityPrivate,
		uploadedBy:  0,
	}
	for _, opt := range opts {
		opt(u)
	}
	return u
}

func NewWithID(
	id uint,
	tenantID uuid.UUID,
	hash, path, name, slug string,
	size int,
	mime *mimetype.MIME,
	_type UploadType,
	createdAt, updatedAt time.Time,
	opts ...Option,
) Upload {
	if slug == "" {
		slug = hash
	}
	u := &upload{
		id:          id,
		tenantID:    tenantID,
		hash:        hash,
		slug:        slug,
		path:        path,
		name:        name,
		size:        NewSize(size),
		geoPoint:    nil,
		mimetype:    mime,
		_type:       _type,
		createdAt:   createdAt,
		updatedAt:   updatedAt,
		uploadsPath: "static",
		domain:      "",
		scheme:      "",
		visibility:  VisibilityPrivate,
		uploadedBy:  0,
	}
	for _, opt := range opts {
		opt(u)
	}
	return u
}

type upload struct {
	id          uint
	tenantID    uuid.UUID
	hash        string
	path        string
	slug        string
	name        string
	size        Size
	geoPoint    geopoint.GeoPoint
	_type       UploadType
	mimetype    *mimetype.MIME
	createdAt   time.Time
	updatedAt   time.Time
	uploadsPath string // base directory for stored files (e.g. "static")
	domain      string // HTTP domain for URL construction
	scheme      string // HTTP scheme for URL construction ("http"/"https")
	visibility  Visibility
	uploadedBy  uint
}

func (u *upload) Visibility() Visibility {
	return u.visibility
}

func (u *upload) UploadedBy() (uint, bool) {
	return u.uploadedBy, u.uploadedBy != 0
}

func (u *upload) SetUploadedBy(userID uint) {
	u.uploadedBy = userID
}

func (u *upload) ID() uint {
	return u.id
}

func (u *upload) TenantID() uuid.UUID {
	return u.tenantID
}

func (u *upload) Type() UploadType {
	return u._type
}

func (u *upload) Hash() string {
	return u.hash
}

func (u *upload) Slug() string {
	return u.slug
}

func (u *upload) Path() string {
	return u.path
}

func (u *upload) Name() string {
	return u.name
}

func (u *upload) Size() Size {
	return u.size
}

func (u *upload) GeoPoint() geopoint.GeoPoint {
	return u.geoPoint
}

func (u *upload) SetHash(hash string) {
	u.hash = hash
}

func (u *upload) SetName(name string) {
	u.name = name
}

func (u *upload) SetSlug(slug string) {
	u.slug = slug
	ext := filepath.Ext(u.name)
	if bucket, key, err := ParseS3Path(u.path); err == nil {
		u.path = S3Path(bucket, path.Join(path.Dir(key), u.slug+ext))
		return
	}
	u.path = filepath.Join(u.uploadsPath, u.slug+ext)
}

func (u *upload) SetSize(size Size) {
	u.size = size
}

func (u *upload) SetGeoPoint(geoPoint geopoint.GeoPoint) {
	u.geoPoint = geoPoint
}

func (u *upload) SetID(id uint) {
	u.id = id
}

// URL points S3 objects at the authenticated download route because the
// public file handler never serves them; a public upload gets its stable
// public URL instead. Without a configured domain it is host-relative
// ("/static/<file>"): an invented host such as "localhost" would send
// browsers away from the application that serves the file.
func (u *upload) URL() *url.URL {
	if public, ok := u.publicURL(); ok {
		return public
	}
	urlPath := u.path
	if IsS3Path(u.path) {
		urlPath = DownloadPath(u.id)
	}
	// TrimLeft, not TrimPrefix: "//host/x" would otherwise become a
	// protocol-relative URL that leaves the application.
	urlPath = "/" + strings.TrimLeft(urlPath, "/")
	if u.domain == "" {
		return &url.URL{Path: urlPath}
	}
	scheme := u.scheme
	if scheme == "" {
		scheme = "http"
	}
	return &url.URL{
		Scheme: scheme,
		Host:   u.domain,
		Path:   urlPath,
	}
}

// DownloadPath is the authenticated in-app route that streams an upload by ID.
func DownloadPath(id uint) string {
	return "/uploads/" + strconv.FormatUint(uint64(id), 10)
}

func (u *upload) PreviewURL() string {
	// TODO: this is gotta be implemented better
	if u.mimetype != nil && slices.Contains([]string{".xls", ".xlsx", ".csv"}, u.mimetype.Extension()) {
		return "/assets/" + assets.HashFS.HashName("images/excel-logo.svg")
	}

	if public, ok := u.publicURL(); ok {
		return public.String()
	}
	if IsS3Path(u.path) {
		return DownloadPath(u.id)
	}
	// An absolute uploads root would otherwise give "//root/file", a
	// protocol-relative URL naming another host.
	return "/" + strings.TrimLeft(u.path, "/")
}

func (u *upload) publicURL() (*url.URL, bool) {
	if u.visibility != VisibilityPublic {
		return nil, false
	}
	return PublicURL(u.path)
}

func (u *upload) IsImage() bool {
	return u.mimetype != nil && strings.HasPrefix(u.mimetype.String(), "image")
}

func (u *upload) Mimetype() *mimetype.MIME {
	return u.mimetype
}

func (u *upload) CreatedAt() time.Time {
	return u.createdAt
}

func (u *upload) UpdatedAt() time.Time {
	return u.updatedAt
}

// ---- Size Implementation ----

func NewSize(size int) Size {
	return &sizeImpl{size: size}
}

type sizeImpl struct {
	size int
}

func (s *sizeImpl) String() string {
	const unit = 1024
	if s.size < unit {
		return fmt.Sprintf("%d B", s.size)
	}
	div, exp := int64(unit), 0
	suffixes := []string{"KB", "MB", "GB", "TB", "PB", "EB"}
	for n := s.size / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.2f %s", float64(s.size)/float64(div), suffixes[exp])
}

func (s *sizeImpl) Bytes() int {
	return s.size
}

func (s *sizeImpl) Kilobytes() int {
	return s.size / 1024
}

func (s *sizeImpl) Megabytes() int {
	return s.size / 1024 / 1024
}

func (s *sizeImpl) Gigabytes() int {
	return s.size / 1024 / 1024 / 1024
}
