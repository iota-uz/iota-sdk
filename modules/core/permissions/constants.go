// Package permissions provides this package.
package permissions

import (
	"github.com/google/uuid"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
)

const (
	ResourceUser              permission.Resource = "user"
	ResourceRole              permission.Resource = "role"
	ResourceGroup             permission.Resource = "group"
	ResourceUpload            permission.Resource = "upload"
	ResourceSession           permission.Resource = "session"
	ResourceDepartment        permission.Resource = "department"
	ResourcePosition          permission.Resource = "position"
	ResourceNotificationRules permission.Resource = "notification_rules"
	ResourceExtension         permission.Resource = "extension"
	ResourceRuntimeSettings   permission.Resource = "runtime_settings"
)

// Extension runtime management. Author edits drafts and runs check/build/test;
// Review approves an exact version; Publish publishes and activates versions
// and manages bindings; Operate executes and terminates running work.
const (
	ActionAuthor  permission.Action = "author"
	ActionReview  permission.Action = "review"
	ActionPublish permission.Action = "publish"
	ActionOperate permission.Action = "operate"
)

var (
	ExtensionsRead = permission.MustCreate(
		uuid.MustParse("5b0f1a42-2f0c-4e5e-9a52-6a0f3cf1d001"),
		"Extensions.Read", ResourceExtension, permission.ActionRead, permission.ModifierAll,
	)
	ExtensionsAuthor = permission.MustCreate(
		uuid.MustParse("5b0f1a42-2f0c-4e5e-9a52-6a0f3cf1d002"),
		"Extensions.Author", ResourceExtension, ActionAuthor, permission.ModifierAll,
	)
	ExtensionsReview = permission.MustCreate(
		uuid.MustParse("5b0f1a42-2f0c-4e5e-9a52-6a0f3cf1d003"),
		"Extensions.Review", ResourceExtension, ActionReview, permission.ModifierAll,
	)
	ExtensionsPublish = permission.MustCreate(
		uuid.MustParse("5b0f1a42-2f0c-4e5e-9a52-6a0f3cf1d004"),
		"Extensions.Publish", ResourceExtension, ActionPublish, permission.ModifierAll,
	)
	ExtensionsOperate = permission.MustCreate(
		uuid.MustParse("5b0f1a42-2f0c-4e5e-9a52-6a0f3cf1d005"),
		"Extensions.Operate", ResourceExtension, ActionOperate, permission.ModifierAll,
	)
	NotificationRulesRead = permission.MustCreate(
		uuid.MustParse("c196d78b-c653-4783-af32-87d7a823440b"),
		"NotificationRules.Read", ResourceNotificationRules, permission.ActionRead, permission.ModifierAll,
	)
	NotificationRulesManage = permission.MustCreate(
		uuid.MustParse("3a72dc29-2048-421b-807b-4307b7080868"),
		"NotificationRules.Manage", ResourceNotificationRules, permission.ActionUpdate, permission.ModifierAll,
	)
	RuntimeSettingsRead = permission.MustCreate(
		uuid.MustParse("c7d419d2-9c83-4c28-9217-12e54f2b8a01"),
		"RuntimeSettings.Read", ResourceRuntimeSettings, permission.ActionRead, permission.ModifierAll,
	)
	RuntimeSettingsUpdate = permission.MustCreate(
		uuid.MustParse("c7d419d2-9c83-4c28-9217-12e54f2b8a02"),
		"RuntimeSettings.Update", ResourceRuntimeSettings, permission.ActionUpdate, permission.ModifierAll,
	)
	UserCreate = permission.MustCreate(
		uuid.MustParse("8b6060b3-af5e-4ae0-b32d-b33695141066"),
		"User.Create",
		ResourceUser,
		permission.ActionCreate,
		permission.ModifierAll,
	)
	UserRead = permission.MustCreate(
		uuid.MustParse("13f011c8-1107-4957-ad19-70cfc167a775"),
		"User.Read",
		ResourceUser,
		permission.ActionRead,
		permission.ModifierAll,
	)
	UserUpdate = permission.MustCreate(
		uuid.MustParse("1c351fd3-9a2b-40b9-80b1-11ba81e645c8"),
		"User.Update",
		ResourceUser,
		permission.ActionUpdate,
		permission.ModifierAll,
	)
	UserDelete = permission.MustCreate(
		uuid.MustParse("547cded3-6754-4a05-aeb0-a38d12ed05ee"),
		"User.Delete",
		ResourceUser,
		permission.ActionDelete,
		permission.ModifierAll,
	)
	UserUpdateBlockStatus = permission.MustCreate(
		uuid.MustParse("6aec630b-be56-4a34-ae65-7958d693ecb9"),
		"User.UpdateBlockStatus",
		ResourceUser,
		permission.ActionUpdateBlockStatus,
		permission.ModifierAll,
	)
	RoleCreate = permission.MustCreate(
		uuid.MustParse("60f195ed-d373-41c3-a39d-bb7484850840"),
		"Role.Create",
		ResourceRole,
		permission.ActionCreate,
		permission.ModifierAll,
	)
	RoleRead = permission.MustCreate(
		uuid.MustParse("51d1025e-11fe-405e-9ab4-88078c28e110"),
		"Role.Read",
		ResourceRole,
		permission.ActionRead,
		permission.ModifierAll,
	)
	RoleUpdate = permission.MustCreate(
		uuid.MustParse("ea18e9d1-6ac4-4b2a-861c-cc89d95d7a19"),
		"Role.Update",
		ResourceRole,
		permission.ActionUpdate,
		permission.ModifierAll,
	)
	RoleDelete = permission.MustCreate(
		uuid.MustParse("5fcea09b-913e-4bbf-bb00-66586c29e930"),
		"Role.Delete",
		ResourceRole,
		permission.ActionDelete,
		permission.ModifierAll,
	)
	RoleAssignSystem = permission.MustCreate(
		uuid.MustParse("b7a17a2c-7a31-4a42-8a16-951255aabf81"),
		"Role.AssignSystem",
		ResourceRole,
		permission.Action("assign_system"),
		permission.ModifierAll,
	)
	GroupCreate = permission.MustCreate(
		uuid.MustParse("7e8f9a0b-1c2d-3e4f-5a6b-7c8d9e0f1a2b"),
		"Group.Create",
		ResourceGroup,
		permission.ActionCreate,
		permission.ModifierAll,
	)
	GroupRead = permission.MustCreate(
		uuid.MustParse("8f9a0b1c-2d3e-4f5a-6b7c-8d9e0f1a2b3c"),
		"Group.Read",
		ResourceGroup,
		permission.ActionRead,
		permission.ModifierAll,
	)
	GroupUpdate = permission.MustCreate(
		uuid.MustParse("9a0b1c2d-3e4f-5a6b-7c8d-9e0f1a2b3c4d"),
		"Group.Update",
		ResourceGroup,
		permission.ActionUpdate,
		permission.ModifierAll,
	)
	GroupDelete = permission.MustCreate(
		uuid.MustParse("a0b1c2d3-4e5f-6a7b-8c9d-0e1f2a3b4c5d"),
		"Group.Delete",
		ResourceGroup,
		permission.ActionDelete,
		permission.ModifierAll,
	)
	GroupAssignSystem = permission.MustCreate(
		uuid.MustParse("c64d7b55-39d9-4aa2-b38d-b17514afbe17"),
		"Group.AssignSystem",
		ResourceGroup,
		permission.Action("assign_system"),
		permission.ModifierAll,
	)
	UploadCreate = permission.MustCreate(
		uuid.MustParse("a1b2c3d4-e5f6-7890-abcd-ef1234567890"),
		"Upload.Create",
		ResourceUpload,
		permission.ActionCreate,
		permission.ModifierAll,
	)
	UploadRead = permission.MustCreate(
		uuid.MustParse("b2c3d4e5-f6a7-8901-bcde-f23456789012"),
		"Upload.Read",
		ResourceUpload,
		permission.ActionRead,
		permission.ModifierAll,
	)
	UploadUpdate = permission.MustCreate(
		uuid.MustParse("c3d4e5f6-a7b8-9012-cdef-345678901234"),
		"Upload.Update",
		ResourceUpload,
		permission.ActionUpdate,
		permission.ModifierAll,
	)
	// UploadReadAll reads every private upload of the tenant, whichever module owns it.
	UploadReadAll = permission.MustCreate(
		uuid.MustParse("6f1c2a7e-3b5d-4e8f-9a0b-1c2d3e4f5a6b"),
		"Upload.ReadAll",
		ResourceUpload,
		permission.Action("read_all"),
		permission.ModifierAll,
	)
	UploadDelete = permission.MustCreate(
		uuid.MustParse("d4e5f6a7-b8c9-0123-defa-456789012345"),
		"Upload.Delete",
		ResourceUpload,
		permission.ActionDelete,
		permission.ModifierAll,
	)
	SessionRead = permission.MustCreate(
		uuid.MustParse("cc187054-0175-4536-a3f4-1d9f5ff45ec2"),
		"Session.Read",
		ResourceSession,
		permission.ActionRead,
		permission.ModifierAll,
	)
	SessionDelete = permission.MustCreate(
		uuid.MustParse("595b6051-6974-4807-b059-ad4a96f51819"),
		"Session.Delete",
		ResourceSession,
		permission.ActionDelete,
		permission.ModifierAll,
	)
	DepartmentCreate = permission.MustCreate(
		uuid.MustParse("773a81ca-1893-420b-a659-d3752d80e99f"),
		"Department.Create",
		ResourceDepartment,
		permission.ActionCreate,
		permission.ModifierAll,
	)
	DepartmentRead = permission.MustCreate(
		uuid.MustParse("e98757cf-ee24-44bb-83b1-d91a123a9479"),
		"Department.Read",
		ResourceDepartment,
		permission.ActionRead,
		permission.ModifierAll,
	)
	DepartmentUpdate = permission.MustCreate(
		uuid.MustParse("911da3f7-14ae-4e70-b546-5267f19d087f"),
		"Department.Update",
		ResourceDepartment,
		permission.ActionUpdate,
		permission.ModifierAll,
	)
	DepartmentDelete = permission.MustCreate(
		uuid.MustParse("c8634512-d87e-452b-b731-e8ef1d0a452d"),
		"Department.Delete",
		ResourceDepartment,
		permission.ActionDelete,
		permission.ModifierAll,
	)
	PositionCreate = permission.MustCreate(
		uuid.MustParse("3b006eaa-dc10-4f69-85ef-31b5c0afc1f4"),
		"Position.Create",
		ResourcePosition,
		permission.ActionCreate,
		permission.ModifierAll,
	)
	PositionRead = permission.MustCreate(
		uuid.MustParse("f4d5d8a8-8ed4-4067-9536-d5d5832ca938"),
		"Position.Read",
		ResourcePosition,
		permission.ActionRead,
		permission.ModifierAll,
	)
	PositionUpdate = permission.MustCreate(
		uuid.MustParse("1619acab-6b1a-4909-b4a8-38fafeee4ed5"),
		"Position.Update",
		ResourcePosition,
		permission.ActionUpdate,
		permission.ModifierAll,
	)
	PositionDelete = permission.MustCreate(
		uuid.MustParse("17655dc7-b5aa-4c05-83ee-e01be1a17fac"),
		"Position.Delete",
		ResourcePosition,
		permission.ActionDelete,
		permission.ModifierAll,
	)
)

var Permissions = []permission.Permission{
	ExtensionsRead,
	ExtensionsAuthor,
	ExtensionsReview,
	ExtensionsPublish,
	ExtensionsOperate,
	NotificationRulesRead,
	NotificationRulesManage,
	RuntimeSettingsRead,
	RuntimeSettingsUpdate,
	UserCreate,
	UserRead,
	UserUpdate,
	UserDelete,
	UserUpdateBlockStatus,
	RoleCreate,
	RoleRead,
	RoleUpdate,
	RoleDelete,
	RoleAssignSystem,
	GroupCreate,
	GroupRead,
	GroupUpdate,
	GroupDelete,
	GroupAssignSystem,
	UploadCreate,
	UploadRead,
	UploadReadAll,
	UploadUpdate,
	UploadDelete,
	SessionRead,
	SessionDelete,
	DepartmentCreate,
	DepartmentRead,
	DepartmentUpdate,
	DepartmentDelete,
	PositionCreate,
	PositionRead,
	PositionUpdate,
	PositionDelete,
}
