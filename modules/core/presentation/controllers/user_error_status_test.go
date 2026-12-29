package controllers_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/iota-uz/iota-sdk/modules"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/controllers"
	"github.com/iota-uz/iota-sdk/pkg/accessrequest"
	"github.com/iota-uz/iota-sdk/pkg/defaults"
	"github.com/iota-uz/iota-sdk/pkg/itf"
)

type userRequest struct {
	name   string
	method string
	path   string
	form   map[string]any
	htmx   bool
	// denied is the actor's permissions when the operation must be refused.
	denied []permission.Permission
}

func userRequests() []userRequest {
	valid := map[string]any{"FirstName": "A", "LastName": "B", "Email": "status@test.com", "Language": "en"}
	return []userRequest{
		{name: "card", method: http.MethodGet},
		{name: "edit", method: http.MethodGet, path: "/edit"},
		{name: "block drawer without block right", method: http.MethodGet, path: "/block/drawer", htmx: true,
			denied: []permission.Permission{permissions.UserRead}},
		{name: "block drawer without read right", method: http.MethodGet, path: "/block/drawer", htmx: true,
			denied: []permission.Permission{permissions.UserUpdateBlockStatus}},
		{name: "block", method: http.MethodPost, path: "/block", htmx: true, form: map[string]any{"BlockReason": "Reason"},
			denied: []permission.Permission{permissions.UserRead}},
		{name: "block with an invalid reason", method: http.MethodPost, path: "/block", htmx: true, form: map[string]any{"BlockReason": ""},
			denied: []permission.Permission{permissions.UserUpdateBlockStatus}},
		{name: "unblock", method: http.MethodPost, path: "/unblock", htmx: true,
			denied: []permission.Permission{permissions.UserRead}},
		{name: "temporary password", method: http.MethodPost, path: "/temporary-password", htmx: true,
			denied: []permission.Permission{permissions.UserRead}},
		{name: "sessions without session right", method: http.MethodGet, path: "/sessions", htmx: true,
			denied: []permission.Permission{permissions.UserRead}},
		{name: "sessions without read right", method: http.MethodGet, path: "/sessions", htmx: true,
			denied: []permission.Permission{permissions.SessionRead}},
		{name: "revoke session", method: http.MethodDelete, path: "/sessions/unknown", htmx: true,
			denied: []permission.Permission{permissions.UserRead}},
		{name: "update without update right", method: http.MethodPost, htmx: true, form: valid,
			denied: []permission.Permission{permissions.UserRead}},
		{name: "update with an invalid form", method: http.MethodPost, htmx: true, form: map[string]any{"FirstName": ""},
			denied: []permission.Permission{permissions.UserUpdate}},
	}
}

func (u userRequest) send(t *testing.T, suite *itf.Suite, id uint) *itf.Response {
	t.Helper()
	path := fmt.Sprintf("/users/%d%s", id, u.path)
	var request *itf.Request
	switch u.method {
	case http.MethodPost:
		request = suite.POST(path).FormFields(u.form)
	case http.MethodDelete:
		request = suite.DELETE(path)
	default:
		request = suite.GET(path)
	}
	if u.htmx {
		request = request.HTMX()
	}
	return request.Expect(t)
}

func newUserStatusSuite(t *testing.T, perms ...permission.Permission) *itf.Suite {
	t.Helper()
	suite := itf.NewSuiteBuilder(t).WithComponents(modules.Components()...).AsUser(perms...).Build()
	persistAdministrativeTestActor(t, suite, perms...)
	suite.Register(controllers.NewUsersController(suite.Env().App,
		controllers.WithUserControllerBasePath("/users"),
		controllers.WithUserControllerPermissionSchema(defaults.PermissionSchema()),
	))
	return suite
}

func TestUsersController_MissingPermissionShowsTheRefusalScreen(t *testing.T) {
	t.Parallel()

	for _, request := range userRequests() {
		t.Run(request.name, func(t *testing.T) {
			t.Parallel()
			suite := newUserStatusSuite(t, request.denied...)
			target := createTargetUserForControllerTest(t, suite, "refusal-target@test.com")

			response := request.send(t, suite, target.ID())

			response.Status(http.StatusForbidden)
			kind := "page"
			if request.htmx {
				kind = "fragment"
			}
			assert.Equal(t, kind, response.Header(accessrequest.DeniedHeader))
		})
	}
}

func TestUsersController_MissingUserIsNotFound(t *testing.T) {
	t.Parallel()

	suite := newUserStatusSuite(t, permissions.UserRead, permissions.UserUpdate, permissions.UserUpdateBlockStatus,
		permissions.UserDelete, permissions.SessionRead, permissions.SessionDelete)
	requests := append(userRequests(), userRequest{name: "delete", method: http.MethodDelete, htmx: true})
	for _, request := range requests {
		t.Run(request.name, func(t *testing.T) {
			request.send(t, suite, 99999).Status(http.StatusNotFound)
		})
	}
}

func TestUsersController_UnblockingAnActiveUserIsAConflict(t *testing.T) {
	t.Parallel()

	suite := newUserStatusSuite(t, permissions.UserRead, permissions.UserUpdateBlockStatus)
	target := createTargetUserForControllerTest(t, suite, "active-target@test.com")

	suite.POST(fmt.Sprintf("/users/%d/unblock", target.ID())).HTMX().Expect(t).Status(http.StatusConflict)
}
