package upload

import (
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"io"
	"path/filepath"

	"context"

	"github.com/gabriel-vasile/mimetype"
	"github.com/google/uuid"
	"github.com/iota-uz/go-i18n/v2/i18n"

	"github.com/go-playground/validator/v10"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/geopoint"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/intl"
)

// slugTag validates CreateDTO.Slug with ValidateSlug, so struct validation
// and the upload service accept the same slugs.
const slugTag = "upload_slug"

func init() {
	if err := constants.Validate.RegisterValidation(slugTag, func(fl validator.FieldLevel) bool {
		return ValidateSlug(fl.Field().String()) == nil
	}); err != nil {
		panic(err)
	}
}

type TypePolicy func(name string, detected *mimetype.MIME) error

func (policy TypePolicy) Check(file Upload) error {
	if policy == nil {
		return nil
	}
	if err := policy(file.Name(), file.Mimetype()); err != nil {
		return err
	}
	return policy(file.Path(), file.Mimetype())
}

// CheckServed applies the policy to the stored path only (see
// Policy.CheckServed).
func (policy TypePolicy) CheckServed(file Upload) error {
	if policy == nil {
		return nil
	}
	return policy(file.Path(), file.Mimetype())
}

type GeoPoint struct {
	Lat float64
	Lng float64
}

// CreateDTO carries data for upload creation.
// UploadsPath, Domain, and Scheme are populated by the service layer from
// uploadsconfig.Config and httpconfig.Config respectively. A zero UploadsPath
// defaults to "static"; a zero Domain leaves URL host-relative.
type CreateDTO struct {
	// Profile is what the upload service accepts for this file; zero means
	// ProfilePublic for the public root and ProfilePrivate for CreatePrivate.
	// The public root never accepts a profile that is not PublicSafe.
	Profile      Profile       `json:"-" form:"-" validate:"-"`
	ValidateType TypePolicy    `json:"-" form:"-" validate:"-"`
	File         io.ReadSeeker `validate:"required"`
	Name         string        `validate:"required"`
	Size         int           `validate:"required"`
	Slug         string        `validate:"omitempty,upload_slug"`
	GeoPoint     *GeoPoint
	UploadsPath  string // populated by service from uploadsconfig.Config.Path
	Domain       string // populated by service from httpconfig.Config.Domain
	Scheme       string // populated by service from httpconfig.Config.Scheme()
	// StorageLocation is set by the service from the primary storage backend
	// ("" for the filesystem, "s3://<bucket>" for S3).
	StorageLocation string
	// TenantID is set by the service from the context and names the stored
	// file (StoredFileName).
	TenantID uuid.UUID `json:"-" form:"-" validate:"-"`
}

func (d *CreateDTO) Ok(ctx context.Context) (map[string]string, bool) {
	l, ok := intl.UseLocalizer(ctx)
	if !ok {
		panic(intl.ErrNoLocalizer)
	}
	errorMessages := map[string]string{}
	errs := constants.Validate.Struct(d)
	if errs == nil {
		return errorMessages, true
	}
	for _, err := range errs.(validator.ValidationErrors) {
		if err.Tag() == slugTag {
			errorMessages[err.Field()] = l.MustLocalize(&i18n.LocalizeConfig{MessageID: "UploadPolicy.InvalidSlug"})
			continue
		}
		errorMessages[err.Field()] = l.MustLocalize(&i18n.LocalizeConfig{
			MessageID: fmt.Sprintf("ValidationErrors.%s", err.Tag()),
			TemplateData: map[string]string{
				"Field": err.Field(),
			},
		})
	}

	return errorMessages, len(errorMessages) == 0
}

func (d *CreateDTO) ToEntity() (Upload, []byte, error) {
	uploadsPath := d.UploadsPath
	if uploadsPath == "" {
		uploadsPath = "static"
	}
	domain := d.Domain
	scheme := d.Scheme

	raw, err := io.ReadAll(d.File)
	if err != nil {
		return nil, nil, err
	}
	mdsum := md5.Sum(raw)
	hash := hex.EncodeToString(mdsum[:])
	ext := filepath.Ext(d.Name)
	if d.Slug == "" {
		d.Slug = hash
	}
	u := New(
		hash,
		LocatePath(d.StorageLocation, filepath.Join(uploadsPath, StoredFileName(d.TenantID, d.Slug, ext))),
		d.Name,
		d.Slug,
		d.Size,
		mimetype.Detect(raw),
		WithUploadsPath(uploadsPath),
		WithDomain(domain),
		WithScheme(scheme),
		WithTenantID(d.TenantID),
	)
	if d.GeoPoint != nil {
		u.SetGeoPoint(geopoint.New(d.GeoPoint.Lat, d.GeoPoint.Lng))
	}
	return u, raw, nil
}
