package controllers

import (
	"net/http"

	"github.com/gorilla/mux"

	"github.com/iota-uz/iota-sdk/modules/core/resumableupload"
	"github.com/iota-uz/iota-sdk/pkg/application"
)

// UploadTusController mounts the SDK's tus 1.0.0 resumable upload service.
// Authentication is owned by each registered resumableupload.Handler and the
// per-upload bearer token, so background mobile/browser agents can resume
// uploads without ERP cookie middleware.
type UploadTusController struct {
	service *resumableupload.Service
}

func NewUploadTusController(service *resumableupload.Service) application.Controller {
	return &UploadTusController{service: service}
}

func (c *UploadTusController) Descriptor() application.ControllerDescriptor {
	return application.Descriptor("core.upload_tus", 0, application.Route("", c.service.BasePath()))
}

func (c *UploadTusController) Register(r *mux.Router) {
	base := c.service.BasePath()
	methods := []string{http.MethodOptions, http.MethodPost, http.MethodHead, http.MethodPatch, http.MethodDelete}
	r.Handle(base, c.service).Methods(methods...)
	r.Handle(base+"/", c.service).Methods(methods...)
	r.Handle(base+"/{id}", c.service).Methods(methods...)
}
