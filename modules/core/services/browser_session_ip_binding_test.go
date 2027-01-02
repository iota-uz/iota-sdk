package services_test

import (
	"context"
	"net/http"
	"net/http/cookiejar"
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

// strictBrowser is one browser of a deployment with strict IP binding. Its jar
// carries every Set-Cookie to the next request.
type strictBrowser struct {
	t        *testing.T
	f        *itf.TestEnvironment
	jar      *cookiejar.Jar
	service  *services.BrowserSessionService
	sessions *services.SessionService
}

func newStrictBrowser(t *testing.T) *strictBrowser {
	t.Helper()
	f := setupTestWithPermissions(t)
	persistAuthTestUser(t, f)
	jar, err := cookiejar.New(nil)
	require.NoError(t, err)
	sessions := itf.GetService[services.SessionService](f)
	service := services.NewBrowserSessionService(
		sessions,
		persistence.NewUserRepository(persistence.NewUploadRepository()),
		&cookies.Config{SID: "sid"},
		&appconfig.Config{},
	)
	service.SetSessionAddressValidator(services.NewAuthService(nil, sessions,
		&googleoauthconfig.Config{}, &httpconfig.Config{}, &cookies.Config{}, &appconfig.Config{}, logrus.New(),
		services.WithIPBindingMode(services.IPBindingStrict)))
	return &strictBrowser{t: t, f: f, jar: jar, service: service, sessions: sessions}
}

func (b *strictBrowser) request(address string, handle http.HandlerFunc) {
	b.t.Helper()
	r := httptest.NewRequest(http.MethodGet, "http://app.example.test/", nil).
		WithContext(composables.WithParams(b.f.Ctx, &composables.Params{IP: address}))
	for _, cookie := range b.jar.Cookies(r.URL) {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	handle(w, r)
	b.jar.SetCookies(r.URL, w.Result().Cookies())
}

func (b *strictBrowser) signIn(address string, userID uint) string {
	b.t.Helper()
	token := uuid.NewString()
	require.NoError(b.t, b.sessions.Create(b.f.Ctx, &session.CreateDTO{
		Token: token, UserID: userID, TenantID: b.f.Tenant.ID, IP: address, UserAgent: "test",
	}))
	sess, err := b.sessions.GetBrowserSessionByToken(b.f.Ctx, token)
	require.NoError(b.t, err)
	b.request(address, func(w http.ResponseWriter, r *http.Request) {
		cookie, err := b.service.AddFromRequest(r.Context(), r, sess)
		if assert.NoError(b.t, err) {
			http.SetCookie(w, cookie)
		}
	})
	return token
}

// load opens a page and returns the active token and the tokens offered.
func (b *strictBrowser) load(address string) (string, []string) {
	b.t.Helper()
	active, offered := "", []string{}
	b.request(address, func(w http.ResponseWriter, r *http.Request) {
		listed, err := b.service.Resolve(w, r)
		assert.NoError(b.t, err)
		for _, browserSession := range listed {
			offered = append(offered, browserSession.Session.Token())
			if browserSession.Active {
				active = browserSession.Session.Token()
			}
		}
	})
	return active, offered
}

func (b *strictBrowser) signOut(address string) {
	b.t.Helper()
	b.request(address, func(w http.ResponseWriter, r *http.Request) {
		_, err := b.service.RemoveCurrent(w, r)
		assert.NoError(b.t, err)
	})
}

func (b *strictBrowser) signOutAll(address string) {
	b.t.Helper()
	b.request(address, func(w http.ResponseWriter, r *http.Request) {
		assert.NoError(b.t, b.service.RemoveAll(w, r))
	})
}

func (b *strictBrowser) alive(token string) bool {
	b.t.Helper()
	_, err := b.sessions.GetBrowserSessionByToken(b.f.Ctx, token)
	if err != nil {
		require.ErrorIs(b.t, err, persistence.ErrSessionNotFound)
	}
	return err == nil
}

func (b *strictBrowser) anotherUser() uint {
	b.t.Helper()
	// The fixture user takes its ID without advancing the sequence.
	id := b.f.User.ID() + 1000
	_, err := b.f.Tx.Exec(b.f.Ctx, `
		INSERT INTO users (id, tenant_id, type, first_name, last_name, email, ui_language)
		VALUES ($1, $2, 'user', 'Second', 'User', $3, 'en')`,
		id, b.f.Tenant.ID, "second-"+uuid.NewString()+"@example.test")
	require.NoError(b.t, err)
	return id
}

func TestBrowserSessionService_StrictBindingAcrossRequests(t *testing.T) {
	t.Parallel()
	const home, elsewhere = "203.0.113.9", "198.51.100.1"

	// refused signs in at home and loads a page from elsewhere.
	refused := func(t *testing.T) (*strictBrowser, string) {
		t.Helper()
		b := newStrictBrowser(t)
		token := b.signIn(home, b.f.User.ID())
		active, offered := b.load(elsewhere)
		require.Empty(t, active)
		require.Empty(t, offered)
		return b, token
	}

	t.Run("works again from its own address, sign-out from another ends it", func(t *testing.T) {
		b, token := refused(t)
		active, offered := b.load(home)
		assert.Equal(t, token, active)
		assert.Equal(t, []string{token}, offered)

		b.load(elsewhere)
		b.signOut(elsewhere)
		assert.False(t, b.alive(token))
		_, offered = b.load(home)
		assert.Empty(t, offered)
	})

	t.Run("sign-out everywhere ends it", func(t *testing.T) {
		b, token := refused(t)
		b.signOutAll(elsewhere)
		assert.False(t, b.alive(token))
	})

	t.Run("signing in again replaces it", func(t *testing.T) {
		b, token := refused(t)
		replacement := b.signIn(elsewhere, b.f.User.ID())
		assert.False(t, b.alive(token))
		active, offered := b.load(elsewhere)
		assert.Equal(t, replacement, active)
		assert.Equal(t, []string{replacement}, offered)
	})

	t.Run("another account takes over only when chosen", func(t *testing.T) {
		b := newStrictBrowser(t)
		other := b.signIn(elsewhere, b.anotherUser())
		token := b.signIn(home, b.f.User.ID())

		active, offered := b.load(elsewhere)
		assert.Empty(t, active)
		assert.Equal(t, []string{other}, offered)
		active, offered = b.load(home)
		assert.Equal(t, token, active)
		assert.Equal(t, []string{token}, offered)

		activate := func(chosen string) error {
			var err error
			b.request(elsewhere, func(w http.ResponseWriter, r *http.Request) {
				_, err = b.service.Activate(w, r, services.BrowserSessionReference(chosen))
			})
			return err
		}
		require.ErrorIs(t, activate(token), persistence.ErrSessionNotFound)
		require.NoError(t, activate(other))
		active, _ = b.load(elsewhere)
		assert.Equal(t, other, active)

		b.signOut(elsewhere)
		assert.False(t, b.alive(other))
		assert.True(t, b.alive(token))
		active, _ = b.load(home)
		assert.Equal(t, token, active)
	})
}
