package services

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/appconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/googleoauthconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/cookies"
)

// The Google sign-in cookies reach the callback whatever path started the
// sign-in, and are Secure wherever the public address is https.
func TestGoogleSignInCookies(t *testing.T) {
	t.Parallel()
	for origin, secure := range map[string]bool{"https://staging.example.com": true, "http://localhost:3200": false} {
		auth := NewAuthService(nil, nil, &googleoauthconfig.Config{}, &httpconfig.Config{OriginOverride: origin},
			&cookies.Config{SID: "sid", OAuthState: "oauthState"}, &appconfig.Config{Environment: "staging"}, nil)
		w := httptest.NewRecorder()
		_, err := auth.GoogleAuthenticateFor(w, "/", "")
		require.NoError(t, err)
		response := http.Response{Header: w.Header()}
		set := response.Cookies()
		require.Len(t, set, 2)
		for _, cookie := range set {
			require.Equal(t, "/", cookie.Path, cookie.Name)
			require.Equal(t, secure, cookie.Secure, "%s on %s", cookie.Name, origin)
			require.True(t, cookie.HttpOnly, cookie.Name)
		}
	}
}

func TestBrowserSessionCookie_Secure(t *testing.T) {
	t.Parallel()
	browser := NewBrowserSessionService(nil, nil, &cookies.Config{SID: "sid"}, &appconfig.Config{Environment: "staging"})
	require.False(t, browser.clearCookie().Secure)
	browser.SetSecureCookies(true)
	require.True(t, browser.clearCookie().Secure)
	production := NewBrowserSessionService(nil, nil, &cookies.Config{SID: "sid"}, &appconfig.Config{Environment: "production"})
	require.True(t, production.clearCookie().Secure)
}
