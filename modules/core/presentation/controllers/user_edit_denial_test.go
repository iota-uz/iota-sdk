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
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/controllers"
	"github.com/iota-uz/iota-sdk/pkg/itf"
)

const (
	selfReason    = "This is your own account"
	systemReason  = "This is a system account"
	missingReason = "This user holds permissions you do not have: Delete user"
)

// withoutSpaces ignores the breaks between the paragraphs of the card.
func withoutSpaces(text string) string { return strings.Join(strings.Fields(text), "") }

// The card and the list name the reason a user cannot be edited, but only to a
// viewer who may update users.
func TestUsersController_NamesTheReasonEditIsUnavailable(t *testing.T) {
	t.Parallel()

	for _, viewer := range []struct {
		name  string
		perms []permission.Permission
		told  bool
	}{
		{"may update users", []permission.Permission{permissions.UserRead, permissions.UserUpdate}, true},
		{"may only read users", []permission.Permission{permissions.UserRead}, false},
	} {
		t.Run(viewer.name, func(t *testing.T) {
			t.Parallel()
			suite := itf.NewSuiteBuilder(t).WithComponents(modules.Components()...).AsUser(viewer.perms...).Build()
			persistAdministrativeTestActor(t, suite, viewer.perms...)
			ctx := suite.Env().Ctx
			require.NoError(t, persistence.NewPermissionRepository().Save(ctx, permissions.UserDelete))
			repository := persistence.NewUserRepository(persistence.NewUploadRepository())
			actor, err := repository.GetByID(ctx, suite.Env().User.ID())
			require.NoError(t, err)
			suite.AsUser(actor)
			suite.Register(controllers.NewUsersController(suite.Env().App,
				controllers.WithUserControllerBasePath("/users"),
				controllers.WithUserControllerPermissionSchema(createTestPermissionSchema()),
			))
			create := func(email string, kind user.Type, held ...permission.Permission) uint {
				created, err := repository.Create(ctx, user.New("Target", "User", internet.MustParseEmail(email), user.UILanguageEN,
					user.WithTenantID(suite.Env().Tenant.ID), user.WithType(kind), user.WithPermissions(held)))
				require.NoError(t, err)
				return created.ID()
			}

			targets := []struct {
				id     uint
				reason string
			}{
				{actor.ID(), selfReason},
				{create("system-target@example.com", user.TypeSystem), systemReason},
				{create("stronger-target@example.com", user.TypeUser, permissions.UserDelete), missingReason},
				{create("weaker-target@example.com", user.TypeUser, permissions.UserRead), ""},
			}
			list, err := goquery.NewDocumentFromReader(strings.NewReader(suite.GET("/users").Expect(t).Status(200).Body()))
			require.NoError(t, err)

			for _, target := range targets {
				card, err := goquery.NewDocumentFromReader(strings.NewReader(
					suite.GET(fmt.Sprintf("/users/%d", target.id)).Expect(t).Status(200).Body()))
				require.NoError(t, err)
				cardReason := card.Find(`[data-test-id="user-edit-denial"]`)
				row := list.Find(fmt.Sprintf("#user-%d", target.id))
				require.Equal(t, 1, row.Length())
				rowReason := row.Find(`[data-test-id="user-edit-denial"]`)

				if !viewer.told || target.reason == "" {
					assert.Zero(t, cardReason.Length(), target.reason)
					assert.Zero(t, rowReason.Length(), target.reason)
				} else {
					assert.Contains(t, withoutSpaces(cardReason.Text()), withoutSpaces(target.reason))
					assert.Contains(t, rowReason.AttrOr("aria-label", ""), target.reason)
				}
				editable := viewer.told && target.reason == ""
				edit := fmt.Sprintf(`a[href="/users/%d/edit"]`, target.id)
				assert.Equal(t, editable, card.Find(edit).Length() == 1)
				assert.Equal(t, editable, row.Find(edit).Length() == 1)
			}
		})
	}
}

// A realtime row carries the reason computed for its own recipient.
func TestUserRealtimeRowNamesTheReason(t *testing.T) {
	t.Parallel()

	tenant := uuid.New()
	editor := realtimeUser(7, tenant, permissions.UserRead, permissions.UserUpdate)
	reader := realtimeUser(8, tenant, permissions.UserRead)
	stronger := realtimeUser(42, tenant, permissions.UserDelete)

	assert.Contains(t, broadcastUser(t, userUpdated, editor, stronger, false), missingReason)
	assert.Contains(t, broadcastUser(t, userUpdated, editor, editor, false), selfReason)
	assert.NotContains(t, broadcastUser(t, userUpdated, reader, stronger, false), "user-edit-denial")
}
