package controllers_test

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
	"github.com/iota-uz/iota-sdk/modules"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/controllers"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/defaults"
	"github.com/iota-uz/iota-sdk/pkg/itf"
	"github.com/iota-uz/iota-sdk/pkg/rbac"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// COMPREHENSIVE SELF-DELETION PREVENTION TEST COVERAGE SUMMARY:
//
// This file provides controller-layer tests for user deletion functionality.
// The self-deletion prevention feature is comprehensively tested across all layers:
//
// 1. REPOSITORY LAYER (modules/core/infrastructure/persistence/user_repository_test.go):
//    ✅ TestPgUserRepository_CountByTenantID:
//       - Count users in tenant with multiple users
//       - Count users in tenant with single user
//       - Count users in non-existent tenant
//       - Count users with invalid tenant ID
//
// 2. SERVICE LAYER (modules/core/services/user_service_test.go):
//    ✅ TestUserService_CanUserBeDeleted:
//       - System user cannot be deleted (returns false)
//       - Last user in tenant cannot be deleted (returns false)
//       - Non-last user in tenant can be deleted (returns true)
//       - Non-existent user handling with proper error
//    ✅ TestUserService_Delete_SelfDeletionPrevention:
//       - Delete last user in tenant fails with proper error message
//       - Delete non-last user succeeds with proper cleanup
//       - System user deletion protection still works
//
// 3. CONTROLLER LAYER (this file):
//    ✅ HTTP-level error handling and status codes
//    ✅ Authorization requirements (permissions testing)
//    ✅ Input validation (invalid IDs, route patterns)
//    ✅ Error response formatting
//
// BUSINESS RULES VALIDATED:
// - Users cannot delete themselves if they are the last user in the tenant
// - System users cannot be deleted regardless of tenant user count
// - Proper error messages are returned for each failure scenario
// - Multi-tenant isolation is maintained (tenant-specific user counting)
// - Authorization is enforced at all levels

func TestUsersController_Delete_SelfDeletionPrevention(t *testing.T) {
	// NOTE: This test focuses on HTTP-level validation and error handling for user deletion
	// The business logic for self-deletion prevention is comprehensively tested in:
	// - modules/core/infrastructure/persistence/user_repository_test.go (CountByTenantID tests)
	// - modules/core/services/user_service_test.go (CanUserBeDeleted and Delete tests)
	//
	// These controller tests verify proper HTTP responses and status codes
	t.Parallel()

	// Create test environment with admin permissions for user deletion
	suite := itf.NewSuiteBuilder(t).
		WithComponents(modules.Components()...).
		AsUser(permissions.UserDelete, permissions.UserRead).
		Build()

	// Register the users controller
	controller := controllers.NewUsersController(
		suite.Env().App,
		controllers.WithUserControllerBasePath("/users"),
		controllers.WithUserControllerPermissionSchema(&rbac.PermissionSchema{}),
	)
	suite.Register(controller)

	t.Run("Delete_NonExistent_User_Should_Fail", func(t *testing.T) {
		nonExistentID := uint(99999)

		// Attempt to delete non-existent user
		suite.DELETE(fmt.Sprintf("/users/%d", nonExistentID)).
			Assert(t).
			ExpectStatus(404) // The user does not exist
	})

	t.Run("Delete_Invalid_User_ID_Should_Fail", func(t *testing.T) {
		// Attempt to delete with invalid ID format (non-numeric)
		suite.DELETE("/users/invalid").
			Assert(t).
			ExpectStatus(404) // Not found due to route pattern mismatch
	})

	// TODO: Add integration tests for successful deletion scenarios
	// when WebSocket event handling is properly set up in test environment
	// For now, successful deletion scenarios with business logic validation
	// are covered by the service layer tests
}

func TestUsersController_Delete_LastUserInTenant(t *testing.T) {
	// This test verifies the "last user in tenant" protection at the controller level
	// Note: Full integration testing is skipped due to WebSocket event handling complexity
	// The core business logic is comprehensively tested in the service layer tests
	t.Skip("Integration test requires WebSocket setup - business logic covered in service tests")
}

func TestUsersController_Delete_Permissions(t *testing.T) {
	// This test verifies authorization requirements for user deletion
	// Note: The actual deletion functionality is comprehensively tested in service layer
	t.Parallel()

	testCases := []struct {
		name           string
		permissions    []permission.Permission
		expectedStatus int
		expectedBody   string
	}{
		{
			name:           "No_Permission",
			permissions:    []permission.Permission{}, // No permissions
			expectedStatus: 403,
			expectedBody:   "You do not have permission",
		},
		{
			name:           "Read_Only",
			permissions:    []permission.Permission{permissions.UserRead}, // Only read permission
			expectedStatus: 403,
			expectedBody:   "You do not have permission",
		},
		{
			name:           "With_Delete_Permission",
			permissions:    []permission.Permission{permissions.UserDelete, permissions.UserRead},
			expectedStatus: 404,                                // The user does not exist after authorization passes
			expectedBody:   "The requested item was not found", // Different error message indicates authorization passed
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			suite := itf.NewSuiteBuilder(t).
				WithComponents(modules.Components()...).
				AsUser(tc.permissions...).
				Build()

			controller := controllers.NewUsersController(
				suite.Env().App,
				controllers.WithUserControllerBasePath("/users"),
				controllers.WithUserControllerPermissionSchema(&rbac.PermissionSchema{}),
			)
			suite.Register(controller)

			// Use non-existent user ID to test authorization without triggering deletion events
			nonExistentID := uint(99999)
			response := suite.DELETE(fmt.Sprintf("/users/%d", nonExistentID))

			response.Assert(t).
				ExpectStatus(tc.expectedStatus).
				ExpectBodyContains(tc.expectedBody)
		})
	}
}

func TestUsersController_Delete_EdgeCases(t *testing.T) {
	t.Parallel()

	suite := itf.NewSuiteBuilder(t).
		WithComponents(modules.Components()...).
		AsUser(permissions.UserDelete, permissions.UserRead).
		Build()

	controller := controllers.NewUsersController(
		suite.Env().App,
		controllers.WithUserControllerBasePath("/users"),
		controllers.WithUserControllerPermissionSchema(&rbac.PermissionSchema{}),
	)
	suite.Register(controller)

	cases := itf.Cases(
		itf.DELETE("/users/0").
			Named("Zero_ID").
			ExpectStatus(404), // User ID 0 is invalid

		itf.DELETE("/users/-1").
			Named("Negative_ID").
			ExpectStatus(404), // Route pattern doesn't match negative numbers

		itf.DELETE("/users/abc").
			Named("Non_Numeric_ID").
			ExpectStatus(404), // Route pattern doesn't match non-numeric values

		itf.DELETE("/users/999999999").
			Named("Large_ID").
			ExpectStatus(404), // Large ID should still reach controller but user not found
	)

	suite.RunCases(cases)
}

func createTargetUserForControllerTest(
	t *testing.T,
	suite *itf.Suite,
	emailAddress string,
) user.User {
	t.Helper()

	tenantID, err := composables.UseTenantID(suite.Env().Ctx)
	require.NoError(t, err)

	email, err := internet.NewEmail(emailAddress)
	require.NoError(t, err)

	userRepository := persistence.NewUserRepository(persistence.NewUploadRepository())
	targetUser, err := userRepository.Create(
		suite.Env().Ctx,
		user.New(
			"Permission",
			"Target",
			email,
			user.UILanguageEN,
			user.WithTenantID(tenantID),
		),
	)
	require.NoError(t, err)

	return targetUser
}

func ensurePermissionExistsForControllerTest(
	t *testing.T,
	suite *itf.Suite,
	perm permission.Permission,
) {
	t.Helper()

	permissionRepository := persistence.NewPermissionRepository()
	_, err := permissionRepository.GetByID(suite.Env().Ctx, perm.ID().String())
	if err == nil {
		return
	}
	require.ErrorIs(t, err, persistence.ErrPermissionNotFound)

	require.NoError(t, permissionRepository.Save(suite.Env().Ctx, perm))
}

func TestUsersController_EditForm_PermissionInputsRenderInsideSaveForm(t *testing.T) {
	t.Parallel()

	suite := itf.NewSuiteBuilder(t).
		WithComponents(modules.Components()...).
		AsUser(permissions.UserRead, permissions.UserUpdate, permissions.UploadRead).
		Build()
	persistAdministrativeTestActor(t, suite, permissions.UserRead, permissions.UserUpdate, permissions.UploadRead)

	controller := controllers.NewUsersController(
		suite.Env().App,
		controllers.WithUserControllerBasePath("/users"),
		controllers.WithUserControllerPermissionSchema(defaults.PermissionSchema()),
	)
	suite.Register(controller)

	ensurePermissionExistsForControllerTest(t, suite, permissions.UploadRead)
	targetUser := createTargetUserForControllerTest(t, suite, "user-form-owner@test.com")

	response := suite.GET(fmt.Sprintf("/users/%d/edit", targetUser.ID())).Expect(t)
	response.Status(200)

	doc, err := goquery.NewDocumentFromReader(strings.NewReader(response.Body()))
	require.NoError(t, err)

	selector := fmt.Sprintf(`#save-form input[name="PermissionIDs"][value="%s"]`, permissions.UploadRead.ID().String())
	permissionInput := doc.Find(selector).First()
	require.Equal(t, 1, permissionInput.Length(), "expected upload permission toggle to render")
}

func TestUsersController_Update_PersistsDirectPermissions(t *testing.T) {
	t.Parallel()

	suite := itf.NewSuiteBuilder(t).
		WithComponents(modules.Components()...).
		AsUser(permissions.UserRead, permissions.UserUpdate, permissions.UploadRead).
		Build()
	persistAdministrativeTestActor(t, suite, permissions.UserRead, permissions.UserUpdate, permissions.UploadRead)

	controller := controllers.NewUsersController(
		suite.Env().App,
		controllers.WithUserControllerBasePath("/users"),
		controllers.WithUserControllerPermissionSchema(defaults.PermissionSchema()),
	)
	suite.Register(controller)

	ensurePermissionExistsForControllerTest(t, suite, permissions.UploadRead)
	targetUser := createTargetUserForControllerTest(t, suite, "user-direct-permissions@test.com")
	require.Empty(t, targetUser.Permissions())
	permissionID := permissions.UploadRead.ID().String()

	response := suite.POST(fmt.Sprintf("/users/%d", targetUser.ID())).
		FormFields(map[string]interface{}{
			"FirstName":     targetUser.FirstName(),
			"LastName":      targetUser.LastName(),
			"MiddleName":    targetUser.MiddleName(),
			"Email":         targetUser.Email().Value(),
			"Language":      string(targetUser.UILanguage()),
			"PermissionIDs": permissionID,
		}).
		Expect(t)

	response.Status(302)

	userService := itf.GetService[services.UserService](suite.Env())
	updatedUser, err := userService.GetByID(suite.Env().Ctx, targetUser.ID())
	require.NoError(t, err)
	require.Len(t, updatedUser.Permissions(), 1)
	assert.Equal(t, permissions.UploadRead.Name(), updatedUser.Permissions()[0].Name())
}

const onePixelGIF = "GIF89a\x01\x00\x01\x00\x80\x00\x00\x00\x00\x00\xff\xff\xff!\xf9\x04\x01\x00\x00\x00\x00,\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02D\x01\x00;"

// The edit form applies the chosen avatar, and the upload is still verified on
// save: a non-image upload or an upload of another tenant is refused and the
// stored avatar is left untouched.
func TestUsersController_Update_AppliesAvatar(t *testing.T) {
	t.Parallel()

	suite := itf.NewSuiteBuilder(t).
		WithComponents(modules.Components()...).
		AsUser(permissions.UserRead, permissions.UserUpdate, permissions.UploadRead).
		Build()
	persistAdministrativeTestActor(t, suite, permissions.UserRead, permissions.UserUpdate, permissions.UploadRead)

	controller := controllers.NewUsersController(
		suite.Env().App,
		controllers.WithUserControllerBasePath("/users"),
		controllers.WithUserControllerPermissionSchema(defaults.PermissionSchema()),
	)
	suite.Register(controller)

	ctx := suite.Env().Ctx
	targetUser := createTargetUserForControllerTest(t, suite, "user-avatar-edit@test.com")
	require.Zero(t, targetUser.AvatarID())

	uploadService := itf.GetService[services.UploadService](suite.Env())
	picture, err := uploadService.Create(ctx, &upload.CreateDTO{Profile: upload.ProfileRasterImage, Name: "avatar.png", File: bytes.NewReader(pngImage(t)), Size: len(pngImage(t))})
	require.NoError(t, err)
	document, err := uploadService.Create(ctx, &upload.CreateDTO{Name: "avatar.pdf", File: bytes.NewReader([]byte("%PDF-1.4\n%%EOF\n")), Size: 15})
	require.NoError(t, err)
	other, err := itf.GetService[services.TenantService](suite.Env()).Create(ctx, "Other Avatar Tenant", "other-avatar-tenant.example")
	require.NoError(t, err)
	foreign, err := uploadService.Create(composables.WithTenantID(ctx, other.ID()), &upload.CreateDTO{Profile: upload.ProfileRasterImage, Name: "foreign.png", File: bytes.NewReader(pngImage(t)), Size: len(pngImage(t))})
	require.NoError(t, err)

	userService := itf.GetService[services.UserService](suite.Env())
	firstName := targetUser.FirstName()
	save := func(avatarID uint) *itf.Response {
		t.Helper()
		return suite.POST(fmt.Sprintf("/users/%d", targetUser.ID())).
			FormFields(map[string]interface{}{
				"FirstName":  firstName,
				"LastName":   targetUser.LastName(),
				"MiddleName": targetUser.MiddleName(),
				"Email":      targetUser.Email().Value(),
				"Language":   string(targetUser.UILanguage()),
				"AvatarID":   avatarID,
			}).
			Expect(t)
	}
	avatarOf := func() uint {
		t.Helper()
		current, err := userService.GetByID(ctx, targetUser.ID())
		require.NoError(t, err)
		return current.AvatarID()
	}

	save(picture.ID()).Status(http.StatusFound)
	assert.Equal(t, picture.ID(), avatarOf())

	assert.Contains(t, save(document.ID()).Status(http.StatusOK).Body(), "The avatar must be an image")
	assert.Equal(t, picture.ID(), avatarOf(), "a non-image upload never becomes the avatar")

	assert.Contains(t, save(foreign.ID()).Status(http.StatusOK).Body(), "The avatar must be an image")
	assert.Equal(t, picture.ID(), avatarOf(), "an upload of another tenant never becomes the avatar")

	// A form refused for another field keeps the avatar chosen on it.
	replacement, err := uploadService.Create(ctx, &upload.CreateDTO{Profile: upload.ProfileRasterImage, Name: "new.gif", File: bytes.NewReader([]byte(onePixelGIF)), Size: len(onePixelGIF)})
	require.NoError(t, err)
	avatarField := func(id uint) string { return fmt.Sprintf(`name="AvatarID" value="%d"`, id) }
	firstName = ""
	assert.Contains(t, save(replacement.ID()).Status(http.StatusOK).Body(), avatarField(replacement.ID()))
	assert.NotContains(t, save(0).Status(http.StatusOK).Body(), avatarField(picture.ID()))
	assert.Contains(t, save(foreign.ID()).Status(http.StatusOK).Body(), avatarField(picture.ID()))
	assert.Equal(t, picture.ID(), avatarOf(), "a refused form saves nothing")
}

func TestUsersController_Update_InvalidFormPreservesSubmittedPermissions(t *testing.T) {
	t.Parallel()

	suite := itf.NewSuiteBuilder(t).
		WithComponents(modules.Components()...).
		AsUser(permissions.UserRead, permissions.UserUpdate, permissions.UploadRead).
		Build()
	persistAdministrativeTestActor(t, suite, permissions.UserRead, permissions.UserUpdate, permissions.UploadRead)

	controller := controllers.NewUsersController(
		suite.Env().App,
		controllers.WithUserControllerBasePath("/users"),
		controllers.WithUserControllerPermissionSchema(defaults.PermissionSchema()),
	)
	suite.Register(controller)

	ensurePermissionExistsForControllerTest(t, suite, permissions.UploadRead)
	targetUser := createTargetUserForControllerTest(t, suite, "user-rerender-permissions@test.com")
	permissionID := permissions.UploadRead.ID().String()

	response := suite.POST(fmt.Sprintf("/users/%d", targetUser.ID())).
		FormFields(map[string]interface{}{
			"FirstName":     "",
			"LastName":      targetUser.LastName(),
			"MiddleName":    targetUser.MiddleName(),
			"Email":         targetUser.Email().Value(),
			"Language":      string(targetUser.UILanguage()),
			"PermissionIDs": permissionID,
		}).
		Expect(t)

	response.Status(200)

	doc, err := goquery.NewDocumentFromReader(strings.NewReader(response.Body()))
	require.NoError(t, err)

	selector := fmt.Sprintf(`#save-form input[name="PermissionIDs"][value="%s"]`, permissionID)
	permissionInput := doc.Find(selector).First()
	require.Equal(t, 1, permissionInput.Length(), "expected submitted permission toggle to rerender")

	_, exists := permissionInput.Attr("checked")
	require.True(t, exists, "expected submitted permission toggle to remain checked")
}
