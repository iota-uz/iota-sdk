// Package services provides this package.
package services

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/pkg/agentsession"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/appconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/googleoauthconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/cookies"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	"github.com/sirupsen/logrus"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	"google.golang.org/api/option"
	"google.golang.org/api/people/v1"
)

var (
	ErrGoogleEmailNotFound = errors.New("google account email not found")
	// ErrOnboardingRequired rejects a full session for a user who has not
	// finished onboarding.
	ErrOnboardingRequired = errors.New("user must complete onboarding")
	ErrUserBlocked        = errors.New("user is blocked")
)

// OnboardingPath is the only page a pending-onboarding session may open.
const OnboardingPath = "/onboarding"

const onboardingSessionTTL = time.Hour

// IPBindingMode defines how strictly IP addresses are validated for sessions
type IPBindingMode string

const (
	// IPBindingDisabled means IP binding validation is not performed
	IPBindingDisabled IPBindingMode = "disabled"
	// IPBindingWarn means IP mismatches are logged but allowed
	IPBindingWarn IPBindingMode = "warn"
	// IPBindingStrict means IP mismatches result in authorization failure
	IPBindingStrict IPBindingMode = "strict"
)

var (
	ErrAudienceMismatch = errors.New("session audience mismatch")
	ErrIPMismatch       = errors.New("session IP address mismatch")
	ErrIPUnavailable    = errors.New("client IP address unavailable for validation")
	ErrSessionExpired   = errors.New("session expired")
)

type AuthService struct {
	oAuthConfig    *oauth2.Config
	usersService   *UserService
	sessionService *SessionService
	ipBindingMode  IPBindingMode
	httpCfg        *httpconfig.Config
	cookiesCfg     *cookies.Config
	appCfg         *appconfig.Config
	logger         *logrus.Logger
}

// AuthServiceOption is a functional option for configuring AuthService
type AuthServiceOption func(*AuthService)

// WithIPBindingMode sets the IP binding mode for session authorization
func WithIPBindingMode(mode IPBindingMode) AuthServiceOption {
	return func(s *AuthService) {
		s.ipBindingMode = mode
	}
}

func NewAuthService(
	usersService *UserService,
	sessionService *SessionService,
	googleCfg *googleoauthconfig.Config,
	httpCfg *httpconfig.Config,
	cookiesCfg *cookies.Config,
	appCfg *appconfig.Config,
	logger *logrus.Logger,
	opts ...AuthServiceOption,
) *AuthService {
	svc := &AuthService{
		oAuthConfig: &oauth2.Config{
			RedirectURL:  googleCfg.RedirectURL,
			ClientID:     googleCfg.ClientID,
			ClientSecret: googleCfg.ClientSecret,
			Scopes: []string{
				"https://www.googleapis.com/auth/userinfo.email",
				"https://www.googleapis.com/auth/userinfo.profile",
			},
			Endpoint: google.Endpoint,
		},
		usersService:   usersService,
		sessionService: sessionService,
		ipBindingMode:  IPBindingDisabled, // Default to disabled for backward compatibility
		httpCfg:        httpCfg,
		cookiesCfg:     cookiesCfg,
		appCfg:         appCfg,
		logger:         logger,
	}
	for _, opt := range opts {
		opt(svc)
	}
	return svc
}

// AuthenticateGoogle creates a full session for a Google account.
// It applies no login access check, two-factor policy or attempt limit: a
// sign-in endpoint must use AuthFlowService instead.
func (s *AuthService) AuthenticateGoogle(ctx context.Context, code string) (user.User, session.Session, error) {
	u, err := s.VerifyGoogle(ctx, code)
	if err != nil {
		return nil, nil, err
	}
	sess, err := s.authenticate(ctx, u, "")
	if err != nil {
		return nil, nil, err
	}
	return u, sess, nil
}

// AuthenticateGoogleWithAudience authenticates a user via Google OAuth and creates a session with a specific audience.
// It applies no login access check, two-factor policy or attempt limit: a
// sign-in endpoint must use AuthFlowService instead.
func (s *AuthService) AuthenticateGoogleWithAudience(ctx context.Context, code string, audience session.SessionAudience) (user.User, session.Session, error) {
	u, err := s.VerifyGoogle(ctx, code)
	if err != nil {
		return nil, nil, err
	}
	sess, err := s.authenticate(ctx, u, audience)
	if err != nil {
		return nil, nil, err
	}
	return u, sess, nil
}

// CookieGoogleAuthenticate is AuthenticateGoogle with the session as a cookie.
// It applies no login access check, two-factor policy or attempt limit: a
// sign-in endpoint must use AuthFlowService instead.
func (s *AuthService) CookieGoogleAuthenticate(ctx context.Context, code string) (*http.Cookie, error) {
	_, sess, err := s.AuthenticateGoogle(ctx, code)
	if err != nil {
		return nil, err
	}
	cookie := &http.Cookie{
		Name:     s.cookiesCfg.SID,
		Value:    sess.Token(),
		Expires:  sess.ExpiresAt(),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.httpCfg.SecureCookies(s.appCfg),
		Domain:   s.cookiesCfg.Domain,
		Path:     "/",
	}
	return cookie, nil
}

// Authorize accepts an unexpired session without an audience, whatever its
// status. A session issued for an audience belongs to another application
// surface and gets ErrAudienceMismatch, except for local agent sign-in and for
// the restricted browser session the request was admitted with.
func (s *AuthService) Authorize(ctx context.Context, token string) (session.Session, error) {
	return s.AuthorizeAudiences(ctx, token)
}

// AuthorizeAudiences accepts the sessions of Authorize and those issued for one
// of audiences. Use AuthorizeWithAudience to accept one audience only.
func (s *AuthService) AuthorizeAudiences(ctx context.Context, token string, audiences ...session.SessionAudience) (session.Session, error) {
	sess, err := s.authorize(ctx, token)
	if err != nil {
		return nil, err
	}
	if !s.acceptsAudience(ctx, sess, audiences) {
		return nil, ErrAudienceMismatch
	}
	s.recordSessionActivity(ctx, sess)
	return sess, nil
}

func (s *AuthService) acceptsAudience(ctx context.Context, sess session.Session, audiences []session.SessionAudience) bool {
	if sess.Audience() == "" || slices.Contains(audiences, sess.Audience()) || agentsession.Is(sess, s.appCfg.Environment) {
		return true
	}
	_, guarded := restrictedBrowserSession(ctx)
	return guarded
}

// authorize checks everything except the audience an endpoint accepts.
func (s *AuthService) authorize(ctx context.Context, token string) (session.Session, error) {
	restricted, guarded := restrictedBrowserSession(ctx)
	if guarded {
		if restricted.Session.Token() != token || !restricted.Session.IsActive() {
			return nil, ErrAudienceMismatch
		}
	} else if session.IsRestrictedToken(token) {
		return nil, ErrAudienceMismatch
	}
	sess, err := s.sessionService.GetByToken(ctx, token)
	if err != nil {
		return nil, err
	}

	if guarded && (!sess.IsActive() || sess.Audience() != restricted.Session.Audience()) {
		return nil, ErrAudienceMismatch
	}
	if sess.IsExpired() {
		if deleteErr := s.sessionService.Delete(ctx, token); deleteErr != nil {
			s.logger.WithError(deleteErr).Warn("failed to cleanup expired session")
		}
		return nil, ErrSessionExpired
	}
	if sess.Audience() == agentsession.Audience && !agentsession.Is(sess, s.appCfg.Environment) {
		return nil, ErrAudienceMismatch
	}

	if err := s.ValidateSessionAddress(ctx, sess); err != nil {
		return nil, err
	}

	return sess, nil
}

// AuthorizeWithAudience validates a token and ensures the session audience matches the expected audience
func (s *AuthService) AuthorizeWithAudience(ctx context.Context, token string, expectedAudience session.SessionAudience) (session.Session, error) {
	sess, err := s.authorize(ctx, token)
	if err != nil {
		return nil, err
	}

	// Validate audience
	if sess.Audience() != expectedAudience {
		s.logger.Warnf("Session audience mismatch: expected %s, got %s", expectedAudience, sess.Audience())
		return nil, ErrAudienceMismatch
	}

	s.recordSessionActivity(ctx, sess)
	return sess, nil
}

func (s *AuthService) recordSessionActivity(ctx context.Context, sess session.Session) {
	if _, guarded := restrictedBrowserSession(ctx); guarded || !sess.IsActive() {
		return
	}
	if err := s.sessionService.RecordActivity(ctx, sess, time.Now()); err != nil {
		s.logger.WithError(err).Warn("failed to record session activity")
	}
}

func (s *AuthService) Logout(ctx context.Context, token string) error {
	return s.sessionService.Delete(ctx, token)
}

func (s *AuthService) newSessionToken() (string, error) {
	b := make([]byte, 24)
	_, err := rand.Read(b)
	if err != nil {
		return "", err
	}
	encoded := base64.RawURLEncoding.EncodeToString(b)
	return encoded, nil
}

// CreateSession creates a full session for an already-authenticated user.
// It applies no login access check, two-factor policy or attempt limit: a
// sign-in endpoint must use AuthFlowService instead.
func (s *AuthService) CreateSession(ctx context.Context, u user.User) (session.Session, error) {
	return s.authenticate(ctx, u, "")
}

// CreateOnboardingSession creates a session that only opens the onboarding
// flow. It never outlives the temporary password. The session is created
// under the user lock and only for the verified password hash, so a
// concurrent reissue either rejects it or revokes it.
func (s *AuthService) CreateOnboardingSession(ctx context.Context, u user.User) (session.Session, error) {
	if !u.IsPendingOnboarding() {
		return nil, user.ErrNotPendingOnboarding
	}
	var sess session.Session
	err := composables.InTx(composables.WithTenantID(ctx, u.TenantID()), func(txCtx context.Context) error {
		locked, err := s.usersService.LockCredentials(txCtx, u.ID())
		if err != nil {
			return err
		}
		if !locked.IsPendingOnboarding() || locked.Password() != u.Password() {
			return composables.ErrInvalidPassword
		}
		expiresAt := time.Now().Add(onboardingSessionTTL)
		if locked.HasTemporaryPassword() && locked.PasswordExpiresAt().Before(expiresAt) {
			expiresAt = locked.PasswordExpiresAt()
		}
		sess, err = s.createSession(txCtx, locked, "", session.StatusPendingOnboarding, expiresAt)
		return err
	})
	if err != nil {
		return nil, err
	}
	return sess, nil
}

func (s *AuthService) authenticate(ctx context.Context, u user.User, audience session.SessionAudience) (session.Session, error) {
	if u.IsPendingOnboarding() {
		return nil, ErrOnboardingRequired
	}
	return s.createSession(ctx, u, audience, "", time.Time{})
}

func (s *AuthService) createSession(
	ctx context.Context,
	u user.User,
	audience session.SessionAudience,
	status session.SessionStatus,
	expiresAt time.Time,
) (session.Session, error) {
	if _, guarded := restrictedBrowserSession(ctx); guarded {
		return nil, session.ErrRestrictedSession
	}
	s.logger.Infof("Creating session for user ID: %d, tenant ID: %d, audience: %s", u.ID(), u.TenantID(), audience)
	ctx = composables.WithTenantID(ctx, u.TenantID())

	// Get IP and user agent
	ip, ok := composables.UseIP(ctx)
	if !ok {
		s.logger.Warnf("Could not get IP, using default")
		ip = "0.0.0.0"
	}

	userAgent, ok := composables.UseUserAgent(ctx)
	if !ok {
		s.logger.Warnf("Could not get User-Agent, using default")
		userAgent = "Unknown"
	}

	// Generate session token
	token, err := s.newSessionToken()
	if err != nil {
		s.logger.Errorf("Failed to generate session token: %v", err)
		return nil, err
	}

	// Create session DTO with specified audience
	sess := &session.CreateDTO{
		Token:     token,
		UserID:    u.ID(),
		IP:        ip,
		UserAgent: userAgent,
		TenantID:  u.TenantID(),
		Audience:  audience,
		Status:    status,
		ExpiresAt: expiresAt,
	}

	// Update user last login
	if err := s.usersService.UpdateLastLogin(ctx, u.ID()); err != nil {
		s.logger.Errorf("Failed to update last login: %v", err)
		return nil, err
	}

	// Update user last action
	if err := s.usersService.UpdateLastAction(ctx, u.ID()); err != nil {
		s.logger.Errorf("Failed to update last action: %v", err)
		return nil, err
	}

	// Create the session
	s.logger.Infof("Creating session in DB for user ID: %d", u.ID())
	if err := s.sessionService.Create(ctx, sess); err != nil {
		s.logger.Errorf("Failed to create session in DB: %v", err)
		return nil, err
	}

	s.logger.Infof("Session created successfully")
	return sess.ToEntity(), nil
}

// AuthenticateWithUserID creates a full session for a user ID and password.
// It applies no login access check, two-factor policy or attempt limit: a
// sign-in endpoint must use AuthFlowService instead.
func (s *AuthService) AuthenticateWithUserID(ctx context.Context, id uint, password string) (user.User, session.Session, error) {
	u, err := s.usersService.GetByID(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if err := s.checkPassword(ctx, u, password); err != nil {
		return nil, nil, err
	}
	sess, err := s.authenticate(ctx, u, "")
	if err != nil {
		return nil, nil, err
	}
	return u, sess, nil
}

// AuthenticateWithUserIDAndAudience authenticates a user by ID and password, creating a session with a specific audience.
// It applies no login access check, two-factor policy or attempt limit: a
// sign-in endpoint must use AuthFlowService instead.
func (s *AuthService) AuthenticateWithUserIDAndAudience(ctx context.Context, id uint, password string, audience session.SessionAudience) (user.User, session.Session, error) {
	u, err := s.usersService.GetByID(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if err := s.checkPassword(ctx, u, password); err != nil {
		return nil, nil, err
	}
	sess, err := s.authenticate(ctx, u, audience)
	if err != nil {
		return nil, nil, err
	}
	return u, sess, nil
}

// CookieAuthenticateWithUserID is AuthenticateWithUserID with the session as a cookie.
// It applies no login access check, two-factor policy or attempt limit: a
// sign-in endpoint must use AuthFlowService instead.
func (s *AuthService) CookieAuthenticateWithUserID(ctx context.Context, id uint, password string) (*http.Cookie, error) {
	_, sess, err := s.AuthenticateWithUserID(ctx, id, password)
	if err != nil {
		return nil, err
	}
	cookie := &http.Cookie{
		Name:     s.cookiesCfg.SID,
		Value:    sess.Token(),
		Expires:  sess.ExpiresAt(),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.httpCfg.SecureCookies(s.appCfg),
		Domain:   s.cookiesCfg.Domain,
		Path:     "/",
	}
	return cookie, nil
}

// Authenticate creates a full session for an email and password.
// It applies no login access check, two-factor policy or attempt limit: a
// sign-in endpoint must use AuthFlowService instead.
func (s *AuthService) Authenticate(ctx context.Context, email, password string) (user.User, session.Session, error) {
	s.logger.Infof("Authentication attempt for email: %s", email)

	u, err := s.VerifyPassword(ctx, email, password)
	if err != nil {
		s.logger.Errorf("Failed to verify credentials: %v", err)
		return nil, nil, err
	}

	s.logger.Infof("User authenticated, creating session for user ID: %d", u.ID())
	sess, err := s.authenticate(ctx, u, "")
	if err != nil {
		s.logger.Errorf("Failed to create session: %v", err)
		return nil, nil, err
	}

	s.logger.Info("Session created successfully")
	return u, sess, nil
}

// AuthenticateWithAudience authenticates a user by email and password, creating a session with a specific audience.
// It applies no login access check, two-factor policy or attempt limit: a
// sign-in endpoint must use AuthFlowService instead.
func (s *AuthService) AuthenticateWithAudience(ctx context.Context, email, password string, audience session.SessionAudience) (user.User, session.Session, error) {
	s.logger.Infof("Authentication attempt for email: %s, audience: %s", email, audience)

	u, err := s.VerifyPassword(ctx, email, password)
	if err != nil {
		s.logger.Errorf("Failed to verify credentials: %v", err)
		return nil, nil, err
	}

	sess, err := s.authenticate(ctx, u, audience)
	if err != nil {
		return nil, nil, err
	}

	return u, sess, nil
}

// CookieAuthenticate is Authenticate with the session as a cookie.
// It applies no login access check, two-factor policy or attempt limit: a
// sign-in endpoint must use AuthFlowService instead.
func (s *AuthService) CookieAuthenticate(ctx context.Context, email, password string) (*http.Cookie, error) {
	_, sess, err := s.Authenticate(ctx, email, password)
	if err != nil {
		return nil, err
	}
	cookie := &http.Cookie{
		Name:     s.cookiesCfg.SID,
		Value:    sess.Token(),
		Expires:  sess.ExpiresAt(),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.httpCfg.SecureCookies(s.appCfg),
		Domain:   s.cookiesCfg.Domain,
		Path:     "/",
	}
	return cookie, nil
}

func (s *AuthService) VerifyGoogle(ctx context.Context, code string) (user.User, error) {
	// Use code to get token and get user info from Google.
	token, err := s.oAuthConfig.Exchange(ctx, code)
	if err != nil {
		return nil, err
	}
	client := s.oAuthConfig.Client(ctx, token)
	svc, err := people.NewService(ctx, option.WithHTTPClient(client))
	if err != nil {
		return nil, err
	}
	p, err := svc.People.Get("people/me").PersonFields("emailAddresses,names").Do()
	if err != nil {
		return nil, err
	}
	if len(p.EmailAddresses) == 0 || p.EmailAddresses[0] == nil || p.EmailAddresses[0].Value == "" {
		return nil, ErrGoogleEmailNotFound
	}
	return s.usersService.GetByEmail(ctx, p.EmailAddresses[0].Value)
}

// VerifyPassword checks an email and password without creating a session. An
// unknown email takes as long to refuse as a wrong password.
func (s *AuthService) VerifyPassword(ctx context.Context, email, password string) (user.User, error) {
	u, err := s.usersService.GetByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, persistence.ErrUserNotFound) {
			spendPasswordCheck(user.PasswordHashCost)
		}
		return nil, err
	}
	if err := s.checkPassword(ctx, u, password); err != nil {
		return nil, err
	}
	return u, nil
}

// checkPassword verifies a password. A temporary password is limited in time
// and in attempts; an attempt is claimed before the comparison so parallel
// guesses cannot exceed the limit.
func (s *AuthService) checkPassword(ctx context.Context, u user.User, password string) error {
	if u.Password() == "" {
		spendPasswordCheck(user.PasswordHashCost)
		return composables.ErrInvalidPassword
	}
	if !u.HasTemporaryPassword() {
		if !u.CheckPassword(password) {
			evenPasswordCheck(u.Password())
			return composables.ErrInvalidPassword
		}
		return nil
	}
	userCtx := composables.WithTenantID(ctx, u.TenantID())
	reserved, err := s.usersService.ReserveTemporaryPasswordAttempt(userCtx, u.ID(), u.Password())
	if err != nil {
		return err
	}
	if !reserved {
		spendPasswordCheck(user.PasswordHashCost)
		return user.ErrTemporaryPasswordExhausted
	}
	if !u.CheckPassword(password) {
		evenPasswordCheck(u.Password())
		return composables.ErrInvalidPassword
	}
	if err := s.usersService.ReleaseTemporaryPasswordAttempt(userCtx, u.ID()); err != nil {
		return err
	}
	if !time.Now().Before(u.PasswordExpiresAt()) {
		return user.ErrTemporaryPasswordExpired
	}
	return nil
}

// spendPasswordCheck takes as long as checking a password against a hash with
// this work factor.
func spendPasswordCheck(cost int) {
	_, _ = bcrypt.GenerateFromPassword([]byte("decoy"), cost)
}

// evenPasswordCheck makes a check against an older, cheaper hash as long as one
// against a new hash. Each factor doubles the work, so the factors from the old
// one up to the one before the new add up to the difference.
func evenPasswordCheck(hash string) {
	cost, err := bcrypt.Cost([]byte(hash))
	if err != nil { // not a hash, so the check did no work
		spendPasswordCheck(user.PasswordHashCost)
		return
	}
	for ; cost < user.PasswordHashCost; cost++ {
		spendPasswordCheck(cost)
	}
}

func (s *AuthService) generateStateOauthCookie() (*http.Cookie, error) {
	b := make([]byte, 16)
	_, err := rand.Read(b)
	if err != nil {
		return nil, err
	}
	state := base64.URLEncoding.EncodeToString(b)
	cookie := &http.Cookie{
		Name:     s.cookiesCfg.OAuthState,
		Value:    state,
		Expires:  time.Now().Add(time.Minute * 5),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.httpCfg.SecureCookies(s.appCfg),
		Domain:   s.cookiesCfg.Domain,
		Path:     "/",
	}
	return cookie, nil
}

func (s *AuthService) GoogleAuthenticate(w http.ResponseWriter) (string, error) {
	return s.GoogleAuthenticateFor(w, "", "")
}

type oauthContinuation struct {
	NextURL       string `json:"next_url"`
	AuthRequestID string `json:"auth_request_id"`
}

func (s *AuthService) GoogleAuthenticateFor(w http.ResponseWriter, nextURL, authRequestID string) (string, error) {
	const op serrors.Op = "AuthService.GoogleAuthenticateFor"
	cookie, err := s.generateStateOauthCookie()
	if err != nil {
		return "", serrors.Wrap(op, err)
	}
	http.SetCookie(w, cookie)
	payload, err := json.Marshal(oauthContinuation{NextURL: nextURL, AuthRequestID: authRequestID})
	if err != nil {
		return "", serrors.Wrap(op, err)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     s.cookiesCfg.OAuthState + "-continuation",
		Value:    base64.RawURLEncoding.EncodeToString(payload),
		Expires:  cookie.Expires,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.httpCfg.SecureCookies(s.appCfg),
		Domain:   s.cookiesCfg.Domain,
		Path:     "/",
	})
	u := s.oAuthConfig.AuthCodeURL(cookie.Value, oauth2.AccessTypeOffline, oauth2.ApprovalForce)
	return u, nil
}

func (s *AuthService) OAuthContinuation(r *http.Request) (string, string) {
	cookie, err := r.Cookie(s.cookiesCfg.OAuthState + "-continuation")
	if err != nil {
		return "", ""
	}
	payload, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil {
		return "", ""
	}
	var continuation oauthContinuation
	if err := json.Unmarshal(payload, &continuation); err != nil {
		return "", ""
	}
	return continuation.NextURL, continuation.AuthRequestID
}
