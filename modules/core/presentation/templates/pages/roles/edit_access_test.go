package roles

import (
	"bytes"
	"context"
	"io"
	"net/url"
	"testing"

	"github.com/a-h/templ"
	"github.com/iota-uz/go-i18n/v2/i18n"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/language"

	"github.com/iota-uz/iota-sdk/components/sidebar"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/viewmodels"
	pkgaccess "github.com/iota-uz/iota-sdk/pkg/accessrequest"
	"github.com/iota-uz/iota-sdk/pkg/accessrequest/accessrequesttest"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/intl"
	"github.com/iota-uz/iota-sdk/pkg/types"
)

// renderRoleEdit renders the whole role editor page for a user holding perms,
// with a host that lets the user request Role.Update and Role.Delete.
func renderRoleEdit(t *testing.T, perms ...permission.Permission) string {
	t.Helper()
	return renderRole(t, Edit, perms...)
}

func renderRole(t *testing.T, page func(*EditFormProps) templ.Component, perms ...permission.Permission) string {
	t.Helper()
	return renderRoleAs(t, page, &viewmodels.Role{ID: "7", Name: "Accountant", CanUpdate: true, CanDelete: true}, true, perms...)
}

// renderRoleAs renders page for role, for a signed-in viewer holding perms
// when signedIn, and with no user in the context otherwise.
func renderRoleAs(t *testing.T, page func(*EditFormProps) templ.Component, role *viewmodels.Role, signedIn bool, perms ...permission.Permission) string {
	t.Helper()
	bundle := i18n.NewBundle(language.English)
	_, err := bundle.LoadMessageFile("../../../locales/en.json")
	require.NoError(t, err)
	localizer := i18n.NewLocalizer(bundle, "en")
	ctx := intl.WithLocalizer(context.Background(), localizer)
	ctx = composables.WithPageCtx(ctx, types.NewPageContext(language.English, &url.URL{Path: "/roles/7"}, localizer))
	ctx = context.WithValue(ctx, constants.HeadKey, templ.ComponentFunc(func(context.Context, io.Writer) error { return nil }))
	ctx = context.WithValue(ctx, constants.SidebarPropsKey, sidebar.Props{})
	u := user.New("Test", "User", internet.MustParseEmail("test@example.com"), user.UILanguageEN, user.WithPermissions(perms))
	if signedIn {
		ctx = context.WithValue(ctx, constants.UserKey, u)
	}
	ctx = pkgaccess.WithHandler(ctx, accessrequesttest.New().Allow(
		pkgaccess.ForPermission(permissions.RoleUpdate), pkgaccess.ForPermission(permissions.RoleDelete)))

	var buf bytes.Buffer
	require.NoError(t, page(&EditFormProps{Role: role}).Render(ctx, &buf))
	return buf.String()
}

// The role editor renders the form, the handler and the dialog of an
// operation only for a user who may perform it; any other user gets the
// locked request control and no URL of the operation.
func TestRoleEditRendersOnlyPermittedOperations(t *testing.T) {
	t.Parallel()
	const (
		saveForm   = `hx-post="/roles/7"`
		deleteForm = `hx-delete="/roles/7"`
		deleteOpen = "open-delete-role-confirmation"
	)
	for _, tc := range []struct {
		name      string
		perms     []permission.Permission
		canUpdate bool
		canDelete bool
	}{
		{name: "read only", perms: []permission.Permission{permissions.RoleRead}},
		{name: "read and update", perms: []permission.Permission{permissions.RoleRead, permissions.RoleUpdate}, canUpdate: true},
		{name: "read and delete", perms: []permission.Permission{permissions.RoleRead, permissions.RoleDelete}, canDelete: true},
		{name: "all", perms: []permission.Permission{permissions.RoleRead, permissions.RoleUpdate, permissions.RoleDelete}, canUpdate: true, canDelete: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			html := renderRoleEdit(t, tc.perms...)
			assert.Contains(t, html, `value="Accountant"`, "the role stays readable")

			if tc.canUpdate {
				assert.Contains(t, html, saveForm)
				assert.Contains(t, html, `data-test-id="save-role-btn"`)
				assert.NotContains(t, html, `data-access-locked="Role.Update"`)
				assert.NotContains(t, html, `<fieldset class="min-w-0" disabled`)
			} else {
				assert.NotContains(t, html, saveForm, "no active save form without Role.Update")
				assert.NotContains(t, html, `data-test-id="save-role-btn"`)
				assert.NotContains(t, html, `<form id="save-form"`)
				assert.Contains(t, html, `data-access-locked="Role.Update"`)
				assert.Contains(t, html, "you don&#39;t have permission to change it")
				assert.Contains(t, html, `<fieldset class="min-w-0" disabled`, "the read-only fields are inert")
			}

			if tc.canDelete {
				assert.Contains(t, html, deleteForm)
				assert.Contains(t, html, deleteOpen)
				assert.NotContains(t, html, `data-access-locked="Role.Delete"`)
			} else {
				assert.NotContains(t, html, deleteForm, "no delete form without Role.Delete")
				assert.NotContains(t, html, deleteOpen, "no delete dialog without Role.Delete")
				assert.Contains(t, html, `data-access-locked="Role.Delete"`)
			}
		})
	}
}

// The fragment a validation response swaps in (EditForm) renders the Delete
// button together with its confirmation, so a permission granted while the
// editor was open works without a reload; without Role.Delete it renders
// neither.
func TestRoleEditFormFragmentCarriesPermittedConfirmation(t *testing.T) {
	t.Parallel()
	fragment := renderRole(t, EditForm, permissions.RoleRead, permissions.RoleUpdate, permissions.RoleDelete)
	assert.Contains(t, fragment, `data-test-id="delete-role-btn"`)
	assert.Contains(t, fragment, `hx-delete="/roles/7"`)
	assert.Contains(t, fragment, "open-delete-role-confirmation")
	assert.Contains(t, fragment, `hx-target="#role-editor"`, "the save form swaps the whole fragment")

	denied := renderRole(t, EditForm, permissions.RoleRead, permissions.RoleUpdate)
	assert.NotContains(t, denied, `hx-delete="/roles/7"`)
	assert.NotContains(t, denied, `"open-delete-role-confirmation"`)
}

// A role that cannot be changed (a system role, or one the viewer may not
// manage) is shown read-only whatever the viewer holds: no form, no
// confirmation and no request, since granting a permission would not make
// the operation possible.
func TestRoleEditOfAnUnchangeableRoleOffersNothing(t *testing.T) {
	t.Parallel()
	system := &viewmodels.Role{ID: "7", Name: "Admin", Type: "system"}
	for name, perms := range map[string][]permission.Permission{
		"without permissions": {permissions.RoleRead},
		"with permissions":    {permissions.RoleRead, permissions.RoleUpdate, permissions.RoleDelete},
	} {
		for page, render := range map[string]func(*EditFormProps) templ.Component{"page": Edit, "fragment": EditForm} {
			html := renderRoleAs(t, render, system, true, perms...)
			assert.Contains(t, html, `value="Admin"`, name, page)
			assert.NotContains(t, html, `hx-post="/roles/7"`, name, page)
			assert.NotContains(t, html, `hx-delete="/roles/7"`, name, page)
			assert.NotContains(t, html, "open-delete-role-confirmation", name, page)
			assert.NotContains(t, html, "data-access-locked", name, page)
			assert.NotContains(t, html, "/access-requests", name, page)
			assert.NotContains(t, html, `data-test-id="save-role-btn"`, name, page)
			assert.NotContains(t, html, `data-test-id="delete-role-btn"`, name, page)
			assert.Contains(t, html, `<fieldset class="min-w-0" disabled`, name, page)
		}
	}
}

// Rendered with no user in the context, the editor fragment gets the
// read-only view: the strict check refuses what composables.CanUser would let
// through.
func TestRoleEditWithoutUserRendersNoForms(t *testing.T) {
	t.Parallel()
	role := &viewmodels.Role{ID: "7", Name: "Accountant", CanUpdate: true, CanDelete: true}
	for page, render := range map[string]func(*EditFormProps) templ.Component{"fragment": EditForm} {
		html := renderRoleAs(t, render, role, false)
		assert.NotContains(t, html, `hx-post="/roles/7"`, page)
		assert.NotContains(t, html, `hx-delete="/roles/7"`, page)
		assert.NotContains(t, html, "open-delete-role-confirmation", page)
		assert.Contains(t, html, `data-test-id="role-read-only"`, page)
	}
}
