package controllers_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/iota-uz/go-i18n/v2/i18n"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/notifications"
	"github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/controllers"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/templates/layouts"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/intl"
	"github.com/iota-uz/iota-sdk/pkg/types"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/language"
)

type settingsPageContext struct{ types.PageContext }

func (settingsPageContext) T(key string, _ ...map[string]interface{}) string     { return key }
func (settingsPageContext) TSafe(key string, _ ...map[string]interface{}) string { return key }
func (settingsPageContext) GetLocale() language.Tag                              { return language.English }

type settingsRuleRepo struct {
	saved bool
	rule  notifications.Rule
}

func (r *settingsRuleRepo) Get(_ context.Context, key string) (notifications.Rule, error) {
	rule := r.rule
	rule.EventKey = key
	return rule, nil
}
func (r *settingsRuleRepo) Save(context.Context, notifications.Rule) error {
	r.saved = true
	return nil
}

type settingsUsersRepo struct {
	user.Repository
	users []user.User
}

func (r *settingsUsersRepo) GetByIDs(context.Context, []uint) ([]user.User, error) {
	return r.users, nil
}

type settingsDirectory struct {
	allowed  []notifications.Recipient
	searched []notifications.RecipientQuery
}

func (d *settingsDirectory) Search(_ context.Context, query notifications.RecipientQuery) ([]notifications.Recipient, error) {
	d.searched = append(d.searched, query)
	if query.Offset >= len(d.allowed) {
		return []notifications.Recipient{}, nil
	}
	return d.allowed[query.Offset:min(query.Offset+query.Limit, len(d.allowed))], nil
}
func (d *settingsDirectory) GetByIDs(_ context.Context, ids []uint) ([]notifications.Recipient, error) {
	result := []notifications.Recipient{}
	for _, recipient := range d.allowed {
		if slices.Contains(ids, recipient.ID) {
			result = append(result, recipient)
		}
	}
	return result, nil
}

func settingsRequest(t *testing.T, method, target string, perms ...permission.Permission) *http.Request {
	t.Helper()
	tenant := uuid.New()
	req := httptest.NewRequest(method, target, nil)
	req.Header.Set("Hx-Request", "true")
	ctx := composables.WithTenantID(req.Context(), tenant)
	ctx = composables.WithUser(ctx, user.New("Admin", "", nil, "en", user.WithTenantID(tenant), user.WithPermissions(perms)))
	ctx = composables.WithPageCtx(ctx, settingsPageContext{})
	ctx = context.WithValue(ctx, constants.HeadKey, layouts.DefaultHead())
	bundle := i18n.NewBundle(language.English)
	for _, id := range []string{"ErrorPages.Forbidden.Message", "ErrorPages.Forbidden._Description", "ErrorPages.Forbidden.Home", "ErrorPages.Forbidden.GoBack"} {
		bundle.MustAddMessages(language.English, &i18n.Message{ID: id, Other: id})
	}
	ctx = intl.WithLocalizer(ctx, i18n.NewLocalizer(bundle, "en"))
	return req.WithContext(ctx)
}

// The page once embedded the whole directory in every rule form, which on a
// 39k-user tenant hung the browser. Falsely green if the directory fake had no
// bystander: Unlisted Person exists and must reach the page only through search.

// Falsely green if the page size were not enforced by the service: the fake
// holds one person more than a page and honours whatever limit it is asked for.

// Falsely green if the limit sat above the request: the fake records any query that reaches it.

// Falsely green if the check only hid the picker: the endpoint itself refuses.

func TestNotificationSettings_UserChannelsRequireManageToSave(t *testing.T) {
	directory := &settingsDirectory{allowed: []notifications.Recipient{{ID: 1, Name: "Visible Person"}}}
	service := services.NewNotificationRoutingService(notifications.NewCatalog(), &settingsRuleRepo{}, &settingsUsersRepo{}, nil, settingsAudienceRepo{}, directory)
	c := controllers.NewNotificationSettingsController().(*controllers.NotificationSettingsController)
	req := settingsRequest(t, http.MethodPost, "/settings/notifications/users/1", permissions.NotificationRulesRead)
	req = mux.SetURLVars(req, map[string]string{"id": "1"})
	response := httptest.NewRecorder()
	c.SaveUserChannels(response, req, service)
	require.Equal(t, http.StatusForbidden, response.Code)
}

func TestNotificationSettings_UserChannelsListPeopleForReaders(t *testing.T) {
	directory := &settingsDirectory{allowed: []notifications.Recipient{{ID: 1, Name: "Visible Person"}}}
	service := services.NewNotificationRoutingService(notifications.NewCatalog(), &settingsRuleRepo{}, &settingsUsersRepo{}, nil, settingsAudienceRepo{}, directory)
	c := controllers.NewNotificationSettingsController().(*controllers.NotificationSettingsController)
	response := httptest.NewRecorder()
	req := settingsRequest(t, http.MethodGet, "/settings/notifications/users", permissions.NotificationRulesRead)
	req.Header.Set("Hx-Request", "true")
	c.UserChannels(response, req, service)
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), "Visible Person")
}

type settingsAudienceRepo struct{}

func (settingsAudienceRepo) Groups(context.Context) ([]notifications.GroupOption, error) {
	return nil, nil
}
func (settingsAudienceRepo) Roles(context.Context) ([]notifications.RoleOption, error) {
	return nil, nil
}
func (settingsAudienceRepo) Resolve(context.Context, []uuid.UUID, []uint) ([]uint, error) {
	return nil, nil
}

func TestNotificationSettings_ReadOnlyCannotRetry(t *testing.T) {
	c := controllers.NewNotificationSettingsController().(*controllers.NotificationSettingsController)
	{
		req := httptest.NewRequest(http.MethodPost, "/settings/notifications/queue/retry", nil)
		ctx := composables.WithUser(req.Context(), user.New("Reader", "", nil, "en", user.WithPermissions([]permission.Permission{permissions.NotificationRulesRead})))
		ctx = composables.WithPageCtx(ctx, settingsPageContext{})
		ctx = context.WithValue(ctx, constants.HeadKey, layouts.DefaultHead())
		bundle := i18n.NewBundle(language.English)
		for _, id := range []string{"ErrorPages.Forbidden.Message", "ErrorPages.Forbidden._Description", "ErrorPages.Forbidden.Home", "ErrorPages.Forbidden.GoBack"} {
			bundle.MustAddMessages(language.English, &i18n.Message{ID: id, Other: id})
		}
		ctx = intl.WithLocalizer(ctx, i18n.NewLocalizer(bundle, "en"))
		response := httptest.NewRecorder()
		c.Retry(response, req.WithContext(ctx), nil)
		require.Equal(t, http.StatusForbidden, response.Code)
	}
}

// The rules page is gone (#1351): its address leads to the notification graphs of automations when the
// composition mounts them (NotificationGraphsPage), else to the channels page.
func TestNotificationSettings_IndexRedirectsToNotificationGraphs(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts []controllers.NotificationSettingsOption
		want string
	}{
		{name: "no graphs page", want: controllers.NotificationChannelsPath},
		{name: "configured", opts: []controllers.NotificationSettingsOption{controllers.WithNotificationGraphsPath("/flows/notifications")}, want: "/flows/notifications"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := controllers.NewNotificationSettingsController(tc.opts...).(*controllers.NotificationSettingsController)
			response := httptest.NewRecorder()
			c.Index(response, settingsRequest(t, http.MethodGet, "/settings/notifications", permissions.NotificationRulesRead))
			require.Equal(t, http.StatusFound, response.Code)
			require.Equal(t, tc.want, response.Header().Get("Location"))
		})
	}
}
