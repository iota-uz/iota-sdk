package runtimesettings

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/language"

	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/intl"
)

func newController(t *testing.T, cfg Config) *Controller {
	t.Helper()
	b, err := DefaultBundle()
	require.NoError(t, err)
	cfg.Host = b.Manifest
	if cfg.Assets == nil {
		cfg.Assets = b.Handler
	}
	c, err := NewController(cfg)
	require.NoError(t, err)
	return c
}

// The page is a client route open to every signed-in user (the API filters each setting by its own
// ReadPermission); the bundle's files are public.
func TestDescriptorRoutes(t *testing.T) {
	t.Parallel()
	d := newController(t, Config{}).Descriptor()
	require.Len(t, d.Routes, 2)
	page := d.Routes[0]
	assert.Equal(t, http.MethodGet, page.Method)
	assert.Equal(t, DefaultPath, page.Path)
	assert.Equal(t, application.RouteRendererClient, page.Renderer)
	assert.Equal(t, RouteID, page.RouteID)
	assert.NotEmpty(t, page.FeatureID)
	assets := d.Routes[1]
	assert.True(t, assets.Prefix)
	assert.Equal(t, AssetsPath, assets.Path)
}

// Paths are configurable, trailing slashes dropped; the screen gets them as its props.
func TestBuildPassesThePaths(t *testing.T) {
	t.Parallel()
	c := newController(t, Config{Path: "/admin/runtime/", APIPath: "/api/v2/runtime/"})
	assert.Equal(t, "/admin/runtime", c.Path())
	payload, err := c.build(context.Background(), nil)
	require.NoError(t, err)
	assert.Equal(t, "Runtime settings", payload.Title)
	raw, err := json.Marshal(payload.Screen.Props())
	require.NoError(t, err)
	assert.JSONEq(t, `{"basePath":"/admin/runtime","apiPath":"/api/v2/runtime","settingsPath":"/settings"}`, string(raw))

	d := newController(t, Config{}).cfg
	assert.Equal(t, DefaultAPIPath, d.APIPath)
}

// The client gets the full locale tag: uz-Cyrl formats dates in Cyrillic, not as Latin uz.
func TestLocaleTagKeepsTheScript(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "en", localeTag(context.Background()))
	for _, tag := range []string{"uz-Cyrl", "uz", "ru", "pt-BR"} {
		ctx := intl.WithLocale(context.Background(), language.MustParse(tag))
		assert.Equal(t, tag, localeTag(ctx))
	}
}
