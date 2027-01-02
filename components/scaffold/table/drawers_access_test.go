package table_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/iota-uz/go-i18n/v2/i18n"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/language"

	"github.com/iota-uz/iota-sdk/components/scaffold/table"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	pkgaccess "github.com/iota-uz/iota-sdk/pkg/accessrequest"
	"github.com/iota-uz/iota-sdk/pkg/accessrequest/accessrequesttest"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/intl"
)

var promoDelete = permission.MustCreate(uuid.New(), "Promo.Delete", "promo", permission.ActionDelete, permission.ModifierAll)

func drawerContext(t *testing.T, perms ...permission.Permission) context.Context {
	t.Helper()
	bundle := i18n.NewBundle(language.English)
	_, err := bundle.LoadMessageFile("../../../modules/core/presentation/locales/en.json")
	require.NoError(t, err)
	ctx := intl.WithLocalizer(context.Background(), i18n.NewLocalizer(bundle, "en"))
	u := user.New("Test", "User", internet.MustParseEmail("test@example.com"), user.UILanguageEN, user.WithPermissions(perms))
	return context.WithValue(ctx, constants.UserKey, u)
}

func renderDrawer(t *testing.T, ctx context.Context) string {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, table.DetailsDrawer(table.DetailsDrawerProps{
		ID:    "drawer-1",
		Title: "Promo code",
		Actions: []table.DetailAction{
			{Label: "Open", URL: "/promos/9/open", Method: "GET", Class: "btn-secondary"},
			{Label: "Delete", URL: "/promos/9?token=s3cret", Method: "DELETE", Class: "btn-danger", Permissions: []permission.Permission{promoDelete}},
		},
	}).Render(ctx, &buf))
	return buf.String()
}

func TestDetailActionWithPermissions(t *testing.T) {
	t.Parallel()
	allowed := renderDrawer(t, drawerContext(t, promoDelete))
	assert.Contains(t, allowed, `hx-delete="/promos/9?token=s3cret"`, "a permitted action works as before")
	assert.NotContains(t, allowed, "data-access-locked")

	hidden := renderDrawer(t, drawerContext(t))
	assert.Contains(t, hidden, "/promos/9/open", "unguarded actions are unchanged")
	assert.NotContains(t, hidden, "/promos/9?token", "without integration the guarded action is hidden")
	assert.NotContains(t, hidden, "data-access-locked")

	ctx := pkgaccess.WithHandler(drawerContext(t), accessrequesttest.New().Allow(pkgaccess.Target{Action: "Promo.Delete"}))
	locked := renderDrawer(t, ctx)
	assert.Contains(t, locked, `data-access-locked="Promo.Delete"`, "a host Handler shows the locked action")
	assert.NotContains(t, locked, "/promos/9?token", "the locked action never carries its URL")
	assert.NotContains(t, locked, "hx-delete")
}
