// Package middleware provides this package.
package middleware

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/gorilla/mux"
	"github.com/iota-uz/go-i18n/v2/i18n"
	"golang.org/x/text/language"

	accesscomponents "github.com/iota-uz/iota-sdk/components/accessrequest"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/templates/pages/error_pages"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/accessrequest"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/cookies"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/htmx"
	"github.com/iota-uz/iota-sdk/pkg/intl"
)

// resolveSIDKey returns the session-ID cookie key from the typed cookies.Config
// registered in the composition container, falling back to "sid" if unavailable.
func resolveSIDKey(ctx context.Context) string {
	container, err := composition.UseContainer(ctx)
	if err != nil {
		return "sid"
	}
	cfg, err := composition.Resolve[*cookies.Config](container)
	if err != nil || cfg == nil {
		return "sid"
	}
	if cfg.SID == "" {
		return "sid"
	}
	return cfg.SID
}

func getToken(r *http.Request, sidKey string) (string, bool, error) {
	token, err := r.Cookie(sidKey)
	if errors.Is(err, http.ErrNoCookie) {
		v := r.Header.Get("Authorization")
		if v == "" {
			return "", false, errors.New("no token found")
		}
		return v, false, nil
	}
	if err != nil {
		return "", false, err
	}
	return token.Value, true, nil
}

func resolveBrowserToken(
	w http.ResponseWriter,
	r *http.Request,
	container *composition.Container,
	fallback string,
) (string, []services.BrowserSession, error) {
	browserSessionService, _ := composition.Resolve[*services.BrowserSessionService](container)
	if browserSessionService == nil {
		return fallback, nil, nil
	}
	browserSessions, err := browserSessionService.Resolve(w, r)
	if err != nil {
		return "", nil, err
	}
	for _, browserSession := range browserSessions {
		if browserSession.Active {
			return browserSession.Session.Token(), browserSessions, nil
		}
	}
	return "", browserSessions, errors.New("no active session found")
}

// Authorize signs the request in from the browser-session cookie or, without
// one, from a raw "Authorization: <token>" header. It accepts active sessions
// without an audience; see AuthorizeAudiences for the others.
func Authorize() mux.MiddlewareFunc {
	return AuthorizeAudiences()
}

// AuthorizeAudiences is Authorize that also accepts sessions issued for one of
// audiences, sent in the header. The browser-session cookie never holds such a
// session.
func AuthorizeAudiences(audiences ...session.SessionAudience) mux.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(
			func(w http.ResponseWriter, r *http.Request) {
				ctx := r.Context()
				token, fromCookie, err := getToken(r, resolveSIDKey(ctx))
				if err != nil {
					next.ServeHTTP(w, r)
					return
				}
				container, err := composition.UseContainer(ctx)
				if err != nil {
					composables.UseLogger(ctx).WithError(err).Error("Authorize: composition container not found in context")
					http.Error(w, "Internal Server Error", http.StatusInternalServerError)
					return
				}
				var browserSessions []services.BrowserSession
				if fromCookie {
					token, browserSessions, err = resolveBrowserToken(w, r, container, token)
					if err != nil {
						next.ServeHTTP(w, r)
						return
					}
				}
				ctx = services.WithBrowserSessions(ctx, browserSessions)
				authService, err := composition.Resolve[*services.AuthService](container)
				if err != nil {
					composables.UseLogger(ctx).WithError(err).Error("Authorize: failed to resolve AuthService")
					http.Error(w, "Internal Server Error", http.StatusInternalServerError)
					return
				}
				sess, err := authService.AuthorizeAudiences(ctx, token, audiences...)
				if err != nil {
					next.ServeHTTP(w, r)
					return
				}

				// Security: an onboarding session never authenticates a route;
				// only the onboarding controller accepts it. Page navigation is
				// sent back to onboarding instead of the login form.
				if sess.IsPendingOnboarding() && !sess.IsExpired() {
					if r.Method == http.MethodGet && !htmx.IsHxRequest(r) && !onboardingRedirectExempt(r.URL.Path) {
						http.Redirect(w, r, services.OnboardingPath, http.StatusFound)
						return
					}
					next.ServeHTTP(w, r)
					return
				}

				// Security: pending 2FA sessions are only allowed on 2FA routes.
				// Other inactive sessions (expired, invalid status) are not authenticated.
				if !sess.IsActive() {
					if !sess.IsPending() || !strings.HasPrefix(r.URL.Path, "/login/2fa/") {
						next.ServeHTTP(w, r)
						return
					}
				}

				if _, err := composables.UseTenantID(ctx); err != nil {
					ctx = composables.WithTenantID(ctx, sess.TenantID())
				}

				params, ok := composables.UseParams(ctx)
				if !ok {
					panic("params not found. Add RequestParams middleware up the chain")
				}
				params.Authenticated = true
				next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, constants.SessionKey, sess)))
			},
		)
	}
}

// AuthorizeAnySession attaches the session context when the token is valid,
// regardless of the session status (active, pending 2FA, etc.). It accepts
// unexpired sessions without an audience.
func AuthorizeAnySession() mux.MiddlewareFunc {
	return AuthorizeAnySessionAudiences()
}

// AuthorizeAnySessionAudiences is AuthorizeAnySession that also accepts
// sessions issued for one of audiences, sent in the header.
func AuthorizeAnySessionAudiences(audiences ...session.SessionAudience) mux.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(
			func(w http.ResponseWriter, r *http.Request) {
				ctx := r.Context()
				token, fromCookie, err := getToken(r, resolveSIDKey(ctx))
				if err != nil {
					next.ServeHTTP(w, r)
					return
				}
				container, err := composition.UseContainer(ctx)
				if err != nil {
					composables.UseLogger(ctx).WithError(err).Error("AuthorizeAnySession: composition container not found in context")
					http.Error(w, "Internal Server Error", http.StatusInternalServerError)
					return
				}
				var browserSessions []services.BrowserSession
				if fromCookie {
					token, browserSessions, err = resolveBrowserToken(w, r, container, token)
					if err != nil {
						next.ServeHTTP(w, r)
						return
					}
				}
				ctx = services.WithBrowserSessions(ctx, browserSessions)
				authService, err := composition.Resolve[*services.AuthService](container)
				if err != nil {
					composables.UseLogger(ctx).WithError(err).Error("AuthorizeAnySession: failed to resolve AuthService")
					http.Error(w, "Internal Server Error", http.StatusInternalServerError)
					return
				}
				sess, err := authService.AuthorizeAudiences(ctx, token, audiences...)
				if err != nil {
					next.ServeHTTP(w, r)
					return
				}

				if _, err := composables.UseTenantID(ctx); err != nil {
					ctx = composables.WithTenantID(ctx, sess.TenantID())
				}

				params, ok := composables.UseParams(ctx)
				if !ok {
					panic("params not found. Add RequestParams middleware up the chain")
				}
				params.Authenticated = true
				next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, constants.SessionKey, sess)))
			},
		)
	}
}

// onboardingRedirectExempt keeps sign-in pages reachable so a global
// Authorize chain (e.g. the superadmin binary) cannot loop.
func onboardingRedirectExempt(path string) bool {
	return path == services.OnboardingPath || path == "/logout" || path == "/login" || strings.HasPrefix(path, "/login/")
}

func ProvideUser() mux.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(
			func(w http.ResponseWriter, r *http.Request) {
				ctx := r.Context()
				sess, err := composables.UseSession(ctx)
				if err != nil {
					if routeAuthRequiresUser(ctx, r) {
						http.Error(w, "Unauthorized", http.StatusUnauthorized)
						return
					}
					next.ServeHTTP(w, r)
					return
				}
				container, err := composition.UseContainer(ctx)
				if err != nil {
					composables.UseLogger(ctx).WithError(err).Error("ProvideUser: composition container not found in context")
					http.Error(w, "Internal Server Error", http.StatusInternalServerError)
					return
				}
				userService, err := composition.Resolve[*services.UserService](container)
				if err != nil {
					composables.UseLogger(ctx).WithError(err).Error("ProvideUser: failed to resolve UserService")
					http.Error(w, "Internal Server Error", http.StatusInternalServerError)
					return
				}
				u, err := userService.GetByID(ctx, sess.UserID())
				if err != nil {
					next.ServeHTTP(w, r)
					return
				}

				// Refresh the localizer early so that the user's saved UI
				// language takes precedence over the header-based locale
				// that the global ProvideLocalizer middleware installed
				// earlier in the chain. This must run before the
				// blocked-user check so the error message is rendered in
				// the user's preferred language.
				ctx = refreshLocalizerForUser(ctx, container, string(u.UILanguage()))

				// A full session must never outlive a pending onboarding.
				if u.IsPendingOnboarding() && !sess.IsPendingOnboarding() && !isAgentSession(ctx, container, sess) {
					browserSessionService, resolveErr := composition.Resolve[*services.BrowserSessionService](container)
					if resolveErr == nil {
						_, _ = browserSessionService.RemoveCurrent(w, r)
					}
					http.Redirect(w, r.WithContext(ctx), "/login", http.StatusFound)
					return
				}

				// Check if user is blocked
				if u.IsBlocked() && !isAgentSession(ctx, container, sess) {
					browserSessionService, resolveErr := composition.Resolve[*services.BrowserSessionService](container)
					if resolveErr == nil {
						_, _ = browserSessionService.RemoveCurrent(w, r)
					}
					// Redirect to login with localized error
					errorMsg := intl.MustT(ctx, "Login.Errors.AccountBlocked")
					escapedError := url.QueryEscape(errorMsg)
					redirectURL := fmt.Sprintf("/login?error=%s", escapedError)
					http.Redirect(w, r.WithContext(ctx), redirectURL, http.StatusFound)
					return
				}

				// Set the user in context
				ctx = context.WithValue(ctx, constants.UserKey, u)

				// Check if we already have a tenant in context; the 403 below
				// asks the host for request states, which may need it.
				_, tenantErr := composables.UseTenantID(ctx)
				if tenantErr != nil {
					ctx = context.WithValue(ctx, constants.TenantIDKey, u.TenantID())
				}

				if !routeAuthAllowsUser(ctx, r, u) {
					renderRouteForbidden(w, r.WithContext(ctx))
					return
				}

				next.ServeHTTP(w, r.WithContext(ctx))
			},
		)
	}
}

func renderRouteForbidden(w http.ResponseWriter, r *http.Request) {
	target := routeDeniedTarget(r.Context(), r)
	if err := renderForbiddenPage(w, r, target); err != nil {
		logForbiddenRenderError(r.Context(), err)
		if w.Header().Get(accessrequest.DeniedHeader) == "" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusForbidden)
		}
		_, _ = w.Write([]byte("<h1>403 Forbidden</h1>"))
	}
}

func renderForbiddenPage(w http.ResponseWriter, r *http.Request, target accessrequest.Target) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("render forbidden page panic: %v", recovered)
		}
	}()
	var handler http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err = error_pages.WriteForbidden(w, r, target)
	})
	if _, appErr := application.UseApp(r.Context()); appErr == nil && !error_pages.IsFragmentRequest(r) {
		// The page renders inside the authenticated layout, like the 403 of a controller.
		handler = ProvideDynamicLogo()(NavItems()(WithPageContext()(handler)))
	}
	handler.ServeHTTP(w, r)
	return err
}

// routeDeniedTarget names the route permission the user of ctx lacks.
func routeDeniedTarget(ctx context.Context, r *http.Request) accessrequest.Target {
	policy, ok := routeAuthPolicy(ctx, r)
	if !ok {
		return accessrequest.Target{}
	}
	return policyDeniedTarget(ctx, policy)
}

// policyDeniedTarget names the permission of policy the 403 offers to
// request. For a RequireAny policy it is the alternative the host offers to
// the user (accessrequest.Choose), as on the sidebar item and the action of
// the same route.
func policyDeniedTarget(ctx context.Context, policy application.AuthPolicy) accessrequest.Target {
	target, _ := accesscomponents.Denied(ctx, accesscomponents.ActionProps{
		Permissions: policy.Permissions,
		Any:         policy.Logic == application.PermissionLogicAny,
	})
	return target
}

func logForbiddenRenderError(ctx context.Context, err error) {
	defer func() {
		_ = recover()
	}()
	composables.UseLogger(ctx).WithError(err).Error("failed to render forbidden page")
}

func routeAuthRequiresUser(ctx context.Context, r *http.Request) bool {
	policy, ok := routeAuthPolicy(ctx, r)
	if !ok || policy.Public {
		return false
	}
	return len(policy.Permissions) > 0
}

func routeAuthAllowsUser(ctx context.Context, r *http.Request, u interface {
	Can(permission.Permission) bool
}) bool {
	policy, ok := routeAuthPolicy(ctx, r)
	if !ok || policy.Public || len(policy.Permissions) == 0 {
		return true
	}
	switch policy.Logic {
	case application.PermissionLogicAny:
		for _, perm := range policy.Permissions {
			if perm != nil && u.Can(perm) {
				return true
			}
		}
		return false
	case application.PermissionLogicAll:
		fallthrough
	default:
		for _, perm := range policy.Permissions {
			if perm == nil {
				continue
			}
			if !u.Can(perm) {
				return false
			}
		}
		return true
	}
}

func routeAuthPolicy(ctx context.Context, r *http.Request) (application.AuthPolicy, bool) {
	container, err := composition.UseContainer(ctx)
	if err != nil || container == nil {
		return application.AuthPolicy{}, false
	}
	return container.AuthPolicyForRoute(r.Method, r.Host, r.URL.Path)
}

// refreshLocalizerForUser rebuilds the localizer on the context using the
// user's saved UI language as the primary source, falling back to whatever
// was already in context if the user's preference cannot be parsed or the
// bundle cannot be resolved. Called from ProvideUser after the user has
// been loaded, so the authenticated request rendering uses the user's
// preferred language — not the Accept-Language header the global
// ProvideLocalizer middleware selected pre-auth.
//
// Resolves the bundle lazily through the composition container rather
// than capturing it at install time because ProvideUser has no access to
// a captured bundle.
func refreshLocalizerForUser(ctx context.Context, container *composition.Container, uiLanguage string) context.Context {
	code := strings.TrimSpace(uiLanguage)
	if code == "" {
		return ctx
	}
	tag, err := language.Parse(code)
	if err != nil {
		return ctx
	}
	bundle, err := composition.Resolve[*i18n.Bundle](container)
	if err != nil || bundle == nil {
		return ctx
	}
	ctx = intl.WithLocalizer(ctx, i18n.NewLocalizer(bundle, tag.String()))
	ctx = intl.WithLocale(ctx, tag)
	return ctx
}

func RedirectNotAuthenticated() mux.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(
			func(w http.ResponseWriter, r *http.Request) {
				params, ok := composables.UseParams(r.Context())
				if !ok {
					panic("params not found. Add RequestParams middleware up the chain")
				}
				if !params.Authenticated {
					http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
					return
				}
				next.ServeHTTP(w, r)
			},
		)
	}
}

func RequireAuthorization() mux.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(
			func(w http.ResponseWriter, r *http.Request) {
				params, ok := composables.UseParams(r.Context())
				if !ok {
					panic("params not found. Add RequestParams middleware up the chain")
				}
				if !params.Authenticated {
					http.Error(w, "Unauthorized", http.StatusUnauthorized)
					return
				}
				next.ServeHTTP(w, r)
			},
		)
	}
}
