package services_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/appconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/googleoauthconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/cookies"
	"github.com/iota-uz/iota-sdk/pkg/itf"
)

func TestBrowserSessionService_IPBinding(t *testing.T) {
	t.Parallel()
	const home, elsewhere = "203.0.113.9", "198.51.100.1"

	for _, tc := range []struct {
		name     string
		mode     services.IPBindingMode
		address  string
		accepted bool
	}{
		{"disabled from another address", services.IPBindingDisabled, elsewhere, true},
		{"warn from another address", services.IPBindingWarn, elsewhere, true},
		{"strict from the same address", services.IPBindingStrict, home, true},
		{"strict from another address", services.IPBindingStrict, elsewhere, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setupTestWithPermissions(t)
			persistAuthTestUser(t, f)
			store := itf.GetService[services.SessionService](f)
			browser := itf.GetService[services.BrowserSessionService](f)
			sid := itf.GetService[cookies.Config](f).SID
			browser.SetSessionAddressValidator(services.NewAuthService(nil, store,
				&googleoauthconfig.Config{}, &httpconfig.Config{}, &cookies.Config{}, &appconfig.Config{}, logrus.New(),
				services.WithIPBindingMode(tc.mode)))

			create := func() string {
				token := uuid.NewString()
				require.NoError(t, store.Create(f.Ctx, &session.CreateDTO{
					Token: token, UserID: f.User.ID(), TenantID: f.Tenant.ID, IP: home, UserAgent: "test",
				}))
				return token
			}
			ctx := composables.WithParams(f.Ctx, &composables.Params{IP: tc.address})
			request := func(token string) *http.Request {
				r := httptest.NewRequest(http.MethodGet, "/login", nil).WithContext(ctx)
				r.AddCookie(&http.Cookie{Name: sid, Value: token})
				return r
			}
			requireRevoked := func(ctx context.Context, token string) {
				_, err := store.GetByToken(ctx, token)
				require.ErrorIs(t, err, persistence.ErrSessionNotFound)
			}

			token := create()
			listed, err := browser.Resolve(nil, request(token))
			require.NoError(t, err)
			assert.Equal(t, tc.accepted, len(listed) == 1)
			_, err = browser.Active(nil, request(token))
			assert.Equal(t, tc.accepted, err == nil, "Active: %v", err)
			_, err = browser.Activate(httptest.NewRecorder(), request(token), services.BrowserSessionReference(token))
			assert.Equal(t, tc.accepted, err == nil, "Activate: %v", err)

			replacement, err := store.GetBrowserSessionByToken(f.Ctx, create())
			require.NoError(t, err)
			_, err = browser.Add(ctx, token, replacement)
			require.NoError(t, err)
			requireRevoked(f.Ctx, token)

			_, err = browser.RemoveCurrent(httptest.NewRecorder(), request(replacement.Token()))
			require.NoError(t, err)
			requireRevoked(f.Ctx, replacement.Token())

			token = create()
			require.NoError(t, browser.RemoveAll(httptest.NewRecorder(), request(token)))
			requireRevoked(f.Ctx, token)
		})
	}
}
