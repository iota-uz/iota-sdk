// Package controllers provides this package.
package controllers

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	"github.com/iota-uz/iota-sdk/modules/core/interfaces/graph/authorizers"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/uploadsconfig"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	"github.com/iota-uz/iota-sdk/pkg/serrors/serrorhttp"
	"github.com/iota-uz/iota-sdk/pkg/types"
)

type UploadAPIController struct {
	uploadService   *services.UploadService
	authorizer      types.UploadsAuthorizer
	cfg             *uploadsconfig.Config
	defaultTenantID uuid.UUID
}

type UploadAPIControllerOption func(*UploadAPIController)

// WithAPIUploadsAuthorizer sets a custom uploads authorizer for the API controller
func WithAPIUploadsAuthorizer(auth types.UploadsAuthorizer) UploadAPIControllerOption {
	return func(c *UploadAPIController) {
		c.authorizer = auth
	}
}

// WithDefaultTenantID sets a fallback tenant ID for unauthenticated requests.
// This is required in single-tenant deployments where public uploads need a tenant context.
func WithDefaultTenantID(id uuid.UUID) UploadAPIControllerOption {
	return func(c *UploadAPIController) {
		c.defaultTenantID = id
	}
}

func NewUploadAPIController(uploadService *services.UploadService, cfg *uploadsconfig.Config, opts ...UploadAPIControllerOption) application.Controller {
	c := &UploadAPIController{
		uploadService: uploadService,
		authorizer:    authorizers.NewDefaultUploadsAuthorizer(),
		cfg:           cfg,
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

func (c *UploadAPIController) Descriptor() application.ControllerDescriptor {
	return application.Descriptor("core.upload_api", 0, application.Route("", "/api/uploads"))
}

func (c *UploadAPIController) Register(r *mux.Router) {
	router := r.PathPrefix("/api/uploads").Subrouter()
	router.Use(middleware.Authorize())
	router.Use(middleware.ProvideUser())
	if c.defaultTenantID != uuid.Nil {
		router.Use(c.ensureTenantID())
	}
	router.HandleFunc("", c.Create).Methods(http.MethodPost)
}

// ensureTenantID injects the default tenant ID when no tenant is set by auth middleware.
func (c *UploadAPIController) ensureTenantID() mux.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, err := composables.UseTenantID(r.Context()); err != nil {
				r = r.WithContext(composables.WithTenantID(r.Context(), c.defaultTenantID))
			}
			next.ServeHTTP(w, r)
		})
	}
}

type UploadAPIResponse struct {
	ID       uint              `json:"id"`
	URL      string            `json:"url"`
	Hash     string            `json:"hash"`
	Path     string            `json:"path"`
	Name     string            `json:"name"`
	Slug     string            `json:"slug"`
	Mimetype string            `json:"mimetype"`
	Type     string            `json:"type"`
	Size     int               `json:"size"`
	GeoPoint *GeoPointResponse `json:"geoPoint,omitempty"`
}

type GeoPointResponse struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

func (c *UploadAPIController) Create(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()
	if err := r.ParseMultipartForm(c.cfg.MaxMemory); err != nil {
		c.writeJSONError(r.Context(), w, http.StatusBadRequest, serrors.Public(err, nil).Message)
		return
	}

	files, ok := r.MultipartForm.File["file"]
	if !ok || len(files) == 0 {
		c.writeJSONError(r.Context(), w, http.StatusBadRequest, "No file found")
		return
	}

	// Get optional fields
	slug := r.FormValue("slug")
	// profile is a client hint limited to the profiles safe for the public root.
	profile := requestedUploadProfile(r.FormValue("profile"), "", false)
	latStr := r.FormValue("lat")
	lngStr := r.FormValue("lng")

	// Check authorization
	if slug != "" {
		if err := c.authorizer.CanUploadFileWithSlug(uploadsAuthorizerContext(r.Context())); err != nil {
			c.writeJSONError(r.Context(), w, http.StatusForbidden, "Unauthorized to upload file with custom slug")
			return
		}
	} else {
		if err := c.authorizer.CanUploadFile(uploadsAuthorizerContext(r.Context())); err != nil {
			c.writeJSONError(r.Context(), w, http.StatusForbidden, "Unauthorized to upload file")
			return
		}
	}

	// Process the first file
	header := files[0]
	file, err := header.Open()
	if err != nil {
		c.writeJSONError(r.Context(), w, http.StatusBadRequest, serrors.Public(err, nil).Message)
		return
	}
	defer func() {
		_ = file.Close()
	}()

	// Build DTO
	dto := &upload.CreateDTO{
		Profile: profile,
		File:    file,
		Name:    header.Filename,
		Size:    int(header.Size),
		Slug:    slug,
	}

	// Parse geo coordinates if provided
	if latStr != "" && lngStr != "" {
		lat, err := strconv.ParseFloat(latStr, 64)
		if err != nil {
			c.writeJSONError(r.Context(), w, http.StatusBadRequest, "Invalid latitude value")
			return
		}
		lng, err := strconv.ParseFloat(lngStr, 64)
		if err != nil {
			c.writeJSONError(r.Context(), w, http.StatusBadRequest, "Invalid longitude value")
			return
		}
		dto.GeoPoint = &upload.GeoPoint{
			Lat: lat,
			Lng: lng,
		}
	}

	// Validate DTO
	if _, ok := dto.Ok(r.Context()); !ok {
		c.writeJSONError(r.Context(), w, http.StatusBadRequest, "Validation failed")
		return
	}
	if err := c.uploadService.Check(r.Context(), dto); err != nil {
		if !writeUploadRefusalJSON(w, r, err) {
			c.writeJSONError(r.Context(), w, http.StatusBadRequest, serrors.Public(err, nil).Message)
		}
		return
	}

	// Create upload
	var uploadEntity upload.Upload
	if err := composables.InTx(r.Context(), func(txCtx context.Context) error {
		var createErr error
		uploadEntity, createErr = c.uploadService.Create(txCtx, dto)
		return createErr
	}); err != nil {
		if writeUploadRefusalJSON(w, r, err) {
			return
		}
		c.writeJSONError(r.Context(), w, http.StatusInternalServerError, serrors.Public(err, nil).Message)
		return
	}

	// Build response
	response := UploadAPIResponse{
		ID:   uploadEntity.ID(),
		URL:  uploadEntity.URL().String(),
		Hash: uploadEntity.Hash(),
		Path: uploadEntity.Path(),
		Name: uploadEntity.Name(),
		Slug: uploadEntity.Slug(),
		Size: uploadEntity.Size().Bytes(),
		Type: uploadEntity.Type().String(),
	}

	if uploadEntity.Mimetype() != nil {
		response.Mimetype = uploadEntity.Mimetype().String()
	}

	if gp := uploadEntity.GeoPoint(); gp != nil {
		response.GeoPoint = &GeoPointResponse{
			Lat: gp.Lat(),
			Lng: gp.Lng(),
		}
	}

	c.writeJSON(r.Context(), w, response)
}

func (c *UploadAPIController) writeJSON(ctx context.Context, w http.ResponseWriter, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(data); err != nil {
		serrorhttp.WriteTextContext(ctx, w, err, http.StatusInternalServerError, nil)
	}
}

func (c *UploadAPIController) writeJSONError(ctx context.Context, w http.ResponseWriter, statusCode int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	if err := json.NewEncoder(w).Encode(map[string]string{"error": message}); err != nil {
		serrorhttp.WriteTextContext(ctx, w, err, http.StatusInternalServerError, nil)
	}
}
