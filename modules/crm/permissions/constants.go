// Package permissions provides this package.
package permissions

import (
	"github.com/google/uuid"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
)

const (
	ResourceClient          permission.Resource = "client"
	ResourceMessageTemplate permission.Resource = "message_template"
)

var (
	ClientCreate = permission.MustCreate(
		uuid.MustParse("7d9454d8-607e-4f30-bc12-459bbcc939b5"),
		"Client.Create",
		ResourceClient,
		permission.ActionCreate,
		permission.ModifierAll,
	)
	ClientRead = permission.MustCreate(
		uuid.MustParse("a5a89cb3-5f9c-4dc1-bf37-bd56dad593f1"),
		"Client.Read",
		ResourceClient,
		permission.ActionRead,
		permission.ModifierAll,
	)
	ClientUpdate = permission.MustCreate(
		uuid.MustParse("7cbcf407-49f7-460c-9038-c2bc6035453e"),
		"Client.Update",
		ResourceClient,
		permission.ActionUpdate,
		permission.ModifierAll,
	)
	ClientDelete = permission.MustCreate(
		uuid.MustParse("080826f0-5667-40c0-a67d-b6e8fcf2a535"),
		"Client.Delete",
		ResourceClient,
		permission.ActionDelete,
		permission.ModifierAll,
	)
	MessageTemplateCreate = permission.MustCreate(
		uuid.MustParse("ece213c8-2c64-4be3-bed4-0a3cb11f8fbf"),
		"MessageTemplate.Create",
		ResourceMessageTemplate,
		permission.ActionCreate,
		permission.ModifierAll,
	)
	MessageTemplateRead = permission.MustCreate(
		uuid.MustParse("dab28681-85cf-482a-be8a-8a681b8e9685"),
		"MessageTemplate.Read",
		ResourceMessageTemplate,
		permission.ActionRead,
		permission.ModifierAll,
	)
	MessageTemplateUpdate = permission.MustCreate(
		uuid.MustParse("27d52236-0685-43ea-b9f4-cf11415ea06d"),
		"MessageTemplate.Update",
		ResourceMessageTemplate,
		permission.ActionUpdate,
		permission.ModifierAll,
	)
	MessageTemplateDelete = permission.MustCreate(
		uuid.MustParse("0372cf9a-9f92-431d-bb1b-084e5d7595f4"),
		"MessageTemplate.Delete",
		ResourceMessageTemplate,
		permission.ActionDelete,
		permission.ModifierAll,
	)
)

var Permissions = []permission.Permission{
	ClientCreate,
	ClientRead,
	ClientUpdate,
	ClientDelete,
	MessageTemplateCreate,
	MessageTemplateRead,
	MessageTemplateUpdate,
	MessageTemplateDelete,
}
