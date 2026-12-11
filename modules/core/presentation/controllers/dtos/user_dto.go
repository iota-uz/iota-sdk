// Package dtos provides this package.
package dtos

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/iota-uz/iota-sdk/pkg/intl"

	"github.com/iota-uz/go-i18n/v2/i18n"

	"github.com/go-playground/validator/v10"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/role"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/phone"
	"github.com/iota-uz/iota-sdk/pkg/constants"
)

// CreateUserDTO creates an account that the user activates through onboarding.
// Password is the temporary password; an empty one is generated.
type CreateUserDTO struct {
	FirstName     string   `form:"FirstName" validate:"omitempty"`
	LastName      string   `form:"LastName" validate:"omitempty"`
	MiddleName    string   `form:"MiddleName" validate:"omitempty"`
	Email         string   `form:"Email" validate:"required,email"`
	Phone         string   `form:"Phone" validate:"omitempty"`
	Password      string   `form:"Password" validate:"omitempty"`
	RoleIDs       []uint   `form:"RoleIDs" validate:"omitempty,dive,required"`
	GroupIDs      []string `form:"GroupIDs" validate:"omitempty,dive,required"`
	PermissionIDs []string `form:"PermissionIDs" validate:"omitempty,dive,uuid"`
	AvatarID      uint     `form:"AvatarID" validate:"omitempty,gt=0"`
	Language      string   `form:"Language" validate:"omitempty"`
}

type UpdateUserDTO struct {
	FirstName     string   `form:"FirstName" validate:"required"`
	LastName      string   `form:"LastName" validate:"required"`
	MiddleName    string   `form:"MiddleName" validate:"omitempty"`
	Email         string   `form:"Email" validate:"required,email"`
	Phone         string   `form:"Phone" validate:"omitempty"`
	RoleIDs       []uint   `form:"RoleIDs" validate:"omitempty,dive,required"`
	GroupIDs      []string `form:"GroupIDs" validate:"omitempty,dive,required"`
	PermissionIDs []string `form:"PermissionIDs" validate:"omitempty,dive,uuid"`
	AvatarID      uint     `form:"AvatarID" validate:"omitempty,gt=0"`
	Language      string   `form:"Language" validate:"required"`
}

func (dto *CreateUserDTO) Ok(ctx context.Context) (map[string]string, bool) {
	l, ok := intl.UseLocalizer(ctx)
	if !ok {
		panic(intl.ErrNoLocalizer)
	}
	errorMessages := map[string]string{}
	if dto.Language != "" && !user.UILanguage(dto.Language).IsValid() {
		errorMessages["Language"] = l.MustLocalize(&i18n.LocalizeConfig{MessageID: "Onboarding.Errors.LanguageRequired"})
	}
	if dto.Password != "" {
		if messageID := PasswordPolicyMessageID(user.ValidatePassword(dto.Password)); messageID != "" {
			errorMessages["Password"] = l.MustLocalize(&i18n.LocalizeConfig{MessageID: messageID})
		}
	}
	errs := constants.Validate.Struct(dto)
	if errs == nil {
		return errorMessages, len(errorMessages) == 0
	}
	for _, err := range errs.(validator.ValidationErrors) {
		translatedFieldName := l.MustLocalize(&i18n.LocalizeConfig{
			MessageID: fmt.Sprintf("Users.Single.%s", err.Field()),
		})
		errorMessages[err.Field()] = l.MustLocalize(&i18n.LocalizeConfig{
			MessageID: fmt.Sprintf("ValidationErrors.%s", err.Tag()),
			TemplateData: map[string]string{
				"Field": translatedFieldName,
			},
		})
	}

	return errorMessages, len(errorMessages) == 0
}

func (dto *UpdateUserDTO) Ok(ctx context.Context) (map[string]string, bool) {
	l, ok := intl.UseLocalizer(ctx)
	if !ok {
		panic(intl.ErrNoLocalizer)
	}
	errorMessages := map[string]string{}
	errs := constants.Validate.Struct(dto)
	if errs == nil {
		return errorMessages, true
	}
	for _, err := range errs.(validator.ValidationErrors) {
		translatedFieldName := l.MustLocalize(&i18n.LocalizeConfig{
			MessageID: fmt.Sprintf("Users.Single.%s", err.Field()),
		})
		errorMessages[err.Field()] = l.MustLocalize(&i18n.LocalizeConfig{
			MessageID: fmt.Sprintf("ValidationErrors.%s", err.Tag()),
			TemplateData: map[string]string{
				"Field": translatedFieldName,
			},
		})
	}

	return errorMessages, len(errorMessages) == 0
}

// ToEntity builds the account without credentials; the caller issues the
// temporary password.
func (dto *CreateUserDTO) ToEntity(tenantID uuid.UUID) (user.User, error) {
	roles := make([]role.Role, len(dto.RoleIDs))
	for i, rID := range dto.RoleIDs {
		r := role.New("", role.WithID(rID))
		roles[i] = r
	}

	groupUUIDs := make([]uuid.UUID, len(dto.GroupIDs))
	for i, gID := range dto.GroupIDs {
		groupUUID, err := uuid.Parse(gID)
		if err != nil {
			return nil, err
		}
		groupUUIDs[i] = groupUUID
	}

	permissions := make([]permission.Permission, len(dto.PermissionIDs))
	for i, pID := range dto.PermissionIDs {
		permissionUUID, err := uuid.Parse(pID)
		if err != nil {
			return nil, err
		}
		permissions[i] = permission.New(permission.WithID(permissionUUID))
	}

	email, err := internet.NewEmail(dto.Email)
	if err != nil {
		return nil, err
	}

	options := []user.Option{
		user.WithTenantID(tenantID),
		user.WithMiddleName(dto.MiddleName),
		user.WithRoles(roles),
		user.WithPermissions(permissions),
		user.WithGroupIDs(groupUUIDs),
		user.WithAvatarID(dto.AvatarID),
	}

	if dto.Phone != "" {
		p, err := phone.NewFromE164(dto.Phone)
		if err != nil {
			return nil, err
		}
		options = append(options, user.WithPhone(p))
	}

	return user.New(
		dto.FirstName,
		dto.LastName,
		email,
		user.UILanguage(dto.Language),
		options...,
	), nil
}

func (dto *UpdateUserDTO) Apply(u user.User, roles []role.Role, permissions []permission.Permission) (user.User, error) {
	if u.ID() == 0 {
		return nil, errors.New("id cannot be 0")
	}

	email, err := internet.NewEmail(dto.Email)
	if err != nil {
		return nil, err
	}

	groupUUIDs := make([]uuid.UUID, len(dto.GroupIDs))
	for i, gID := range dto.GroupIDs {
		groupUUID, err := uuid.Parse(gID)
		if err != nil {
			return nil, err
		}
		groupUUIDs[i] = groupUUID
	}

	u = u.SetName(dto.FirstName, dto.LastName, dto.MiddleName).
		SetEmail(email).
		SetUILanguage(user.UILanguage(dto.Language)).
		SetRoles(roles).
		SetGroupIDs(groupUUIDs).
		SetPermissions(permissions).
		SetAvatarID(dto.AvatarID)

	if dto.Phone != "" {
		p, err := phone.NewFromE164(dto.Phone)
		if err != nil {
			return nil, err
		}
		u = u.SetPhone(p)
	} else {
		u = u.SetPhone(nil)
	}

	return u, nil
}
