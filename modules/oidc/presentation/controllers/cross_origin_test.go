package controllers_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/middleware"
)

// Clients on other origins post to the provider's endpoints. Choosing the
// account uses the browser's sessions, so it stays protected.
func TestProviderEndpoints_AcceptOtherOrigins(t *testing.T) {
	t.Parallel()
	p := newProvider(t, "web")
	p.router.Use(middleware.CSRF(nil))
	post := func(path string) int {
		request := httptest.NewRequest(http.MethodPost, path, nil).WithContext(p.ctx)
		request.Header.Set("Origin", "https://client.example.test")
		request.Header.Set("Sec-Fetch-Site", "cross-site")
		request.AddCookie(&http.Cookie{Name: "any", Value: "cookie"})
		recorder := httptest.NewRecorder()
		p.router.ServeHTTP(recorder, request)
		return recorder.Code
	}
	for _, path := range []string{"/oidc/token", "/oidc/revoke", "/oidc/end_session", "/oidc/authorize", "/oidc/register"} {
		require.NotEqual(t, http.StatusForbidden, post(path), path)
	}
	require.Equal(t, http.StatusForbidden, post("/oidc/authorize/select"))
}
