// Package controllers provides this package.
package controllers

import (
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/tenant"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/phone"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/controllers/dtos"
	"github.com/iota-uz/iota-sdk/modules/core/services"

	"github.com/a-h/templ"
	"github.com/gorilla/mux"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/mappers"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/templates/pages/settings"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/viewmodels"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	"github.com/iota-uz/iota-sdk/pkg/serrors/serrorhttp"
	settingsreg "github.com/iota-uz/iota-sdk/pkg/settings"
)

type SettingsHubController struct {
	basePath string
	source   settingsreg.Source
}

// NewSettingsHubController renders the settings hub from source, or from the
// composition container in the request context when no source is given.
func NewSettingsHubController(source ...settingsreg.Source) application.Controller {
	c := &SettingsHubController{basePath: "/settings"}
	if len(source) > 0 {
		c.source = source[0]
	}
	return c
}

func (c *SettingsHubController) Descriptor() application.ControllerDescriptor {
	return application.Descriptor("core.settings", 0, application.Route("", c.basePath))
}

func (c *SettingsHubController) Register(r *mux.Router) {
	router := r.PathPrefix(c.basePath).Subrouter()
	router.Use(
		middleware.Authorize(),
		middleware.RedirectNotAuthenticated(),
		middleware.ProvideUser(),
		middleware.ProvideDynamicLogo(),
		middleware.NavItems(),
		middleware.WithPageContext(),
	)
	router.HandleFunc("", c.GetHub).Methods(http.MethodGet)
}

func (c *SettingsHubController) GetHub(w http.ResponseWriter, r *http.Request) {
	source := c.source
	if source == nil {
		container, err := composition.UseContainer(r.Context())
		if err != nil {
			serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
			return
		}
		source = container
	}
	props := &settings.HubPageProps{Sections: settingsreg.Resolve(r.Context(), source)}
	templ.Handler(settings.Hub(props)).ServeHTTP(w, r)
}

type SettingsLogoController struct {
	tenantService  *services.TenantService
	uploadService  *services.UploadService
	basePath       string
	navPermissions []permission.Permission
}

func NewSettingsLogoController(
	tenantService *services.TenantService,
	uploadService *services.UploadService,
	navPermissions ...[]permission.Permission,
) application.Controller {
	return &SettingsLogoController{
		tenantService:  tenantService,
		uploadService:  uploadService,
		basePath:       "/settings/logo",
		navPermissions: firstPermissionSet(navPermissions),
	}
}

func (c *SettingsLogoController) Descriptor() application.ControllerDescriptor {
	return application.Descriptor("core.settings.logo", 0, application.Route("", c.basePath, navRouteOptions(c.navPermissions)...)).
		WithNav(application.NavNode{
			ID:       "core.settings",
			Parent:   "core.administration",
			TitleKey: "NavigationLinks.Settings",
			// The sidebar entry opens the hub, which lists the logo page among
			// the others; it keeps the visibility of the logo route it used to open.
			Path:       "/settings",
			Order:      60,
			Visibility: navAuthPolicy(c.navPermissions),
		})
}

func (c *SettingsLogoController) Register(r *mux.Router) {
	router := r.PathPrefix(c.basePath).Subrouter()
	router.Use(
		middleware.Authorize(),
		middleware.RedirectNotAuthenticated(),
		middleware.ProvideUser(),
		middleware.ProvideDynamicLogo(),
		middleware.NavItems(),
		middleware.WithPageContext(),
	)
	router.HandleFunc("", c.GetLogo).Methods(http.MethodGet)
	router.HandleFunc("", c.PostLogo).Methods(http.MethodPost)
}

func (c *SettingsLogoController) GetLogo(w http.ResponseWriter, r *http.Request) {
	props, err := c.logoProps(r, nil, nil)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}
	templ.Handler(settings.Logo(props)).ServeHTTP(w, r)
}

func (c *SettingsLogoController) PostLogo(w http.ResponseWriter, r *http.Request) {
	logger := composables.UseLogger(r.Context())

	dto, err := composables.UseForm(&dtos.SaveLogosDTO{}, r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
		return
	}

	if errors, ok := dto.Ok(r.Context()); !ok {
		props, err := c.logoProps(r, errors, nil)
		if err != nil {
			serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
			return
		}
		templ.Handler(settings.LogoForm(props)).ServeHTTP(w, r)
		return
	}

	u, err := composables.UseUser(r.Context())
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	tenant, err := c.tenantService.GetByID(r.Context(), u.TenantID())
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	logoErrors := map[string]string{}
	if dto.LogoID > 0 {
		logoID := dto.LogoID
		if current := tenant.LogoID(); current == nil || *current != logoID {
			if !c.verifyLogo(w, r, logger, tenant.ID(), uint(logoID), "LogoID", logoErrors) {
				return
			}
		}
		tenant = tenant.SetLogoID(&logoID)
	}
	if dto.LogoCompactID > 0 {
		logoCompactID := dto.LogoCompactID
		if current := tenant.LogoCompactID(); current == nil || *current != logoCompactID {
			if !c.verifyLogo(w, r, logger, tenant.ID(), uint(logoCompactID), "LogoCompactID", logoErrors) {
				return
			}
		}
		tenant = tenant.SetLogoCompactID(&logoCompactID)
	}
	if len(logoErrors) > 0 {
		props, err := c.logoProps(r, logoErrors, nil)
		if err != nil {
			serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
			return
		}
		templ.Handler(settings.LogoForm(props)).ServeHTTP(w, r)
		return
	}

	if dto.Phone != "" {
		parsedPhone, err := phone.NewFromE164(dto.Phone)
		if err != nil {
			logger.WithError(err).Error("invalid phone number")
			props, propErr := c.logoProps(r, map[string]string{"Phone": "Invalid phone number format"}, tenant)
			if propErr != nil {
				serrorhttp.WriteTextContext(r.Context(), w, propErr, http.StatusInternalServerError, nil)
				return
			}
			templ.Handler(settings.LogoForm(props)).ServeHTTP(w, r)
			return
		}
		tenant = tenant.SetPhone(parsedPhone)
	} else {
		tenant = tenant.SetPhone(nil)
	}

	if dto.Email != "" {
		parsedEmail, err := internet.NewEmail(dto.Email)
		if err != nil {
			logger.WithError(err).Error("invalid email")
			props, propErr := c.logoProps(r, map[string]string{"Email": "Invalid email format"}, tenant)
			if propErr != nil {
				serrorhttp.WriteTextContext(r.Context(), w, propErr, http.StatusInternalServerError, nil)
				return
			}
			templ.Handler(settings.LogoForm(props)).ServeHTTP(w, r)
			return
		}
		tenant = tenant.SetEmail(parsedEmail)
	} else {
		tenant = tenant.SetEmail(nil)
	}

	if _, err := c.tenantService.Update(r.Context(), tenant); err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	props, err := c.logoProps(r, nil, tenant)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}
	templ.Handler(settings.LogoForm(props)).ServeHTTP(w, r)
}

func (c *SettingsLogoController) logoProps(r *http.Request, errors map[string]string, tenant tenant.Tenant) (*settings.LogoPageProps, error) {
	nonNilErrors := make(map[string]string)
	if errors != nil {
		nonNilErrors = errors
	}

	if tenant == nil {
		u, err := composables.UseUser(r.Context())
		if err != nil {
			return nil, err
		}

		tenant, err = c.tenantService.GetByID(r.Context(), u.TenantID())
		if err != nil {
			return nil, err
		}
	}

	uploadCtx := composables.WithTenantID(r.Context(), tenant.ID())
	var logoUpload *viewmodels.Upload
	var logoCompactUpload *viewmodels.Upload

	if tenant.LogoID() != nil {
		upload, err := c.uploadService.GetByID(uploadCtx, uint(*tenant.LogoID()))
		if err == nil && c.uploadService.IsAccessible(uploadCtx, upload) {
			logoUpload = mappers.UploadToViewModel(upload)
		}
	}

	if tenant.LogoCompactID() != nil {
		upload, err := c.uploadService.GetByID(uploadCtx, uint(*tenant.LogoCompactID()))
		if err == nil && c.uploadService.IsAccessible(uploadCtx, upload) {
			logoCompactUpload = mappers.UploadToViewModel(upload)
		}
	}

	phoneValue := ""
	if tenant.Phone() != nil {
		phoneValue = tenant.Phone().E164()
	}

	emailValue := ""
	if tenant.Email() != nil {
		emailValue = tenant.Email().Value()
	}

	props := &settings.LogoPageProps{
		PostPath:          c.basePath,
		LogoUpload:        logoUpload,
		LogoCompactUpload: logoCompactUpload,
		Phone:             phoneValue,
		Email:             emailValue,
		Errors:            nonNilErrors,
	}

	return props, nil
}

// verifyLogo checks the upload a logo field is set to against the field's
// profile (a raster image or a safe SVG of the tenant). A refusal is recorded
// in fieldErrors; any other failure is answered and reported as false.
func (c *SettingsLogoController) verifyLogo(w http.ResponseWriter, r *http.Request, logger *logrus.Entry, tenantID uuid.UUID, id uint, field string, fieldErrors map[string]string) bool {
	_, err := c.uploadService.VerifyAssignable(r.Context(), tenantID, id, upload.ProfileImageOrSVG)
	if rejection, ok := upload.AsRejection(err); ok {
		fieldErrors[field] = rejection.Message(r.Context())
		return true
	}
	if errors.Is(err, persistence.ErrUploadNotFound) {
		logger.Error("logo upload not found")
		http.Error(w, "Logo upload not found", http.StatusBadRequest)
		return false
	}
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return false
	}
	return true
}
