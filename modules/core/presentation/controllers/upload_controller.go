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
)

type UploadController struct {
	uploadService *services.UploadService
	cfg           *uploadsconfig.Config
	basePath      string
}

func NewUploadController(uploadService *services.UploadService, cfg *uploadsconfig.Config) application.Controller {
	return &UploadController{
		uploadService: uploadService,
		cfg:           cfg,
		basePath:      "/uploads",
	}
}

func (c *UploadController) Descriptor() application.ControllerDescriptor {
	return application.Descriptor("core.upload", 0, application.Route("", "/upload"))
}

func (c *UploadController) Register(r *mux.Router) {
	router := r.PathPrefix(c.basePath).Subrouter()
	router.Use(middleware.Authorize())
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
		name := strings.TrimPrefix(r.URL.Path, prefix)
		if namesPrivateDirectory(name) {
			http.NotFound(w, r)
			return
		}
		if c.redirectRelocated(w, r, name) {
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

// Download streams one upload of the current tenant to a signed-in user who
// may read it (UploadService.CanRead). It serves only uploads inside the
// uploads root and outside its private namespace, from either storage
// backend, so S3-backed uploads stay off the anonymous file handler.
func (c *UploadController) Download(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	currentUser, err := composables.UseUser(ctx)
	if err != nil {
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
	// GetByID looks the row up by id alone; a foreign tenant's upload must
	// look exactly like a missing one.
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil || entity.TenantID() != tenantID {
		http.NotFound(w, r)
		return
	}
	if !c.isPublicUploadPath(entity.Path()) {
		http.NotFound(w, r)
		return
	}
	// Refused access looks exactly like a missing upload.
	allowed, err := c.uploadService.CanRead(ctx, currentUser, entity)
	if err != nil {
		serrorhttp.WriteTextContext(ctx, w, err, http.StatusInternalServerError, nil)
		return
	}
	if !allowed {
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

// redirectRelocated answers a legacy "/<uploads root>/<file>" URL of an upload
// that now lives in S3: a public upload moves permanently to its public URL,
// a private one to the signed-in download route, where access is checked.
// Uploads still on the filesystem are served from disk as before.
func (c *UploadController) redirectRelocated(w http.ResponseWriter, r *http.Request, name string) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	if c.uploadService == nil || !c.uploadService.S3Configured() {
		return false
	}
	root := strings.Trim(filepath.ToSlash(filepath.Clean(c.cfg.Path)), "/")
	entity, err := c.uploadService.GetByLayoutPath(r.Context(), root+"/"+name)
	if err != nil {
		if !errors.Is(err, persistence.ErrUploadNotFound) {
			composables.UseLogger(r.Context()).WithError(err).Warn("legacy upload lookup failed")
		}
		return false
	}
	if !upload.IsS3Path(entity.Path()) {
		return false
	}
	if entity.Visibility() == upload.VisibilityPublic {
		if public, ok := upload.PublicURL(entity.Path()); ok {
			http.Redirect(w, r, public.String(), http.StatusMovedPermanently)
			return true
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, upload.DownloadPath(entity.ID()), http.StatusFound)
	return true
}

func (c *UploadController) isPublicUploadPath(storedPath string) bool {
	return services.PublicUploadPath(c.cfg.Path, storedPath)
}
