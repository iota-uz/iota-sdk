package users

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

// renderUserEdit renders the whole user editor page of a blocked user for a
// viewer holding perms, with a host that lets the viewer request the user
// management permissions.
func renderUserEdit(t *testing.T, perms ...permission.Permission) string {
	t.Helper()
	return renderUser(t, Edit, perms...)
}

func renderUser(t *testing.T, page func(*EditFormProps) templ.Component, perms ...permission.Permission) string {
	t.Helper()
	bundle := i18n.NewBundle(language.English)
	_, err := bundle.LoadMessageFile("../../../locales/en.json")
	require.NoError(t, err)
	localizer := i18n.NewLocalizer(bundle, "en")
	ctx := intl.WithLocalizer(context.Background(), localizer)
	ctx = composables.WithPageCtx(ctx, types.NewPageContext(language.English, &url.URL{Path: "/users/42"}, localizer))
	ctx = context.WithValue(ctx, constants.HeadKey, templ.ComponentFunc(func(context.Context, io.Writer) error { return nil }))
	ctx = context.WithValue(ctx, constants.SidebarPropsKey, sidebar.Props{})
	viewer := user.New("Test", "Viewer", internet.MustParseEmail("viewer@example.com"), user.UILanguageEN, user.WithPermissions(perms))
	ctx = context.WithValue(ctx, constants.UserKey, viewer)
	ctx = pkgaccess.WithHandler(ctx, accessrequesttest.New().Allow(
		pkgaccess.ForPermission(permissions.UserUpdate),
		pkgaccess.ForPermission(permissions.UserDelete),
		pkgaccess.ForPermission(permissions.UserUpdateBlockStatus),
	))

	var buf bytes.Buffer
	require.NoError(t, page(&EditFormProps{
		User: &viewmodels.User{
			ID: "42", FirstName: "Jane", LastName: "Doe", Email: "jane@example.com",
			CanUpdate: true, CanDelete: true, IsBlocked: true, BlockReason: "Audit",
		},
		CanDelete: true,
	}).Render(ctx, &buf))
	return buf.String()
}

// The user editor renders the form, the handler and the dialog of an
// operation only for a viewer who may perform it; any other viewer gets the
// locked request control and no URL of the operation.
func TestUserEditRendersOnlyPermittedOperations(t *testing.T) {
	t.Parallel()
	const (
		saveForm     = `hx-post="/users/42"`
		deleteForm   = `hx-delete="/users/42"`
		deleteOpen   = "open-delete-user-confirmation"
		unblockURL   = "/users/42/unblock"
		unblockOpen  = "open-unblock-user-confirmation"
		tempPassword = "/users/42/temporary-password"
	)
	for _, tc := range []struct {
		name       string
		perms      []permission.Permission
		canUpdate  bool
		canDelete  bool
		canUnblock bool
	}{
		{name: "read only", perms: []permission.Permission{permissions.UserRead}},
		{name: "read and update", perms: []permission.Permission{permissions.UserRead, permissions.UserUpdate}, canUpdate: true},
		{name: "read and delete", perms: []permission.Permission{permissions.UserRead, permissions.UserDelete}, canDelete: true},
		{name: "read and block status", perms: []permission.Permission{permissions.UserRead, permissions.UserUpdateBlockStatus}, canUnblock: true},
		{
			name:      "all",
			perms:     []permission.Permission{permissions.UserRead, permissions.UserUpdate, permissions.UserDelete, permissions.UserUpdateBlockStatus},
			canUpdate: true, canDelete: true, canUnblock: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			html := renderUserEdit(t, tc.perms...)
			assert.Contains(t, html, `value="Jane"`, "the user stays readable")

			if tc.canUpdate {
				assert.Contains(t, html, saveForm)
				assert.Contains(t, html, tempPassword)
				assert.NotContains(t, html, `data-access-locked="User.Update"`)
				assert.NotContains(t, html, `min-w-0" disabled`)
			} else {
				assert.NotContains(t, html, saveForm, "no active save form without User.Update")
				assert.NotContains(t, html, `<form id="save-form"`)
				assert.NotContains(t, html, tempPassword)
				assert.Contains(t, html, `data-access-locked="User.Update"`)
				assert.Contains(t, html, "you don&#39;t have permission to change it")
				assert.Contains(t, html, `class="flex flex-col md:flex-row gap-5 mt-5 min-w-0" disabled`, "the read-only fields are inert")
			}

			if tc.canDelete {
				assert.Contains(t, html, deleteForm)
				assert.Contains(t, html, deleteOpen)
			} else {
				assert.NotContains(t, html, deleteForm, "no delete form without User.Delete")
				assert.NotContains(t, html, deleteOpen, "no delete dialog without User.Delete")
				assert.Contains(t, html, `data-access-locked="User.Delete"`)
			}

			if tc.canUnblock {
				assert.Contains(t, html, unblockURL)
				assert.Contains(t, html, unblockOpen)
			} else {
				assert.NotContains(t, html, unblockURL, "no unblock handler without the block status permission")
				assert.NotContains(t, html, unblockOpen)
				assert.Contains(t, html, `data-access-locked="`+permissions.UserUpdateBlockStatus.Name()+`"`)
			}
		})
	}
}

// The fragment validation, block and unblock responses swap in (EditForm)
// renders the Delete and Unblock buttons together with their confirmations,
// so a permission granted while the editor was open works without a reload.
func TestUserEditFormFragmentCarriesPermittedConfirmations(t *testing.T) {
	t.Parallel()
	for name, fragment := range map[string]func(*EditFormProps) templ.Component{
		"fragment":     EditForm,
		"oob fragment": EditFormContentOOB,
	} {
		html := renderUser(t, fragment, permissions.UserRead, permissions.UserUpdate, permissions.UserDelete, permissions.UserUpdateBlockStatus)
		assert.Contains(t, html, `hx-delete="/users/42"`, name)
		assert.Contains(t, html, "open-delete-user-confirmation", name)
		assert.Contains(t, html, "/users/42/unblock", name)

		denied := renderUser(t, fragment, permissions.UserRead, permissions.UserUpdate)
		assert.NotContains(t, denied, `hx-delete="/users/42"`, name)
		assert.NotContains(t, denied, "/users/42/unblock", name)
	}
}
