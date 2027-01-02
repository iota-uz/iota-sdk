// Package services provides this package.
package services

import (
	"cmp"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gabriel-vasile/mimetype"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/geopoint"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/uploadsconfig"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/eventbus"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

var ErrUploadSlugConflict = errors.New("upload slug already belongs to different content")

// ErrUploadPathInUse is returned instead of writing over the stored file of
// another upload.
var ErrUploadPathInUse = errors.New("upload path belongs to another upload")
var ErrPrivateUploadPathRequired = errors.New("private upload path is required")
var ErrPrivateUploadPathInvalid = errors.New("private upload path escapes namespace")

type UploadService struct {
	repo        upload.Repository
	storage     upload.Storage
	publisher   eventbus.EventBus
	uploadsPath string
	policy      upload.Policy
}

// NewConfiguredUploadService uses the same upload root as the mounted file controller.
func NewConfiguredUploadService(repo upload.Repository, storage upload.Storage, publisher eventbus.EventBus, cfg *uploadsconfig.Config) *UploadService {
	service := NewUploadService(repo, storage, publisher)
	if cfg != nil {
		service.uploadsPath = cfg.Path
		service.policy = PolicyFromConfig(cfg)
	}
	return service
}

func NewUploadService(
	repo upload.Repository,
	storage upload.Storage,
	publisher eventbus.EventBus,
) *UploadService {
	return &UploadService{
		repo:      repo,
		publisher: publisher,
		storage:   storage,
		policy:    upload.DefaultPolicy(),
	}
}

// PolicyFromConfig builds the acceptance policy the uploads configuration describes.
func PolicyFromConfig(cfg *uploadsconfig.Config) upload.Policy {
	return upload.NewPolicy(upload.PolicyOptions{
		AllowedExtensions:    cfg.AllowedExtensions,
		DeniedExtensions:     cfg.DeniedExtensions,
		PermittedExtensions:  cfg.PermittedExtensions,
		PrivateRefusesMarkup: cfg.PrivateRefusesMarkup,
	})
}

// Policy is the acceptance policy every Create* call enforces.
func (s *UploadService) Policy() upload.Policy {
	return s.policy
}

// SetPolicy replaces the acceptance policy.
func (s *UploadService) SetPolicy(policy upload.Policy) {
	s.policy = policy
}

// publicProfile is the profile a file stored in the public root is checked
// with: one that is not PublicSafe falls back to ProfilePublic.
func publicProfile(profile upload.Profile) upload.Profile {
	if profile.PublicSafe() {
		return profile
	}
	return upload.ProfilePublic
}

// Check refuses a file Create would refuse, before anything is stored, and
// rewinds data.File. Entry points that store several files check them all
// first, so a refused file leaves no stored sibling behind.
func (s *UploadService) Check(ctx context.Context, data *upload.CreateDTO) error {
	err := validateSlug(data)
	if err == nil {
		err = s.policy.CheckReader(publicProfile(data.Profile), data.Name, data.File)
	}
	logRejection(ctx, err)
	return err
}

// VerifyAssignable loads the upload a typed field of tenantID is about to
// reference and checks it against the field's profile: its stored content must
// pass the profile, including the SVG check. An upload of another tenant is
// persistence.ErrUploadNotFound, like one that does not exist.
// The client-sent field name of the upload request is only a hint; this is
// the check that decides.
func (s *UploadService) VerifyAssignable(ctx context.Context, tenantID uuid.UUID, id uint, profile upload.Profile) (upload.Upload, error) {
	const op serrors.Op = "UploadService.VerifyAssignable"
	ctx = composables.WithTenantID(ctx, tenantID)
	entity, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	if entity.TenantID() != tenantID {
		return nil, serrors.Wrap(op, persistence.ErrUploadNotFound)
	}
	content, err := s.storage.Open(ctx, entity.Path())
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	if err := s.policy.CheckServed(profile, entity, content); err != nil {
		logRejection(ctx, err)
		return nil, err
	}
	return entity, nil
}

// validateSlug refuses a caller-chosen slug that is not a plain name: it
// becomes the stored file's base name.
func validateSlug(data *upload.CreateDTO) error {
	err := upload.ValidateSlug(data.Slug)
	if rejection, ok := upload.AsRejection(err); ok {
		rejection.FileName = data.Name
		rejection.Profile = data.Profile
	}
	return err
}

func logRejection(ctx context.Context, err error) {
	rejection, ok := upload.AsRejection(err)
	if !ok {
		return
	}
	logger, ok := ctx.Value(constants.LoggerKey).(*logrus.Entry)
	if !ok {
		logger = logrus.NewEntry(logrus.StandardLogger())
	}
	logger.WithFields(logrus.Fields{
		"reason":  rejection.Reason,
		"profile": rejection.Profile,
		"rule":    rejection.Rule,
		"file":    strconv.Quote(rejection.LogFileName()),
	}).Warn("upload refused")
}

func (s *UploadService) GetByID(ctx context.Context, id uint) (upload.Upload, error) {
	return s.repo.GetByID(ctx, id)
}

func (s *UploadService) Exists(ctx context.Context, id uint) (bool, error) {
	return s.repo.Exists(ctx, id)
}

// IsAccessible checks if upload metadata exists in DB and backing storage content can be opened.
func (s *UploadService) IsAccessible(ctx context.Context, entity upload.Upload) bool {
	if entity == nil {
		return false
	}
	body, _, err := s.OpenReader(ctx, entity.Path())
	if err != nil {
		return false
	}
	_ = body.Close()
	return true
}

// Open reads a whole stored upload by its stored path (Upload.Path()), on
// whichever backend holds it. Prefer OpenReader for large files.
func (s *UploadService) Open(ctx context.Context, storedPath string) ([]byte, error) {
	const op serrors.Op = "UploadService.Open"
	data, err := s.storage.Open(ctx, storedPath)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return data, nil
}

// OpenReader streams a stored upload by its stored path (Upload.Path()):
// "s3://<bucket>/<key>" paths are read from S3, any other path from the local
// filesystem. It performs no authorization; callers check access first and
// must close the reader.
func (s *UploadService) OpenReader(ctx context.Context, storedPath string) (io.ReadCloser, upload.ObjectInfo, error) {
	const op serrors.Op = "UploadService.OpenReader"
	body, info, err := persistence.OpenUploadReader(ctx, s.storage, storedPath)
	if err != nil {
		return nil, upload.ObjectInfo{}, serrors.Wrap(op, err)
	}
	return body, info, nil
}

// PresignGetURL returns a short-lived direct download URL for an S3-backed
// upload. A non-positive ttl uses UPLOAD_S3_PRESIGN_TTL_SECONDS. Filesystem
// paths return upload.ErrPresignNotSupported. It performs no authorization.
func (s *UploadService) PresignGetURL(ctx context.Context, storedPath string, ttl time.Duration) (string, error) {
	const op serrors.Op = "UploadService.PresignGetURL"
	presigner, ok := s.storage.(upload.PresigningStorage)
	if !ok {
		return "", serrors.Wrap(op, upload.ErrPresignNotSupported)
	}
	presigned, err := presigner.PresignGetURL(ctx, storedPath, ttl)
	if err != nil {
		return "", serrors.Wrap(op, err)
	}
	return presigned, nil
}

func (s *UploadService) storageLocation() string {
	if locating, ok := s.storage.(upload.LocatingStorage); ok {
		return locating.StorageLocation()
	}
	return ""
}

// GetByHash returns the tenant's upload with this Upload.Hash().
//
// Deprecated: use GetByContent to find the upload of a content: uploads of
// earlier releases have another kind of hash than new ones. For a hash read
// from an upload, use GetPaginated with FindParams.Hash.
func (s *UploadService) GetByHash(ctx context.Context, hash string) (upload.Upload, error) {
	return s.repo.GetByHash(ctx, hash)
}

// GetByContent returns the tenant's upload of this content, or
// persistence.ErrUploadNotFound. It reads content from the start and rewinds
// it. An upload that still carries the MD5 of an earlier release is returned
// only when its stored file is byte for byte the same content.
func (s *UploadService) GetByContent(ctx context.Context, content io.ReadSeeker) (upload.Upload, error) {
	const op serrors.Op = "UploadService.GetByContent"
	if _, err := content.Seek(0, io.SeekStart); err != nil {
		return nil, serrors.Wrap(op, err)
	}
	hasher, legacyHasher := sha256.New(), md5.New()
	if _, err := io.Copy(io.MultiWriter(hasher, legacyHasher), content); err != nil {
		return nil, serrors.Wrap(op, err)
	}
	if _, err := content.Seek(0, io.SeekStart); err != nil {
		return nil, serrors.Wrap(op, err)
	}
	entity, err := s.findByContent(ctx, s.repo, contentHashes{
		hash:   hex.EncodeToString(hasher.Sum(nil)),
		legacy: hex.EncodeToString(legacyHasher.Sum(nil)),
	}, nil)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	if entity == nil {
		return nil, serrors.Wrap(op, persistence.ErrUploadNotFound)
	}
	return entity, nil
}

func (s *UploadService) GetBySlug(ctx context.Context, slug string) (upload.Upload, error) {
	return s.repo.GetBySlug(ctx, slug)
}

func (s *UploadService) GetAll(ctx context.Context) ([]upload.Upload, error) {
	return s.repo.GetAll(ctx)
}

func (s *UploadService) GetPaginated(ctx context.Context, params *upload.FindParams) ([]upload.Upload, error) {
	return s.repo.GetPaginated(ctx, params)
}

func (s *UploadService) Create(ctx context.Context, data *upload.CreateDTO) (upload.Upload, error) {
	if data.UploadsPath != "" || s.uploadsPath == "" {
		return s.create(ctx, data, true, true, false)
	}
	configured := *data
	configured.UploadsPath = s.uploadsPath
	return s.create(ctx, &configured, true, true, false)
}

// DownloadableByRoute reports whether the signed-in download route of the upload controller serves an upload stored
// at the path (see PublicUploadPath, which the route itself uses).
func (s *UploadService) DownloadableByRoute(storedPath string) bool {
	return PublicUploadPath(s.uploadsPath, storedPath)
}

// PublicUploadPath reports whether a stored path is inside the public uploads root and outside its private
// namespace: what the public file handler and the download route serve. Paths are compared as the route compares
// them (cleaned, in the layout form of the storage), so a root such as "../uploads" gives the same answer here as
// there.
func PublicUploadPath(uploadsRoot, storedPath string) bool {
	root := strings.Trim(filepath.ToSlash(filepath.Clean(uploadsRoot)), "/")
	candidate := strings.TrimPrefix(path.Clean("/"+filepath.ToSlash(upload.LayoutPath(storedPath))), "/")
	if root == "" || root == "." || !strings.HasPrefix(candidate, root+"/") {
		return false
	}
	rest := strings.TrimPrefix(candidate, root+"/")
	return rest != uploadsconfig.PrivateDirectory && !strings.HasPrefix(rest, uploadsconfig.PrivateDirectory+"/")
}

// CreateKeeping stores an upload in the public root, or returns the tenant's existing upload of the same content
// exactly as it is: its record, its name and its path are not changed, and it is not moved out of a private namespace
// into the public root. For content that comes from outside (a file a chat sends), where a match with a file that
// was stored for another purpose, perhaps under an HTML name or privately, must neither publish it nor rename it.
// A slug that another content holds is a conflict, not a replacement.
func (s *UploadService) CreateKeeping(ctx context.Context, data *upload.CreateDTO) (upload.Upload, error) {
	if data.UploadsPath != "" || s.uploadsPath == "" {
		return s.create(ctx, data, true, false, true)
	}
	configured := *data
	configured.UploadsPath = s.uploadsPath
	return s.create(ctx, &configured, true, false, true)
}

// CreatePrivate stores an upload in a caller-provided non-public namespace.
// Hash deduplication is intentionally limited to the deterministic slug so a
// private upload can never resolve to content from the public namespace.
func (s *UploadService) CreatePrivate(ctx context.Context, data *upload.CreateDTO, privatePath string) (upload.Upload, error) {
	const op serrors.Op = "UploadService.CreatePrivate"
	if privatePath == "" {
		return nil, serrors.Wrap(op, ErrPrivateUploadPathRequired)
	}
	privateData := *data
	privateData.UploadsPath = privatePath
	return s.create(ctx, &privateData, false, false, false, privatePath)
}

// AdoptLocalFile registers a file already on local disk as an upload without
// buffering the whole file in memory. On the filesystem backend it moves the
// file with Storage.Rename when localPath is already under the uploads root,
// falling back to streaming SaveReader otherwise. On success localPath has been
// moved or removed; on error localPath is left untouched.
func (s *UploadService) AdoptLocalFile(ctx context.Context, localPath string, data *upload.CreateDTO) (upload.Upload, error) {
	prepared := *data
	if prepared.UploadsPath == "" && s.uploadsPath != "" {
		prepared.UploadsPath = s.uploadsPath
	}
	return s.adoptLocalFile(ctx, localPath, &prepared, true)
}

// AdoptLocalFilePrivate is AdoptLocalFile scoped to a caller-provided non-public namespace.
func (s *UploadService) AdoptLocalFilePrivate(ctx context.Context, localPath string, data *upload.CreateDTO, privatePath string) (upload.Upload, error) {
	const op serrors.Op = "UploadService.AdoptLocalFilePrivate"
	if privatePath == "" {
		return nil, serrors.Wrap(op, ErrPrivateUploadPathRequired)
	}
	prepared := *data
	prepared.UploadsPath = privatePath
	return s.adoptLocalFile(ctx, localPath, &prepared, false, privatePath)
}

func (s *UploadService) adoptLocalFile(ctx context.Context, localPath string, data *upload.CreateDTO, deduplicateByHash bool, requiredPath ...string) (upload.Upload, error) {
	const op serrors.Op = "UploadService.adoptLocalFile"
	if err := validateSlug(data); err != nil {
		logRejection(ctx, err)
		return nil, err
	}
	data = s.located(ctx, data)
	uploadsPath := data.UploadsPath
	if uploadsPath == "" {
		uploadsPath = "static"
	}

	profile := data.Profile
	if len(requiredPath) == 0 {
		profile = publicProfile(profile)
	} else if profile == upload.ProfileDefault {
		profile = upload.ProfilePrivate
	}

	file, err := os.Open(localPath)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	closed := false
	closeFile := func() {
		if !closed {
			closed = true
			_ = file.Close()
		}
	}
	defer closeFile()

	if err := s.policy.CheckReader(profile, data.Name, file); err != nil {
		logRejection(ctx, err)
		return nil, err
	}

	// Stream the file once to compute its hashes, size and sniff prefix.
	const sniffLimit = 3072
	prefixLimit := sniffLimit
	if strings.EqualFold(filepath.Ext(data.Name), ".svg") && profile == upload.ProfileImageOrSVG {
		prefixLimit = upload.SVGMaxBytes + 1
	}
	var prefix []byte
	hasher, legacyHasher := sha256.New(), md5.New()
	buf := make([]byte, 32*1024)
	var totalSize int64
	for {
		n, readErr := file.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			totalSize += int64(n)
			_, _ = hasher.Write(chunk)
			_, _ = legacyHasher.Write(chunk)
			if len(prefix) < prefixLimit {
				rem := prefixLimit - len(prefix)
				if rem > len(chunk) {
					rem = len(chunk)
				}
				prefix = append(prefix, chunk[:rem]...)
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return nil, serrors.Wrap(op, readErr)
		}
	}

	hash := hex.EncodeToString(hasher.Sum(nil))
	slug := data.Slug
	if slug == "" {
		slug = hash
	}
	ext := filepath.Ext(data.Name)
	detected := mimetype.Detect(prefix)
	entity := upload.New(
		hash,
		upload.LocatePath(data.StorageLocation, filepath.Join(uploadsPath, upload.StoredFileName(data.TenantID, slug, ext))),
		data.Name,
		slug,
		int(totalSize),
		detected,
		upload.WithUploadsPath(uploadsPath),
		upload.WithDomain(data.Domain),
		upload.WithScheme(data.Scheme),
		upload.WithTenantID(data.TenantID),
	)
	if data.GeoPoint != nil {
		entity.SetGeoPoint(geopoint.New(data.GeoPoint.Lat, data.GeoPoint.Lng))
	}

	if err := s.policy.CheckStored(profile, entity, prefix); err != nil {
		logRejection(ctx, err)
		return nil, err
	}
	if err := data.ValidateType.Check(entity); err != nil {
		return nil, err
	}
	if len(requiredPath) > 0 && !pathWithin(requiredPath[0], entity.Path()) {
		return nil, serrors.Wrap(op, ErrPrivateUploadPathInvalid)
	}

	targets, err := s.reuseOrFreePath(ctx, entity, func() (reuseTargets, error) {
		return s.findReuseTargets(ctx, s.repo, profile, data, entity, hex.EncodeToString(legacyHasher.Sum(nil)), prefix, legacySlugNamespace(data, requiredPath), deduplicateByHash, false)
	})
	if err != nil {
		return nil, err
	}
	// The stored file of an upload is copied, not taken over.
	sourceInUse, _, err := s.pathInUse(ctx, localPath)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	if up := targets.up; up != nil {
		if len(requiredPath) > 0 && !pathWithin(requiredPath[0], up.Path()) {
			return nil, serrors.Wrap(op, fmt.Errorf("%w: %s", ErrUploadSlugConflict, entity.Slug()))
		}
		if !targets.same && !targets.lost {
			return nil, serrors.Wrap(op, fmt.Errorf("%w: %s", ErrUploadSlugConflict, entity.Slug()))
		}
		if targets.lost {
			if _, err := file.Seek(0, io.SeekStart); err != nil {
				return nil, serrors.Wrap(op, err)
			}
			if err := persistence.SaveUploadReader(ctx, s.storage, up.Path(), file, totalSize, detected.String()); err != nil {
				return nil, serrors.Wrap(op, err)
			}
		}
		closeFile()
		if !sameLocalFile(localPath, up.Path()) && !sourceInUse {
			deferRemoveLocalFile(ctx, localPath)
		}
		return up, nil
	}

	_, txErr := composables.UseTx(ctx)
	inTx := txErr == nil

	sameTarget := sameLocalFile(localPath, entity.Path())
	moved := false
	// Use O(1) atomic rename on fs only outside an uncommitted DB transaction;
	// inside an explicit transaction stream-copy and defer source removal via
	// AfterCommit so a commit failure leaves localPath intact for retry.
	if !sameTarget && !sourceInUse && !upload.IsS3Path(entity.Path()) && !inTx {
		closeFile()
		if err := s.storage.Rename(ctx, localPath, entity.Path()); err == nil {
			moved = true
		}
	}
	if !sameTarget && !moved {
		if closed {
			file, err = os.Open(localPath)
			if err != nil {
				return nil, serrors.Wrap(op, err)
			}
			closed = false
		} else if _, err := file.Seek(0, io.SeekStart); err != nil {
			return nil, serrors.Wrap(op, err)
		}
		if err := persistence.SaveUploadReader(ctx, s.storage, entity.Path(), file, totalSize, detected.String()); err != nil {
			return nil, serrors.Wrap(op, err)
		}
		closeFile()
	} else {
		closeFile()
	}

	createdEntity, err := s.repo.Create(ctx, entity)
	if err != nil {
		if moved {
			_ = s.storage.Rename(context.WithoutCancel(ctx), entity.Path(), localPath)
		}
		return nil, serrors.Wrap(op, err)
	}
	if !moved && !sameTarget && !sourceInUse {
		deferRemoveLocalFile(ctx, localPath)
	}
	createdEvent, err := upload.NewCreatedEvent(ctx, *data, createdEntity)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	s.publisher.Publish(createdEvent)
	return createdEntity, nil
}

func sameLocalFile(a, b string) bool {
	if upload.IsS3Path(b) {
		return false
	}
	cleanA := filepath.Clean(a)
	cleanB := filepath.Clean(upload.LayoutPath(b))
	if cleanA == cleanB {
		return true
	}
	infoA, errA := os.Stat(cleanA)
	infoB, errB := os.Stat(cleanB)
	if errA != nil || errB != nil {
		return false
	}
	return os.SameFile(infoA, infoB)
}

func deferRemoveLocalFile(ctx context.Context, localPath string) {
	removeFn := func() {
		if err := os.Remove(localPath); err != nil && !os.IsNotExist(err) {
			if logger := composables.UseLogger(ctx); logger != nil {
				logger.WithError(err).WithField("path", localPath).Warn("failed to remove adopted local staging file")
			}
		}
	}
	if err := composables.AfterCommit(ctx, removeFn); err != nil {
		// Transaction has no declared commit owner; leave staging file for sweeper rather than risking premature deletion.
		if logger := composables.UseLogger(ctx); logger != nil {
			logger.WithError(err).WithField("path", localPath).Warn("deferred local staging file cleanup skipped")
		}
	}
}

// pathWithin compares filesystem layouts, so S3 keys match the same roots as local paths.
func pathWithin(root, candidate string) bool {
	if upload.IsS3Path(candidate) {
		root = strings.TrimPrefix(filepath.ToSlash(filepath.Clean(root)), "/")
		candidate = upload.LayoutPath(candidate)
	}
	rel, err := filepath.Rel(filepath.Clean(filepath.FromSlash(root)), filepath.Clean(filepath.FromSlash(candidate)))
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (s *UploadService) create(ctx context.Context, data *upload.CreateDTO, deduplicateByHash, replaceSlug, keepExisting bool, requiredPath ...string) (upload.Upload, error) {
	const op serrors.Op = "UploadService.create"
	if err := validateSlug(data); err != nil {
		logRejection(ctx, err)
		return nil, err
	}
	data = s.located(ctx, data)
	legacySlugIn := legacySlugNamespace(data, requiredPath)
	entity, bytes, err := data.ToEntity()
	if err != nil {
		return nil, err
	}
	profile := data.Profile
	if len(requiredPath) == 0 {
		profile = publicProfile(profile)
	} else if profile == upload.ProfileDefault {
		profile = upload.ProfilePrivate
	}
	if err := s.policy.CheckStored(profile, entity, bytes); err != nil {
		logRejection(ctx, err)
		return nil, err
	}
	if err := data.ValidateType.Check(entity); err != nil {
		return nil, err
	}
	if len(requiredPath) > 0 && !pathWithin(requiredPath[0], entity.Path()) {
		return nil, serrors.Wrap(op, ErrPrivateUploadPathInvalid)
	}

	targets, err := s.reuseOrFreePath(ctx, entity, func() (reuseTargets, error) {
		return s.findReuseTargets(ctx, s.repo, profile, data, entity, legacyContentHash(bytes), bytes, legacySlugIn, deduplicateByHash, replaceSlug)
	})
	if err != nil {
		return nil, err
	}
	if up, existing := targets.up, targets.existing; up != nil {
		if len(requiredPath) > 0 && !pathWithin(requiredPath[0], up.Path()) {
			return nil, serrors.Wrap(op, fmt.Errorf("%w: %s", ErrUploadSlugConflict, entity.Slug()))
		}
		switch {
		case targets.same:
		case targets.lost:
			if err := s.storage.Save(ctx, up.Path(), bytes); err != nil {
				return nil, serrors.Wrap(op, err)
			}
		default:
			if !replaceSlug {
				return nil, serrors.Wrap(op, fmt.Errorf("%w: %s", ErrUploadSlugConflict, entity.Slug()))
			}
			if existing != nil {
				if up, err = s.moveSlugToExisting(ctx, up, existing, entity.Slug()); err != nil {
					return nil, err
				}
			} else {
				if entity, err = s.replacement(ctx, up, entity, data); err != nil {
					return nil, serrors.Wrap(op, err)
				}
				if err := s.storage.Save(ctx, entity.Path(), bytes); err != nil {
					return nil, err
				}
				if err := s.repo.Update(ctx, entity); err != nil {
					return nil, err
				}
				up = entity
			}
		}
		if !keepExisting && data.UploadsPath != "" && !pathWithin(data.UploadsPath, up.Path()) && !s.publicRoot(data).hides(up) {
			rooted := upload.NewWithID(up.ID(), up.TenantID(), up.Hash(), upload.LocatePath(data.StorageLocation, filepath.Join(data.UploadsPath, upload.StoredFileName(data.TenantID, up.Slug(), filepath.Ext(upload.LayoutPath(up.Path()))))), up.Name(), up.Slug(), up.Size().Bytes(), up.Mimetype(), up.Type(), up.CreatedAt(), up.UpdatedAt(), upload.WithUploadsPath(data.UploadsPath))
			rooted.SetGeoPoint(up.GeoPoint())
			if err := s.requireFreePath(ctx, rooted.Path(), up.ID()); err != nil {
				return nil, serrors.Wrap(op, err)
			}
			if err := s.storage.Save(ctx, rooted.Path(), bytes); err != nil {
				return nil, err
			}
			if err := s.repo.Update(ctx, rooted); err != nil {
				return nil, err
			}
			up = rooted
		}
		return up, nil
	}
	if err := s.storage.Save(ctx, entity.Path(), bytes); err != nil {
		return nil, err
	}
	createdEntity, err := s.repo.Create(ctx, entity)
	if err != nil {
		return nil, err
	}
	createdEvent, err := upload.NewCreatedEvent(ctx, *data, createdEntity)
	if err != nil {
		return nil, err
	}
	s.publisher.Publish(createdEvent)
	return createdEntity, nil
}

// located is a copy of data with the storage backend and the tenant new files
// are stored under. Without a tenant the repository refuses the upload before
// anything is stored.
func (s *UploadService) located(ctx context.Context, data *upload.CreateDTO) *upload.CreateDTO {
	located := *data
	if located.StorageLocation == "" {
		located.StorageLocation = s.storageLocation()
	}
	located.TenantID = uuid.Nil
	if tenantID, err := composables.UseTenantID(ctx); err == nil {
		located.TenantID = tenantID
	}
	return &located
}

// pathInUse reports whether another upload than the excepted ones, of any
// tenant, is stored at storedPath, and whether the repository can tell.
func (s *UploadService) pathInUse(ctx context.Context, storedPath string, except ...uint) (bool, bool, error) {
	usage, ok := s.repo.(upload.PathUsageRepository)
	if !ok {
		return false, false, nil
	}
	inUse, err := usage.PathInUse(ctx, pathSpellings(storedPath), except...)
	return inUse, true, err
}

// pathSpellings are the ways one local file may be recorded: the uploads root
// may have been configured relative to the working directory or absolute.
func pathSpellings(storedPath string) []string {
	if upload.IsS3Path(storedPath) {
		return []string{storedPath}
	}
	spellings := []string{storedPath, filepath.Clean(storedPath)}
	if absolute, err := filepath.Abs(storedPath); err == nil {
		spellings = append(spellings, absolute)
		if workDir, err := os.Getwd(); err == nil {
			if relative, err := filepath.Rel(workDir, absolute); err == nil {
				spellings = append(spellings, relative)
			}
		}
	}
	return spellings
}

// requireFreePath refuses a path another upload is stored at.
func (s *UploadService) requireFreePath(ctx context.Context, storedPath string, except ...uint) error {
	inUse, _, err := s.pathInUse(ctx, storedPath, except...)
	if err != nil {
		return err
	}
	if inUse {
		return ErrUploadPathInUse
	}
	return nil
}

// replacement is entity taking the place of up, which holds its slug. It keeps
// the path of up, and so its URL, when the file there is up's alone and has the
// same directory and extension.
func (s *UploadService) replacement(ctx context.Context, up, entity upload.Upload, data *upload.CreateDTO) (upload.Upload, error) {
	entity.SetID(up.ID())
	current, next := up.Path(), entity.Path()
	if current != next && path.Dir(filepath.ToSlash(current)) == path.Dir(filepath.ToSlash(next)) && path.Ext(current) == path.Ext(next) {
		inUse, known, err := s.pathInUse(ctx, current, up.ID())
		if err != nil {
			return nil, err
		}
		if known && !inUse {
			kept := upload.New(entity.Hash(), current, entity.Name(), entity.Slug(), entity.Size().Bytes(), entity.Mimetype(),
				upload.WithUploadsPath(filepath.Dir(current)), upload.WithDomain(data.Domain), upload.WithScheme(data.Scheme), upload.WithTenantID(data.TenantID))
			kept.SetGeoPoint(entity.GeoPoint())
			kept.SetID(up.ID())
			return kept, nil
		}
	}
	return entity, s.requireFreePath(ctx, next, up.ID())
}

// relocate moves a stored file from source to target and returns how to undo
// it. A file that another upload than the excepted ones is stored at too, or
// may be, is copied and stays where it is.
func (s *UploadService) relocate(ctx context.Context, source, target string, except ...uint) (func(context.Context) error, error) {
	if source == target {
		return func(context.Context) error { return nil }, nil
	}
	inUse, known, err := s.pathInUse(ctx, source, except...)
	if err != nil {
		return nil, err
	}
	if known && !inUse {
		undo := func(ctx context.Context) error { return s.storage.Rename(ctx, target, source) }
		return undo, s.storage.Rename(ctx, source, target)
	}
	undo := func(ctx context.Context) error {
		if deleter, ok := s.storage.(upload.DeletingStorage); ok {
			return deleter.Delete(ctx, target)
		}
		return nil
	}
	return undo, persistence.CopyUpload(ctx, s.storage, source, target)
}

// reuseTargets are the uploads create would reuse instead of storing a new
// one: up, the upload holding the slug or (with hash deduplication) the
// content, same, whether up has the same content, and existing, the upload of
// the same content that takes the slug over from an up of other content (with
// slug replacement). lost is set when up has the slug and the MD5 of the
// content, its file is gone and the slug is not replaced.
type reuseTargets struct {
	up, existing upload.Upload
	same, lost   bool
}

// contentHashes are the hashes the uploads of one content may be stored with.
type contentHashes struct {
	hash   string // upload.ContentHash
	legacy string // the MD5 earlier releases stored
}

// legacyContentHash is the MD5 earlier releases stored as the hash. It only
// finds a candidate whose stored bytes are then compared (hasContent).
func legacyContentHash(content []byte) string {
	sum := md5.Sum(content)
	return hex.EncodeToString(sum[:])
}

// foundUpload turns "not found" into no upload.
func foundUpload(u upload.Upload, err error) (upload.Upload, error) {
	if errors.Is(err, persistence.ErrUploadNotFound) {
		return nil, nil //nolint:nilnil // not found is no upload
	}
	return u, err
}

// findByContent finds the upload of the content, or nil. With a public root it
// prefers an upload the public routes serve. A private one is then found only
// by its SHA-256, because a tenant cannot have a second upload with that hash.
func (s *UploadService) findByContent(ctx context.Context, uploads uploadLookup, content contentHashes, public *publicRoot) (upload.Upload, error) {
	current, err := foundUpload(uploads.GetByHash(ctx, content.hash))
	if err != nil || (current != nil && public.serves(current)) {
		return current, err
	}
	legacy, err := foundUpload(uploads.GetByHash(ctx, content.legacy))
	if err != nil {
		return nil, err
	}
	if legacy == nil || (current != nil && !public.serves(legacy)) || public.hides(legacy) {
		return current, nil
	}
	same, err := s.hasContent(ctx, uploads, legacy, content)
	if err != nil {
		return nil, err
	}
	if !same {
		return current, nil
	}
	return legacy, nil
}

// publicRoot tells public uploads from private ones for a call that stores a
// public file. A nil one makes no difference between them.
type publicRoot struct {
	service, call string // the uploads roots of the service and of the call
}

func (s *UploadService) publicRoot(data *upload.CreateDTO) *publicRoot {
	service := cmp.Or(s.uploadsPath, data.UploadsPath, "static")
	return &publicRoot{service: service, call: cmp.Or(data.UploadsPath, service)}
}

// serves reports whether u is a public upload.
func (r *publicRoot) serves(u upload.Upload) bool {
	return r == nil || PublicUploadPath(r.service, u.Path()) || PublicUploadPath(r.call, u.Path())
}

// hides reports whether u is in the private namespace of an uploads root. An
// upload outside the roots is neither served nor hidden, and create stores it
// in the root.
func (r *publicRoot) hides(u upload.Upload) bool {
	return r != nil && !r.serves(u) && (pathWithin(r.service, u.Path()) || pathWithin(r.call, u.Path()))
}

// unreachable reports an error that reading a stored file again does not solve:
// it is gone, or it is in an object store or a bucket this deployment is not
// configured for.
func unreachable(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, upload.ErrS3NotConfigured) || errors.Is(err, upload.ErrInvalidS3Path)
}

// hasContent reports whether u has the content. A legacy hash proves nothing:
// the stored file is read and compared, and an unreachable one does not match.
func (s *UploadService) hasContent(ctx context.Context, uploads uploadLookup, u upload.Upload, content contentHashes) (bool, error) {
	if u.Hash() != content.legacy {
		return u.Hash() == content.hash, nil
	}
	storedPath := u.Path()
	if plan, ok := uploads.(*batchPlan); ok {
		storedPath = plan.storedPath(u)
	}
	stored, _, err := persistence.OpenUploadReader(ctx, s.storage, storedPath)
	if unreachable(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer func() { _ = stored.Close() }()
	hasher := sha256.New()
	if _, err := io.Copy(hasher, stored); err != nil {
		return false, err
	}
	return hex.EncodeToString(hasher.Sum(nil)) == content.hash, nil
}

// lostFile reports whether u has the MD5 of the content and its file, which no
// other upload has, is gone: the received bytes can be written there.
func (s *UploadService) lostFile(ctx context.Context, u upload.Upload, content contentHashes) (bool, error) {
	if u.Hash() != content.legacy {
		return false, nil
	}
	stored, _, err := persistence.OpenUploadReader(ctx, s.storage, u.Path())
	if err == nil {
		return false, stored.Close()
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return false, nil // hasContent has reported every error that may pass
	}
	inUse, known, err := s.pathInUse(ctx, u.Path(), u.ID())
	return known && !inUse, err
}

// legacySlugNamespace is the private namespace to look for the default slug of
// earlier releases in, or "" when the caller chose the slug or the upload is
// public and found by its content.
func legacySlugNamespace(data *upload.CreateDTO, requiredPath []string) string {
	if data.Slug != "" || len(requiredPath) == 0 {
		return ""
	}
	return requiredPath[0]
}

// findByLegacySlug finds the upload of the content that an earlier release
// stored in namespace under its default slug, also when its file is lost.
func (s *UploadService) findByLegacySlug(ctx context.Context, uploads uploadLookup, content contentHashes, namespace string) (reuseTargets, error) {
	u, err := foundUpload(uploads.GetBySlug(ctx, content.legacy))
	if err != nil || u == nil || !pathWithin(namespace, u.Path()) {
		return reuseTargets{}, err
	}
	same, err := s.hasContent(ctx, uploads, u, content)
	if err != nil {
		return reuseTargets{}, err
	}
	lost := false
	if !same {
		if lost, err = s.lostFile(ctx, u, content); err != nil || !lost {
			return reuseTargets{}, err
		}
	}
	return reuseTargets{up: u, same: same, lost: lost}, nil
}

// reuseOrFreePath finds the reuse targets of entity. Without one the path of
// entity has to be free. If it is not, another call may have stored the same
// upload in the meantime, so it looks once more.
func (s *UploadService) reuseOrFreePath(ctx context.Context, entity upload.Upload, find func() (reuseTargets, error)) (reuseTargets, error) {
	const op serrors.Op = "UploadService.reuseOrFreePath"
	targets, err := find()
	if err != nil || targets.up != nil {
		return targets, err
	}
	pathErr := s.requireFreePath(ctx, entity.Path())
	if pathErr == nil {
		return targets, nil
	}
	if errors.Is(pathErr, ErrUploadPathInUse) {
		if targets, err = find(); err != nil || targets.up != nil {
			return targets, err
		}
	}
	return reuseTargets{}, serrors.Wrap(op, pathErr)
}

// findReuseTargets finds the reuse targets of entity. Each one create would
// serve for entity must pass profile under its own stored path; the incoming
// name is checked separately. legacySlugIn is legacySlugNamespace.
func (s *UploadService) findReuseTargets(ctx context.Context, uploads uploadLookup, profile upload.Profile, data *upload.CreateDTO, entity upload.Upload, legacyHash string, content []byte, legacySlugIn string, deduplicateByHash, replaceSlug bool) (reuseTargets, error) {
	hashes := contentHashes{hash: entity.Hash(), legacy: legacyHash}
	var public *publicRoot
	if deduplicateByHash {
		public = s.publicRoot(data)
	}
	served := func(u upload.Upload) error { return s.checkServedTarget(ctx, profile, data, u, content) }
	var targets reuseTargets
	var err error
	if targets.up, err = foundUpload(uploads.GetBySlug(ctx, entity.Slug())); err != nil {
		return reuseTargets{}, err
	}
	if legacySlugIn != "" && (targets.up == nil || !pathWithin(legacySlugIn, targets.up.Path())) {
		// A public upload may hold the default slug.
		legacy, err := s.findByLegacySlug(ctx, uploads, hashes, legacySlugIn)
		if err != nil {
			return reuseTargets{}, err
		}
		if legacy.up != nil {
			return legacy, served(legacy.up)
		}
	}
	if targets.up != nil {
		if targets.same, err = s.hasContent(ctx, uploads, targets.up, hashes); err != nil {
			return reuseTargets{}, err
		}
		if targets.same && public.hides(targets.up) {
			other, err := s.findByContent(ctx, uploads, hashes, public)
			if err != nil {
				return reuseTargets{}, err
			}
			if other != nil {
				targets.up = other
			}
		}
	} else if deduplicateByHash {
		if targets.up, err = s.findByContent(ctx, uploads, hashes, public); err != nil {
			return reuseTargets{}, err
		}
		targets.same = targets.up != nil
	}
	switch {
	case targets.up == nil:
		return targets, nil
	case targets.same:
		return targets, served(targets.up)
	case !replaceSlug:
		if targets.lost, err = s.lostFile(ctx, targets.up, hashes); err != nil || !targets.lost {
			return targets, err
		}
		return targets, served(targets.up)
	}
	if targets.existing, err = s.findByContent(ctx, uploads, hashes, public); err != nil || targets.existing == nil {
		return targets, err
	}
	// The address of a public file must not lead to a private one.
	if public.hides(targets.existing) {
		return reuseTargets{}, fmt.Errorf("%w: %s", ErrUploadSlugConflict, entity.Slug())
	}
	return targets, served(targets.existing)
}

// checkServedTarget refuses reusing target for content when target's stored
// path fails profile or the DTO's type policy.
func (s *UploadService) checkServedTarget(ctx context.Context, profile upload.Profile, data *upload.CreateDTO, target upload.Upload, content []byte) error {
	if err := s.policy.CheckServed(profile, target, content); err != nil {
		logRejection(ctx, err)
		return err
	}
	return data.ValidateType.CheckServed(target)
}

// uploadLookup is what findReuseTargets resolves uploads through.
type uploadLookup interface {
	GetBySlug(ctx context.Context, slug string) (upload.Upload, error)
	GetByHash(ctx context.Context, hash string) (upload.Upload, error)
}

// batchPlan replays, without storing anything, what Create does to the
// uploads later files of a batch resolve against: it adds new uploads, gives
// a slug to an existing upload of the same content, or overwrites the holder
// of a slug. Lookups see the planned state first, then the repository without
// the uploads the batch has changed: a content lookup takes the first
// unchanged match in the order GetByHash takes the first match.
type batchPlan struct {
	repo     upload.Repository
	planned  []upload.Upload
	replaced map[uint]bool   // repository uploads the batch has changed
	paths    map[uint]string // where the changed uploads are stored until then
}

func newBatchPlan(repo upload.Repository) *batchPlan {
	return &batchPlan{repo: repo, replaced: map[uint]bool{}, paths: map[uint]string{}}
}

func (p *batchPlan) find(ctx context.Context, match func(upload.Upload) bool, fromRepo func(context.Context) (upload.Upload, error)) (upload.Upload, error) {
	for k := len(p.planned) - 1; k >= 0; k-- {
		if match(p.planned[k]) {
			return p.planned[k], nil
		}
	}
	u, err := fromRepo(ctx)
	if err == nil && u != nil && u.ID() != 0 && p.replaced[u.ID()] {
		return nil, persistence.ErrUploadNotFound
	}
	return u, err
}

func (p *batchPlan) GetBySlug(ctx context.Context, slug string) (upload.Upload, error) {
	return p.find(ctx, func(u upload.Upload) bool { return u.Slug() == slug },
		func(ctx context.Context) (upload.Upload, error) { return p.repo.GetBySlug(ctx, slug) })
}

func (p *batchPlan) GetByHash(ctx context.Context, hash string) (upload.Upload, error) {
	return p.find(ctx, func(u upload.Upload) bool { return u.Hash() == hash },
		func(ctx context.Context) (upload.Upload, error) {
			matches, err := p.repo.GetPaginated(ctx, &upload.FindParams{Hash: hash})
			if err != nil {
				return nil, err
			}
			for _, u := range matches {
				if u.ID() == 0 || !p.replaced[u.ID()] {
					return u, nil
				}
			}
			return nil, persistence.ErrUploadNotFound
		})
}

// replace puts next in the place of old.
func (p *batchPlan) replace(old, next upload.Upload) {
	if old.ID() != 0 {
		if !p.replaced[old.ID()] {
			p.paths[old.ID()] = old.Path()
		}
		p.replaced[old.ID()] = true
	}
	kept := p.planned[:0]
	for _, u := range p.planned {
		if u != old {
			kept = append(kept, u)
		}
	}
	p.planned = append(kept, next)
}

// storedPath is where the file of u is while the batch is only planned.
func (p *batchPlan) storedPath(u upload.Upload) string {
	if stored, ok := p.paths[u.ID()]; ok {
		return stored
	}
	return u.Path()
}

// withSlug is a copy of u under slug, stored where Upload.SetSlug would move it.
func withSlug(u upload.Upload, slug string) upload.Upload {
	ext := filepath.Ext(u.Name())
	fileName := upload.StoredFileName(u.TenantID(), slug, ext)
	moved := filepath.Join(filepath.Dir(u.Path()), fileName)
	if bucket, key, err := upload.ParseS3Path(u.Path()); err == nil {
		moved = upload.S3Path(bucket, path.Join(path.Dir(key), fileName))
	}
	return withSlugAt(u, slug, moved)
}

// withSlugAt is a copy of u under slug, stored at storedPath.
func withSlugAt(u upload.Upload, slug, storedPath string) upload.Upload {
	renamed := upload.NewWithID(u.ID(), u.TenantID(), u.Hash(), storedPath, u.Name(), slug, u.Size().Bytes(), u.Mimetype(), u.Type(), u.CreatedAt(), u.UpdatedAt(), upload.WithUploadsPath(filepath.Dir(u.Path())))
	renamed.SetGeoPoint(u.GeoPoint())
	return renamed
}

// checkCreate refuses a file Create would refuse for its policy, including an
// upload it would reuse, as the uploads stand once the earlier files of the
// batch are created (plan), then records what Create would do. It rewinds
// data.File.
func (s *UploadService) checkCreate(ctx context.Context, data *upload.CreateDTO, plan *batchPlan) error {
	if err := s.Check(ctx, data); err != nil {
		return err
	}
	prepared := *data
	if prepared.UploadsPath == "" {
		prepared.UploadsPath = s.uploadsPath
	}
	prepared = *s.located(ctx, &prepared)
	entity, content, err := prepared.ToEntity()
	if err != nil {
		return err
	}
	if _, err := data.File.Seek(0, io.SeekStart); err != nil {
		return err
	}
	targets, err := s.findReuseTargets(ctx, plan, publicProfile(data.Profile), data, entity, legacyContentHash(content), content, "", true, true)
	if err != nil {
		return err
	}
	switch up, existing := targets.up, targets.existing; {
	case up == nil:
		plan.planned = append(plan.planned, entity)
	case targets.same:
	case existing != nil:
		plan.replace(up, withSlug(up, up.Hash()))
		plan.replace(existing, withSlug(existing, entity.Slug()))
	default:
		entity.SetID(up.ID())
		plan.replace(up, entity)
	}
	return nil
}

// moveSlugToExisting gives slug to existing, which it returns as it is then
// stored, and parks holder under its own hash. Objects move before the rows and
// every step is undone on failure, so a failed step never leaves a row pointing
// at an object that has moved.
func (s *UploadService) moveSlugToExisting(ctx context.Context, holder, existing upload.Upload, slug string) (upload.Upload, error) {
	const op serrors.Op = "UploadService.moveSlugToExisting"
	parked, renamed := withSlug(holder, holder.Hash()), withSlug(existing, slug)
	// Objects move before the rows, so the unique slug constraint would fire too
	// late: refuse any move that lands on an object another row still owns.
	if parked.Path() == existing.Path() || parked.Path() == renamed.Path() {
		return nil, serrors.Wrap(op, fmt.Errorf("%w: %s", ErrUploadSlugConflict, slug))
	}
	occupant, err := s.repo.GetBySlug(ctx, holder.Hash())
	if err != nil && !errors.Is(err, persistence.ErrUploadNotFound) {
		return nil, serrors.Wrap(op, err)
	}
	if occupant != nil && occupant.ID() != holder.ID() {
		return nil, serrors.Wrap(op, fmt.Errorf("%w: %s", ErrUploadSlugConflict, slug))
	}

	for _, target := range []string{parked.Path(), renamed.Path()} {
		if err := s.requireFreePath(ctx, target, holder.ID(), existing.ID()); err != nil {
			return nil, serrors.Wrap(op, err)
		}
	}

	undoCtx := context.WithoutCancel(ctx)
	undoHolder, err := s.relocate(ctx, holder.Path(), parked.Path(), holder.ID(), existing.ID())
	nothing := func(context.Context) error { return nil }
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// The file of holder is gone: there is nothing to move, only its row.
		undoHolder = nothing
	case unreachable(err):
		// The file of holder stays where it is, and its row keeps the path.
		parked, undoHolder = withSlugAt(holder, holder.Hash(), holder.Path()), nothing
	case err != nil:
		return nil, serrors.Wrap(op, err)
	case renamed.Path() == holder.Path():
		// existing is written over the file of holder: put that one back, even
		// if it was copied.
		undoHolder = func(ctx context.Context) error { return s.storage.Rename(ctx, parked.Path(), holder.Path()) }
	}
	undoExisting, err := s.relocate(ctx, existing.Path(), renamed.Path(), holder.ID(), existing.ID())
	if err != nil {
		return nil, serrors.Wrap(op, errors.Join(err, undoHolder(undoCtx)))
	}
	undoMoves := func() error {
		return errors.Join(undoExisting(undoCtx), undoHolder(undoCtx))
	}
	if err := s.repo.Update(ctx, parked); err != nil {
		return nil, serrors.Wrap(op, errors.Join(err, undoMoves()))
	}
	if err := s.repo.Update(ctx, renamed); err != nil {
		return nil, serrors.Wrap(op, errors.Join(err, s.repo.Update(undoCtx, holder), undoMoves()))
	}
	return renamed, nil
}

// CreateMany checks every file, and every upload it would reuse (an existing
// one or one an earlier file of the batch stores), before it stores the first
// one, so a policy refusal leaves no stored sibling behind. Each file is read twice: once for the checks and once to store it.
func (s *UploadService) CreateMany(ctx context.Context, data []*upload.CreateDTO) ([]upload.Upload, error) {
	plan := newBatchPlan(s.repo)
	for _, d := range data {
		if err := s.checkCreate(ctx, d, plan); err != nil {
			return nil, err
		}
	}
	entities := make([]upload.Upload, 0, len(data))
	for _, d := range data {
		entity, err := s.Create(ctx, d)
		if err != nil {
			return nil, err
		}
		entities = append(entities, entity)
	}
	return entities, nil
}

func (s *UploadService) Delete(ctx context.Context, id uint) (upload.Upload, error) {
	entity, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.repo.Delete(ctx, id); err != nil {
		return nil, err
	}
	deletedEvent, err := upload.NewDeletedEvent(ctx, entity)
	if err != nil {
		return nil, err
	}
	s.publisher.Publish(deletedEvent)
	return entity, nil
}
