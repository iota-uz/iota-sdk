package controllers_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"

	"github.com/iota-uz/iota-sdk/modules/core"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	corepermissions "github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/controllers"
	pkgaccess "github.com/iota-uz/iota-sdk/pkg/accessrequest"
	"github.com/iota-uz/iota-sdk/pkg/accessrequest/accessrequesttest"
	"github.com/iota-uz/iota-sdk/pkg/itf"
	"github.com/iota-uz/iota-sdk/pkg/rbac"
)

// crudAccessSuite serves a CRUD list whose read, create, update and delete
// need User.Read, User.Create, User.Update and User.Delete, for a user holding
// perms, in a host that lets the user request all of them when withHost.
func crudAccessSuite(t *testing.T, withHost bool, perms ...permission.Permission) (*itf.Suite, exportEntity) {
	t.Helper()
	viewer := user.New("Test", "User", internet.MustParseEmail("crud-access@example.com"), user.UILanguageEN,
		user.WithPermissions(perms))
	suite := itf.NewSuiteBuilder(t).WithComponents(core.NewComponent(&core.ModuleOptions{
		PermissionSchema: &rbac.PermissionSchema{Sets: []rbac.PermissionSet{}},
	})).Build().AsUser(viewer)
	if withHost {
		// The host's Handler, as the core component installs it for a
		// Handler provided in the container.
		handler := accessRequestHostAll()
		suite.BeforeEach(func(ctx context.Context) context.Context { return pkgaccess.WithHandler(ctx, handler) })
	}
	service := seededExportService(1)
	suite.Register(controllers.NewCrudController[exportEntity](
		"/dictionary",
		newExportBuilder(service),
		controllers.WithReadPermission[exportEntity](corepermissions.UserRead),
		controllers.WithCreatePermission[exportEntity](corepermissions.UserCreate),
		controllers.WithUpdatePermission[exportEntity](corepermissions.UserUpdate),
		controllers.WithDeletePermission[exportEntity](corepermissions.UserDelete),
	))
	return suite, service.entities[0]
}

func accessRequestHostAll() pkgaccess.Handler {
	return accessrequesttest.New().Allow(
		pkgaccess.ForPermission(corepermissions.UserCreate),
		pkgaccess.ForPermission(corepermissions.UserUpdate),
		pkgaccess.ForPermission(corepermissions.UserDelete),
	)
}

// The CRUD list and its details drawer show Create, Edit and Delete only to
// a user who may perform them. A user who may only read gets the same locked
// request control in the list and in the drawer, and no URL of the
// operations; without a host the operations are hidden.
func TestCrudListGuardsStandardActionsLikeTheDrawer(t *testing.T) {
	read := []permission.Permission{corepermissions.UserRead}
	update := []permission.Permission{corepermissions.UserRead, corepermissions.UserUpdate}
	all := []permission.Permission{corepermissions.UserRead, corepermissions.UserCreate, corepermissions.UserUpdate, corepermissions.UserDelete}
	for _, tc := range []struct {
		name                         string
		withHost                     bool
		perms                        []permission.Permission
		create, edit, delete, locked bool
	}{
		{name: "read only with host", withHost: true, perms: read, locked: true},
		{name: "read only without host", perms: read},
		{name: "read and update with host", withHost: true, perms: update, edit: true, locked: true},
		{name: "all permissions", withHost: true, perms: all, create: true, edit: true, delete: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			suite, entity := crudAccessSuite(t, tc.withHost, tc.perms...)

			list := suite.GET("/dictionary").Expect(t).Status(http.StatusOK).Body()
			drawer := suite.GET(fmt.Sprintf("/dictionary/%s/details", entity.ID)).HTMX().
				Expect(t).Status(http.StatusOK).Body()

			// The fixture service answers the drawer with a zero entity.
			for name, id := range map[string]string{"list": entity.ID.String(), "drawer": uuid.Nil.String()} {
				body := list
				if name == "drawer" {
					body = drawer
				}
				editURL := fmt.Sprintf(`href="/dictionary/%s/edit"`, id)
				deleteURL := fmt.Sprintf(`hx-delete="/dictionary/%s"`, id)
				if tc.edit {
					assert.Contains(t, body, editURL, name)
					assert.NotContains(t, body, `data-access-locked="User.Update"`, name)
				} else {
					assert.NotContains(t, body, editURL, "%s: no edit URL without User.Update", name)
					assert.Equal(t, tc.locked, strings.Contains(body, `data-access-locked="User.Update"`), name)
				}
				if tc.delete {
					assert.Contains(t, body, deleteURL, name)
					assert.NotContains(t, body, `data-access-locked="User.Delete"`, name)
				} else {
					assert.NotContains(t, body, deleteURL, "%s: no delete handler without User.Delete", name)
					assert.Equal(t, tc.locked, strings.Contains(body, `data-access-locked="User.Delete"`), name)
				}
			}

			if tc.create {
				assert.Contains(t, list, `href="/dictionary/new"`)
				return
			}
			assert.NotContains(t, list, "/dictionary/new", "no create URL without User.Create")
			assert.Equal(t, tc.locked, strings.Contains(list, `data-access-locked="User.Create"`))
		})
	}
}
