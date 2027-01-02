package bootstrap

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/config"
	"github.com/iota-uz/iota-sdk/pkg/config/providers/static"
	"github.com/iota-uz/iota-sdk/pkg/itf"
)

// The hub of an application refuses a handshake from a foreign origin. A
// recorder cannot be hijacked, so an accepted one ends with 500, not 101.
func TestIotaSource_WebsocketOrigin(t *testing.T) {
	env := itf.Setup(t)
	src, err := config.Build(static.New(map[string]any{"http.allowedorigins": "https://ui.test"}))
	require.NoError(t, err)
	opts := &options{}
	IotaSource(src)(opts)
	app, err := opts.appFactory(context.Background(), &Runtime{Pool: env.Pool, Logger: logrus.New(), Bundle: application.LoadBundle()})
	require.NoError(t, err)
	t.Cleanup(func() { _ = app.Websocket().Close() })

	for origin, status := range map[string]int{
		"https://other.test": http.StatusForbidden,
		"https://ui.test":    http.StatusInternalServerError,
		"http://erp.test":    http.StatusInternalServerError,
	} {
		r := httptest.NewRequest(http.MethodGet, "http://erp.test/ws", nil)
		for name, value := range map[string]string{
			"Origin": origin, "Connection": "Upgrade", "Upgrade": "websocket",
			"Sec-Websocket-Version": "13", "Sec-Websocket-Key": "dGhlIHNhbXBsZSBub25jZQ==",
		} {
			r.Header.Set(name, value)
		}
		w := httptest.NewRecorder()
		app.Websocket().ServeHTTP(w, r)
		require.Equal(t, status, w.Code, origin)
	}
}
