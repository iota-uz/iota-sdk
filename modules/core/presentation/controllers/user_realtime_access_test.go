package controllers_test

import (
	"context"
	"net/url"
	"path/filepath"
	"runtime"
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

// broadcastUserUpdate sends the update of a user to one recipient who may
// only read users, in a host that lets the recipient request User.Update.
func broadcastUserUpdate(t *testing.T, withHost bool) string {
	t.Helper()
	tenant := uuid.New()
	recipient := user.New("Read", "Only", internet.MustParseEmail("reader@example.com"), user.UILanguageEN,
		user.WithID(7), user.WithTenantID(tenant), user.WithType(user.TypeUser), user.WithStatus(user.StatusActive),
		user.WithPermissions([]permission.Permission{corepermissions.UserRead}))
	updated := user.New("Jane", "Doe", internet.MustParseEmail("jane@example.com"), user.UILanguageEN,
		user.WithID(42), user.WithTenantID(tenant))

	bundle := i18n.NewBundle(language.English)
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	_, err := bundle.LoadMessageFile(filepath.Join(filepath.Dir(file), "..", "locales", "en.json"))
	require.NoError(t, err)
	localizer := i18n.NewLocalizer(bundle, "en")
	ctx := intl.WithLocalizer(composables.WithUser(context.Background(), recipient), localizer)
	ctx = composables.WithPageCtx(ctx, types.NewPageContext(language.English, &url.URL{Path: "/"}, localizer))

	conn := &realtimeConn{user: recipient}
	updates := controllers.NewUserRealtimeUpdates(realtimeApp{hub: &realtimeHub{ctx: ctx, conn: conn}}, logrus.New())
	if withHost {
		updates.WithAccessRequestHandler(accessrequesttest.New().Allow(pkgaccess.ForPermission(corepermissions.UserUpdate)))
	}
	updates.OnUserUpdated(&user.UpdatedEvent{Result: updated})
	require.Len(t, conn.sent, 1)
	return conn.sent[0]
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
