package controllers_test

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules"
	"github.com/iota-uz/iota-sdk/modules/core"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/phone"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/modules/core/services/twofactor"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/cookies"
	"github.com/iota-uz/iota-sdk/pkg/defaults"
	"github.com/iota-uz/iota-sdk/pkg/itf"
	tf "github.com/iota-uz/iota-sdk/pkg/twofactor"
)

const (
	contactTestPassword = "ProfilePassword123!"
	factorSetupPath     = "/login/2fa/setup"
	factorVerifyPath    = "/login/2fa/verify"
)

type contactTestSender struct {
	requests []tf.SendRequest
}

func (s *contactTestSender) Send(_ context.Context, req tf.SendRequest) error {
	s.requests = append(s.requests, req)
	return nil
}

func (s *contactTestSender) last(t *testing.T, count int, channel tf.OTPChannel, recipient string) string {
	t.Helper()
	require.Len(t, s.requests, count)
	req := s.requests[count-1]
	require.Equal(t, channel, req.Channel)
	require.Equal(t, recipient, req.Recipient)
	require.NotEmpty(t, req.Code)
	return req.Code
}

type contactTestRequiredPolicy struct{}

func (contactTestRequiredPolicy) Requires(context.Context, tf.AuthAttempt) (bool, error) {
	return true, nil
}

func newContactSuite(t *testing.T, methods twofactor.EnrollmentMethods, eligible twofactor.ContactEligibility, sender tf.OTPSender) *itf.Suite {
	t.Helper()
	components := modules.Components()
	components[0] = core.NewComponent(&core.ModuleOptions{
		PermissionSchema:        defaults.PermissionSchema(),
		SkipDashboardController: true,
		ContactEligibility:      eligible,
		TwoFactorMethods:        methods,
		TwoFactorOTPSender:      sender,
	})
	return itf.NewSuiteBuilder(t).WithComponents(components...).Build().MountAll()
}

func createContactUser(t *testing.T, suite *itf.Suite, domain string, p phone.Phone) user.User {
	t.Helper()
	env := suite.Env()
	email := internet.MustParseEmail("person-" + uuid.NewString() + "@" + domain)
	u, err := user.New("Contact", "User", email, user.UILanguageEN, user.WithTenantID(env.Tenant.ID), user.WithPhone(p)).
		SetPassword(contactTestPassword)
	require.NoError(t, err)
	u, err = persistence.NewUserRepository(persistence.NewUploadRepository()).Create(env.Ctx, u)
	require.NoError(t, err)
	return u
}

func contactLogin(t *testing.T, suite *itf.Suite, u user.User) *itf.Response {
	t.Helper()
	return suite.POST("/login?next=/account").Form(url.Values{"Email": {u.Email().Value()}, "Password": {contactTestPassword}}).
		Expect(t).Status(http.StatusFound)
}

func contactSetup(t *testing.T, suite *itf.Suite, cookie *http.Cookie, method tf.Method) *itf.Response {
	t.Helper()
	return suite.POST(factorSetupPath).Cookie(cookie.Name, cookie.Value).Form(url.Values{
		"Method": {string(method)}, "CurrentPassword": {contactTestPassword}, "NextURL": {"/account"},
	}).Expect(t).Status(http.StatusFound)
}

func contactChallenge(t *testing.T, response *itf.Response, path string) (string, string) {
	t.Helper()
	location := response.Header("Location")
	parsed, err := url.Parse(location)
	require.NoError(t, err)
	require.Equal(t, path, parsed.Path)
	id := parsed.Query().Get("challengeId")
	require.NotEmpty(t, id)
	return location, id
}

func TestContactEligibility_ProfileAndVoluntarySetup(t *testing.T) {
	sender := new(contactTestSender)
	p, err := phone.NewFromE164("+998901234567")
	require.NoError(t, err)
	suite := newContactSuite(t, twofactor.EnrollmentMethods{tf.MethodEmail, tf.MethodSMS, tf.MethodTOTP},
		func(method tf.Method, address string) bool {
			return method != tf.MethodEmail || !strings.HasSuffix(address, "@internal.example")
		}, sender)
	u := createContactUser(t, suite, "internal.example", p)
	cookie := sessionCookieFrom(t, suite, contactLogin(t, suite, u).RedirectTo("/account"))

	suite.GET("/account").Cookie(cookie.Name, cookie.Value).Expect(t).Status(http.StatusOK).
		Contains(p.Value()).NotContains("internal.example")
	suite.POST("/account").Cookie(cookie.Name, cookie.Value).HTMX().Form(url.Values{
		"FirstName": {"Updated"}, "LastName": {"User"}, "Language": {"en"},
	}).Expect(t).Status(http.StatusOK).Contains("Updated").NotContains("internal.example")
	repo := persistence.NewUserRepository(persistence.NewUploadRepository())
	saved, err := repo.GetByID(suite.Env().Ctx, u.ID())
	require.NoError(t, err)
	require.Equal(t, "Updated", saved.FirstName())
	require.Equal(t, u.Email().Value(), saved.Email().Value())

	suite.POST("/account").Cookie(cookie.Name, cookie.Value).HTMX().Form(url.Values{
		"FirstName": {"Updated"}, "LastName": {"User"}, "Language": {"en"},
		"Email": {"replacement@example.test"},
	}).Expect(t).Status(http.StatusForbidden).NotContains("internal.example")

	choices := suite.GET(factorSetupPath).Cookie(cookie.Name, cookie.Value).Expect(t).Status(http.StatusOK)
	choices.Contains(`value="email" disabled`).Contains("4567").NotContains("internal.example")
	contactSetup(t, suite, cookie, tf.MethodEmail).RedirectTo(factorSetupPath + "?next=%2Faccount")
	require.Empty(t, sender.requests)

	location, id := contactChallenge(t, contactSetup(t, suite, cookie, tf.MethodTOTP), factorSetupPath+"/totp")
	suite.GET(location).Cookie(cookie.Name, cookie.Value).Expect(t).Status(http.StatusOK).NotContains("internal.example")
	challenge, err := itf.GetService[twofactor.TwoFactorService](suite.Env()).GetSetupChallenge(id)
	require.NoError(t, err)
	require.Contains(t, challenge.QRCodeURL, ":user-")
	require.NotContains(t, challenge.QRCodeURL, "internal.example")

	_, id = contactChallenge(t, contactSetup(t, suite, cookie, tf.MethodSMS), factorSetupPath+"/otp")
	sender.last(t, 1, tf.ChannelSMS, p.Value())
	form := url.Values{"Method": {"sms"}, "ChallengeID": {id}, "NextURL": {"/account"}}
	suite.POST(factorSetupPath+"/otp/send").Cookie(cookie.Name, cookie.Value).Form(form).Expect(t).Status(http.StatusFound)
	form.Set("Code", sender.last(t, 2, tf.ChannelSMS, p.Value()))
	suite.POST(factorSetupPath+"/otp/confirm").Cookie(cookie.Name, cookie.Value).Form(form).Expect(t).Status(http.StatusOK)

	cookie = sessionCookieFrom(t, suite, contactLogin(t, suite, u).RedirectTo(factorVerifyPath+"?next=%2Faccount"))
	suite.GET(factorVerifyPath).Cookie(cookie.Name, cookie.Value).Expect(t).Status(http.StatusOK).Contains("4567")
	sender.last(t, 3, tf.ChannelSMS, p.Value())
	suite.POST(factorVerifyPath+"/resend").Cookie(cookie.Name, cookie.Value).Expect(t).Status(http.StatusFound)
	code := sender.last(t, 4, tf.ChannelSMS, p.Value())
	suite.POST(factorVerifyPath).Cookie(cookie.Name, cookie.Value).Form(url.Values{"Code": {code}, "NextURL": {"/account"}}).
		Expect(t).Status(http.StatusFound).RedirectTo("/account")
}

func TestContactEligibility_MandatoryEmailAndRevokedContact(t *testing.T) {
	sender := new(contactTestSender)
	blockedDomain := "@internal.example"
	suite := newContactSuite(t, twofactor.EnrollmentMethods{tf.MethodEmail},
		func(method tf.Method, address string) bool {
			return method != tf.MethodEmail || !strings.HasSuffix(address, blockedDomain)
		}, sender)
	itf.GetService[services.AuthFlowService](suite.Env()).SetTwoFactorPolicy(contactTestRequiredPolicy{})

	blocked := createContactUser(t, suite, "internal.example", nil)
	rejected := contactLogin(t, suite, blocked)
	require.True(t, strings.HasPrefix(rejected.Header("Location"), "/login?"), rejected.Header("Location"))
	require.NotContains(t, rejected.Header("Location"), factorSetupPath)
	cfg := itf.GetService[cookies.Config](suite.Env())
	for _, cookie := range rejected.Cookies() {
		require.NotEqual(t, cfg.SID, cookie.Name)
	}
	require.Empty(t, sender.requests)

	u := createContactUser(t, suite, "example.test", nil)
	cookie := sessionCookieFrom(t, suite, contactLogin(t, suite, u).RedirectTo(factorSetupPath+"?next=%2Faccount"))
	suite.GET(factorSetupPath).Cookie(cookie.Name, cookie.Value).Expect(t).Status(http.StatusOK).
		Contains("p•••@example.test").Contains(`value="totp" disabled`)

	location, id := contactChallenge(t, contactSetup(t, suite, cookie, tf.MethodEmail), factorSetupPath+"/otp")
	code := sender.last(t, 1, tf.ChannelEmail, u.Email().Value())
	form := url.Values{"Method": {"email"}, "ChallengeID": {id}, "NextURL": {"/account"}, "Code": {code}}

	blockedDomain = "@example.test"
	suite.GET(location).Cookie(cookie.Name, cookie.Value).Expect(t).Status(http.StatusFound).NotContains("example.test")
	suite.POST(factorSetupPath+"/otp/send").Cookie(cookie.Name, cookie.Value).Form(form).Expect(t).Status(http.StatusForbidden)
	suite.POST(factorSetupPath+"/otp/confirm").Cookie(cookie.Name, cookie.Value).Form(form).
		Expect(t).Status(http.StatusFound).RedirectTo(location)
	require.Len(t, sender.requests, 1)

	blockedDomain = "@internal.example"
	suite.POST(factorSetupPath+"/otp/confirm").Cookie(cookie.Name, cookie.Value).Form(form).Expect(t).Status(http.StatusOK)
	cookie = sessionCookieFrom(t, suite, contactLogin(t, suite, u).RedirectTo(factorVerifyPath+"?next=%2Faccount"))
	suite.GET(factorVerifyPath).Cookie(cookie.Name, cookie.Value).Expect(t).Status(http.StatusOK).Contains("p•••@example.test")
	code = sender.last(t, 2, tf.ChannelEmail, u.Email().Value())

	blockedDomain = "@example.test"
	suite.GET(factorVerifyPath+"?next=/account").Cookie(cookie.Name, cookie.Value).Expect(t).Status(http.StatusFound).
		RedirectTo(factorVerifyPath + "/recovery?next=%2Faccount")
	suite.POST(factorVerifyPath+"/resend").Cookie(cookie.Name, cookie.Value).Expect(t).Status(http.StatusFound)
	suite.POST(factorVerifyPath).Cookie(cookie.Name, cookie.Value).Form(url.Values{"Code": {code}, "NextURL": {"/account"}}).
		Expect(t).Status(http.StatusFound).RedirectTo(factorVerifyPath + "?next=%2Faccount")
	require.Len(t, sender.requests, 2)

	factors := itf.GetService[twofactor.TwoFactorService](suite.Env())
	twofactor.WithRecoveryCodeCount(1)(factors)
	codes, err := factors.RegenerateRecoveryCodes(suite.Env().Ctx, u.ID())
	require.NoError(t, err)
	twofactor.WithRecoveryCodeCount(8)(factors)
	recovered := suite.POST(factorVerifyPath+"/recovery").Cookie(cookie.Name, cookie.Value).
		Form(url.Values{"Code": {codes[0]}, "NextURL": {"/account"}}).Expect(t).Status(http.StatusOK)
	recovered.Contains("data-iota-recovery-codes").NotContains(codes[0])
	matches := regexp.MustCompile(`data-iota-recovery-code[^>]*>([^<]+)</div>`).FindAllStringSubmatch(recovered.Body(), -1)
	require.Len(t, matches, 8)

	nextLogin := sessionCookieFrom(t, suite, contactLogin(t, suite, u).RedirectTo(factorVerifyPath+"?next=%2Faccount"))
	suite.POST(factorVerifyPath+"/recovery").Cookie(nextLogin.Name, nextLogin.Value).
		Form(url.Values{"Code": {codes[0]}, "NextURL": {"/account"}}).
		Expect(t).Status(http.StatusFound).RedirectTo(factorVerifyPath + "/recovery?next=%2Faccount")
	suite.POST(factorVerifyPath+"/recovery").Cookie(nextLogin.Name, nextLogin.Value).
		Form(url.Values{"Code": {matches[0][1]}, "NextURL": {"/account"}}).
		Expect(t).Status(http.StatusFound).RedirectTo("/account")

	cookie = sessionCookieFrom(t, suite, recovered)
	blockedDomain = "@internal.example"
	suite.GET("/account").Cookie(cookie.Name, cookie.Value).Expect(t).Status(http.StatusOK).Contains(u.Email().Value())
}
