package controllers_test

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/iota-uz/iota-sdk/modules"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/assets"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/controllers"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/templates/pages/account"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/modules/core/services/twofactor"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/cookies"
	httpsession "github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/session"
	"github.com/iota-uz/iota-sdk/pkg/itf"
	tf "github.com/iota-uz/iota-sdk/pkg/twofactor"
	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"
)

// TestAccountController_Tabs covers the tabbed account page: every tab has an
// address that serves the whole page, a tab switch (htmx aimed at the tab
// panel) gets the tab alone, and the ?tab= links of the old page still land.
func TestAccountController_Tabs(t *testing.T) {
	suite := itf.NewSuiteBuilder(t).WithComponents(modules.Components()...).AsUser().Build()
	persistTestUser(t, suite.Env())
	suite.Register(newAccountController(suite))
	cfg := itf.GetService[cookies.Config](suite.Env())
	const token = "account-tabs-token"
	createTestSession(t, suite.Env(), token)

	tabs := []struct {
		path   string
		marker string
	}{
		{"/account", `data-testid="account-profile-form"`},
		{"/account/password", `data-testid="change-password-form"`},
		{"/account/sessions", `data-testid="account-sessions"`},
	}

	for _, tab := range tabs {
		t.Run("full page "+tab.path, func(t *testing.T) {
			body := suite.GET(tab.path).Cookie(cfg.SID, token).Expect(t).Status(http.StatusOK).Body()
			require.Contains(t, body, "<html")
			require.Contains(t, body, `id="`+account.TabPanelID+`"`)
			require.Contains(t, body, tab.marker)
			for _, other := range account.Tabs {
				require.Contains(t, body, `href="`+other.Path+`"`)
			}
		})

		t.Run("tab switch "+tab.path, func(t *testing.T) {
			body := suite.GET(tab.path).Cookie(cfg.SID, token).HTMX().HTMXTarget(account.TabPanelID).
				Expect(t).Status(http.StatusOK).Body()
			require.NotContains(t, body, "<html")
			require.NotContains(t, body, `id="`+account.TabPanelID+`"`)
			require.Contains(t, body, "<title>")
			require.Contains(t, body, tab.marker)
		})

		t.Run("history restore "+tab.path, func(t *testing.T) {
			body := suite.GET(tab.path).Cookie(cfg.SID, token).HTMX().HTMXTarget(account.TabPanelID).HTMXHistoryRestore().
				Expect(t).Status(http.StatusOK).Body()
			require.Contains(t, body, "<html")
		})
	}

	t.Run("the old ?tab= link goes to the tab", func(t *testing.T) {
		suite.GET("/account?tab=password").Cookie(cfg.SID, token).Expect(t).Status(http.StatusFound).RedirectTo("/account/password")
	})

	t.Run("a chip change of the sessions tab still gets the list only", func(t *testing.T) {
		body := suite.GET("/account/sessions").Cookie(cfg.SID, token).HTMX().HTMXTarget("account-sessions-results").
			Expect(t).Status(http.StatusOK).Body()
		require.Contains(t, body, `id="account-sessions-results"`)
		require.NotContains(t, body, `data-testid="account-sessions"`)
	})
}

// TestAccountController_ChangePasswordErrors covers the inline errors of the
// password tab: the form comes back with the field's message, never a page.
func TestAccountController_ChangePasswordErrors(t *testing.T) {
	suite := itf.NewSuiteBuilder(t).WithComponents(modules.Components()...).AsUser().Build()
	persistTestUser(t, suite.Env())
	suite.Register(newAccountController(suite))
	cfg := itf.GetService[cookies.Config](suite.Env())
	const token = "account-password-token"
	createTestSession(t, suite.Env(), token)

	post := func(current, next, confirm string) string {
		return suite.POST(account.PasswordPath).Cookie(cfg.SID, token).HTMX().Form(url.Values{
			"CurrentPassword": {current}, "NewPassword": {next}, "ConfirmPassword": {confirm},
		}).Expect(t).Status(http.StatusOK).Body()
	}

	t.Run("short and mismatched", func(t *testing.T) {
		body := post("", "short", "other")
		require.Contains(t, body, `data-testid="change-password-form"`)
		require.NotContains(t, body, "<html")
		require.Contains(t, body, "Enter your current password.")
		require.Contains(t, body, "The new password must contain at least 8 characters.")
		require.Contains(t, body, "The password confirmation does not match.")
	})

	t.Run("wrong current password", func(t *testing.T) {
		body := post("NotThePassword1!", "ChangedPass123!", "ChangedPass123!")
		require.Contains(t, body, "The current password is incorrect.")
	})
}

func createTestSession(t *testing.T, env *itf.TestEnvironment, token string) {
	t.Helper()
	sessionService := itf.GetService[services.SessionService](env)
	require.NoError(t, sessionService.Create(env.Ctx, &session.CreateDTO{
		UserID: env.User.ID(), TenantID: env.Tenant.ID, IP: "127.0.0.1", UserAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64)", Token: token,
	}))
}

func TestAccountController_Replacement(t *testing.T) {
	suite := itf.NewSuiteBuilder(t).WithComponents(modules.Components()...).AsUser().Build()
	env := suite.Env()
	persistTestUser(t, env)
	repo := persistence.NewUserRepository(persistence.NewUploadRepository())
	require.NoError(t, repo.Update2FASettings(env.Ctx, env.User.ID(), user.Update2FADTO{Method: tf.MethodTOTP, EnabledAt: sql.NullTime{Time: time.Now(), Valid: true}}))
	suite.Register(newAccountController(suite))
	svc := itf.GetService[twofactor.TwoFactorService](env)
	suite.Register(controllers.NewTwoFactorSetupController(
		svc, itf.GetService[services.SessionService](env), itf.GetService[services.UserService](env),
		itf.GetService[httpconfig.Config](env), itf.GetService[httpsession.Config](env),
		itf.GetService[services.BrowserSessionService](env),
	))
	cfg := itf.GetService[cookies.Config](env)
	const token = "account-replacement-token"
	createTestSession(t, env, token)
	twofactor.WithMethods(tf.MethodTOTP)(svc)
	t.Run("reissue requires primary factor", func(t *testing.T) {
		body := suite.POST("/account/2fa/codes").Cookie(cfg.SID, token).Expect(t).Status(200).Body()
		require.NotContains(t, body, `name="Recovery"`)
		suite.POST("/account/2fa/codes").Cookie(cfg.SID, token).Form(url.Values{"Recovery": {"true"}}).Expect(t).Status(403)
	})
	t.Run("no alternative", func(t *testing.T) {
		body := suite.GET(account.PasswordPath).Cookie(cfg.SID, token).Expect(t).Status(http.StatusOK).Body()
		require.NotContains(t, body, `action="/account/2fa/change"`)
		suite.POST("/account/2fa/change").Cookie(cfg.SID, token).Expect(t).Status(http.StatusForbidden)
	})
	twofactor.WithMethods(tf.MethodTOTP, tf.MethodEmail)(svc)
	t.Run("expired proof", func(t *testing.T) {
		body := suite.POST("/login/2fa/setup").Cookie(cfg.SID, token).Form(url.Values{"Proof": {"expired"}, "Method": {"email"}, "NextURL": {account.PasswordPath}}).Expect(t).Status(http.StatusOK).Body()
		require.Contains(t, body, "Failed to set up two-factor authentication")
		require.Contains(t, body, `action="/account/2fa/change"`)
	})
	t.Run("restart", func(t *testing.T) {
		body := suite.GET("/login/2fa/setup?restart=1&next=/account/password").Cookie(cfg.SID, token).Expect(t).Status(http.StatusOK).Body()
		require.Contains(t, body, `action="/account/2fa/change"`)
	})
}

func TestTwoFactorVerify_NoStaleFlash(t *testing.T) {
	suite := itf.NewSuiteBuilder(t).WithComponents(modules.Components()...).AsUser().Build()
	env := suite.Env()
	persistTestUser(t, env)
	repo := persistence.NewUserRepository(persistence.NewUploadRepository())
	const secret = "JBSWY3DPEHPK3PXP"
	require.NoError(t, repo.Update2FASettings(env.Ctx, env.User.ID(), user.Update2FADTO{Method: tf.MethodTOTP, TOTPSecretEncrypted: secret, EnabledAt: sql.NullTime{Time: time.Now(), Valid: true}}))
	locked := false
	svc, err := twofactor.NewTwoFactorService(persistence.NewOTPRepository(), persistence.NewRecoveryCodeRepository(), repo,
		twofactor.WithSecretEncryptor(tf.NewNoopEncryptor()), twofactor.WithOTPSender(tf.NewNoopSender()), twofactor.WithRecoveryCodeCount(1),
		twofactor.WithManagement(twofactor.Management{Lock: func(context.Context, uint) error { locked = true; return nil }}))
	require.NoError(t, err)
	codes, err := svc.RegenerateRecoveryCodes(env.Ctx, env.User.ID())
	require.NoError(t, err)
	sessions := itf.GetService[services.SessionService](env)
	suite.Register(controllers.NewTwoFactorVerifyController(svc, sessions, itf.GetService[services.UserService](env),
		itf.GetService[httpconfig.Config](env), itf.GetService[httpsession.Config](env), itf.GetService[services.BrowserSessionService](env)))
	cfg := itf.GetService[cookies.Config](env)
	otp, err := totp.GenerateCode(secret, time.Now())
	require.NoError(t, err)
	for _, tc := range []struct{ name, path, code string }{{"verify", "", otp}, {"recovery", "/recovery", codes[0]}} {
		t.Run(tc.name, func(t *testing.T) {
			locked = false
			token := "pending-" + tc.name
			require.NoError(t, sessions.Create(env.Ctx, &session.CreateDTO{UserID: env.User.ID(), TenantID: env.Tenant.ID, IP: "127.0.0.1", UserAgent: "test", Token: token, Status: session.StatusPending2FA}))
			res := suite.POST("/login/2fa/verify"+tc.path).Cookie(cfg.SID, token).Form(url.Values{"Code": {tc.code}, "NextURL": {"/account"}}).Expect(t).Status(http.StatusFound)
			res.RedirectTo("/account")
			require.True(t, locked)
			for _, cookie := range res.Cookies() {
				require.NotEqual(t, "success", cookie.Name)
			}
		})
	}
}

func checkTwoFactorTheme(t *testing.T, body string) {
	t.Helper()
	t.Run("loads saved theme", func(t *testing.T) {
		require.Contains(t, body, `<script src="/assets/`+assets.HashFS.HashName("js/theme.js")+`"></script>`)
	})
}

func TestTwoFactorSetup_FreshPassword(t *testing.T) {
	suite := itf.NewSuiteBuilder(t).WithComponents(modules.Components()...).AsUser().Build()
	env := suite.Env()
	persistTestUser(t, env)
	u, err := env.User.SetPassword("TestPass123!")
	require.NoError(t, err)
	_, err = env.Pool.Exec(env.Ctx, "UPDATE users SET password=$1 WHERE id=$2 AND tenant_id=$3", u.Password(), u.ID(), env.Tenant.ID)
	require.NoError(t, err)
	svc := itf.GetService[twofactor.TwoFactorService](env)
	twofactor.WithMethods(tf.MethodTOTP)(svc)
	sessions := itf.GetService[services.SessionService](env)
	suite.Register(controllers.NewTwoFactorSetupController(svc, sessions, itf.GetService[services.UserService](env),
		itf.GetService[httpconfig.Config](env), itf.GetService[httpsession.Config](env), itf.GetService[services.BrowserSessionService](env)))
	cfg := itf.GetService[cookies.Config](env)
	const path = "/login/2fa/setup"
	createTestSession(t, env, "active-setup")
	body := suite.GET(path+"?next=/account/password").Cookie(cfg.SID, "active-setup").Expect(t).Status(200).Body()
	checkTwoFactorTheme(t, body)
	for _, pw := range []string{"", "wrong"} {
		res := suite.POST(path).Cookie(cfg.SID, "active-setup").Form(url.Values{"Method": {"totp"}, "CurrentPassword": {pw}}).Expect(t)
		require.NotContains(t, res.Header("Location"), "challengeId")
		require.Contains(t, res.Status(http.StatusOK).Body(), "The current password is incorrect.")
	}
	require.Contains(t, body, `name="CurrentPassword"`)
	start := func(token, pw string) {
		res := suite.POST(path).Cookie(cfg.SID, token).Form(url.Values{"Method": {"totp"}, "CurrentPassword": {pw}}).Expect(t).Status(302)
		require.Contains(t, res.Header("Location"), "challengeId")
	}
	start("active-setup", "TestPass123!")
	require.NoError(t, sessions.Create(env.Ctx, &session.CreateDTO{UserID: u.ID(), TenantID: env.Tenant.ID, IP: "127.0.0.1", UserAgent: "test", Token: "pending-setup", Status: session.StatusPending2FA}))
	start("pending-setup", "")
	tx, err := composables.UseTx(env.Ctx)
	require.NoError(t, err)
	twofactor.WithMethods(tf.MethodEmail)(svc)
	_, err = tx.Exec(env.Ctx, "UPDATE users SET email=$1 WHERE id=$2 AND tenant_id=$3", "original@example.test", u.ID(), env.Tenant.ID)
	require.NoError(t, err)
	res := suite.POST(path).Cookie(cfg.SID, "pending-setup").Form(url.Values{"Method": {"email"}}).Expect(t).Status(302)
	_, err = tx.Exec(env.Ctx, "UPDATE users SET email=$1 WHERE id=$2 AND tenant_id=$3", "changed@other.test", u.ID(), env.Tenant.ID)
	require.NoError(t, err)
	page := suite.GET(res.Header("Location")).Cookie(cfg.SID, "pending-setup").Expect(t).Status(200).Body()
	require.Contains(t, page, "o•••@example.test")
	require.NotContains(t, page, "original@example.test")
}

func TestAccountController_PolicyFailure(t *testing.T) {
	suite := itf.NewSuiteBuilder(t).WithComponents(modules.Components()...).AsUser().Build()
	env := suite.Env()
	persistTestUser(t, env)
	suite.Register(newAccountController(suite))
	repo := persistence.NewUserRepository(persistence.NewUploadRepository())
	require.NoError(t, repo.Update2FASettings(env.Ctx, env.User.ID(), user.Update2FADTO{Method: tf.MethodTOTP, EnabledAt: sql.NullTime{Time: time.Now(), Valid: true}}))
	createTestSession(t, env, "policy-error")
	svc := itf.GetService[twofactor.TwoFactorService](env)
	twofactor.WithManagement(twofactor.Management{Required: func(context.Context, user.User) (bool, error) { return false, errors.New("policy unavailable") }})(svc)
	body := suite.GET(account.PasswordPath).Cookie(itf.GetService[cookies.Config](env).SID, "policy-error").Expect(t).Status(200).Body()
	require.Contains(t, body, `data-testid="change-password-form"`)
	require.NotContains(t, body, `action="/account/2fa/disable"`)
}

type verificationSender struct{ sent int }

func (s *verificationSender) Send(context.Context, tf.SendRequest) error { s.sent++; return nil }

func TestTwoFactorVerify_FlashIsolation(t *testing.T) {
	suite := itf.NewSuiteBuilder(t).WithComponents(modules.Components()...).AsUser().Build()
	env := suite.Env()
	persistTestUser(t, env)
	repo := persistence.NewUserRepository(persistence.NewUploadRepository())
	require.NoError(t, repo.Update2FASettings(env.Ctx, env.User.ID(), user.Update2FADTO{Method: tf.MethodEmail, EnabledAt: sql.NullTime{Time: time.Now(), Valid: true}}))
	sender := new(verificationSender)
	svc, err := twofactor.NewTwoFactorService(persistence.NewOTPRepository(), persistence.NewRecoveryCodeRepository(), repo,
		twofactor.WithSecretEncryptor(tf.NewNoopEncryptor()), twofactor.WithOTPSender(tf.NewNoopSender()))
	require.NoError(t, err)
	twofactor.WithOTPSender(sender)(svc)
	sessions := itf.GetService[services.SessionService](env)
	suite.Register(controllers.NewTwoFactorVerifyController(svc, sessions, itf.GetService[services.UserService](env),
		itf.GetService[httpconfig.Config](env), itf.GetService[httpsession.Config](env), itf.GetService[services.BrowserSessionService](env)))
	cfg := itf.GetService[cookies.Config](env)
	const path = "/login/2fa/verify"
	const token = "pending-email"
	for _, sid := range []string{token, "next-login"} {
		require.NoError(t, sessions.Create(env.Ctx, &session.CreateDTO{UserID: env.User.ID(), TenantID: env.Tenant.ID, IP: "127.0.0.1", UserAgent: "test", Token: sid, Status: session.StatusPending2FA}))
	}
	body := suite.GET(path).Cookie(cfg.SID, token).Cookie("success", "c2V0dXA=").Expect(t).Status(200).Body()
	checkTwoFactorTheme(t, body)
	require.Equal(t, 1, sender.sent)
	res := suite.POST(path+"/resend").Cookie(cfg.SID, token).Expect(t).Status(302)
	require.Equal(t, 2, sender.sent)
	redirected := suite.GET(path).Cookie(cfg.SID, token)
	next := suite.GET(path).Cookie(cfg.SID, "next-login")
	for _, cookie := range res.Cookies() {
		if cookie.Name != cfg.SID {
			require.Equal(t, path, cookie.Path)
			redirected.Cookie(cookie.Name, cookie.Value)
			next.Cookie(cookie.Name, cookie.Value)
		}
	}
	cleared := redirected.Expect(t).Status(200).Cookies()
	require.True(t, slices.ContainsFunc(cleared, func(c *http.Cookie) bool { return c.Path == path && c.MaxAge < 0 }))
	require.Equal(t, 2, sender.sent)
	next.Expect(t).Status(200)
	require.Equal(t, 3, sender.sent)
}
