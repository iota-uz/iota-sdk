package core

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/appconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/googleoauthconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/cookies"
	httpsession "github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/session"
)

type storedSession struct {
	session.Repository
	session session.Session
}

func (r storedSession) GetByToken(context.Context, string) (session.Session, error) {
	return r.session, nil
}

func (r storedSession) GetByTokenAnyTenant(context.Context, string) (session.Session, error) {
	return r.session, nil
}

func TestNewCoreBrowserSessionService_FollowsIPBinding(t *testing.T) {
	t.Parallel()
	store := services.NewSessionService(storedSession{session: session.New("token", 1, uuid.New(), "203.0.113.9", "test-agent")}, nil, nil)
	c := &component{options: &ModuleOptions{}}
	auth := c.newCoreAuthService(nil, store, &googleoauthconfig.Config{}, &httpconfig.Config{}, &cookies.Config{},
		&httpsession.Config{IPBinding: httpsession.IPBindingStrict}, &appconfig.Config{}, logrus.New())
	browser := newCoreBrowserSessionService(store, unusedUsers{}, &httpconfig.Config{}, &cookies.Config{SID: "sid"}, &appconfig.Config{}, auth)

	request := httptest.NewRequest(http.MethodGet, "/login", nil)
	request.AddCookie(&http.Cookie{Name: "sid", Value: "token"})
	offered, err := browser.Resolve(nil, request.WithContext(
		composables.WithParams(context.Background(), &composables.Params{IP: "198.51.100.1"})))
	require.NoError(t, err)
	require.Empty(t, offered)
}

func TestNewCoreBrowserSessionService_SecureCookies(t *testing.T) {
	t.Parallel()
	c := &component{options: &ModuleOptions{}}
	for origin, want := range map[string]bool{"https://staging.example.com": true, "http://staging.example.com": false} {
		httpCfg := &httpconfig.Config{OriginOverride: origin}
		appCfg := &appconfig.Config{Environment: "staging"}
		store := services.NewSessionService(storedSession{}, nil, nil)
		auth := c.newCoreAuthService(nil, store, &googleoauthconfig.Config{}, httpCfg, &cookies.Config{}, &httpsession.Config{}, appCfg, logrus.New())
		w := httptest.NewRecorder()
		newCoreBrowserSessionService(store, unusedUsers{}, httpCfg, &cookies.Config{SID: "sid"}, appCfg, auth).Clear(w)

		result := w.Result()
		require.NoError(t, result.Body.Close())
		require.Len(t, result.Cookies(), 1)
		require.Equal(t, want, result.Cookies()[0].Secure, origin)
	}
}

type unusedUsers struct{ user.Repository }

func (unusedUsers) GetByID(context.Context, uint) (user.User, error) {
	return nil, errors.New("the session must be rejected before its user is loaded")
}

func TestNewCoreAuthService_IPBinding(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		config  httpsession.Config
		options []services.AuthServiceOption
		wantErr error
	}{
		{"default", httpsession.Config{}, nil, nil},
		{"configured strict", httpsession.Config{IPBinding: httpsession.IPBindingStrict}, nil, services.ErrIPMismatch},
		{"explicit option overrides config", httpsession.Config{IPBinding: httpsession.IPBindingStrict},
			[]services.AuthServiceOption{services.WithIPBindingMode(services.IPBindingDisabled)}, nil},
		{"explicit option without config", httpsession.Config{IPBinding: httpsession.IPBindingDisabled},
			[]services.AuthServiceOption{services.WithIPBindingMode(services.IPBindingStrict)}, services.ErrIPMismatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := storedSession{session: session.New("token", 1, uuid.New(), "203.0.113.9", "test-agent")}
			c := &component{options: &ModuleOptions{AuthServiceOptions: tc.options}}
			auth := c.newCoreAuthService(nil, services.NewSessionService(repo, nil, nil),
				&googleoauthconfig.Config{}, &httpconfig.Config{}, &cookies.Config{}, &tc.config, &appconfig.Config{}, logrus.New())

			ctx := composables.WithParams(context.Background(), &composables.Params{IP: "198.51.100.1"})
			_, err := auth.Authorize(ctx, "token")
			require.ErrorIs(t, err, tc.wantErr)
		})
	}
}
