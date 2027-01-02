package persistence_test

import (
	"context"
	"testing"
	"time"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/currency"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/tax"
	corepersistence "github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/hrm/domain/aggregates/employee"
	"github.com/iota-uz/iota-sdk/modules/hrm/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/itf"
	"github.com/iota-uz/iota-sdk/pkg/money"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func createSearchEmployee(
	t *testing.T,
	ctx context.Context,
	repo employee.Repository,
	firstName, lastName, middleName, phone, mail string,
	resignation *time.Time,
) {
	t.Helper()

	email, err := internet.NewEmail(mail)
	require.NoError(t, err)
	_, err = repo.Create(ctx, employee.New(
		firstName, lastName, middleName, phone, email,
		money.NewFromFloat(1000, string(currency.UsdCode)),
		tax.NilTin, tax.NilPin,
		employee.NewLanguage("", ""),
		time.Date(2024, 1, 10, 0, 0, 0, 0, time.UTC),
		employee.WithResignationDate(resignation),
	))
	require.NoError(t, err)
}

func TestEmployeeRepository_GetPaginated_FiltersByQueryWithinTenant(t *testing.T) {
	t.Parallel()
	f := setupTest(t)
	require.NoError(t, corepersistence.NewCurrencyRepository().Create(f.Ctx, currency.USD))
	repo := persistence.NewEmployeeRepository()

	resigned := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	createSearchEmployee(t, f.Ctx, repo, "Aziz", "Karimov", "Olimovich", "+998901112233", "aziz@example.com", nil)
	createSearchEmployee(t, f.Ctx, repo, "Dilnoza", "Rustamova", "Bahromovna", "+998904445566", "dilnoza@example.com", &resigned)
	createSearchEmployee(t, f.Ctx, repo, "Bobur", "Saidov", "", "", "bobur@example.com", nil)

	otherTenant, err := itf.CreateTestTenant(f.Ctx, f.Pool)
	require.NoError(t, err)
	otherCtx := composables.WithTenantID(f.Ctx, otherTenant.ID)
	createSearchEmployee(t, otherCtx, repo, "Aziz", "Karimov", "Olimovich", "+998901112233", "aziz.other@example.com", nil)
	createSearchEmployee(t, otherCtx, repo, "Nodir", "OtherLast", "OtherMiddle", "+998909998877", "nodir.other@example.com", nil)

	allTenantNames := []string{"Aziz", "Dilnoza", "Bobur"}

	for _, tc := range []struct {
		name   string
		params employee.FindParams
		want   []string
	}{
		{"empty query", employee.FindParams{}, allTenantNames},
		{"whitespace query", employee.FindParams{Query: "   "}, allTenantNames},
		{"first name partial case-insensitive", employee.FindParams{Query: "  AZI "}, []string{"Aziz"}},
		{"last name partial", employee.FindParams{Query: "rustam"}, []string{"Dilnoza"}},
		{"middle name partial with null siblings", employee.FindParams{Query: "olim"}, []string{"Aziz"}},
		{"full name", employee.FindParams{Query: "Aziz Karimov"}, []string{"Aziz"}},
		{"email partial", employee.FindParams{Query: "bobur@example"}, []string{"Bobur"}},
		{"phone partial with null siblings", employee.FindParams{Query: "4445566"}, []string{"Dilnoza"}},
		{"combined with active status", employee.FindParams{Query: "aziz", Status: employee.StatusActive}, []string{"Aziz"}},
		{"combined with former status excludes active match", employee.FindParams{Query: "aziz", Status: employee.StatusFormer}, nil},
		{"combined with former status matches former", employee.FindParams{Query: "rustam", Status: employee.StatusFormer}, []string{"Dilnoza"}},
		{"other tenant last name does not leak", employee.FindParams{Query: "OtherLast"}, nil},
		{"other tenant middle name does not leak", employee.FindParams{Query: "OtherMiddle"}, nil},
		{"other tenant email does not leak", employee.FindParams{Query: "nodir.other"}, nil},
		{"other tenant phone does not leak", employee.FindParams{Query: "9998877"}, nil},
		{"no match", employee.FindParams{Query: "nonexistent"}, nil},
		{"explicit allowed field matches column", employee.FindParams{Query: "karim", Field: "last_name"}, []string{"Aziz"}},
		{"explicit allowed field skips other columns", employee.FindParams{Query: "karim", Field: "first_name"}, nil},
		{"explicit allowed middle_name field", employee.FindParams{Query: "bahrom", Field: "middle_name"}, []string{"Dilnoza"}},
		{"explicit allowed email field", employee.FindParams{Query: "bobur@", Field: "email"}, []string{"Bobur"}},
		{"explicit allowed phone field", employee.FindParams{Query: "1112233", Field: "phone"}, []string{"Aziz"}},
		{"unknown field is ignored", employee.FindParams{Query: "9999", Field: "salary"}, allTenantNames},
		{"unsafe field expression is ignored", employee.FindParams{Query: "aziz", Field: "first_name) OR (1=1"}, allTenantNames},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := repo.GetPaginated(f.Ctx, &tc.params)
			require.NoError(t, err)
			assert.ElementsMatch(t, tc.want, firstNames(got))
		})
	}
}
