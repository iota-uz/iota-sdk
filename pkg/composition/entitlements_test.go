package composition

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/config"
	"github.com/iota-uz/iota-sdk/pkg/config/providers/env"
	"github.com/iota-uz/iota-sdk/pkg/entitlements"
	"github.com/iota-uz/iota-sdk/pkg/health"
	"github.com/iota-uz/iota-sdk/pkg/runtimesettings"
	"github.com/iota-uz/iota-sdk/pkg/spotlight"
	"github.com/iota-uz/iota-sdk/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type entitledController string

func (c entitledController) Descriptor() application.ControllerDescriptor {
	return application.ControllerDescriptor{
		ID:     string(c),
		Routes: []application.RouteSpec{application.Get("/"+string(c), application.Public())},
		Nav:    []application.NavNode{{ID: string(c), TitleKey: string(c), Path: "/" + string(c)}},
	}
}

func (c entitledController) Register(r *mux.Router) {
	r.HandleFunc("/"+string(c), func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}).Methods(http.MethodGet)
}

type entitledSpotlight struct{ spotlight.StaticProvider }

func (entitledSpotlight) StreamDocuments(context.Context, spotlight.ProviderScope, spotlight.DocumentBatchEmitter) error {
	return nil
}

type splitEntitlementComponent struct{ testComponent }

func (splitEntitlementComponent) CoreProviders(b *Builder) error {
	Provide[greetingPort](b, &greetingService{value: "shared"})
	return nil
}

func TestEntitlements_CompileIntersectionAndMount(t *testing.T) {
	ctx := t.Context()
	t.Setenv("ACCOUNTING_ENABLED", "true")
	t.Setenv("EDO_ENABLED", "true")
	source, err := config.Build(env.New())
	require.NoError(t, err)
	require.True(t, source.HasPrefix("accounting"))
	require.True(t, source.HasPrefix("edo"))

	profile, err := entitlements.NewBuildProfile("claims-and-edo", map[FeatureKey]bool{
		"accounting": false, "edo": true, "claims": true, "omitted": false, "paused": true,
	})
	require.NoError(t, err)
	pub, priv, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	tenant := uuid.New()
	now := time.Now()
	data, err := entitlements.SignLicense([]byte(fmt.Sprintf(
		`{"customer":"Example","tenant":%q,"edition":"starter","features":["accounting","claims","unknown","paused"],"issued_at":%q,"key_id":"vendor"}`,
		tenant, now.Format(time.RFC3339Nano),
	)), priv)
	require.NoError(t, err)
	license, err := entitlements.VerifyLicense(data, "vendor", pub, tenant, now)
	require.NoError(t, err)

	registered := []string{}
	started := []string{}
	surface := func(name string) func(*Builder) error {
		return func(b *Builder) error {
			registered = append(registered, name)
			AddControllers(b, entitledController(name))
			AddSettings(b, types.SettingsSection{Key: name, Name: name, Pages: []types.SettingsPage{{Key: name, Name: name, Href: "/" + name}}})
			AddRuntimeSettings(b, runtimesettings.Definition{
				Key: name + ".enabled", Group: runtimesettings.Group{Key: name, LabelKey: name},
				LabelKey: name + ".enabled", Type: runtimesettings.TypeBool, Default: true,
			})
			ContributeSpotlightProviders(b, func(*Container) ([]spotlight.SearchProvider, error) {
				return []spotlight.SearchProvider{entitledSpotlight{spotlight.StaticProvider{ID: name}}}, nil
			})
			ContributeSchemas(b, func(*Container) ([]application.GraphSchema, error) {
				return []application.GraphSchema{{BasePath: "/" + name}}, nil
			})
			ContributeHooks(b, func(*Container) ([]Hook, error) {
				return []Hook{{Name: name, Start: func(context.Context) (StopFn, error) {
					started = append(started, name)
					return nil, nil
				}}}, nil
			})
			return nil
		}
	}

	claims := testComponent{descriptor: Descriptor{Name: "claims", Feature: "claims", Requires: []string{"accounting"}}, build: func(b *Builder) error {
		ProvideFunc(b, func(service greetingPort) string { return service.Greet() })
		return surface("claims")(b)
	}}
	accounting := splitEntitlementComponent{testComponent{
		descriptor: Descriptor{Name: "accounting", Feature: "accounting", RequiresSurfaces: []string{"never-registered"}},
		build:      surface("accounting"),
	}}
	edo := testComponent{descriptor: Descriptor{Name: "edo"}, build: func(b *Builder) error {
		return ForFeature(b, "edo", surface("edo"))
	}}
	unknown := testComponent{descriptor: Descriptor{Name: "unknown", Feature: "unknown"}, build: surface("unknown")}

	paused := testComponent{descriptor: Descriptor{Name: "paused", Feature: "paused"}, build: func(b *Builder) error {
		IfConfigured(b, "paused.runtime", &gatedCfg{}, func() {
			AddControllers(b, entitledController("paused"))
		})
		return nil
	}}

	engine := NewEngine()
	require.NoError(t, engine.Register(claims, accounting, edo, unknown, paused))
	policy := NewEntitlementPolicy(profile, license)
	container, err := engine.Compile(NewBuildContext(nil, source, WithEntitlementPolicy(policy)), CapabilityAPI)
	require.NoError(t, err)
	serviceResult, err := Resolve[string](container)
	require.NoError(t, err)
	assert.Equal(t, "shared", serviceResult)
	assert.Equal(t, []string{"claims"}, registered)

	router := mux.NewRouter()
	for _, controller := range container.Controllers() {
		controller.Register(router)
	}
	for name, status := range map[string]int{
		"claims": http.StatusNoContent, "accounting": http.StatusNotFound, "edo": http.StatusNotFound, "unknown": http.StatusNotFound, "paused": http.StatusNotFound,
	} {
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/"+name, nil))
		assert.Equal(t, status, resp.Code, name)
	}

	require.Len(t, container.NavItems(), 1)
	assert.Equal(t, "claims", container.NavItems()[0].Key)
	require.Len(t, container.SettingsSections(), 1)
	assert.Equal(t, "claims", container.SettingsSections()[0].Key)
	require.Len(t, container.SpotlightProviders(), 1)
	assert.Equal(t, "claims", container.SpotlightProviders()[0].ProviderID())
	require.Len(t, container.GraphSchemas(), 1)
	assert.Equal(t, "/claims", container.GraphSchemas()[0].BasePath)

	store := container.RuntimeSettingsStore()
	_, err = store.Set(ctx, "accounting.enabled", true, "try to enable a disabled feature")
	require.ErrorIs(t, err, runtimesettings.ErrKeyNotRegistered)
	_, err = store.Set(ctx, "edo.enabled", true, "try to enable an unlicensed feature")
	require.ErrorIs(t, err, runtimesettings.ErrKeyNotRegistered)

	require.NoError(t, Start(ctx, container))
	t.Cleanup(func() { assert.NoError(t, Stop(context.Background(), container)) })
	assert.Equal(t, []string{"claims"}, started)

	registry, err := Resolve[health.CapabilityRegistry](container)
	require.NoError(t, err)
	assert.Equal(t, health.StatusDisabled, mustFirstCapability(t, registry, "paused.runtime").Status)
	statuses := map[string]health.Status{}
	for _, cap := range health.NewCapabilityService(registry).GetCapabilities(ctx) {
		if !strings.HasPrefix(cap.Key, "entitlement.") {
			continue
		}
		assert.Equal(t, "claims-and-edo", cap.Source)
		assert.False(t, cap.Enabled)
		statuses[cap.Key] = cap.Status
	}
	assert.Equal(t, map[string]health.Status{
		"entitlement.profile":            health.StatusPermittedByPolicy,
		"entitlement.feature.accounting": health.StatusDisabledByBuild,
		"entitlement.feature.claims":     health.StatusPermittedByPolicy,
		"entitlement.feature.paused":     health.StatusPermittedByPolicy,
		"entitlement.feature.edo":        health.StatusDisabledByLicense,
		"entitlement.feature.omitted":    health.StatusDisabledByBuild,
		"entitlement.feature.unknown":    health.StatusDisabledByBuild,
	}, statuses)
}

func TestEntitlements_ExplicitSurfaceDependency(t *testing.T) {
	t.Parallel()

	target := splitEntitlementComponent{testComponent{descriptor: Descriptor{Name: "target", Feature: "target"}}}
	consumer := testComponent{descriptor: Descriptor{Name: "consumer", RequiresSurfaces: []string{"target"}}}
	engine := NewEngine()
	require.NoError(t, engine.Register(consumer, target))

	for _, allowed := range []bool{true, false} {
		profile, err := entitlements.NewBuildProfile("demo", map[FeatureKey]bool{"target": allowed})
		require.NoError(t, err)
		_, err = engine.Compile(NewBuildContext(nil, WithEntitlementPolicy(NewEntitlementPolicy(profile, nil))))
		if allowed {
			require.NoError(t, err)
		} else {
			require.ErrorContains(t, err, `component "consumer" requires unavailable surface "target"`)
		}
	}
}

func TestEntitlements_InvalidLicenseFailsBeforeBuild(t *testing.T) {
	t.Parallel()

	engine := NewEngine()
	require.NoError(t, engine.Register(testComponent{
		descriptor: Descriptor{Name: "unreachable"},
		build: func(*Builder) error {
			t.Fatal("Build called with invalid license")
			return nil
		},
	}))
	policy := NewEntitlementPolicy(nil, new(entitlements.VerifiedLicense))
	_, err := engine.Compile(NewBuildContext(nil, WithEntitlementPolicy(policy)))
	require.ErrorContains(t, err, "verified license required")
}
