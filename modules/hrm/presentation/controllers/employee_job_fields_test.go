package controllers_test

import (
	"fmt"
	"maps"
	"net/url"
	"strings"
	"testing"

	"github.com/iota-uz/iota-sdk/pkg/itf"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func employeeForm(e string, job url.Values) url.Values {
	form := url.Values{
		"FirstName": {e}, "LastName": {"Doe"}, "Email": {strings.ToLower(e) + "@example.com"},
		"Phone": {"+998901112233"}, "Salary": {"1000"}, "HireDate": {"2024-01-10"},
	}
	maps.Copy(form, job)
	return form
}

// jobFields reads the job fields the way a browser would submit them.
func jobFields(t *testing.T, html *itf.HTML) url.Values {
	t.Helper()
	fields := url.Values{}
	for _, node := range html.Elements("//input[@name='Position']") {
		for _, attr := range node.Attr {
			if attr.Key == "value" {
				fields.Add("Position", attr.Val)
			}
		}
	}
	for _, name := range []string{"Level", "EmploymentStatus"} {
		require.Len(t, html.Elements("//select[@name='"+name+"']"), 1, "the %s select is submitted", name)
		value := ""
		if len(html.Elements("//select[@name='"+name+"']/option[@selected]")) > 0 {
			value = html.Element("//select[@name='" + name + "']/option[@selected]").Attr("value")
		}
		fields.Set(name, value)
	}
	return fields
}

func storedPositions(t *testing.T, suite *itf.Suite, employeeID uint) []string {
	t.Helper()
	var names []string
	require.NoError(t, suite.Env().Tx.QueryRow(suite.Env().Ctx, `
		SELECT coalesce(array_agg(p.name ORDER BY p.name), '{}') FROM employee_positions ep
		JOIN positions p ON p.id = ep.position_id WHERE ep.employee_id = $1`, employeeID).Scan(&names))
	return names
}

func TestEmployeeController_JobFields_SavedOnCreateAndUpdate(t *testing.T) {
	t.Parallel()
	suite, service := setupEmployees(t)

	empty := jobFields(t, suite.GET(employeesPath+"/new").Expect(t).Status(200).HTML())
	assert.Equal(t, url.Values{"Position": {""}, "Level": {""}, "EmploymentStatus": {""}}, empty)

	job := url.Values{"Position": {"  Accountant "}, "Level": {"senior"}, "EmploymentStatus": {"part_time"}}
	suite.POST(employeesPath).Form(employeeForm("Alice", job)).Expect(t).Status(302)
	all, err := service.GetAll(suite.Env().Ctx)
	require.NoError(t, err)
	require.Len(t, all, 1)
	path := fmt.Sprintf("%s/%d", employeesPath, all[0].ID())

	page := suite.GET(path).Expect(t).Status(200).HTML()
	assert.Equal(t, url.Values{"Position": {"Accountant"}, "Level": {"senior"}, "EmploymentStatus": {"part_time"}}, jobFields(t, page))
	assert.Len(t, page.Elements("//*[@form='save-form'][@name='Position' or @name='Level' or @name='EmploymentStatus']"), 3)
	assert.Len(t, page.Elements("//datalist/option[@value='Accountant']"), 1, "positions of the tenant are suggested")

	changed := url.Values{"Position": {"Chief accountant"}, "Level": {"middle"}, "EmploymentStatus": {"full_time"}}
	suite.POST(path).Form(employeeForm("Alice", changed)).Expect(t).Status(302)
	assert.Equal(t, changed, jobFields(t, suite.GET(path).Expect(t).Status(200).HTML()))

	suite.POST(path).Form(employeeForm("Alice", nil)).Expect(t).Status(302)
	assert.Equal(t, changed, jobFields(t, suite.GET(path).Expect(t).Status(200).HTML()), "omitted fields are kept")

	suite.POST(path).Form(employeeForm("Alice", empty)).Expect(t).Status(302)
	assert.Equal(t, empty, jobFields(t, suite.GET(path).Expect(t).Status(200).HTML()), "blank fields are cleared")
	assert.Empty(t, storedPositions(t, suite, all[0].ID()))
}

func TestEmployeeController_JobFields_RefusesInvalidValues(t *testing.T) {
	t.Parallel()
	suite, service := setupEmployees(t)
	alice := createEmployee(t, suite, service, "Alice", "")

	for _, tc := range []struct{ field, value, message string }{
		{"Level", "Senior", "Level must be one of the allowed values"},
		{"EmploymentStatus", "Full time", "Employment status must be one of the allowed values"},
		{"Position", strings.Repeat("я", 256), "Position must not exceed the maximum value"},
	} {
		t.Run(tc.field, func(t *testing.T) {
			form := employeeForm("Renamed", url.Values{tc.field: {tc.value}})
			for _, path := range []string{employeesPath, fmt.Sprintf("%s/%d", employeesPath, alice.ID())} {
				html := suite.POST(path).Form(form).Expect(t).Status(200).HTML()
				errors := html.Elements("//*[@data-testid='field-error']")
				require.Len(t, errors, 1, path)
				assert.Equal(t, tc.message, strings.TrimSpace(html.Element("//*[@data-testid='field-error']").Text()))
			}
		})
	}
	all, err := service.GetAll(suite.Env().Ctx)
	require.NoError(t, err)
	require.Len(t, all, 1, "nothing is created")
	assert.Equal(t, "Alice", all[0].FirstName(), "nothing is updated")
}

func TestEmployeeController_JobFields_KeepsSeveralPositions(t *testing.T) {
	t.Parallel()
	suite, service := setupEmployees(t)
	alice := createEmployee(t, suite, service, "Alice", "")
	_, err := suite.Env().Tx.Exec(suite.Env().Ctx, `
		WITH p AS (INSERT INTO positions (tenant_id, name) SELECT $1::uuid, unnest($2::text[]) RETURNING id)
		INSERT INTO employee_positions (employee_id, position_id) SELECT $3, id FROM p`,
		suite.Env().TenantID(), []string{"Driver", " Cashier", "Cashier"}, alice.ID())
	require.NoError(t, err)
	path := fmt.Sprintf("%s/%d", employeesPath, alice.ID())

	shown := jobFields(t, suite.GET(path).Expect(t).Status(200).HTML())
	assert.ElementsMatch(t, []string{"Driver", " Cashier", "Cashier"}, shown["Position"])
	suite.POST(path).Form(employeeForm("Alice", shown)).Expect(t).Status(302)
	assert.ElementsMatch(t, []string{"Driver", " Cashier", "Cashier"}, storedPositions(t, suite, alice.ID()), "an unchanged form keeps every position")

	suite.POST(path).Form(employeeForm("Alice", url.Values{"Position": {"Driver", "Courier", ""}})).Expect(t).Status(302)
	assert.Equal(t, []string{"Courier", "Driver"}, storedPositions(t, suite, alice.ID()), "the submitted positions replace the stored ones")
}

// Names that differ only in spaces are different positions, and names typed
// before the form existed may hold any space or no timestamps.
func TestEmployeeController_JobFields_UnusualPositionNames(t *testing.T) {
	t.Parallel()
	suite, service := setupEmployees(t)
	alice := createEmployee(t, suite, service, "Alice", "")
	_, err := suite.Env().Tx.Exec(suite.Env().Ctx, `
		WITH p AS (INSERT INTO positions (tenant_id, name, created_at, updated_at) SELECT $1::uuid, unnest($2::text[]), NULL, NULL RETURNING id)
		INSERT INTO employee_positions (employee_id, position_id) SELECT $3, id FROM p`,
		suite.Env().TenantID(), []string{" Cashier", "Cashier", "Senior\nDriver", "  "}, alice.ID())
	require.NoError(t, err)
	_, err = suite.Env().Tx.Exec(suite.Env().Ctx, `INSERT INTO positions (tenant_id, name) SELECT $1::uuid, unnest($2::text[])`,
		suite.Env().TenantID(), []string{"Clerk\t", "Courier\u00a0"})
	require.NoError(t, err)
	path := fmt.Sprintf("%s/%d", employeesPath, alice.ID())
	suite.GET(employeesPath).Expect(t).Status(200)

	shown := jobFields(t, suite.GET(path).Expect(t).Status(200).HTML())
	for i, name := range shown["Position"] {
		shown["Position"][i] = strings.ReplaceAll(name, "\n", "") // as a browser does
	}
	suite.POST(path).Form(employeeForm("Alice", shown)).Expect(t).Status(302)
	assert.ElementsMatch(t, []string{" Cashier", "Cashier", "Senior\nDriver", "  "}, storedPositions(t, suite, alice.ID()))

	suite.POST(path).Form(employeeForm("Alice", url.Values{"Position": {"", "Cashier"}})).Expect(t).Status(302)
	assert.Equal(t, []string{"Cashier"}, storedPositions(t, suite, alice.ID()), "a cleared input removes its position")

	suite.POST(path).Form(employeeForm("Alice", url.Values{"Position": {"Clerk", "Courier"}})).Expect(t).Status(302)
	assert.ElementsMatch(t, []string{"Clerk\t", "Courier\u00a0"}, storedPositions(t, suite, alice.ID()), "a suggested name uses the stored position")
}

func TestEmployeeController_JobFields_NeverUsesPositionOfAnotherTenant(t *testing.T) {
	t.Parallel()
	suite, service := setupEmployees(t)
	alice := createEmployee(t, suite, service, "Alice", "")
	other, err := itf.CreateTestTenant(suite.Env().Ctx, suite.Env().Pool)
	require.NoError(t, err)
	_, err = suite.Env().Tx.Exec(suite.Env().Ctx, `INSERT INTO positions (tenant_id, name) VALUES ($1, 'Lawyer')`, other.ID)
	require.NoError(t, err)
	path := fmt.Sprintf("%s/%d", employeesPath, alice.ID())

	page := suite.GET(path).Expect(t).Status(200).HTML()
	assert.Empty(t, page.Elements("//datalist/option[@value='Lawyer']"))
	suite.POST(path).Form(employeeForm("Alice", url.Values{"Position": {"Lawyer"}})).Expect(t).Status(302)

	var own, foreign int
	require.NoError(t, suite.Env().Tx.QueryRow(suite.Env().Ctx, `
		SELECT count(*) FILTER (WHERE p.tenant_id = $1), count(*) FILTER (WHERE p.tenant_id <> $1)
		FROM employee_positions ep JOIN positions p ON p.id = ep.position_id WHERE ep.employee_id = $2`,
		suite.Env().TenantID(), alice.ID()).Scan(&own, &foreign))
	assert.Equal(t, 1, own)
	assert.Zero(t, foreign)
}
