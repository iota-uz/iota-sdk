// Package controllers provides this package.
package controllers

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/a-h/templ"
	"github.com/gorilla/mux"

	"github.com/iota-uz/iota-sdk/components"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/mappers"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/uploadsconfig"
	"github.com/iota-uz/iota-sdk/pkg/mapping"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	"github.com/iota-uz/iota-sdk/pkg/multifs"
	"github.com/iota-uz/iota-sdk/pkg/serrors/serrorhttp"
	"github.com/iota-uz/iota-sdk/pkg/types"
)

type UploadController struct {
	uploadService *services.UploadService
	authorizer    types.UploadsAuthorizer
	cfg           *uploadsconfig.Config
	basePath      string
}

type UploadControllerOption func(*UploadController)

// WithUploadsAuthorizer also asks CanUploadFile of auth before the upload form
// stores a file. The avatar route asks only for a signed-in user.
func WithUploadsAuthorizer(auth types.UploadsAuthorizer) UploadControllerOption {
	return func(c *UploadController) {
		c.authorizer = auth
	}
}

func NewUploadController(uploadService *services.UploadService, cfg *uploadsconfig.Config, opts ...UploadControllerOption) application.Controller {
	c := &UploadController{
		uploadService: uploadService,
		cfg:           cfg,
		basePath:      "/uploads",
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

func (c *UploadController) Descriptor() application.ControllerDescriptor {
	return application.Descriptor("core.upload", 0, application.Route("", "/upload"))
}

func (c *UploadController) Register(r *mux.Router) {
	router := r.PathPrefix(c.basePath).Subrouter()
	router.Use(middleware.Authorize(), middleware.ProvideUser())
	router.HandleFunc("", c.Create).Methods(http.MethodPost)
	router.HandleFunc("/avatar", c.createAvatar).Methods(http.MethodPost)

	download := r.PathPrefix(c.basePath).Subrouter()
	download.Use(middleware.Authorize(), middleware.ProvideUser())
	download.HandleFunc("/{id:[0-9]+}", c.Download).Methods(http.MethodGet)

	workDir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	fullPath := c.cfg.Path
	if !filepath.IsAbs(fullPath) {
		fullPath = filepath.Join(workDir, fullPath)
	}
	prefix := path.Join("/", c.cfg.Path) + "/"
	neuteredFS := multifs.NewNeuteredFileSystem(newPublicUploadsFS(fullPath))
	publicFiles := publicUploadHeaders(http.StripPrefix(prefix, http.FileServer(neuteredFS)))
	r.PathPrefix(prefix).Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if namesPrivateDirectory(strings.TrimPrefix(r.URL.Path, prefix)) {
			http.NotFound(w, r)
			return
		}
		publicFiles.ServeHTTP(w, r)
	}))
}

func (c *UploadController) Create(w http.ResponseWriter, r *http.Request) {
	c.create(w, r, false)
}

func (c *UploadController) createAvatar(w http.ResponseWriter, r *http.Request) {
	c.create(w, r, true)
}

func (c *UploadController) create(w http.ResponseWriter, r *http.Request, avatar bool) {
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()
	if _, err := composables.UseUser(r.Context()); err != nil {
		writeUploadDenialText(w, r, http.StatusUnauthorized, "UploadPolicy.SignInRequired")
		return
	}
	if !avatar && c.authorizer != nil {
		if err := c.authorizer.CanUploadFile(uploadsAuthorizerContext(r.Context())); err != nil {
			composables.UseLogger(r.Context()).WithError(err).Warn("upload not permitted")
			writeUploadDenialText(w, r, http.StatusForbidden, "UploadPolicy.NotPermitted")
			return
		}
	}
	if err := r.ParseMultipartForm(c.cfg.MaxMemory); err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
		return
	}
	files, ok := r.MultipartForm.File["file"]
	if !ok {
		http.Error(w, "No file(s) found", http.StatusBadRequest)
		return
	}

	id := r.FormValue("_id")
	name := r.FormValue("_name")
	formName := r.FormValue("_formName")
	multiple := r.FormValue("_multiple") == "true"

	profile := requestedUploadProfile(r.FormValue("_profile"), name, avatar)

	dtos := make([]*upload.CreateDTO, 0, len(files))
	for _, header := range files {
		file, err := header.Open()
		if err != nil {
			serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
			return
		}
		defer func(file multipart.File) {
			if err := file.Close(); err != nil {
				log.Println(err)
			}
		}(file)

		dto := &upload.CreateDTO{
			Profile: profile,
			File:    file,
			Name:    header.Filename,
			Size:    int(header.Size),
		}

		// TODO: proper error handling
		if _, ok := dto.Ok(r.Context()); !ok {
			_, _, err := dto.ToEntity()
			if err != nil {
				serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
				return
			}
			props := &components.UploadInputProps{
				ID:       id,
				Uploads:  nil,
				Error:    "",
				Name:     name,
				Form:     formName,
				Multiple: multiple,
			}
			templ.Handler(components.UploadTarget(props), templ.WithStreaming()).ServeHTTP(w, r)
			return
		}
		if err := c.uploadService.Check(r.Context(), dto); err != nil {
			if writeUploadRefusalText(w, r, err) {
				return
			}
			serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
			return
		}
		dtos = append(dtos, dto)
	}

	var uploadEntities []upload.Upload
	err := composables.InTx(r.Context(), func(txCtx context.Context) error {
		var err error
		uploadEntities, err = c.uploadService.CreateMany(txCtx, dtos)
		return err
	})
	if writeUploadRefusalText(w, r, err) {
		return
	}
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	props := &components.UploadInputProps{
		ID:       id,
		Uploads:  mapping.MapViewModels(uploadEntities, mappers.UploadToViewModel),
		Name:     name,
		Form:     formName,
		Multiple: multiple,
	}

	templ.Handler(components.UploadTarget(props), templ.WithStreaming()).ServeHTTP(w, r)
}

// uploadFieldProfiles are the SDK's own upload fields, for forms that post
// without _profile.
var uploadFieldProfiles = map[string]upload.Profile{
	"AvatarID":      upload.ProfileRasterImage,
	"LogoID":        upload.ProfileImageOrSVG,
	"LogoCompactID": upload.ProfileImageOrSVG,
}

// requestedUploadProfile reads the profile an upload form asks for. It is a
// client hint: only a profile whose own checks suffice for the public root
// can be selected, and the field the upload is later assigned to verifies the
// stored file again.
func requestedUploadProfile(hint, fieldName string, avatarRoute bool) upload.Profile {
	if avatarRoute {
		return upload.ProfileRasterImage
	}
	if profile, ok := upload.ParseProfile(hint); ok && profile.PublicSafe() {
		return profile
	}
	if profile, ok := uploadFieldProfiles[fieldName]; ok {
		return profile
	}
	return upload.ProfilePublic
}

// Download streams one upload of the current tenant to a signed-in user. It
// serves exactly the uploads the public file handler would expose (inside the
// uploads root, outside its private namespace) from either storage backend,
// so S3-backed uploads stay off the anonymous file handler.
func (c *UploadController) Download(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if _, err := composables.UseUser(ctx); err != nil {
		http.Error(w, http.StatusText(http.StatusUnauthorized), http.StatusUnauthorized)
		return
	}
	id, err := strconv.ParseUint(mux.Vars(r)["id"], 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	entity, err := c.uploadService.GetByID(ctx, uint(id))
	if err != nil {
		if errors.Is(err, persistence.ErrUploadNotFound) {
			http.NotFound(w, r)
			return
		}
		serrorhttp.WriteTextContext(ctx, w, err, http.StatusInternalServerError, nil)
		return
	}
	// The repository is an interface: a foreign tenant's upload looks exactly
	// like a missing one whatever implements it.
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil || entity.TenantID() != tenantID {
		http.NotFound(w, r)
		return
	}
	if !c.isPublicUploadPath(entity.Path()) {
		http.NotFound(w, r)
		return
	}
	body, info, err := c.uploadService.OpenReader(ctx, entity.Path())
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			http.NotFound(w, r)
			return
		}
		serrorhttp.WriteTextContext(ctx, w, err, http.StatusInternalServerError, nil)
		return
	}
	defer func() { _ = body.Close() }()

	// The MIME type detected from the content at upload time beats the
	// filesystem's extension-based guess.
	contentType := ""
	if entity.Mimetype() != nil {
		contentType = entity.Mimetype().String()
	}
	if contentType == "" {
		contentType = info.ContentType
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	header := w.Header()
	header.Set("Content-Type", contentType)
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Content-Security-Policy", "sandbox")
	header.Set("Cache-Control", "private, no-store")
	if disposition := mime.FormatMediaType("inline", map[string]string{"filename": entity.Name()}); disposition != "" {
		header.Set("Content-Disposition", disposition)
	}
	if info.Size > 0 {
		header.Set("Content-Length", strconv.FormatInt(info.Size, 10))
	}
	if _, err := io.Copy(w, body); err != nil {
		composables.UseLogger(ctx).WithError(err).Warn("upload download interrupted")
	}
}

func (c *UploadController) isPublicUploadPath(storedPath string) bool {
	return services.PublicUploadPath(c.cfg.Path, storedPath)
}
