package controllers_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/hrm/domain/aggregates/employee"
	"github.com/iota-uz/iota-sdk/modules/hrm/permissions"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/itf"
)

func TestEmployeeController_NeedsEmployeePermissions(t *testing.T) {
	t.Parallel()
	suite, service := setupEmployees(t)
	alice := createEmployee(t, suite, service, "Alice", "")
	path := fmt.Sprintf("%s/%d", employeesPath, alice.ID())
	change := map[string]interface{}{"FirstName": "Mallory"}

	suite.AsUser(itf.User())
	for _, request := range []*itf.Request{
		suite.GET(employeesPath),
		suite.GET(path),
		suite.GET(employeesPath + "/new"),
		suite.POST(employeesPath).FormFields(change),
		suite.POST(path).FormFields(change),
		suite.DELETE(path),
	} {
		request.Expect(t).Status(http.StatusForbidden)
	}

	suite.AsUser(itf.User(permissions.EmployeeRead))
	suite.GET(employeesPath).Expect(t).Status(http.StatusOK).Contains("Alice").NotContains(employeesPath + "/new")
	suite.GET(path).Expect(t).Status(http.StatusOK).NotContains(`id="save-form"`).NotContains(`id="delete-form"`)
	suite.POST(path).FormFields(change).Expect(t).Status(http.StatusForbidden)
	suite.DELETE(path).Expect(t).Status(http.StatusForbidden)

	suite.AsUser(itf.User(permissions.Permissions...))
	suite.GET(employeesPath).Expect(t).Status(http.StatusOK).Contains(employeesPath + "/new")
	suite.GET(path).Expect(t).Status(http.StatusOK).Contains(`id="save-form"`).Contains(`id="delete-form"`)
	suite.DELETE(path).Expect(t)
	_, err := service.GetByID(suite.Env().Ctx, alice.ID())
	require.Error(t, err)
}

func TestEmployeeService_NeedsEmployeePermissions(t *testing.T) {
	t.Parallel()
	suite, service := setupEmployees(t)
	alice := createEmployee(t, suite, service, "Alice", "")
	ctx := composables.WithUser(suite.Env().Ctx, itf.User())

	_, err := service.Count(ctx)
	require.ErrorIs(t, err, composables.ErrForbidden)
	_, err = service.GetAll(ctx)
	require.ErrorIs(t, err, composables.ErrForbidden)
	_, err = service.GetByID(ctx, alice.ID())
	require.ErrorIs(t, err, composables.ErrForbidden)
	_, err = service.GetPaginated(ctx, &employee.FindParams{Limit: 1})
	require.ErrorIs(t, err, composables.ErrForbidden)
	require.ErrorIs(t, service.Create(ctx, &employee.CreateDTO{}), composables.ErrForbidden)
	require.ErrorIs(t, service.Update(ctx, alice.ID(), &employee.UpdateDTO{}), composables.ErrForbidden)
	_, err = service.Delete(ctx, alice.ID())
	require.ErrorIs(t, err, composables.ErrForbidden)
}
