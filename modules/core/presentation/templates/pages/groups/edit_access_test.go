package groups

import (
	"bytes"
	"context"
	"net/url"
	"testing"

	"github.com/iota-uz/go-i18n/v2/i18n"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/language"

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

func renderGroupEdit(t *testing.T, group *viewmodels.Group, perms ...permission.Permission) string {
	t.Helper()
	bundle := i18n.NewBundle(language.English)
	_, err := bundle.LoadMessageFile("../../../locales/en.json")
	require.NoError(t, err)
	localizer := i18n.NewLocalizer(bundle, "en")
	ctx := intl.WithLocalizer(context.Background(), localizer)
	ctx = composables.WithPageCtx(ctx, types.NewPageContext(language.English, &url.URL{Path: "/groups/9"}, localizer))
	viewer := user.New("Test", "Viewer", internet.MustParseEmail("viewer@example.com"), user.UILanguageEN, user.WithPermissions(perms))
	ctx = context.WithValue(ctx, constants.UserKey, viewer)
	ctx = pkgaccess.WithHandler(ctx, accessrequesttest.New().Allow(
		pkgaccess.ForPermission(permissions.GroupUpdate), pkgaccess.ForPermission(permissions.GroupDelete)))

	var buf bytes.Buffer
	require.NoError(t, EditForm(&EditFormProps{Group: group}).Render(ctx, &buf))
	return buf.String()
}

// A group that cannot be changed (a system group, or one the viewer may not
// manage) offers no form and no request for its operations, whatever the
// viewer holds; a changeable group keeps the request for a missing
// permission.
func TestGroupEditOfAnUnchangeableGroupOffersNothing(t *testing.T) {
	t.Parallel()
	for name, perms := range map[string][]permission.Permission{
		"without permissions": {permissions.GroupRead},
		"with permissions":    {permissions.GroupRead, permissions.GroupUpdate, permissions.GroupDelete},
	} {
		html := renderGroupEdit(t, &viewmodels.Group{ID: "9", Name: "Admins", Type: "system"}, perms...)
		assert.NotContains(t, html, `hx-post="/groups/9"`, name)
		assert.NotContains(t, html, `hx-delete="/groups/9"`, name)
		assert.NotContains(t, html, "data-access-locked", name)
		assert.NotContains(t, html, "/access-requests", name)
	}

	html := renderGroupEdit(t, &viewmodels.Group{ID: "9", Name: "Sales", CanUpdate: true, CanDelete: true}, permissions.GroupRead)
	assert.Contains(t, html, `data-access-locked="Group.Update"`)
	assert.Contains(t, html, `data-access-locked="Group.Delete"`)
	assert.NotContains(t, html, `hx-post="/groups/9"`)
}
