package services

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/pkg/agentsession"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

// RestrictedBrowserPolicy enables one browser-only audience.
type RestrictedBrowserPolicy struct {
	Audience session.SessionAudience
	Lifetime time.Duration
	// Generation returns the current non-secret credential or policy version.
	// An empty value disables issuance and use for the tenant.
	Generation func(context.Context, uuid.UUID) string
	// AllowRead positively identifies side-effect-free GET and HEAD requests.
	// It runs before route matching or user authentication.
	AllowRead func(*http.Request) bool
}

// RestrictedBrowserSessions pairs trusted cookie issuance with pre-router
// enforcement. Its policy registry is immutable once constructed.
type RestrictedBrowserSessions struct {
	browser  *BrowserSessionService
	policies map[session.SessionAudience]RestrictedBrowserPolicy
}

var restrictedAudiencePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,31}$`)

func NewRestrictedBrowserSessions(browser *BrowserSessionService, policies ...RestrictedBrowserPolicy) (*RestrictedBrowserSessions, error) {
	if browser == nil || len(policies) == 0 {
		return nil, errors.New("browser session service and restricted policies are required")
	}
	registry := make(map[session.SessionAudience]RestrictedBrowserPolicy, len(policies))
	for _, policy := range policies {
		if !restrictedAudiencePattern.MatchString(string(policy.Audience)) ||
			policy.Audience == agentsession.Audience || policy.Lifetime <= 0 ||
			policy.Generation == nil || policy.AllowRead == nil {
			return nil, fmt.Errorf("invalid restricted browser policy for %q", policy.Audience)
		}
		if _, exists := registry[policy.Audience]; exists {
			return nil, fmt.Errorf("duplicate restricted browser policy for %q", policy.Audience)
		}
		registry[policy.Audience] = policy
	}
	return &RestrictedBrowserSessions{browser: browser, policies: registry}, nil
}

// Create issues an isolated cookie for an existing user in the context tenant.
// The caller must already have authenticated redemption and must supply the
// generation that authorized it. Issuance bypasses interactive 2FA for this
// cookie only.
func (s *RestrictedBrowserSessions) Create(ctx context.Context, audience session.SessionAudience, userID uint, generation string) (*http.Cookie, error) {
	const op serrors.Op = "core.RestrictedBrowserSessions.Create"

	if _, guarded := restrictedBrowserSession(ctx); guarded {
		return nil, serrors.Wrap(op, session.ErrRestrictedSession)
	}
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	policy, ok := s.policies[audience]
	if !ok || generation == "" || policy.Generation(ctx, tenantID) != generation {
		return nil, serrors.Wrap(op, session.ErrRestrictedSession)
	}
	u, err := s.browser.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	if u.TenantID() != tenantID || u.IsBlocked() || u.IsPendingOnboarding() {
		return nil, serrors.Wrap(op, session.ErrRestrictedSession)
	}

	random := make([]byte, 24)
	if _, err := rand.Read(random); err != nil {
		return nil, serrors.Wrap(op, err)
	}
	token := session.RestrictedTokenPrefix + base64.RawURLEncoding.EncodeToString(random)
	ip, _ := composables.UseIP(ctx)
	userAgent, _ := composables.UseUserAgent(ctx)
	data := &session.CreateDTO{
		Token:  token + "." + generationBinding(token, generation),
		UserID: userID, TenantID: tenantID, IP: ip, UserAgent: userAgent,
		Audience: audience, Status: session.StatusActive,
		ExpiresAt: s.browser.now().Add(policy.Lifetime),
	}
	if err := s.browser.sessionService.Create(ctx, data); err != nil {
		return nil, serrors.Wrap(op, err)
	}
	cookie := s.browser.clearCookie()
	cookie.Value, cookie.Expires, cookie.MaxAge = data.Token, data.ExpiresAt, 0
	return cookie, nil
}

func generationBinding(token, generation string) string {
	digest := sha256.Sum256([]byte(token + "\x00" + generation))
	return base64.RawURLEncoding.EncodeToString(digest[:])
}

type restrictedBrowserKey struct{}

func restrictedBrowserSession(ctx context.Context) (BrowserSession, bool) {
	browser, ok := ctx.Value(restrictedBrowserKey{}).(BrowserSession)
	return browser, ok
}

// Middleware must wrap the entire router, before any dispatch, authentication,
// method overrides or URL rewrites. The request context must carry DB access.
func (s *RestrictedBrowserSessions) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, authorization := range r.Header.Values("Authorization") {
			for _, field := range strings.Fields(authorization) {
				if session.IsRestrictedToken(field) {
					http.Error(w, "Forbidden", http.StatusForbidden)
					return
				}
			}
		}

		var restrictedToken string
		cookies := r.CookiesNamed(s.browser.sidName())
		for _, cookie := range cookies {
			if hasRestrictedBrowserToken(cookie.Value) {
				restrictedToken = cookie.Value
				break
			}
		}
		if restrictedToken == "" {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		// A restricted cookie carries exactly one raw token.
		if len(cookies) != 1 || !session.IsRestrictedToken(restrictedToken) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}

		ctx := r.Context()
		sess, err := s.browser.sessionService.GetBrowserSessionByToken(ctx, restrictedToken)
		if errors.Is(err, persistence.ErrSessionNotFound) {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		if err != nil {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		policy, ok := s.policies[sess.Audience()]
		if !ok || !sess.IsActive() || !matchesGeneration(ctx, sess, policy) {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		if !restrictedRequestAllowed(r, policy) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		userCtx := composables.WithTenantID(ctx, sess.TenantID())
		u, err := s.browser.userRepo.GetByID(userCtx, sess.UserID())
		if errors.Is(err, persistence.ErrUserNotFound) {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		if err != nil {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		if u.TenantID() != sess.TenantID() || u.IsBlocked() || u.IsPendingOnboarding() {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		browser := BrowserSession{Session: sess, User: u, Active: true}
		next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, restrictedBrowserKey{}, browser)))
	})
}

func matchesGeneration(ctx context.Context, sess session.Session, policy RestrictedBrowserPolicy) bool {
	generation := policy.Generation(ctx, sess.TenantID())
	token, binding, ok := strings.Cut(strings.TrimPrefix(sess.Token(), session.RestrictedTokenPrefix), ".")
	return ok && generation != "" && binding == generationBinding(session.RestrictedTokenPrefix+token, generation)
}

func restrictedRequestAllowed(r *http.Request, policy RestrictedBrowserPolicy) bool {
	if len(r.Header.Values("Upgrade")) > 0 {
		return false
	}
	for _, value := range r.Header.Values("Connection") {
		for _, option := range strings.Split(value, ",") {
			if strings.EqualFold(strings.TrimSpace(option), "upgrade") {
				return false
			}
		}
	}
	for _, header := range []string{"X-HTTP-Method-Override", "X-HTTP-Method", "X-Method-Override"} {
		if len(r.Header.Values(header)) > 0 {
			return false
		}
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || query.Has("_method") || r.ContentLength != 0 || len(r.TransferEncoding) > 0 {
		return false
	}
	if r.Method == http.MethodPost && r.URL.EscapedPath() == "/logout" && r.URL.RawQuery == "" {
		return true
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	if r.URL.RawPath != "" {
		return false
	}
	// Core authentication flows may create or upgrade sessions, including on GET.
	cleanPath := path.Clean(r.URL.Path)
	for _, prefix := range []string{"/login", "/oauth", "/onboarding", "/logout", "/query", "/oidc", "/dev/agent-sign-in"} {
		if cleanPath == prefix || strings.HasPrefix(cleanPath, prefix+"/") {
			return false
		}
	}
	return policy.AllowRead(r)
}

func hasRestrictedBrowserToken(value string) bool {
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(value, "v1.") {
		return session.IsRestrictedToken(value)
	}
	state, _ := decodeBrowserSessionState(value, time.Time{})
	return state.hasRestrictedToken()
}

func (s browserSessionState) hasRestrictedToken() bool {
	for _, entry := range s.Entries {
		if session.IsRestrictedToken(entry.Token) {
			return true
		}
	}
	return false
}
