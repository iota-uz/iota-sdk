package controllers

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/role"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	corepermissions "github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/controllers/dtos"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/mappers"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/templates/pages/users"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/viewmodels"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/intl"
	"github.com/iota-uz/iota-sdk/pkg/serrors/serrorhttp"
	"github.com/iota-uz/iota-sdk/pkg/shared"
	"github.com/iota-uz/iota-sdk/pkg/validators"
)

func (c *UsersController) GetNew(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
	roleQueryService *services.RoleQueryService,
	groupQueryService *services.GroupQueryService,
	policy *services.PrivilegeGrantPolicy,
) {
	props, err := c.buildCreateFormProps(r.Context(), roleQueryService, groupQueryService, policy, nil)
	if err != nil {
		logger.WithError(err).Error("error building create form props")
		http.Error(w, "Error retrieving user form options", http.StatusInternalServerError)
		return
	}

	if err := users.New(props).Render(r.Context(), w); err != nil {
		logger.WithError(err).Error("error rendering create page")
		http.Error(w, "Error rendering response", http.StatusInternalServerError)
	}
}

func (c *UsersController) Create(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
	userService *services.UserService,
	roleQueryService *services.RoleQueryService,
	groupQueryService *services.GroupQueryService,
	policy *services.PrivilegeGrantPolicy,
) {
	respondWithForm := func(errors map[string]string, dto *dtos.CreateUserDTO) {
		props, err := c.buildCreateFormProps(r.Context(), roleQueryService, groupQueryService, policy, &userCreateFormState{
			DTO:    dto,
			Errors: errors,
		})
		if err != nil {
			logger.WithError(err).Error("error building create form props")
			http.Error(w, "Error retrieving user form options", http.StatusInternalServerError)
			return
		}

		if err := users.CreateForm(props).Render(r.Context(), w); err != nil {
			logger.WithError(err).Error("error rendering create form")
			http.Error(w, "Error rendering response", http.StatusInternalServerError)
		}
	}

	dto, err := composables.UseForm(&dtos.CreateUserDTO{}, r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
		return
	}

	if errs, ok := dto.Ok(r.Context()); !ok {
		respondWithForm(errs, dto)
		return
	}

	tenantID, err := composables.UseTenantID(r.Context())
	if err != nil {
		logger.WithError(err).Error("error getting tenant")
		http.Error(w, "Error getting tenant", http.StatusInternalServerError)
		return
	}

	userEntity, err := dto.ToEntity(tenantID)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}
	if dto.Language == "" {
		if actor, err := composables.UseUser(r.Context()); err == nil {
			userEntity = userEntity.SetUILanguage(actor.UILanguage())
		}
	}

	result, err := userService.CreateWithTemporaryPassword(r.Context(), userEntity, dto.Password)
	if err != nil {
		var errs *validators.ValidationError
		if errors.As(err, &errs) {
			respondWithForm(errs.Fields, dto)
			return
		}
		if rejection, ok := upload.AsRejection(err); ok {
			respondWithForm(map[string]string{"AvatarID": rejection.Message(r.Context())}, dto)
			return
		}
		if respondPrivilegeDenied(w, r, err) {
			return
		}

		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	if err := users.Created(users.TemporaryPasswordProps{
		Email:     result.User.Email().Value(),
		Password:  result.Password,
		ExpiresAt: result.ExpiresAt.Format(time.RFC3339),
		BackURL:   c.basePath,
	}).Render(r.Context(), w); err != nil {
		logger.WithError(err).Error("error rendering created user")
	}
}

// IssueTemporaryPassword replaces the user's password with a new temporary
// one, revokes the user's sessions and shows the password once.
func (c *UsersController) IssueTemporaryPassword(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
	userService *services.UserService,
) {
	id, err := shared.ParseID(r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
		return
	}
	result, err := userService.IssueTemporaryPassword(r.Context(), id, "")
	if err != nil {
		respondUserError(w, r, err, corepermissions.UserUpdate)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if err := users.TemporaryPassword(users.TemporaryPasswordProps{
		Email:     result.User.Email().Value(),
		Password:  result.Password,
		ExpiresAt: result.ExpiresAt.Format(time.RFC3339),
	}).Render(r.Context(), w); err != nil {
		logger.WithError(err).Error("error rendering temporary password")
	}
}

func (c *UsersController) Update(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
	userService *services.UserService,
	userQueryService *services.UserQueryService,
	roleQueryService *services.RoleQueryService,
	groupQueryService *services.GroupQueryService,
	uploadService *services.UploadService,
	policy *services.PrivilegeGrantPolicy,
) {
	id, err := shared.ParseID(r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
		return
	}

	dto, err := composables.UseForm(&dtos.UpdateUserDTO{}, r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
		return
	}

	respondWithForm := func(errors map[string]string, dto *dtos.UpdateUserDTO) {
		props, err := c.buildEditFormProps(r.Context(), userQueryService, roleQueryService, groupQueryService, policy, id, &userEditFormState{
			DTO:    dto,
			Errors: errors,
		})
		if err != nil {
			respondUserError(w, r, err, corepermissions.UserRead)
			return
		}
		props.User.Avatar = submittedAvatar(r.Context(), uploadService, props.User, dto.AvatarID)

		if err := users.EditForm(props).Render(r.Context(), w); err != nil {
			logger.WithError(err).Error("error rendering edit form")
			http.Error(w, "Error rendering response", http.StatusInternalServerError)
		}
	}

	userEntity, err := userService.GetByID(r.Context(), id)
	if err != nil {
		respondUserError(w, r, err, corepermissions.UserRead)
		return
	}

	if errs, ok := dto.Ok(r.Context()); !ok {
		respondWithForm(errs, dto)
		return
	}

	roles := make([]role.Role, 0, len(dto.RoleIDs))
	for _, roleID := range dto.RoleIDs {
		roles = append(roles, role.New("", role.WithID(roleID)))
	}

	permissions := make([]permission.Permission, 0, len(dto.PermissionIDs))
	for _, permissionID := range dto.PermissionIDs {
		permissionUUID, err := uuid.Parse(permissionID)
		if err != nil {
			serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
			return
		}
		permissions = append(permissions, permission.New(permission.WithID(permissionUUID)))
	}

	userEntity, err = dto.Apply(userEntity, roles, permissions)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	if _, err := userService.Update(r.Context(), userEntity); err != nil {
		var errs *validators.ValidationError
		if errors.As(err, &errs) {
			respondWithForm(errs.Fields, dto)
			return
		}
		if rejection, ok := upload.AsRejection(err); ok {
			respondWithForm(map[string]string{"AvatarID": rejection.Message(r.Context())}, dto)
			return
		}
		if errors.Is(err, upload.ErrAvatarType) {
			respondWithForm(map[string]string{"AvatarID": intl.MustT(r.Context(), "Onboarding.Errors.AvatarNotImage")}, dto)
			return
		}
		respondUserError(w, r, err, corepermissions.UserUpdate)
		return
	}

	shared.Redirect(w, r, c.basePath)
}

// submittedAvatar is the avatar a refused edit form is rendered with: the one
// chosen on it, so saving the corrected form applies it, or the stored one when
// the chosen upload cannot be an avatar.
func submittedAvatar(ctx context.Context, uploads *services.UploadService, u *viewmodels.User, id uint) *viewmodels.Upload {
	if id == 0 {
		return nil
	}
	if u.Avatar != nil && u.Avatar.ID == strconv.FormatUint(uint64(id), 10) {
		return u.Avatar
	}
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return u.Avatar
	}
	chosen, err := uploads.VerifyAssignable(ctx, tenantID, id, upload.ProfileRasterImage)
	if err != nil {
		return u.Avatar
	}
	return mappers.UploadToViewModel(chosen)
}

func (c *UsersController) Delete(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
	userService *services.UserService,
) {
	id, err := shared.ParseID(r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
		return
	}

	if _, err := userService.Delete(r.Context(), id); err != nil {
		if respondPrivilegeDenied(w, r, err) {
			return
		}

		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	shared.Redirect(w, r, c.basePath)
}
