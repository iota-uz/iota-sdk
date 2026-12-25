package controllers_test

import (
	"context"
	"fmt"
	"net/url"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/iota-uz/go-i18n/v2/i18n"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/language"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	corepermissions "github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/controllers"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	pkgaccess "github.com/iota-uz/iota-sdk/pkg/accessrequest"
	"github.com/iota-uz/iota-sdk/pkg/accessrequest/accessrequesttest"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/intl"
	"github.com/iota-uz/iota-sdk/pkg/types"
	"github.com/iota-uz/iota-sdk/pkg/ws"
)

type realtimeApp struct {
	application.Application
	hub *realtimeHub
}

func (a realtimeApp) Websocket() application.Huber { return a.hub }

// realtimeHub delivers a broadcast to one recipient.
type realtimeHub struct {
	application.Huber
	ctx  context.Context
	conn *realtimeConn
}

func (h *realtimeHub) ForEach(_ string, f application.WsCallback) error { return f(h.ctx, h.conn) }

type realtimeConn struct {
	ws.Connectioner
	user user.User
	sent []string
}

func (c *realtimeConn) User() user.User { return c.user }

func (c *realtimeConn) SendMessage(message []byte) error {
	c.sent = append(c.sent, string(message))
	return nil
}

type userEvent int

const (
	userUpdated userEvent = iota
	userCreated
)

// broadcastUser sends event for target to one recipient, through the real
// management policy, in a host that lets the recipient request User.Update
// when withHost.
func broadcastUser(t *testing.T, event userEvent, recipient, target user.User, withHost bool) string {
	t.Helper()
	bundle := i18n.NewBundle(language.English)
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	_, err := bundle.LoadMessageFile(filepath.Join(filepath.Dir(file), "..", "locales", "en.json"))
	require.NoError(t, err)
	localizer := i18n.NewLocalizer(bundle, "en")
	ctx := intl.WithLocalizer(composables.WithUser(context.Background(), recipient), localizer)
	ctx = composables.WithPageCtx(ctx, types.NewPageContext(language.English, &url.URL{Path: "/"}, localizer))

	conn := &realtimeConn{user: recipient}
	updates := controllers.NewUserRealtimeUpdates(realtimeApp{hub: &realtimeHub{ctx: ctx, conn: conn}}, logrus.New()).
		WithManagePolicy(services.NewPrivilegeGrantPolicy(nil, nil, nil, nil, nil, logrus.New()))
	if withHost {
		updates.WithAccessRequestHandler(accessrequesttest.New().Allow(pkgaccess.ForPermission(corepermissions.UserUpdate)))
	}
	switch event {
	case userCreated:
		updates.OnUserCreated(&user.CreatedEvent{Result: target})
	case userUpdated:
		updates.OnUserUpdated(&user.UpdatedEvent{Result: target})
	}
	require.Len(t, conn.sent, 1)
	return conn.sent[0]
}

func realtimeUser(id uint, tenant uuid.UUID, perms ...permission.Permission) user.User {
	return user.New("User", strconv.FormatUint(uint64(id), 10), internet.MustParseEmail(fmt.Sprintf("user%d@example.com", id)), user.UILanguageEN,
		user.WithID(id), user.WithTenantID(tenant), user.WithType(user.TypeUser), user.WithStatus(user.StatusActive),
		user.WithPermissions(perms))
}

// broadcastUserUpdate sends the update of user 42 to a recipient who may
// only read users.
func broadcastUserUpdate(t *testing.T, withHost bool) string {
	t.Helper()
	tenant := uuid.New()
	return broadcastUser(t, userUpdated, realtimeUser(7, tenant, corepermissions.UserRead), realtimeUser(42, tenant), withHost)
}

// A realtime row renders the same locked request control as the HTTP list
// for a recipient who may only read users, and never the edit link.
func TestUserRealtimeRowOffersTheSameRequestAsTheList(t *testing.T) {
	t.Parallel()
	row := broadcastUserUpdate(t, true)
	assert.Contains(t, row, `data-access-locked="User.Update"`)
	assert.NotContains(t, row, "/users/42/edit")

	plain := broadcastUserUpdate(t, false)
	assert.NotContains(t, plain, "data-access-locked", "without a host nothing replaces the edit link")
	assert.NotContains(t, plain, "/users/42/edit")
}

// Each recipient's realtime row applies the management rule of the HTTP
// list to that recipient: a user it may manage gets the edit link, or the
// request without User.Update; its own record and a user holding more than
// the recipient offer neither, whether or not it holds User.Update.
func TestUserRealtimeRowAppliesTheRecipientsManagementRule(t *testing.T) {
	t.Parallel()
	for _, event := range []userEvent{userUpdated, userCreated} {
		for _, tc := range []struct {
			name   string
			perms  []permission.Permission
			target func(recipient user.User, tenant uuid.UUID) user.User
			edit   bool
			locked bool
		}{
			{
				name:   "manageable user, read only",
				perms:  []permission.Permission{corepermissions.UserRead},
				target: func(_ user.User, tenant uuid.UUID) user.User { return realtimeUser(42, tenant) },
				locked: true,
			},
			{
				name:   "manageable user, with User.Update",
				perms:  []permission.Permission{corepermissions.UserRead, corepermissions.UserUpdate},
				target: func(_ user.User, tenant uuid.UUID) user.User { return realtimeUser(42, tenant) },
				edit:   true,
			},
			{
				name:   "own record, read only",
				perms:  []permission.Permission{corepermissions.UserRead},
				target: func(recipient user.User, _ uuid.UUID) user.User { return recipient },
			},
			{
				name:   "own record, with User.Update",
				perms:  []permission.Permission{corepermissions.UserRead, corepermissions.UserUpdate},
				target: func(recipient user.User, _ uuid.UUID) user.User { return recipient },
			},
			{
				name:  "user holding more, read only",
				perms: []permission.Permission{corepermissions.UserRead},
				target: func(_ user.User, tenant uuid.UUID) user.User {
					return realtimeUser(42, tenant, corepermissions.UserDelete)
				},
			},
			{
				name:  "user holding more, with User.Update",
				perms: []permission.Permission{corepermissions.UserRead, corepermissions.UserUpdate},
				target: func(_ user.User, tenant uuid.UUID) user.User {
					return realtimeUser(42, tenant, corepermissions.UserDelete)
				},
			},
		} {
			tenant := uuid.New()
			recipient := realtimeUser(7, tenant, tc.perms...)
			target := tc.target(recipient, tenant)
			row := broadcastUser(t, event, recipient, target, true)
			name := fmt.Sprintf("event %d, %s", event, tc.name)
			editURL := fmt.Sprintf("/users/%d/edit", target.ID())
			if tc.edit {
				assert.Contains(t, row, editURL, name)
			} else {
				assert.NotContains(t, row, editURL, name)
			}
			if tc.locked {
				assert.Contains(t, row, `data-access-locked="User.Update"`, name)
			} else {
				assert.NotContains(t, row, "data-access-locked", name)
				assert.NotContains(t, row, "/access-requests", name)
			}
		}
	}
}
