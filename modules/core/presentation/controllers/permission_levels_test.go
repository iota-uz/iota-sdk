package controllers_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/role"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/controllers"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/viewmodels"
	"github.com/iota-uz/iota-sdk/pkg/itf"
	"github.com/iota-uz/iota-sdk/pkg/rbac"
)

func testPermission(name, resource string) permission.Permission {
	return permission.New(
		permission.WithID(uuid.NewSHA1(uuid.NameSpaceOID, []byte(name))),
		permission.WithName(name),
		permission.WithResource(permission.Resource(resource)),
		permission.WithAction(permission.Action(name)),
		permission.WithModifier(permission.ModifierAll),
	)
}

var (
	clientRead   = testPermission("client.read", "client")
	clientCreate = testPermission("client.create", "client")
	clientDelete = testPermission("client.delete", "client")
)

func clientLevels() []rbac.PermissionSet {
	return rbac.AccessLevels(
		rbac.PermissionSection{Key: "clients", Label: "Clients"},
		rbac.PermissionSet{
			Key: "client_view", Label: "View clients", Module: "CRM",
			Permissions: []permission.Permission{clientRead},
			Links:       []rbac.PermissionLink{{Label: "CRM → Clients", URL: "/clients"}},
		},
		rbac.PermissionSet{
			Key: "client_manage", Label: "Manage clients", Module: "CRM",
			Permissions: []permission.Permission{clientCreate, clientDelete},
			Links: []rbac.PermissionLink{
				{Label: "CRM → Clients", URL: "/clients"},
				{Label: "CRM → Clients", URL: "/clients", Hint: "the Create button"},
			},
		},
	)
}

func onlySets(t *testing.T, schema *rbac.PermissionSchema, selected ...permission.Permission) []*viewmodels.PermissionSetItem {
	t.Helper()
	groups := controllers.BuildModulePermissionGroups(schema, selected...)
	require.Len(t, groups, 1)
	require.Len(t, groups[0].ResourceGroups, 1)
	return groups[0].ResourceGroups[0].PermissionSets
}

func TestBuildModulePermissionGroups_AccessState(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		selected []permission.Permission
		state    string
	}{
		{"nothing", nil, viewmodels.AccessNone},
		{"view", []permission.Permission{clientRead}, viewmodels.AccessView},
		{"manage includes view", []permission.Permission{clientRead, clientCreate, clientDelete}, viewmodels.AccessManage},
		{"manage without view", []permission.Permission{clientCreate, clientDelete}, viewmodels.AccessPartial},
		{"view and a part of manage", []permission.Permission{clientRead, clientCreate}, viewmodels.AccessPartial},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			sets := onlySets(t, &rbac.PermissionSchema{Sets: clientLevels()}, tc.selected...)
			require.Len(t, sets, 1, "the pair is one control")
			levels := sets[0].Levels
			require.NotNil(t, levels)
			assert.Equal(t, tc.state, levels.State)
			assert.Equal(t, len(tc.selected), levels.Granted)
			assert.Equal(t, 3, levels.Total)
			assert.Len(t, sets[0].Links, 2, "equal links of the two sets are shown once")
		})
	}
}

func TestBuildModulePermissionGroups_KeepsTogglesWithoutAPair(t *testing.T) {
	t.Parallel()

	plain := clientLevels()
	for i := range plain {
		plain[i].Section, plain[i].Level = nil, ""
	}
	otherModule := clientLevels()
	otherModule[1].Module = "Finance"
	addsNothing := clientLevels()
	addsNothing[1].Permissions = []permission.Permission{clientRead}

	for name, sets := range map[string][]rbac.PermissionSet{
		"no section":          plain,
		"view only":           clientLevels()[:1],
		"manage only":         clientLevels()[1:],
		"different modules":   otherModule,
		"manage adds nothing": addsNothing,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			shown := 0
			for _, module := range controllers.BuildModulePermissionGroups(&rbac.PermissionSchema{Sets: sets}) {
				for _, resource := range module.ResourceGroups {
					for _, set := range resource.PermissionSets {
						assert.Nil(t, set.Levels)
						shown++
					}
				}
			}
			assert.Equal(t, len(sets), shown)
		})
	}
}

func TestBuildModulePermissionGroups_RepeatedLevelStaysAToggle(t *testing.T) {
	t.Parallel()

	sets := clientLevels()
	extra := sets[1]
	extra.Key = "client_manage_again"
	items := onlySets(t, &rbac.PermissionSchema{Sets: append(sets, extra)})
	require.Len(t, items, 2)
	assert.NotNil(t, items[0].Levels)
	assert.Nil(t, items[1].Levels)
	assert.Equal(t, "client_manage_again", items[1].Key)
}

func TestBuildModulePermissionGroups_RepeatedPermissionIsShownOnce(t *testing.T) {
	t.Parallel()

	sets := clientLevels()
	sets[0].Permissions = []permission.Permission{clientRead, clientRead}
	sets[1].Permissions = []permission.Permission{clientCreate, clientRead, clientCreate}
	toggle := rbac.PermissionSet{
		Key: "client_delete", Label: "Delete clients", Module: "CRM",
		Permissions: []permission.Permission{clientDelete, clientDelete},
	}
	items := onlySets(t, &rbac.PermissionSchema{Sets: append(sets, toggle)}, clientRead)
	require.Len(t, items, 2)
	assert.Equal(t, viewmodels.AccessView, items[0].Levels.State)
	assert.Equal(t, 1, items[0].Levels.Granted)
	assert.Equal(t, 2, items[0].Levels.Total)
	assert.Len(t, items[0].Permissions, 2)
	assert.Len(t, items[1].Permissions, 1)
}

// roleSchema offers users as access levels where manage does not repeat the
// read permission, and roles as a plain toggle.
func roleSchema() *rbac.PermissionSchema {
	return &rbac.PermissionSchema{Sets: append(
		rbac.AccessLevels(
			rbac.PermissionSection{Key: "users", Label: "Users"},
			rbac.PermissionSet{
				Key: "user_view", Label: "View users", Module: "Core",
				Permissions: []permission.Permission{permissions.UserRead},
				Links:       []rbac.PermissionLink{{Label: "Administration → Users", URL: "/users"}},
			},
			rbac.PermissionSet{
				Key: "user_manage", Label: "Manage users", Module: "Core",
				Permissions: []permission.Permission{permissions.UserUpdate, permissions.UserDelete},
				Links:       []rbac.PermissionLink{{Label: "Guide", URL: "https://example.com/guide", Hint: "chapter 2"}},
			},
		),
		rbac.PermissionSet{
			Key: "role_view", Label: "View roles", Module: "Core",
			Permissions: []permission.Permission{permissions.RoleRead},
			Links:       []rbac.PermissionLink{{Label: "Administration → Roles", URL: "/roles"}},
		},
	)}
}

func roleSuite(t *testing.T, actorPermissions ...permission.Permission) *itf.Suite {
	t.Helper()
	suite := itf.NewSuiteBuilder(t).
		WithComponents(modules.Components()...).
		AsUser(actorPermissions...).
		Build()
	persistAdministrativeTestActor(t, suite, actorPermissions...)
	actor, err := persistence.NewUserRepository(persistence.NewUploadRepository()).
		GetByID(suite.Env().Ctx, suite.Env().User.ID())
	require.NoError(t, err)
	suite.AsUser(actor)
	suite.Register(controllers.NewRolesController(&controllers.RolesControllerOptions{
		BasePath: "/roles", PermissionSchema: roleSchema(),
	}))
	return suite
}

func openEditor(t *testing.T, suite *itf.Suite, path string) *goquery.Document {
	t.Helper()
	response := suite.GET(path).Expect(t).Status(200)
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(response.Body()))
	require.NoError(t, err)
	return doc
}

// submittedFields returns what a browser would post for the untouched form.
func submittedFields(doc *goquery.Document) map[string]interface{} {
	fields := map[string]interface{}{
		"Name":        doc.Find(`[name="Name"]`).AttrOr("value", ""),
		"Description": doc.Find(`[name="Description"]`).Text(),
	}
	doc.Find(`#save-form input[type="checkbox"][checked]`).Each(func(_ int, input *goquery.Selection) {
		fields[input.AttrOr("name", "")] = "on"
	})
	return fields
}

func createRole(t *testing.T, suite *itf.Suite, held ...permission.Permission) role.Role {
	t.Helper()
	created, err := persistence.NewRoleRepository().Create(
		suite.Env().Ctx,
		role.New(t.Name()+uuid.NewString(), role.WithDescription("Access levels"), role.WithPermissions(held)),
	)
	require.NoError(t, err)
	return created
}

func storedPermissions(t *testing.T, suite *itf.Suite, id uint) []string {
	t.Helper()
	stored, err := persistence.NewRoleRepository().GetByID(suite.Env().Ctx, id)
	require.NoError(t, err)
	return names(stored.Permissions())
}

func names(held []permission.Permission) []string {
	result := make([]string, 0, len(held))
	for _, p := range held {
		result = append(result, p.Name())
	}
	return result
}

func TestRolesController_SavingAnUntouchedRoleKeepsItsPermissions(t *testing.T) {
	t.Parallel()

	actor := []permission.Permission{
		permissions.RoleRead, permissions.RoleUpdate,
		permissions.UserRead, permissions.UserUpdate, permissions.UserDelete,
		permissions.GroupRead,
	}
	suite := roleSuite(t, actor...)

	for _, tc := range []struct {
		name  string
		held  []permission.Permission
		state string
	}{
		{"none", nil, viewmodels.AccessNone},
		{"view", []permission.Permission{permissions.UserRead}, viewmodels.AccessView},
		{"manage", []permission.Permission{permissions.UserRead, permissions.UserUpdate, permissions.UserDelete}, viewmodels.AccessManage},
		{"manage without view", []permission.Permission{permissions.UserUpdate, permissions.UserDelete}, viewmodels.AccessPartial},
		{"part of manage", []permission.Permission{permissions.UserRead, permissions.UserDelete, permissions.RoleRead}, viewmodels.AccessPartial},
		{"permission missing from the schema", []permission.Permission{permissions.UserRead, permissions.GroupRead}, viewmodels.AccessView},
	} {
		t.Run(tc.name, func(t *testing.T) {
			created := createRole(t, suite, tc.held...)
			path := fmt.Sprintf("/roles/%d", created.ID())

			doc := openEditor(t, suite, path)
			chosen := doc.Find(`[data-test-id="access-level-users"] input[data-access-level][checked]`)
			if tc.state == viewmodels.AccessPartial {
				assert.Zero(t, chosen.Length(), "a partial state is none of the levels")
			} else {
				assert.Equal(t, tc.state, chosen.AttrOr("value", ""))
			}
			badge := doc.Find(`[data-test-id="access-partial"]`)
			assert.Equal(t, tc.state != viewmodels.AccessPartial, strings.Contains(badge.AttrOr("style", ""), "none"))
			hidden := doc.Find(`[data-test-id="role-kept-permissions"]`)
			assert.Equal(t, tc.name == "permission missing from the schema", hidden.Length() == 1)

			suite.POST(path).FormFields(submittedFields(doc)).Assert(t).ExpectStatus(302)
			assert.ElementsMatch(t, names(tc.held), storedPermissions(t, suite, created.ID()))
		})
	}
}

func TestRolesController_LinksStayOutsideTheControls(t *testing.T) {
	t.Parallel()

	suite := roleSuite(t,
		permissions.RoleRead, permissions.RoleCreate,
		permissions.UserRead, permissions.UserUpdate, permissions.UserDelete,
	)
	doc := openEditor(t, suite, "/roles/new")

	links := doc.Find(`[data-test-id="permission-links"] a`)
	var addresses []string
	links.Each(func(_ int, link *goquery.Selection) {
		addresses = append(addresses, link.AttrOr("href", ""))
		assert.Equal(t, "_blank", link.AttrOr("target", ""))
		assert.Contains(t, link.AttrOr("rel", ""), "noopener")
		assert.Zero(t, link.Closest("label, button, summary").Length(), "a link must not operate a control")
	})
	assert.ElementsMatch(t, []string{"/users", "https://example.com/guide", "/roles"}, addresses)
	assert.Contains(t, doc.Find(`[data-test-id="permission-links"]`).Text(), "chapter 2")
	doc.Find("input[data-access-level]").Each(func(_ int, radio *goquery.Selection) {
		assert.Zero(t, doc.Find("#"+radio.AttrOr("form", "")).Length(), "the radios are not submitted")
	})
}

// An actor who holds only a part of a level cannot choose it, does not see the
// permissions they lack, and cannot grant them with a forged request.
func TestRolesController_LevelAboveTheActorIsRefused(t *testing.T) {
	t.Parallel()

	suite := roleSuite(t,
		permissions.RoleRead, permissions.RoleCreate, permissions.RoleUpdate,
		permissions.UserRead, permissions.UserUpdate,
	)
	require.NoError(t, persistence.NewPermissionRepository().Save(suite.Env().Ctx, permissions.UserDelete))

	doc := openEditor(t, suite, "/roles/new")
	section := doc.Find(`[data-test-id="access-level-users"]`)
	assert.Equal(t, 1, section.Find(`input[value="manage"][disabled]`).Length())
	assert.Zero(t, section.Find(`input[value="view"][disabled]`).Length())
	assert.Equal(t, 1, section.Find(`[data-test-id="access-hidden"]`).Length())
	html, err := doc.Html()
	require.NoError(t, err)
	assert.NotContains(t, html, permissions.UserDelete.ID().String())

	created := createRole(t, suite, permissions.UserRead)
	fields := submittedFields(openEditor(t, suite, fmt.Sprintf("/roles/%d", created.ID())))
	fields[fmt.Sprintf("Permissions[%s]", permissions.UserDelete.ID())] = "on"
	suite.POST(fmt.Sprintf("/roles/%d", created.ID())).HTMX().FormFields(fields).Assert(t).ExpectStatus(403)
	assert.Equal(t, []string{permissions.UserRead.Name()}, storedPermissions(t, suite, created.ID()))
}

// A role the actor may only look at shows its real level, although the
// permissions the actor lacks are not listed.
func TestRolesController_ReadOnlyRoleShowsItsRealLevel(t *testing.T) {
	t.Parallel()

	suite := roleSuite(t, permissions.RoleRead, permissions.RoleUpdate, permissions.UserRead)
	for _, p := range []permission.Permission{permissions.UserUpdate, permissions.UserDelete} {
		require.NoError(t, persistence.NewPermissionRepository().Save(suite.Env().Ctx, p))
	}
	created := createRole(t, suite, permissions.UserRead, permissions.UserUpdate, permissions.UserDelete)

	doc := openEditor(t, suite, fmt.Sprintf("/roles/%d", created.ID()))
	assert.Equal(t, 1, doc.Find(`[data-test-id="role-read-only"]`).Length())
	chosen := doc.Find(`[data-test-id="access-level-users"] input[data-access-level][checked]`)
	assert.Equal(t, viewmodels.AccessManage, chosen.AttrOr("value", ""))
	section := doc.Find(`[data-test-id="access-level-users"]`)
	assert.Contains(t, section.AttrOr("x-data", ""), `"hidden":{"manage":2,"view":0}`, "the script keeps counting them")
	assert.Empty(t, section.AttrOr("data-permission-missing", ""))

	// Here the unlisted permissions are not granted, so Manage is incomplete.
	viewer := createRole(t, suite, permissions.UserRead)
	section = openEditor(t, suite, fmt.Sprintf("/roles/%d", viewer.ID())).Find(`[data-test-id="access-level-users"]`)
	assert.Contains(t, section.AttrOr("x-data", ""), `"hidden":{"manage":0,"view":0}`)
	assert.Equal(t, viewmodels.AccessManage, section.AttrOr("data-permission-missing", ""))
}
