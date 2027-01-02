package services

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	coreuser "github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/pkg/agentsession"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/appconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/cookies"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

const (
	browserSessionCookieVersion = 1
	MaxBrowserSessions          = 5
)

type browserSessionEntry struct {
	Token      string `json:"token"`
	LastActive int64  `json:"last_active"`
}

type browserSessionState struct {
	Version    int                   `json:"version"`
	Active     string                `json:"active"`
	Entries    []browserSessionEntry `json:"entries"`
	restricted bool
}

type BrowserSession struct {
	Session session.Session
	User    coreuser.User
	Active  bool
	// addressRejected marks a session that may not be used from the client
	// address of the request. It stays in the cookie so that it can still be
	// revoked, and never leaves this service.
	addressRejected bool
}

type browserAccountKey struct {
	TenantID uuid.UUID
	UserID   uint
}

func (s BrowserSession) Reference() string {
	return BrowserSessionReference(s.Session.Token())
}

type browserSessionsContextKey struct{}

func WithBrowserSessions(ctx context.Context, sessions []BrowserSession) context.Context {
	return context.WithValue(ctx, browserSessionsContextKey{}, sessions)
}

func UseBrowserSessions(ctx context.Context) []BrowserSession {
	sessions, _ := ctx.Value(browserSessionsContextKey{}).([]BrowserSession)
	return sessions
}

func BrowserSessionReference(token string) string {
	digest := sha256.Sum256([]byte(token))
	return base64.RawURLEncoding.EncodeToString(digest[:18])
}

type BrowserSessionService struct {
	sessionService        *SessionService
	userRepo              coreuser.Repository
	cookiesCfg            *cookies.Config
	appCfg                *appconfig.Config
	now                   func() time.Time
	authorizationRequests AuthorizationRequestValidator
	addresses             SessionAddressValidator
	secureCookies         bool
}

type AuthorizationRequestValidator interface {
	ValidateAuthorizationRequest(ctx context.Context, id string) error
}

func (s *BrowserSessionService) SetAuthorizationRequestValidator(validator AuthorizationRequestValidator) {
	s.authorizationRequests = validator
}

// SetSessionAddressValidator rejects sessions used from another address in
// Resolve, Active and Activate. The browser keeps a rejected session, so it works
// again from its own address and can be signed out or replaced from any address.
// Without a validator every address is accepted.
func (s *BrowserSessionService) SetSessionAddressValidator(validator SessionAddressValidator) {
	s.addresses = validator
}

// SetSecureCookies marks the session cookie Secure outside production too, for
// a server that browsers reach over HTTPS (httpconfig.Config.SecureCookies).
// In production the cookie is always Secure.
func (s *BrowserSessionService) SetSecureCookies(secure bool) {
	s.secureCookies = secure
}

func (s *BrowserSessionService) ValidateAuthorizationRequest(ctx context.Context, id string) error {
	const op serrors.Op = "core.BrowserSessionService.ValidateAuthorizationRequest"

	if strings.TrimSpace(id) == "" {
		return nil
	}
	if s.authorizationRequests == nil {
		return serrors.Wrap(op, errors.New("authorization requests are unavailable"))
	}
	if err := s.authorizationRequests.ValidateAuthorizationRequest(ctx, id); err != nil {
		return serrors.Wrap(op, err)
	}
	return nil
}

func NewBrowserSessionService(
	sessionService *SessionService,
	userRepo coreuser.Repository,
	cookiesCfg *cookies.Config,
	appCfg *appconfig.Config,
) *BrowserSessionService {
	return &BrowserSessionService{
		sessionService: sessionService,
		userRepo:       userRepo,
		cookiesCfg:     cookiesCfg,
		appCfg:         appCfg,
		now:            time.Now,
	}
}

func (s *BrowserSessionService) Resolve(w http.ResponseWriter, r *http.Request) ([]BrowserSession, error) {
	const op serrors.Op = "core.BrowserSessionService.Resolve"

	value := ""
	if cookie, err := r.Cookie(s.sidName()); err == nil {
		value = cookie.Value
	} else if !errors.Is(err, http.ErrNoCookie) {
		return nil, serrors.Wrap(op, err)
	}

	state, sessions, changed, err := s.resolveValue(r.Context(), value)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	if changed && w != nil {
		http.SetCookie(w, s.cookie(state, sessions))
	}
	return usableSessions(sessions), nil
}

func (s *BrowserSessionService) Active(w http.ResponseWriter, r *http.Request) (BrowserSession, error) {
	const op serrors.Op = "core.BrowserSessionService.Active"

	sessions, err := s.Resolve(w, r)
	if err != nil {
		return BrowserSession{}, serrors.Wrap(op, err)
	}
	for _, browserSession := range sessions {
		if browserSession.Active {
			return browserSession, nil
		}
	}
	return BrowserSession{}, serrors.Wrap(op, persistence.ErrSessionNotFound)
}

func (s *BrowserSessionService) Add(ctx context.Context, cookieValue string, sess session.Session) (*http.Cookie, error) {
	const op serrors.Op = "core.BrowserSessionService.Add"

	if _, guarded := restrictedBrowserSession(ctx); guarded || hasRestrictedBrowserToken(cookieValue) || session.IsRestrictedToken(sess.Token()) {
		return nil, serrors.Wrap(op, session.ErrRestrictedSession)
	}
	state, sessions, _, err := s.resolveValue(ctx, cookieValue)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}

	now := s.now().UnixNano()
	entries := make([]browserSessionEntry, 0, len(state.Entries)+1)
	entries = append(entries, browserSessionEntry{Token: sess.Token(), LastActive: now})
	retainedSessions := make([]BrowserSession, 0, len(sessions)+1)
	retainedSessions = append(retainedSessions, BrowserSession{Session: sess, Active: true})
	for i, browserSession := range sessions {
		if accountKey(browserSession.Session) == accountKey(sess) {
			if browserSession.Session.Token() != sess.Token() {
				if err := s.deleteToken(ctx, browserSession.Session.Token()); err != nil && !errors.Is(err, persistence.ErrSessionNotFound) {
					return nil, serrors.Wrap(op, err)
				}
			}
			continue
		}
		entries = append(entries, state.Entries[i])
		browserSession.Active = false
		retainedSessions = append(retainedSessions, browserSession)
	}
	state.Active = sess.Token()
	state.Entries = entries
	sessions = retainedSessions

	if len(state.Entries) > MaxBrowserSessions {
		evicted := state.Entries[MaxBrowserSessions:]
		state.Entries = state.Entries[:MaxBrowserSessions]
		sessions = sessions[:MaxBrowserSessions]
		for _, entry := range evicted {
			if err := s.deleteToken(ctx, entry.Token); err != nil && !errors.Is(err, persistence.ErrSessionNotFound) {
				return nil, serrors.Wrap(op, err)
			}
		}
	}

	return s.cookie(state, sessions), nil
}

func (s *BrowserSessionService) AddFromRequest(ctx context.Context, r *http.Request, sess session.Session) (*http.Cookie, error) {
	value := ""
	if cookie, err := r.Cookie(s.sidName()); err == nil {
		value = cookie.Value
	}
	return s.Add(ctx, value, sess)
}

func (s *BrowserSessionService) Activate(w http.ResponseWriter, r *http.Request, reference string) (BrowserSession, error) {
	const op serrors.Op = "core.BrowserSessionService.Activate"

	if cookie, err := r.Cookie(s.sidName()); err == nil && hasRestrictedBrowserToken(cookie.Value) {
		return BrowserSession{}, serrors.Wrap(op, session.ErrRestrictedSession)
	}
	state, sessions, changed, err := s.resolveRequest(r)
	if err != nil {
		return BrowserSession{}, serrors.Wrap(op, err)
	}
	for i, browserSession := range sessions {
		if browserSession.addressRejected || browserSession.Reference() != reference || !browserSession.Session.IsActive() {
			continue
		}
		state.Active = browserSession.Session.Token()
		for j := range state.Entries {
			if state.Entries[j].Token == state.Active {
				state.Entries[j].LastActive = s.now().UnixNano()
			}
		}
		sortEntries(state.Entries)
		for j := range sessions {
			sessions[j].Active = j == i
		}
		http.SetCookie(w, s.cookie(state, sessions))
		return browserSession, nil
	}
	if changed {
		http.SetCookie(w, s.cookie(state, sessions))
	}
	return BrowserSession{}, serrors.Wrap(op, persistence.ErrSessionNotFound)
}

func (s *BrowserSessionService) RemoveCurrent(w http.ResponseWriter, r *http.Request) ([]BrowserSession, error) {
	const op serrors.Op = "core.BrowserSessionService.RemoveCurrent"

	state, sessions, _, err := s.resolveRequest(r)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	activeToken := state.Active
	if activeToken != "" {
		if err := s.deleteToken(r.Context(), activeToken); err != nil && !errors.Is(err, persistence.ErrSessionNotFound) {
			return nil, serrors.Wrap(op, err)
		}
	}
	state.Entries = withoutEntry(state.Entries, activeToken)
	sessions = withoutToken(sessions, activeToken)
	state.Active = nextActiveToken(sessions)
	for i := range sessions {
		sessions[i].Active = sessions[i].Session.Token() == state.Active
	}
	http.SetCookie(w, s.cookie(state, sessions))
	return usableSessions(sessions), nil
}

func (s *BrowserSessionService) RemoveAll(w http.ResponseWriter, r *http.Request) error {
	const op serrors.Op = "core.BrowserSessionService.RemoveAll"

	state, _, _, err := s.resolveRequest(r)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	for _, entry := range state.Entries {
		if err := s.deleteToken(r.Context(), entry.Token); err != nil && !errors.Is(err, persistence.ErrSessionNotFound) {
			return serrors.Wrap(op, err)
		}
	}
	http.SetCookie(w, s.clearCookie())
	return nil
}

func (s *BrowserSessionService) Clear(w http.ResponseWriter) {
	http.SetCookie(w, s.clearCookie())
}

func (s *BrowserSessionService) resolveRequest(r *http.Request) (browserSessionState, []BrowserSession, bool, error) {
	value := ""
	if cookie, err := r.Cookie(s.sidName()); err == nil {
		value = cookie.Value
	}
	return s.resolveValue(r.Context(), value)
}

// resolveValue returns the live sessions of a cookie, one for each entry of the
// state. Callers must not accept a session marked addressRejected.
func (s *BrowserSessionService) resolveValue(ctx context.Context, value string) (browserSessionState, []BrowserSession, bool, error) {
	state, migrated := decodeBrowserSessionState(value, s.now())
	if state.restricted {
		if browser, ok := restrictedBrowserSession(ctx); ok && browser.Session.Token() == value && browser.Session.IsActive() {
			browser.addressRejected = s.rejectsAddress(ctx, browser.Session)
			return state, []BrowserSession{browser}, false, nil
		}
		return browserSessionState{}, nil, false, serrors.Wrap("core.BrowserSessionService.resolveValue", session.ErrRestrictedSession)
	}
	changed := migrated
	resolved := make([]BrowserSession, 0, len(state.Entries))
	validEntries := make([]browserSessionEntry, 0, len(state.Entries))
	accountIndexes := make(map[browserAccountKey]int, len(state.Entries))
	for _, entry := range state.Entries {
		sess, err := s.sessionService.GetBrowserSessionByToken(ctx, entry.Token)
		if errors.Is(err, persistence.ErrSessionNotFound) {
			changed = true
			continue
		}
		if err != nil {
			return state, nil, changed, serrors.Wrap("core.BrowserSessionService.resolveValue", err)
		}
		agentSession := agentsession.Is(sess, s.appCfg.Environment)
		if (sess.Audience() != "" && !agentSession) || sess.IsExpired() || (!sess.IsActive() && !sess.IsPending() && !sess.IsPendingOnboarding()) {
			changed = true
			continue
		}
		if s.rejectsAddress(ctx, sess) {
			validEntries = append(validEntries, entry)
			resolved = append(resolved, BrowserSession{Session: sess, addressRejected: true})
			continue
		}
		userCtx := composables.WithTenantID(ctx, sess.TenantID())
		u, err := s.userRepo.GetByID(userCtx, sess.UserID())
		if errors.Is(err, persistence.ErrUserNotFound) {
			changed = true
			continue
		}
		if err != nil {
			return state, nil, changed, serrors.Wrap("core.BrowserSessionService.resolveValue", err)
		}
		if !agentSession && (u.IsBlocked() || u.IsPendingOnboarding() != sess.IsPendingOnboarding()) {
			changed = true
			continue
		}
		browserSession := BrowserSession{Session: sess, User: u, Active: entry.Token == state.Active}
		key := accountKey(sess)
		if index, ok := accountIndexes[key]; ok {
			changed = true
			if browserSession.Active {
				validEntries[index] = entry
				resolved[index] = browserSession
			}
			continue
		}
		accountIndexes[key] = len(resolved)
		validEntries = append(validEntries, entry)
		resolved = append(resolved, browserSession)
	}
	state.Entries = validEntries
	if !containsToken(state.Entries, state.Active) {
		state.Active = nextActiveToken(resolved)
		changed = true
	}
	for i := range resolved {
		resolved[i].Active = resolved[i].Session.Token() == state.Active
	}
	return state, resolved, changed, nil
}

func (s *BrowserSessionService) rejectsAddress(ctx context.Context, sess session.Session) bool {
	return s.addresses != nil && s.addresses.ValidateSessionAddress(ctx, sess) != nil
}

func usableSessions(sessions []BrowserSession) []BrowserSession {
	usable := make([]BrowserSession, 0, len(sessions))
	for _, browserSession := range sessions {
		if !browserSession.addressRejected {
			usable = append(usable, browserSession)
		}
	}
	return usable
}

// nextActiveToken chooses the account that follows one that ended: the most
// recent usable one, or the most recent one when the address allows none.
func nextActiveToken(sessions []BrowserSession) string {
	if usable := usableSessions(sessions); len(usable) > 0 {
		return usable[0].Session.Token()
	}
	if len(sessions) > 0 {
		return sessions[0].Session.Token()
	}
	return ""
}

func accountKey(sess session.Session) browserAccountKey {
	return browserAccountKey{TenantID: sess.TenantID(), UserID: sess.UserID()}
}

func (s *BrowserSessionService) deleteToken(ctx context.Context, token string) error {
	sess, err := s.sessionService.GetBrowserSessionByToken(ctx, token)
	if err != nil {
		return err
	}
	return s.sessionService.Delete(composables.WithTenantID(ctx, sess.TenantID()), token)
}

func (s *BrowserSessionService) cookie(state browserSessionState, sessions []BrowserSession) *http.Cookie {
	if len(state.Entries) == 0 {
		return s.clearCookie()
	}
	expires := s.now()
	for _, browserSession := range sessions {
		if browserSession.Session.ExpiresAt().After(expires) {
			expires = browserSession.Session.ExpiresAt()
		}
	}
	encoded, err := encodeBrowserSessionState(state)
	if err != nil {
		return s.clearCookie()
	}
	return &http.Cookie{
		Name:     s.sidName(),
		Value:    encoded,
		Expires:  expires,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.secureCookies || s.appCfg.IsProduction(),
		Domain:   s.cookiesCfg.Domain,
		Path:     "/",
	}
}

func (s *BrowserSessionService) clearCookie() *http.Cookie {
	return &http.Cookie{
		Name:     s.sidName(),
		Value:    "",
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.secureCookies || s.appCfg.IsProduction(),
		Domain:   s.cookiesCfg.Domain,
		Path:     "/",
	}
}

func (s *BrowserSessionService) sidName() string {
	if s.cookiesCfg != nil && s.cookiesCfg.SID != "" {
		return s.cookiesCfg.SID
	}
	return "sid"
}

func encodeBrowserSessionState(state browserSessionState) (string, error) {
	state.Version = browserSessionCookieVersion
	payload, err := json.Marshal(state)
	if err != nil {
		return "", err
	}
	return "v1." + base64.RawURLEncoding.EncodeToString(payload), nil
}

func decodeBrowserSessionState(value string, now time.Time) (browserSessionState, bool) {
	empty := browserSessionState{Version: browserSessionCookieVersion, Entries: []browserSessionEntry{}}
	value = strings.TrimSpace(value)
	if value == "" {
		return empty, false
	}
	if !strings.HasPrefix(value, "v1.") {
		empty.Active = value
		empty.restricted = session.IsRestrictedToken(value)
		empty.Entries = []browserSessionEntry{{Token: value, LastActive: now.UnixNano()}}
		return empty, true
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(value, "v1."))
	if err != nil {
		return empty, true
	}
	var state browserSessionState
	if err := json.Unmarshal(payload, &state); err != nil || state.Version != browserSessionCookieVersion {
		return empty, true
	}
	state.restricted = session.IsRestrictedToken(strings.TrimSpace(state.Active))
	seen := make(map[string]struct{}, len(state.Entries))
	entries := make([]browserSessionEntry, 0, len(state.Entries))
	for _, entry := range state.Entries {
		entry.Token = strings.TrimSpace(entry.Token)
		state.restricted = state.restricted || session.IsRestrictedToken(entry.Token)
		if entry.Token == "" {
			continue
		}
		if _, ok := seen[entry.Token]; ok {
			continue
		}
		seen[entry.Token] = struct{}{}
		entries = append(entries, entry)
	}
	state.Entries = entries
	sortEntries(state.Entries)
	if len(state.Entries) > MaxBrowserSessions {
		state.Entries = state.Entries[:MaxBrowserSessions]
		return state, true
	}
	return state, false
}

func sortEntries(entries []browserSessionEntry) {
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].LastActive > entries[j].LastActive })
}

func containsToken(entries []browserSessionEntry, token string) bool {
	for _, entry := range entries {
		if entry.Token == token {
			return true
		}
	}
	return false
}

func withoutEntry(entries []browserSessionEntry, token string) []browserSessionEntry {
	filtered := entries[:0]
	for _, entry := range entries {
		if entry.Token != token {
			filtered = append(filtered, entry)
		}
	}
	return filtered
}

func withoutToken(sessions []BrowserSession, token string) []BrowserSession {
	filtered := make([]BrowserSession, 0, len(sessions))
	for _, browserSession := range sessions {
		if browserSession.Session.Token() != token {
			filtered = append(filtered, browserSession)
		}
	}
	return filtered
}
