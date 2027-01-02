// Package services provides this package.
package services

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"
	coreuser "github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/modules/core/services/twofactor"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/appconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/cookies"
	"github.com/iota-uz/iota-sdk/pkg/security"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	pkgtwofactor "github.com/iota-uz/iota-sdk/pkg/twofactor"
)

type LoginAccessChecker func(ctx context.Context, u coreuser.User) error

type AuthenticationResult struct {
	User               coreuser.User
	Session            session.Session
	Method             pkgtwofactor.AuthMethod
	AuthenticatorID    string
	SatisfiesTwoFactor bool
	// temporaryPasswordVerified is set only by AuthenticatePassword, so a
	// custom login method cannot open onboarding by labelling itself password.
	temporaryPasswordVerified bool
}

type FinalizeAuthenticationOptions struct {
	NextURL            string
	SessionCookieValue string
	// WithoutCookie is for a caller that cannot send a cookie, such as an
	// operation on a WebSocket: the result has none, and the sessions already in
	// SessionCookieValue stay valid instead of being replaced.
	WithoutCookie bool
	AccessCheck   LoginAccessChecker
}

type FinalizeAuthenticationResult struct {
	// Cookie is nil with FinalizeAuthenticationOptions.WithoutCookie.
	Cookie      *http.Cookie
	RedirectURL string
	// Session is active only when the sign-in is complete; its token must not
	// be handed out otherwise.
	Session session.Session
}

type UserVisibleError struct {
	Message string
	Err     error
}

func (e *UserVisibleError) Error() string {
	if e.Err != nil {
		return e.Err.Error()
	}
	return e.Message
}

func (e *UserVisibleError) Unwrap() error {
	return e.Err
}

type AuthFlowService struct {
	authService        *AuthService
	sessionService     *SessionService
	twoFactorPolicy    pkgtwofactor.TwoFactorPolicy
	enrollmentMethods  twofactor.EnrollmentMethods
	contactEligibility twofactor.ContactEligibility
	httpCfg            *httpconfig.Config
	cookiesCfg         *cookies.Config
	appCfg             *appconfig.Config
	browserSessions    *BrowserSessionService
}

// NewAuthFlowServiceWithBrowserSessions requires SetEnrollmentMethods for
// mandatory first-time 2FA setup when constructed outside Core.
func NewAuthFlowServiceWithBrowserSessions(
	authService *AuthService,
	sessionService *SessionService,
	httpCfg *httpconfig.Config,
	cookiesCfg *cookies.Config,
	appCfg *appconfig.Config,
	browserSessions *BrowserSessionService,
) *AuthFlowService {
	service := NewAuthFlowService(authService, sessionService, httpCfg, cookiesCfg, appCfg)
	service.browserSessions = browserSessions
	return service
}

// NewAuthFlowService starts with no enrollment methods. Manual integrations
// must call SetEnrollmentMethods with the same methods as their setup service
// before installing a policy requiring first-time 2FA. Core does this via DI.
func NewAuthFlowService(
	authService *AuthService,
	sessionService *SessionService,
	httpCfg *httpconfig.Config,
	cookiesCfg *cookies.Config,
	appCfg *appconfig.Config,
) *AuthFlowService {
	return &AuthFlowService{
		authService:    authService,
		sessionService: sessionService,
		httpCfg:        httpCfg,
		cookiesCfg:     cookiesCfg,
		appCfg:         appCfg,
	}
}

func (s *AuthFlowService) SetEnrollmentMethods(methods twofactor.EnrollmentMethods) {
	s.enrollmentMethods = methods
}

// SetEnrollmentContactEligibility applies the setup service's predicate to mandatory enrollment.
func (s *AuthFlowService) SetEnrollmentContactEligibility(eligible twofactor.ContactEligibility) {
	s.contactEligibility = eligible
}

func (s *AuthFlowService) SetTwoFactorPolicy(policy pkgtwofactor.TwoFactorPolicy) {
	s.twoFactorPolicy = policy
}

func (s *AuthFlowService) AuthenticatePassword(
	ctx context.Context,
	email string,
	password string,
) (*AuthenticationResult, error) {
	const op serrors.Op = "core.AuthFlowService.AuthenticatePassword"

	u, err := s.authService.VerifyPassword(ctx, email, password)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}

	return &AuthenticationResult{
		User:                      u,
		Method:                    pkgtwofactor.AuthMethodPassword,
		AuthenticatorID:           "password",
		temporaryPasswordVerified: u.HasTemporaryPassword(),
	}, nil
}

func (s *AuthFlowService) AuthenticateGoogle(ctx context.Context, code string) (*AuthenticationResult, error) {
	const op serrors.Op = "core.AuthFlowService.AuthenticateGoogle"

	u, err := s.authService.VerifyGoogle(ctx, code)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}

	return &AuthenticationResult{
		User:            u,
		Method:          pkgtwofactor.AuthMethodOAuth,
		AuthenticatorID: "google",
	}, nil
}

func (s *AuthFlowService) FinalizeAuthenticatedUser(
	ctx context.Context,
	u coreuser.User,
	method pkgtwofactor.AuthMethod,
	opts FinalizeAuthenticationOptions,
) (*FinalizeAuthenticationResult, error) {
	return s.FinalizeAuthentication(ctx, &AuthenticationResult{
		User:            u,
		Method:          method,
		AuthenticatorID: string(method),
	}, opts)
}

func (s *AuthFlowService) FinalizeAuthentication(
	ctx context.Context,
	auth *AuthenticationResult,
	opts FinalizeAuthenticationOptions,
) (*FinalizeAuthenticationResult, error) {
	const op serrors.Op = "core.AuthFlowService.FinalizeAuthentication"

	if auth == nil || auth.User == nil {
		return nil, serrors.New(serrors.Invalid, "").WithOp(op).WithCause(errors.New("authentication result is required"))
	}

	validatedNextURL := security.GetValidatedRedirect(opts.NextURL)

	if opts.AccessCheck != nil {
		if err := opts.AccessCheck(ctx, auth.User); err != nil {
			return nil, &UserVisibleError{
				Message: err.Error(),
				Err:     serrors.Wrap(op, err),
			}
		}
	}

	if auth.User.IsBlocked() {
		return nil, serrors.Wrap(op, ErrUserBlocked)
	}
	if auth.User.IsPendingOnboarding() {
		return s.startOnboarding(ctx, auth, opts)
	}

	requires2FA, err := s.requiresTwoFactor(ctx, auth)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}

	if requires2FA && !auth.User.Has2FAEnabled() && !s.enrollmentMethods.CanEnrollWith(auth.User, s.contactEligibility) {
		return nil, serrors.New(serrors.PermissionDenied, "two-factor enrollment unavailable").WithOp(op)
	}
	sess := auth.Session
	if sess == nil {
		createdSession, err := s.authService.CreateSession(ctx, auth.User)
		if err != nil {
			return nil, serrors.Wrap(op, err)
		}
		sess = createdSession
	}

	if requires2FA {
		pendingSession := session.New(
			sess.Token(),
			sess.UserID(),
			sess.TenantID(),
			sess.IP(),
			sess.UserAgent(),
			session.WithStatus(session.StatusPending2FA),
			session.WithAudience(sess.Audience()),
			session.WithExpiresAt(time.Now().Add(10*time.Minute)),
			session.WithCreatedAt(sess.CreatedAt()),
		)
		if err := s.sessionService.Update(ctx, pendingSession); err != nil {
			return nil, serrors.Wrap(op, err)
		}

		redirectURL := fmt.Sprintf("/login/2fa/setup?next=%s", url.QueryEscape(validatedNextURL))
		if auth.User.Has2FAEnabled() {
			redirectURL = fmt.Sprintf("/login/2fa/verify?next=%s", url.QueryEscape(validatedNextURL))
		}

		result, err := s.finish(ctx, opts, pendingSession, redirectURL)
		if err != nil {
			return nil, serrors.Wrap(op, err)
		}
		return result, nil
	}

	result, err := s.finish(ctx, opts, sess, validatedNextURL)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return result, nil
}

// startOnboarding opens the restricted onboarding flow. Only a verified
// temporary password can open it; 2FA runs on the first full login afterwards.
func (s *AuthFlowService) startOnboarding(
	ctx context.Context,
	auth *AuthenticationResult,
	opts FinalizeAuthenticationOptions,
) (*FinalizeAuthenticationResult, error) {
	const op serrors.Op = "core.AuthFlowService.startOnboarding"

	if !auth.temporaryPasswordVerified {
		return nil, serrors.Wrap(op, ErrOnboardingRequired)
	}
	sess, err := s.authService.CreateOnboardingSession(ctx, auth.User)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	result, err := s.finish(ctx, opts, sess, OnboardingPath)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return result, nil
}

func (s *AuthFlowService) requiresTwoFactor(
	ctx context.Context,
	auth *AuthenticationResult,
) (bool, error) {
	const op serrors.Op = "core.AuthFlowService.requiresTwoFactor"

	if auth.SatisfiesTwoFactor {
		return false, nil
	}

	requires2FA := auth.User.Has2FAEnabled()
	required, err := s.policyRequires(ctx, auth.User, auth.Method)
	if err != nil {
		return false, serrors.Wrap(op, err)
	}
	return requires2FA || required, nil
}

func (s *AuthFlowService) policyRequires(ctx context.Context, u coreuser.User, method pkgtwofactor.AuthMethod) (bool, error) {
	const op serrors.Op = "core.AuthFlowService.policyRequires"
	if s.twoFactorPolicy == nil {
		return false, nil
	}

	ip, _ := composables.UseIP(ctx)
	userAgent, _ := composables.UseUserAgent(ctx)

	attempt := pkgtwofactor.AuthAttempt{
		UserID:    userIDToNamespacedUUID(u.TenantID(), u.ID()),
		Method:    method,
		IPAddress: ip,
		UserAgent: userAgent,
		Timestamp: time.Now(),
	}
	policyRequires2FA, err := s.twoFactorPolicy.Requires(ctx, attempt)
	if err != nil {
		return false, serrors.Wrap(op, err)
	}

	return policyRequires2FA, nil
}

func (s *AuthFlowService) finish(ctx context.Context, opts FinalizeAuthenticationOptions, sess session.Session, redirectURL string) (*FinalizeAuthenticationResult, error) {
	result := &FinalizeAuthenticationResult{RedirectURL: redirectURL, Session: sess}
	if opts.WithoutCookie {
		// The refusal BrowserSessionService.Add would give.
		if _, guarded := restrictedBrowserSession(ctx); guarded || hasRestrictedBrowserToken(opts.SessionCookieValue) {
			return nil, session.ErrRestrictedSession
		}
		return result, nil
	}
	cookie, err := s.sessionCookie(ctx, opts.SessionCookieValue, sess)
	if err != nil {
		return nil, err
	}
	result.Cookie = cookie
	return result, nil
}

func (s *AuthFlowService) sessionCookie(ctx context.Context, currentValue string, sess session.Session) (*http.Cookie, error) {
	if s.browserSessions != nil {
		return s.browserSessions.Add(ctx, currentValue, sess)
	}
	return &http.Cookie{
		Name:     s.cookiesCfg.SID,
		Value:    sess.Token(),
		Expires:  sess.ExpiresAt(),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.httpCfg.SecureCookies(s.appCfg),
		Domain:   s.cookiesCfg.Domain,
		Path:     "/",
	}, nil
}

func userIDToNamespacedUUID(tenantID uuid.UUID, userID uint) uuid.UUID {
	var userIDData [8]byte
	binary.LittleEndian.PutUint64(userIDData[:], uint64(userID))
	return uuid.NewSHA1(tenantID, userIDData[:])
}
