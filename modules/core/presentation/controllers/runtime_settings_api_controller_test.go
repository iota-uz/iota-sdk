package controllers_test

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/iota-uz/go-i18n/v2/i18n"
	"github.com/iota-uz/iota-sdk/modules/core"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	coreperms "github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/controllers"
	runtimesettingsui "github.com/iota-uz/iota-sdk/modules/core/presentation/runtimesettings"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/viewmodels"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/iota-uz/iota-sdk/pkg/entitlements"
	"github.com/iota-uz/iota-sdk/pkg/itf"
	"github.com/iota-uz/iota-sdk/pkg/rbac"
	"github.com/iota-uz/iota-sdk/pkg/runtimesettings"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	"github.com/iota-uz/iota-sdk/pkg/serrors/serrorhttp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/language"
)

const timeoutMinimumMessageID = "TestRuntimeSettings.TimeoutMinimum"

type runtimeSettingsTestComponent struct {
	feature composition.FeatureKey
	defs    []runtimesettings.Definition
}

func (c runtimeSettingsTestComponent) Descriptor() composition.Descriptor {
	return composition.Descriptor{Name: "test-runtime-settings", Feature: c.feature}
}

func (c runtimeSettingsTestComponent) LocaleFS() []*embed.FS {
	return nil
}

func (c runtimeSettingsTestComponent) Build(b *composition.Builder) error {
	composition.AddRuntimeSettings(b, c.defs...)
	return nil
}

func setupRuntimeSettingsAPITest(t *testing.T, perms ...permission.Permission) (*itf.Suite, runtimesettings.Store) {
	t.Helper()

	defs := []runtimesettings.Definition{
		{
			Key:             "osago24.uzum_payouts",
			Group:           runtimesettings.Group{Key: "osago24", LabelKey: "Groups.Osago24", Order: 10},
			LabelKey:        "Osago24.UzumPayouts",
			DescriptionKey:  "Osago24.UzumPayouts.Desc",
			Type:            runtimesettings.TypeBool,
			Default:         false,
			ReadPermission:  coreperms.RuntimeSettingsRead,
			WritePermission: coreperms.RuntimeSettingsUpdate,
			RequireReason:   true,
		},
		{
			Key:             "insurance.brv",
			Group:           runtimesettings.Group{Key: "insurance", LabelKey: "Groups.Insurance", Order: 20},
			LabelKey:        "Insurance.BRV",
			Unit:            "UZS",
			Type:            runtimesettings.TypeInt64,
			Default:         int64(375000),
			ReadPermission:  coreperms.RuntimeSettingsRead,
			WritePermission: coreperms.RuntimeSettingsUpdate,
			Validate: func(v any) error {
				if v.(int64) < 100000 {
					return errors.New("BRV must be at least 100000 UZS")
				}
				return nil
			},
		},
		{
			Key:             "edo.timeout",
			Group:           runtimesettings.Group{Key: "edo", LabelKey: "Groups.Edo", Order: 30},
			LabelKey:        "Edo.Timeout",
			Type:            runtimesettings.TypeDuration,
			Default:         30 * time.Second,
			ReadPermission:  coreperms.RuntimeSettingsRead,
			WritePermission: coreperms.RuntimeSettingsUpdate,
			Validate: func(v any) error {
				const minimum = 10 * time.Second
				if v.(time.Duration) < minimum {
					return fmt.Errorf("timeout validation: %w", serrors.NewInvalid("adapter timeout below minimum").
						WithPublic(serrors.Message{
							ID:   timeoutMinimumMessageID,
							Args: map[string]serrors.Value{"Minimum": serrors.Text(minimum.String())},
						}))
				}
				return nil
			},
		},
		{
			Key:      "edo.mode",
			Group:    runtimesettings.Group{Key: "edo", LabelKey: "Groups.Edo", Order: 30},
			LabelKey: "Edo.Mode",
			Type:     runtimesettings.TypeEnum,
			Options: []runtimesettings.EnumOption{
				{Value: "strict", LabelKey: "Mode.Strict"},
				{Value: "lenient", LabelKey: "Mode.Lenient"},
			},
			Default:         "strict",
			ReadPermission:  coreperms.RoleRead,
			WritePermission: coreperms.RoleUpdate,
		},
	}

	suite := itf.NewSuiteBuilder(t).
		WithComponents(
			core.NewComponent(&core.ModuleOptions{
				PermissionSchema: &rbac.PermissionSchema{Sets: []rbac.PermissionSet{}},
			}),
			runtimeSettingsTestComponent{defs: defs},
		).
		Build().
		AsUser(itf.User(perms...))

	store, err := composition.Resolve[runtimesettings.Store](suite.Environment().Container)
	require.NoError(t, err)
	suite.Register(controllers.NewRuntimeSettingsAPIController(store))

	return suite, store
}

func TestRuntimeSettingsAPI_ListRBACAndFilters(t *testing.T) {
	// User with only RuntimeSettingsRead sees 3 settings (can_write=false), never edo.mode (requires RoleRead).
	suite, _ := setupRuntimeSettingsAPITest(t, coreperms.RuntimeSettingsRead)

	resp := suite.GET("/api/settings/runtime").Expect(t).Status(http.StatusOK)
	var list controllers.RuntimeSettingsListResponse
	require.NoError(t, json.Unmarshal([]byte(resp.Body()), &list))

	require.Len(t, list.Items, 3)
	keys := []string{list.Items[0].Key, list.Items[1].Key, list.Items[2].Key}
	assert.Equal(t, []string{"osago24.uzum_payouts", "insurance.brv", "edo.timeout"}, keys)
	for _, item := range list.Items {
		assert.False(t, item.CanWrite, "read-only user must receive can_write=false for %s", item.Key)
		assert.False(t, item.IsOverridden)
	}
	require.Len(t, list.Groups, 3)

	// Group filter returns only matching items while preserving visible groups list.
	groupResp := suite.GET("/api/settings/runtime?group=insurance").Expect(t).Status(http.StatusOK)
	var filtered controllers.RuntimeSettingsListResponse
	require.NoError(t, json.Unmarshal([]byte(groupResp.Body()), &filtered))
	require.Len(t, filtered.Items, 1)
	assert.Equal(t, "insurance.brv", filtered.Items[0].Key)
	assert.Equal(t, "UZS", filtered.Items[0].Unit)
	require.Len(t, filtered.Groups, 3)

	// Attempting to read an unreadable registered key returns 403.
	suite.GET("/api/settings/runtime/edo.mode").Expect(t).Status(http.StatusForbidden)
	suite.GET("/api/settings/runtime/edo.mode/history").Expect(t).Status(http.StatusForbidden)

	// Attempting to update without WritePermission returns 403.
	suite.PUT("/api/settings/runtime/insurance.brv").
		JSON(map[string]any{"value": 400000}).
		Expect(t).
		Status(http.StatusForbidden)

	// Attempting to read or update an unregistered key returns 404.
	suite.GET("/api/settings/runtime/nonexistent.key").Expect(t).Status(http.StatusNotFound)
	suite.PUT("/api/settings/runtime/nonexistent.key").
		JSON(map[string]any{"value": true}).
		Expect(t).
		Status(http.StatusNotFound)
}

func TestRuntimeSettingsAPI_ZeroPermissionsSeesEmptyList(t *testing.T) {
	suite, _ := setupRuntimeSettingsAPITest(t)

	resp := suite.GET("/api/settings/runtime").Expect(t).Status(http.StatusOK)
	var list controllers.RuntimeSettingsListResponse
	require.NoError(t, json.Unmarshal([]byte(resp.Body()), &list))
	assert.Empty(t, list.Items)
	assert.Empty(t, list.Groups)
}

func TestRuntimeSettingsAPI_UpdateValidationRequireReasonConcurrencyResetAndHistory(t *testing.T) {
	suite, _ := setupRuntimeSettingsAPITest(t, coreperms.RuntimeSettingsRead, coreperms.RuntimeSettingsUpdate)

	// 1. RequireReason enforced on PUT.
	errResp := suite.PUT("/api/settings/runtime/osago24.uzum_payouts").
		JSON(map[string]any{"value": true}).
		Expect(t).
		Status(http.StatusBadRequest)
	var problem serrorhttp.Problem
	require.NoError(t, json.Unmarshal([]byte(errResp.Body()), &problem))
	assert.Equal(t, "reason_required", string(problem.Reason))

	// 2. Backend Validate error is surfaced cleanly without swallowing message.
	valResp := suite.PUT("/api/settings/runtime/insurance.brv").
		JSON(map[string]any{"value": 50000}).
		Expect(t).
		Status(http.StatusBadRequest)
	require.NoError(t, json.Unmarshal([]byte(valResp.Body()), &problem))
	const brvMinimumMessage = "BRV must be at least 100000 UZS"
	assert.Equal(t, brvMinimumMessage, problem.Detail)
	assert.Equal(t, serrors.Reason("validation_failed"), problem.Reason)
	assert.Equal(t, []serrors.PublicField{{Field: "value", Reason: "validation_failed", Message: brvMinimumMessage}}, problem.Fields)

	// 3. Invalid JSON type for int64 (float / string) returns 400.
	suite.PUT("/api/settings/runtime/insurance.brv").
		JSON(map[string]any{"value": 123.45}).
		Expect(t).
		Status(http.StatusBadRequest)
	suite.PUT("/api/settings/runtime/edo.timeout").
		JSON(map[string]any{"value": "not-a-duration"}).
		Expect(t).
		Status(http.StatusBadRequest)

	// 4. Valid PUT updates value, increments revision, and sets is_overridden=true.
	okResp := suite.PUT("/api/settings/runtime/osago24.uzum_payouts").
		JSON(map[string]any{"value": true, "reason": "Enable for rollout", "revision": 0}).
		Expect(t).
		Status(http.StatusOK)
	var updated controllers.RuntimeSettingResponse
	require.NoError(t, json.Unmarshal([]byte(okResp.Body()), &updated))
	assert.True(t, updated.IsOverridden)
	assert.True(t, updated.CanWrite)
	assert.Equal(t, int64(1), updated.Revision)
	assert.Equal(t, true, updated.Value)
	assert.NotNil(t, updated.UpdatedAt)

	// 5. Optimistic concurrency conflict returns 409.
	suite.PUT("/api/settings/runtime/osago24.uzum_payouts").
		JSON(map[string]any{"value": false, "reason": "Stale client", "revision": 0}).
		Expect(t).
		Status(http.StatusConflict)

	// 6. Update duration setting via PUT.
	durResp := suite.PUT("/api/settings/runtime/edo.timeout").
		JSON(map[string]any{"value": "2m30s", "reason": "Allow slow upstream"}).
		Expect(t).
		Status(http.StatusOK)
	var durUpdated controllers.RuntimeSettingResponse
	require.NoError(t, json.Unmarshal([]byte(durResp.Body()), &durUpdated))
	assert.Equal(t, "2m30s", durUpdated.Value)
	assert.Equal(t, "30s", durUpdated.DefaultValue)

	// 7. overridden_only=true returns only the 2 overridden settings.
	ovResp := suite.GET("/api/settings/runtime?overridden_only=true").Expect(t).Status(http.StatusOK)
	var ovList controllers.RuntimeSettingsListResponse
	require.NoError(t, json.Unmarshal([]byte(ovResp.Body()), &ovList))
	require.Len(t, ovList.Items, 2)

	// 8. Reset enforces RequireReason on POST /reset and DELETE.
	suite.POST("/api/settings/runtime/osago24.uzum_payouts/reset").
		JSON(map[string]any{}).
		Expect(t).
		Status(http.StatusBadRequest)

	// 9. Valid reset reverts to default and advances revision monotonically.
	resetResp := suite.POST("/api/settings/runtime/osago24.uzum_payouts/reset").
		JSON(map[string]any{"reason": "Rollout complete", "revision": 1}).
		Expect(t).
		Status(http.StatusOK)
	var resetItem controllers.RuntimeSettingResponse
	require.NoError(t, json.Unmarshal([]byte(resetResp.Body()), &resetItem))
	assert.False(t, resetItem.IsOverridden)
	assert.Equal(t, int64(2), resetItem.Revision)
	assert.Equal(t, false, resetItem.Value)

	// Stale revision 1 must remain rejected after reset and recreation.
	suite.PUT("/api/settings/runtime/osago24.uzum_payouts").
		JSON(map[string]any{"value": true, "reason": "Stale after reset", "revision": 1}).
		Expect(t).
		Status(http.StatusConflict)

	// NUL bytes in reason or string values return 400 (not 500).
	nulResp := suite.PUT("/api/settings/runtime/osago24.uzum_payouts").
		JSON(map[string]any{"value": true, "reason": "bad\u0000reason", "revision": 2}).
		Expect(t).
		Status(http.StatusBadRequest)
	require.NoError(t, json.Unmarshal([]byte(nulResp.Body()), &problem))
	assert.Equal(t, "invalid_reason", string(problem.Reason))

	// 10. DELETE also resets (using query params).
	suite.DELETE("/api/settings/runtime/edo.timeout?reason=back+to+default").
		Expect(t).
		Status(http.StatusOK)

	// 11. History endpoint returns newest-first paginated audit log.
	histResp := suite.GET("/api/settings/runtime/osago24.uzum_payouts/history?limit=1&offset=0").
		Expect(t).
		Status(http.StatusOK)
	var histPage controllers.RuntimeSettingHistoryResponse
	require.NoError(t, json.Unmarshal([]byte(histResp.Body()), &histPage))
	assert.Equal(t, int64(2), histPage.Total)
	assert.True(t, histPage.HasMore)
	require.Len(t, histPage.Items, 1)
	assert.Equal(t, runtimesettings.ActionReset, histPage.Items[0].Action)
	assert.Equal(t, "Rollout complete", histPage.Items[0].Reason)
	assert.Equal(t, true, histPage.Items[0].OldValue)
	assert.Equal(t, false, histPage.Items[0].NewValue)
}

func TestRuntimeSettingsAPI_LocalizesTypedValidationError(t *testing.T) {
	suite, store := setupRuntimeSettingsAPITest(t, coreperms.RuntimeSettingsRead, coreperms.RuntimeSettingsUpdate)
	bundle := suite.Environment().App.Bundle()
	require.NoError(t, bundle.AddMessages(language.English, &i18n.Message{
		ID: timeoutMinimumMessageID, Other: "Timeout must be at least {{.Minimum}}.",
	}))
	require.NoError(t, bundle.AddMessages(language.Russian, &i18n.Message{
		ID: timeoutMinimumMessageID, Other: "Время ожидания должно быть не меньше {{.Minimum}}.",
	}))

	const key = "edo.timeout"
	const path = "/api/settings/runtime/" + key
	suite.PUT(path).JSON(map[string]any{"value": "45s"}).Expect(t).Status(http.StatusOK)

	for _, tt := range []struct {
		locale  string
		message string
	}{
		{locale: "en", message: "Timeout must be at least 10s."},
		{locale: "ru", message: "Время ожидания должно быть не меньше 10s."},
	} {
		t.Run(tt.locale, func(t *testing.T) {
			resp := suite.PUT(path).
				Header("Accept-Language", tt.locale).
				JSON(map[string]any{"value": "5s", "revision": 1}).
				Expect(t).
				Status(http.StatusBadRequest)
			var problem serrorhttp.Problem
			require.NoError(t, json.Unmarshal([]byte(resp.Body()), &problem))
			assert.Equal(t, "invalid", problem.Code)
			assert.Equal(t, serrors.Reason("validation_failed"), problem.Reason)
			assert.Equal(t, tt.message, problem.Detail)
			assert.Equal(t, []serrors.PublicField{{Field: "value", Reason: "validation_failed", Message: tt.message}}, problem.Fields)
		})
	}

	ctx := suite.Environment().Ctx
	_, err := store.Set(ctx, key, 5*time.Second, "")
	require.ErrorIs(t, err, runtimesettings.ErrValidationFailed)

	resp := suite.GET(path).Expect(t).Status(http.StatusOK)
	var current controllers.RuntimeSettingResponse
	require.NoError(t, json.Unmarshal([]byte(resp.Body()), &current))
	assert.Equal(t, "45s", current.Value)
	assert.Equal(t, int64(1), current.Revision)

	history, err := store.History(ctx, key, runtimesettings.HistoryOptions{Limit: 10})
	require.NoError(t, err)
	assert.Equal(t, int64(1), history.Total)
}

func TestSystemInfo_RendersReadableActiveRuntimeSettingOverrides(t *testing.T) {
	suite, store := setupRuntimeSettingsAPITest(t, coreperms.RuntimeSettingsRead)
	suite.Register(controllers.NewHealthUIController(map[string]any{
		"options": &controllers.HealthUIControllerOptions{
			BuildViewModel: viewmodels.DefaultBuildViewModel(viewmodels.SystemInfoBuilderOptions{
				Pool:            suite.Environment().Pool,
				RuntimeSettings: store,
			}),
		},
	}))

	// Write overrides as system actor (no user in ctx): one readable by RuntimeSettingsRead,
	// and one requiring RoleRead which our test user does NOT have.
	sysCtx := composables.WithTenantID(t.Context(), suite.Environment().Tenant.ID)
	_, err := store.Set(sysCtx, "insurance.brv", int64(412000), "Decree update")
	require.NoError(t, err)
	_, err = store.Set(sysCtx, "edo.mode", "lenient", "Restricted override")
	require.NoError(t, err)

	resp := suite.GET("/system/info/metrics").
		Header("HX-Request", "true").
		Expect(t).
		Status(http.StatusOK)

	body := resp.Body()
	assert.Contains(t, body, `data-runtime-setting-override="insurance.brv"`)
	assert.Contains(t, body, "412000 UZS")
	assert.Contains(t, body, "375000 UZS")
	assert.NotContains(t, body, `data-runtime-setting-override="edo.mode"`, "unreadable overrides must not leak onto /system/info")
}

func TestRuntimeSettingsAPI_OriginGuardRejectsSameSiteAndCrossSiteWrites(t *testing.T) {
	suite, store := setupRuntimeSettingsAPITest(t, coreperms.RuntimeSettingsRead, coreperms.RuntimeSettingsUpdate)

	// Save an override first so we can verify rejected resets leave it intact.
	suite.PUT("/api/settings/runtime/insurance.brv").
		JSON(map[string]any{"value": 410000, "reason": "seed"}).
		Expect(t).
		Status(http.StatusOK)

	// Same-site form POST to /reset is rejected with 403.
	suite.POST("/api/settings/runtime/insurance.brv/reset").
		Header("Sec-Fetch-Site", "same-site").
		Expect(t).
		Status(http.StatusForbidden)

	// Cross-site POST to /reset is rejected with 403.
	suite.POST("/api/settings/runtime/insurance.brv/reset").
		Header("Sec-Fetch-Site", "cross-site").
		Expect(t).
		Status(http.StatusForbidden)

	// Legacy browser without Sec-Fetch-Site whose Origin differs from Host is rejected with 403.
	suite.PUT("/api/settings/runtime/insurance.brv").
		Header("Origin", "https://sibling.example.com").
		JSON(map[string]any{"value": 420000}).
		Expect(t).
		Status(http.StatusForbidden)

	// Override remains untouched.
	val, err := store.GetInt64(suite.Environment().Ctx, "insurance.brv")
	require.NoError(t, err)
	assert.Equal(t, int64(410000), val)

	// Safe GET with Sec-Fetch-Site: same-site is allowed.
	suite.GET("/api/settings/runtime").
		Header("Sec-Fetch-Site", "same-site").
		Expect(t).
		Status(http.StatusOK)

	// Same-origin POST to /reset is allowed.
	suite.POST("/api/settings/runtime/insurance.brv/reset").
		Header("Sec-Fetch-Site", "same-origin").
		JSON(map[string]any{"reason": "legit reset"}).
		Expect(t).
		Status(http.StatusOK)
}

// The list carries what the screen's group tabs and its reason dialog need: every readable group in
// Group.Order with its count and overridden count (also under ?group=, so every tab stays), and each
// setting's require_reason, which the screen reads to ask for a reason instead of a list badge.
func TestRuntimeSettingsAPI_ListFeedsGroupTabsAndReasonDialog(t *testing.T) {
	suite, _ := setupRuntimeSettingsAPITest(t, coreperms.RuntimeSettingsRead, coreperms.RuntimeSettingsUpdate)
	suite.PUT("/api/settings/runtime/insurance.brv").
		JSON(map[string]any{"value": 400000, "revision": 0}).
		Expect(t).
		Status(http.StatusOK)

	type tab struct {
		Key             string
		Order           int
		Count           int
		OverriddenCount int
	}
	tabs := func(list controllers.RuntimeSettingsListResponse) []tab {
		out := make([]tab, 0, len(list.Groups))
		for _, g := range list.Groups {
			out = append(out, tab{Key: g.Key, Order: g.Order, Count: g.Count, OverriddenCount: g.OverriddenCount})
		}
		return out
	}
	want := []tab{{"osago24", 10, 1, 0}, {"insurance", 20, 1, 1}, {"edo", 30, 1, 0}}
	for _, path := range []string{"/api/settings/runtime", "/api/settings/runtime?group=insurance", "/api/settings/runtime?q=timeout"} {
		var list controllers.RuntimeSettingsListResponse
		require.NoError(t, json.Unmarshal([]byte(suite.GET(path).Expect(t).Status(http.StatusOK).Body()), &list))
		assert.Equal(t, want, tabs(list), path)
	}

	var list controllers.RuntimeSettingsListResponse
	require.NoError(t, json.Unmarshal([]byte(suite.GET("/api/settings/runtime").Expect(t).Status(http.StatusOK).Body()), &list))
	reason := map[string]bool{}
	for _, item := range list.Items {
		reason[item.Key] = item.RequireReason
	}
	assert.Equal(t, map[string]bool{"osago24.uzum_payouts": true, "insurance.brv": false, "edo.timeout": false}, reason)
}

// /settings/runtime?group=<group> renders the screen (the group is read by the client) with the strings
// of its group tabs, and without the removed «reason required» badge's string.
func TestRuntimeSettingsPage_GroupDeepLinkRendersTheTabbedScreen(t *testing.T) {
	suite, _ := setupRuntimeSettingsAPITest(t, coreperms.RuntimeSettingsRead)
	b, err := runtimesettingsui.DefaultBundle()
	require.NoError(t, err)
	keys, err := core.RuntimeSettingsMessageKeys()
	require.NoError(t, err)
	assert.Contains(t, keys, "RuntimeSettings.Screen.Group.All")
	assert.Contains(t, keys, "RuntimeSettings.Screen.Group.Label")
	assert.NotContains(t, keys, "RuntimeSettings.Screen.ReasonRequired")
	page, err := runtimesettingsui.NewController(runtimesettingsui.Config{Host: b.Manifest, Assets: b.Handler, MessageKeys: keys})
	require.NoError(t, err)
	suite.Register(page)

	resp := suite.GET("/settings/runtime?group=insurance").Expect(t).Status(http.StatusOK)
	resp.Contains("Setting groups").Contains("All groups").NotContains("Reason required")
}

func TestRuntimeSettingsStoredOverrideCannotRestoreExcludedFeature(t *testing.T) {
	suite, fullStore := setupRuntimeSettingsAPITest(t, coreperms.RuntimeSettingsRead)
	env := suite.Environment()
	ctx := composables.WithTenantID(t.Context(), env.TenantID())
	const key = "osago24.uzum_payouts"

	_, err := env.Pool.Exec(ctx, `INSERT INTO public.runtime_settings (tenant_id, key, value_json) VALUES ($1, $2, 'true')`, env.TenantID(), key)
	require.NoError(t, err)
	current, err := fullStore.GetBool(ctx, key)
	require.NoError(t, err)
	require.True(t, current)

	profile, err := entitlements.NewBuildProfile("starter", map[composition.FeatureKey]bool{"osago24": false})
	require.NoError(t, err)
	def, ok := fullStore.Registry().Get(key)
	require.True(t, ok)
	engine := composition.NewEngine()
	require.NoError(t, engine.Register(runtimeSettingsTestComponent{
		feature: "osago24",
		defs:    []runtimesettings.Definition{def},
	}))
	build := composition.NewBuildContext(nil, composition.WithEntitlementPolicy(composition.NewEntitlementPolicy(profile, nil)))
	container, err := engine.Compile(build)
	require.NoError(t, err)
	store := runtimesettings.NewStore(container.RuntimeSettingsRegistry(), env.Pool)

	_, err = store.GetBool(ctx, key)
	require.ErrorIs(t, err, runtimesettings.ErrKeyNotRegistered)
	overrides, err := store.ListOverrides(ctx)
	require.NoError(t, err)
	require.Empty(t, overrides)
}
