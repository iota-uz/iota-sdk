package services

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"path"
	"path/filepath"
	"strings"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

// UploadAccessPolicy is registered by a module that owns uploads (references
// them from its entities) and decides whether a user may read one of them.
type UploadAccessPolicy interface {
	CanRead(ctx context.Context, u user.User, up upload.Upload) (upload.AccessDecision, error)
}

// RegisterAccessPolicy adds a policy consulted on every private download.
func (s *UploadService) RegisterAccessPolicy(p UploadAccessPolicy) {
	if p == nil {
		return
	}
	s.accessMu.Lock()
	defer s.accessMu.Unlock()
	s.accessPolicies = append(s.accessPolicies, p)
}

// CanRead decides whether u may read up. A public upload is readable by
// anyone. Otherwise any Deny refuses, any Allow grants, and when every policy
// abstains only the uploader and holders of Upload.ReadAll may read it.
func (s *UploadService) CanRead(ctx context.Context, u user.User, up upload.Upload) (bool, error) {
	const op serrors.Op = "UploadService.CanRead"
	if up == nil {
		return false, nil
	}
	if up.Visibility() == upload.VisibilityPublic {
		return true, nil
	}
	if u == nil {
		return false, nil
	}
	s.accessMu.RLock()
	policies := append([]UploadAccessPolicy(nil), s.accessPolicies...)
	s.accessMu.RUnlock()
	allowed := false
	for _, p := range policies {
		decision, err := p.CanRead(ctx, u, up)
		if err != nil {
			return false, serrors.Wrap(op, err)
		}
		switch decision {
		case upload.AccessDeny:
			return false, nil
		case upload.AccessAllow:
			allowed = true
		case upload.AccessAbstain:
		}
	}
	if allowed {
		return true, nil
	}
	if uploader, ok := up.UploadedBy(); ok && uploader == u.ID() {
		return true, nil
	}
	return u.Can(permissions.UploadReadAll), nil
}

// GetByLayoutPath finds an upload by its filesystem-layout path
// ("static/<file>"), before and after it is relocated to S3: the current
// tenant's upload, or without a tenant in ctx (an anonymous legacy URL) the
// oldest upload stored at that path.
func (s *UploadService) GetByLayoutPath(ctx context.Context, layoutPath string) (upload.Upload, error) {
	const op serrors.Op = "UploadService.GetByLayoutPath"
	entity, err := s.repo.GetByLayoutPath(ctx, cleanLayoutPath(layoutPath))
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return entity, nil
}

// SetVisibility moves the upload's object between the private and the public
// bucket and updates its path; id and hash are kept. A filesystem upload is
// copied, and its file is left on disk; an S3 source is deleted once the row
// is updated (after commit inside a transaction).
func (s *UploadService) SetVisibility(ctx context.Context, id uint, v upload.Visibility) (upload.Upload, error) {
	const op serrors.Op = "UploadService.SetVisibility"
	if !v.Valid() {
		return nil, serrors.Wrap(op, upload.ErrInvalidVisibility)
	}
	entity, err := s.tenantUpload(ctx, id)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	if entity.Visibility() == v && (v == upload.VisibilityPrivate || upload.IsS3Path(entity.Path())) {
		return entity, nil
	}
	location := s.visibilityLocation(v)
	if location == "" {
		if v == upload.VisibilityPublic {
			return nil, serrors.Wrap(op, upload.ErrPublicationNotConfigured)
		}
		return nil, serrors.Wrap(op, upload.ErrS3NotConfigured)
	}
	moved, err := s.copyTo(ctx, entity, location, v)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	if source := entity.Path(); upload.IsS3Path(source) && source != moved.Path() {
		// A public object must not outlive its publication even when the
		// transaction has no commit owner; a private leftover is only garbage.
		s.deleteAfterCommit(ctx, source, entity.Visibility() == upload.VisibilityPublic)
	}
	return moved, nil
}

// Relocate copies a filesystem upload into the private S3 bucket under the
// same layout key, checks the stored object's md5 against the hash and only
// then updates the path. It is idempotent and never deletes the source file.
func (s *UploadService) Relocate(ctx context.Context, id uint) (upload.Upload, error) {
	const op serrors.Op = "UploadService.Relocate"
	entity, err := s.tenantUpload(ctx, id)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	if upload.IsS3Path(entity.Path()) {
		return entity, nil
	}
	location := s.visibilityLocation(entity.Visibility())
	if location == "" {
		return nil, serrors.Wrap(op, upload.ErrS3NotConfigured)
	}
	moved, err := s.copyTo(ctx, entity, location, entity.Visibility())
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return moved, nil
}

// S3Configured reports whether the private S3 bucket is configured, whatever
// backend new uploads are written to.
func (s *UploadService) S3Configured() bool {
	return s.visibilityLocation(upload.VisibilityPrivate) != ""
}

func (s *UploadService) tenantUpload(ctx context.Context, id uint) (upload.Upload, error) {
	entity, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, err
	}
	if entity.TenantID() != tenantID {
		return nil, persistence.ErrUploadNotFound
	}
	return entity, nil
}

func (s *UploadService) visibilityLocation(v upload.Visibility) string {
	if locating, ok := s.storage.(upload.VisibilityLocatingStorage); ok {
		return locating.VisibilityLocation(v)
	}
	return ""
}

// copyTo streams entity's object to the same layout key under location,
// verifies the stored copy and points the row at it with visibility v.
func (s *UploadService) copyTo(ctx context.Context, entity upload.Upload, location string, v upload.Visibility) (upload.Upload, error) {
	target := upload.LocatePath(location, cleanLayoutPath(upload.LayoutPath(entity.Path())))
	if target != entity.Path() {
		if err := s.copyVerified(ctx, entity, target); err != nil {
			return nil, err
		}
	}
	moved := upload.NewWithID(
		entity.ID(), entity.TenantID(), entity.Hash(), target, entity.Name(), entity.Slug(),
		entity.Size().Bytes(), entity.Mimetype(), entity.Type(), entity.CreatedAt(), entity.UpdatedAt(),
		upload.WithVisibility(v),
	)
	moved.SetGeoPoint(entity.GeoPoint())
	if uploader, ok := entity.UploadedBy(); ok {
		moved.SetUploadedBy(uploader)
	}
	if err := s.repo.Update(ctx, moved); err != nil {
		if target != entity.Path() {
			s.deleteStored(context.WithoutCancel(ctx), target)
		}
		return nil, err
	}
	return moved, nil
}

func (s *UploadService) copyVerified(ctx context.Context, entity upload.Upload, target string) error {
	if err := s.copyObject(ctx, entity, target); err != nil {
		return err
	}
	stored, err := s.storedMD5(ctx, target)
	if err != nil {
		return err
	}
	if !strings.EqualFold(stored, entity.Hash()) {
		s.deleteStored(context.WithoutCancel(ctx), target)
		return upload.ErrHashMismatch
	}
	return nil
}

// copyObject copies inside S3 server-side and streams any other source.
func (s *UploadService) copyObject(ctx context.Context, entity upload.Upload, target string) error {
	if copier, ok := s.storage.(upload.CopyingStorage); ok && upload.IsS3Path(entity.Path()) && upload.IsS3Path(target) {
		err := copier.Copy(ctx, entity.Path(), target)
		if errors.Is(err, fs.ErrNotExist) {
			return errors.Join(upload.ErrSourceMissing, err)
		}
		return err
	}
	body, info, err := s.OpenReader(ctx, entity.Path())
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return errors.Join(upload.ErrSourceMissing, err)
		}
		return err
	}
	size := info.Size
	if size <= 0 {
		size = -1
	}
	contentType := info.ContentType
	if entity.Mimetype() != nil {
		contentType = entity.Mimetype().String()
	}
	err = persistence.SaveUploadReader(ctx, s.storage, target, body, size, contentType)
	_ = body.Close()
	return err
}

func (s *UploadService) storedMD5(ctx context.Context, storedPath string) (string, error) {
	body, _, err := s.OpenReader(ctx, storedPath)
	if err != nil {
		return "", err
	}
	defer func() { _ = body.Close() }()
	hasher := md5.New()
	if _, err := io.Copy(hasher, body); err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

// deleteAfterCommit deletes the object once the transaction commits, or now
// outside a transaction. Without a commit owner it deletes now when force is
// set and otherwise leaves the object.
func (s *UploadService) deleteAfterCommit(ctx context.Context, storedPath string, force bool) {
	remove := func() { s.deleteStored(context.WithoutCancel(ctx), storedPath) }
	if err := composables.AfterCommit(ctx, remove); err != nil {
		if force {
			remove()
			return
		}
		composables.UseLogger(ctx).WithError(err).WithField("path", storedPath).Warn("upload object cleanup skipped")
	}
}

func (s *UploadService) deleteStored(ctx context.Context, storedPath string) {
	deleter, ok := s.storage.(upload.DeletingStorage)
	if !ok {
		return
	}
	if err := deleter.Delete(ctx, storedPath); err != nil {
		composables.UseLogger(ctx).WithError(err).WithField("path", storedPath).Warn("upload object cleanup failed")
	}
}

func cleanLayoutPath(p string) string {
	return strings.TrimPrefix(path.Clean("/"+filepath.ToSlash(p)), "/")
}
