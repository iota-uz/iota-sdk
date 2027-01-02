// Package controllers provides this package.
package controllers

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/iota-uz/go-i18n/v2/i18n"
	coreuser "github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/modules/core/services/twofactor"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/googleoauthconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/cookies"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/headers"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/intl"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	"github.com/iota-uz/iota-sdk/pkg/security"
	"github.com/iota-uz/iota-sdk/pkg/shared"
	pkgtwofactor "github.com/iota-uz/iota-sdk/pkg/twofactor"

	"github.com/go-playground/validator/v10"
	"github.com/gorilla/mux"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/mappers"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/templates/pages/login"
	"github.com/iota-uz/iota-sdk/pkg/serrors/serrorhttp"
)

type LoginDTO struct {
	Email    string `validate:"required"`
	Password string `validate:"required"`
}

type MiddlewareChainCustomizer func(defaults []mux.MiddlewareFunc) []mux.MiddlewareFunc

type LoginControllerOptions struct {
	// LoginAccessCheck runs after successful authentication and before session creation.
	LoginAccessCheck func(ctx context.Context, u coreuser.User) error
	// PasswordAttemptLimit limits POST /login and, in the core component, the
	// GraphQL authenticate mutation; both count against one budget. Nil means 10
	// attempts per minute per client address. The core component reads it when it
	// is built.
	PasswordAttemptLimit mux.MiddlewareFunc
	// CustomizeGetMiddlewares receives default middleware for /login GET and OAuth callback routes
	// and returns the final chain.
	CustomizeGetMiddlewares MiddlewareChainCustomizer
	// CustomizePostMiddlewares receives default middleware for /login POST route
	// and returns the final chain.
	CustomizePostMiddlewares MiddlewareChainCustomizer
	// Renderer allows replacing the default SDK login page rendering while reusing controller logic.
	Renderer LoginPageRenderer
	// MethodProviders allows extending login with custom methods and routes.
	MethodProviders []LoginMethodProvider
	// IncludePasswordMethod controls whether the default password method is shown (defaults to true).
	IncludePasswordMethod *bool
	// IncludeGoogleMethod controls whether the default Google OAuth method is shown (defaults to true).
	IncludeGoogleMethod *bool
}

func (e *LoginDTO) Ok(ctx context.Context) (map[string]string, bool) {
	errorMessages := map[string]string{}
	errs := constants.Validate.Struct(e)
	if errs == nil {
		return errorMessages, true
	}

	l, ok := intl.UseLocalizer(ctx)
	if !ok {
		panic(intl.ErrNoLocalizer)
	}

	for _, err := range errs.(validator.ValidationErrors) {
		translatedFieldName := l.MustLocalize(&i18n.LocalizeConfig{
			MessageID: fmt.Sprintf("Login.%s", err.Field()),
		})
		errorMessages[err.Field()] = l.MustLocalize(&i18n.LocalizeConfig{
			MessageID: fmt.Sprintf("ValidationErrors.%s", err.Tag()),
			TemplateData: map[string]string{
				"Field": translatedFieldName,
			},
		})
	}

	return errorMessages, len(errorMessages) == 0
}

func NewLoginController(
	authService *services.AuthService,
	authFlowService *services.AuthFlowService,
	httpCfg *httpconfig.Config,
	cookiesCfg *cookies.Config,
	headersCfg *headers.Config,
	googleCfg *googleoauthconfig.Config,
	opts ...*LoginControllerOptions,
) application.Controller {
	return NewLoginControllerWithBrowserSessions(
		authService, authFlowService, nil, httpCfg, cookiesCfg, headersCfg, googleCfg, opts...,
	)
}

func NewLoginControllerWithBrowserSessions(
	authService *services.AuthService,
	authFlowService *services.AuthFlowService,
	browserSessions *services.BrowserSessionService,
	httpCfg *httpconfig.Config,
	cookiesCfg *cookies.Config,
	headersCfg *headers.Config,
	googleCfg *googleoauthconfig.Config,
	opts ...*LoginControllerOptions,
) application.Controller {
	options := &LoginControllerOptions{}
	if len(opts) > 0 && opts[0] != nil {
		options = opts[0]
	}
	return &LoginController{
		authService:     authService,
		authFlowService: authFlowService,
		browserSessions: browserSessions,
		httpCfg:         httpCfg,
		cookiesCfg:      cookiesCfg,
		headersCfg:      headersCfg,
		googleCfg:       googleCfg,
		options:         options,
	}
}

// SetTwoFactorPolicy sets the 2FA policy for the controller.
func (c *LoginController) SetTwoFactorPolicy(policy pkgtwofactor.TwoFactorPolicy) {
	c.authFlowService.SetTwoFactorPolicy(policy)
}

// SetTwoFactorService sets the 2FA service for the controller.
func (c *LoginController) SetTwoFactorService(service *twofactor.TwoFactorService) {
	c.twoFactorService = service
}

// SetPasswordAttemptLimit replaces the limit of POST /login, so that another
// password sign-in can share its budget. Call it before Register.
func (c *LoginController) SetPasswordAttemptLimit(limit mux.MiddlewareFunc) {
	c.attemptLimit = limit
}

type LoginController struct {
	authService      *services.AuthService
	authFlowService  *services.AuthFlowService
	browserSessions  *services.BrowserSessionService
	twoFactorService *twofactor.TwoFactorService
	httpCfg          *httpconfig.Config
	cookiesCfg       *cookies.Config
	headersCfg       *headers.Config
	googleCfg        *googleoauthconfig.Config
	options          *LoginControllerOptions
	attemptLimit     mux.MiddlewareFunc
}

func (c *LoginController) Descriptor() application.ControllerDescriptor {
	return application.Descriptor("core.login", 0, application.Route("", "/login"))
}

func (c *LoginController) Register(r *mux.Router) {
	getRouter := r.PathPrefix("/").Subrouter()
	getRouter.Use(c.GetMiddlewares()...)
	getRouter.HandleFunc("/login", c.Get).Methods(http.MethodGet)
	getRouter.HandleFunc("/oauth/google/callback", c.GoogleCallback).Methods(http.MethodGet)

	postRouter := r.PathPrefix("/login").Subrouter()
	postRouter.Use(c.passwordMiddlewares()...)
	postRouter.HandleFunc("", c.Post).Methods(http.MethodPost)
	postRouter.HandleFunc("/session", c.SelectSession).Methods(http.MethodPost)

	for _, provider := range c.optionsOrDefault().MethodProviders {
		if provider == nil {
			continue
		}
		provider.RegisterRoutes(r, c)
	}
}

// GetMiddlewares returns middleware used for login GET routes.
func (c *LoginController) GetMiddlewares() []mux.MiddlewareFunc {
	defaults := []mux.MiddlewareFunc{
		middleware.WithPageContext(),
	}
	if c.optionsOrDefault().CustomizeGetMiddlewares != nil {
		return c.optionsOrDefault().CustomizeGetMiddlewares(cloneMiddlewares(defaults))
	}
	return defaults
}

// DefaultPasswordAttemptLimit allows 10 attempts per minute per client
// address, or per /64 network for IPv6. Every call returns a limit with its own
// budget.
func DefaultPasswordAttemptLimit(headersCfg *headers.Config) mux.MiddlewareFunc {
	return middleware.IPRateLimitPeriod(10, time.Minute, headersCfg)
}

// PostMiddlewares returns middleware for the login POST routes of a method
// provider, with an attempt budget of their own.
func (c *LoginController) PostMiddlewares() []mux.MiddlewareFunc {
	return c.postMiddlewares(DefaultPasswordAttemptLimit(c.headersCfg))
}

func (c *LoginController) passwordMiddlewares() []mux.MiddlewareFunc {
	if c.attemptLimit != nil {
		return c.postMiddlewares(c.attemptLimit)
	}
	if limit := c.optionsOrDefault().PasswordAttemptLimit; limit != nil {
		return c.postMiddlewares(limit)
	}
	return c.PostMiddlewares()
}

func (c *LoginController) postMiddlewares(defaults ...mux.MiddlewareFunc) []mux.MiddlewareFunc {
	if c.optionsOrDefault().CustomizePostMiddlewares != nil {
		return c.optionsOrDefault().CustomizePostMiddlewares(cloneMiddlewares(defaults))
	}
	return defaults
}

func cloneMiddlewares(mws []mux.MiddlewareFunc) []mux.MiddlewareFunc {
	return append([]mux.MiddlewareFunc(nil), mws...)
}

func (c *LoginController) optionsOrDefault() *LoginControllerOptions {
	if c.options == nil {
		return &LoginControllerOptions{}
	}
	return c.options
}

func (c *LoginController) runLoginAccessCheck(ctx context.Context, u coreuser.User) error {
	if c.options == nil || c.options.LoginAccessCheck == nil {
		return nil
	}
	return c.options.LoginAccessCheck(ctx, u)
}

func (c *LoginController) GoogleCallback(w http.ResponseWriter, r *http.Request) {
	// Validate and sanitize the redirect URL to prevent open redirect attacks
	nextURL := security.GetValidatedRedirect(r.URL.Query().Get("next"))
	savedNextURL, authRequestID := c.authService.OAuthContinuation(r)
	if savedNextURL != "" {
		nextURL = security.GetValidatedRedirect(savedNextURL)
	}
	if authRequestID != "" {
		nextURL = fmt.Sprintf("/oidc/authorize/callback?id=%s", url.QueryEscape(authRequestID))
	}
	queryParams := url.Values{
		"next": []string{nextURL},
	}
	if authRequestID != "" {
		queryParams.Set("auth_request", authRequestID)
	}
	code := r.URL.Query().Get("code")
	if code == "" {
		queryParams.Set("error", intl.MustT(r.Context(), "Login.Errors.OauthCodeNotFound"))
		http.Redirect(w, r, fmt.Sprintf("/login?%s", queryParams.Encode()), http.StatusFound)
		return
	}
	state := r.URL.Query().Get("state")
	if state == "" {
		queryParams.Set("error", intl.MustT(r.Context(), "Login.Errors.OauthStateNotFound"))
		http.Redirect(w, r, fmt.Sprintf("/login?%s", queryParams.Encode()), http.StatusFound)
		return
	}
	oauthCookie, err := r.Cookie(c.cookiesCfg.OAuthState)
	if err != nil {
		queryParams.Set("error", intl.MustT(r.Context(), "Login.Errors.OauthStateNotFound"))
		http.Redirect(w, r, fmt.Sprintf("/login?%s", queryParams.Encode()), http.StatusFound)
		return
	}
	if oauthCookie.Value != state {
		queryParams.Set("error", intl.MustT(r.Context(), "Login.Errors.OauthStateInvalid"))
		http.Redirect(w, r, fmt.Sprintf("/login?%s", queryParams.Encode()), http.StatusFound)
		return
	}

	authResult, err := c.authFlowService.AuthenticateGoogle(r.Context(), code)
	if err != nil {
		if errors.Is(err, persistence.ErrUserNotFound) {
			queryParams.Set("error", intl.MustT(r.Context(), "Login.Errors.UserNotFound"))
		} else {
			queryParams.Set("error", intl.MustT(r.Context(), "Errors.Internal"))
		}
		http.Redirect(w, r, fmt.Sprintf("/login?%s", queryParams.Encode()), http.StatusFound)
		return
	}

	loginRedirectURL := fmt.Sprintf("/login?%s", queryParams.Encode())
	finalizeResult, err := c.authFlowService.FinalizeAuthentication(r.Context(), authResult, services.FinalizeAuthenticationOptions{
		NextURL:            nextURL,
		SessionCookieValue: sessionCookieValue(r, c.sidCookieName()),
		AccessCheck:        c.runLoginAccessCheck,
	})
	if err != nil {
		c.handleFinalizeError(w, r, loginRedirectURL, err)
		return
	}

	c.applyFinalizeResult(w, r, finalizeResult)
}

func (c *LoginController) Get(w http.ResponseWriter, r *http.Request) {
	authRequestID := r.URL.Query().Get("auth_request")
	if authRequestID != "" && c.browserSessions != nil &&
		c.browserSessions.ValidateAuthorizationRequest(r.Context(), authRequestID) == nil {
		if active, err := c.browserSessions.Active(w, r); err == nil && active.Session.IsActive() {
			http.Redirect(w, r, "/oidc/authorize/callback?id="+url.QueryEscape(authRequestID), http.StatusSeeOther)
			return
		}
	}

	email := readLoginEmailFlash(w, r)
	errorsMap, err := composables.UseFlashMap[string, string](w, r, "errorsMap")
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}
	errorMessage, err := composables.UseFlash(w, r, "error")
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}
	noticeMessage, err := composables.UseFlash(w, r, "notice")
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	methods, err := c.buildLoginMethods(w, r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}

	logoComponent, _ := composables.UseLogo(r.Context())
	nextURL := security.GetValidatedRedirect(r.URL.Query().Get("next"))
	authRequestInvalid := false
	if authRequestID != "" && (c.browserSessions == nil || c.browserSessions.ValidateAuthorizationRequest(r.Context(), authRequestID) != nil) {
		authRequestInvalid = true
		errorMessage = []byte(intl.MustT(r.Context(), "Login.Errors.AuthorizationRequestInvalid"))
	}
	accounts, err := c.loginAccounts(w, r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		return
	}
	selectionURL := fmt.Sprintf("/login/session?next=%s", url.QueryEscape(nextURL))
	if authRequestID != "" {
		selectionURL = fmt.Sprintf("/oidc/authorize/select?auth_request=%s", url.QueryEscape(authRequestID))
	}

	viewModel := LoginPageViewModel{
		ErrorsMap:                   errorsMap,
		Email:                       email,
		ErrorMessage:                string(errorMessage),
		NoticeMessage:               string(noticeMessage),
		Methods:                     methods,
		Logo:                        logoComponent,
		Accounts:                    accounts,
		NextURL:                     nextURL,
		AuthRequestID:               authRequestID,
		SelectionURL:                selectionURL,
		AuthorizationRequestInvalid: authRequestInvalid,
	}

	if renderer := c.optionsOrDefault().Renderer; renderer != nil {
		if err := c.renderLoginComponent(w, r, renderer(r.Context(), viewModel)); err != nil {
			serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
		}
		return
	}
	if len(methods) == 0 {
		http.Error(w, "no login methods configured", http.StatusInternalServerError)
		return
	}

	if err := c.renderDefaultLogin(w, r, viewModel); err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
	}
}

func (c *LoginController) renderDefaultLogin(w http.ResponseWriter, r *http.Request, vm LoginPageViewModel) error {
	return c.renderLoginComponent(w, r, login.Index(&login.LoginProps{
		ErrorsMap:                   vm.ErrorsMap,
		Email:                       vm.Email,
		ErrorMessage:                vm.ErrorMessage,
		NoticeMessage:               vm.NoticeMessage,
		Methods:                     toTemplateLoginMethods(vm.Methods),
		Logo:                        vm.Logo,
		Accounts:                    toTemplateLoginAccounts(vm.Accounts),
		NextURL:                     vm.NextURL,
		AuthRequestID:               vm.AuthRequestID,
		SelectionURL:                vm.SelectionURL,
		AuthorizationRequestInvalid: vm.AuthorizationRequestInvalid,
	}))
}

func (c *LoginController) loginAccounts(w http.ResponseWriter, r *http.Request) ([]LoginAccount, error) {
	if c.browserSessions == nil {
		return nil, nil
	}
	resolved, err := c.browserSessions.Resolve(w, r)
	if err != nil {
		return nil, err
	}
	accounts := make([]LoginAccount, 0, len(resolved))
	for _, browserSession := range resolved {
		if !browserSession.Session.IsActive() {
			continue
		}
		u := mappers.UserToViewModel(browserSession.User)
		avatarURL := ""
		if u.Avatar != nil {
			avatarURL = u.Avatar.URL
		}
		accounts = append(accounts, LoginAccount{
			SessionReference: browserSession.Reference(),
			UserID:           browserSession.Session.UserID(),
			TenantID:         browserSession.Session.TenantID().String(),
			FullName:         u.Title(),
			Email:            u.Email,
			AvatarURL:        avatarURL,
			Initials:         shared.GetInitials(u.FirstName, u.LastName),
			Active:           browserSession.Active,
		})
	}
	return accounts, nil
}

func toTemplateLoginAccounts(accounts []LoginAccount) []login.Account {
	mapped := make([]login.Account, 0, len(accounts))
	for _, account := range accounts {
		mapped = append(mapped, login.Account{
			SessionReference: account.SessionReference,
			FullName:         account.FullName,
			Email:            account.Email,
			AvatarURL:        account.AvatarURL,
			Initials:         account.Initials,
			Active:           account.Active,
		})
	}
	return mapped
}

func (c *LoginController) renderLoginComponent(w http.ResponseWriter, r *http.Request, component interface {
	Render(context.Context, io.Writer) error
}) error {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	return component.Render(r.Context(), w)
}

func toTemplateLoginMethods(methods []LoginMethod) []login.LoginMethod {
	mapped := make([]login.LoginMethod, 0, len(methods))
	for _, method := range methods {
		mapped = append(mapped, login.LoginMethod{
			ID:         method.ID,
			Label:      method.Label,
			Href:       method.Href,
			Variant:    method.Variant,
			Icon:       method.Icon,
			Attributes: method.Attributes,
		})
	}
	return mapped
}

func (c *LoginController) buildLoginMethods(w http.ResponseWriter, r *http.Request) ([]LoginMethod, error) {
	methods := make([]LoginMethod, 0, len(c.optionsOrDefault().MethodProviders)+2)
	seen := make(map[string]struct{}, len(c.optionsOrDefault().MethodProviders)+2)

	if c.includePasswordMethod() {
		method := LoginMethod{
			ID:      "password",
			Label:   intl.MustT(r.Context(), "Login.Login"),
			Variant: "password",
		}
		methods = append(methods, method)
		seen[method.ID] = struct{}{}
	}

	if c.includeGoogleMethod() && c.googleCfg.IsConfigured() {
		codeURL, err := c.authService.GoogleAuthenticateFor(
			w,
			security.GetValidatedRedirect(r.URL.Query().Get("next")),
			r.URL.Query().Get("auth_request"),
		)
		if err != nil {
			composables.UseLogger(r.Context()).Error("failed to build google login method", "error", err)
		} else {
			method := LoginMethod{
				ID:      "google",
				Label:   intl.MustT(r.Context(), "Login.LoginWithGoogle"),
				Href:    codeURL,
				Variant: "oauth-google",
				Icon:    login.GoogleIcon(),
			}
			methods = append(methods, method)
			seen[method.ID] = struct{}{}
		}
	}

	for _, provider := range c.optionsOrDefault().MethodProviders {
		if provider == nil {
			continue
		}

		method, err := provider.BuildMethod(r.Context(), r)
		if err != nil {
			composables.UseLogger(r.Context()).Error("failed to build login method", "provider", provider.ID(), "error", err)
			continue
		}
		if method == nil {
			continue
		}

		builtMethod := *method
		builtMethod.ID = strings.TrimSpace(builtMethod.ID)
		if builtMethod.ID == "" {
			composables.UseLogger(r.Context()).Warn("login method provider returned empty method id", "provider", provider.ID())
			continue
		}
		if builtMethod.Href != "" && !security.IsValidRedirect(builtMethod.Href) {
			composables.UseLogger(r.Context()).Warn("login method provider returned invalid method href", "provider", provider.ID(), "method", builtMethod.ID, "href", builtMethod.Href)
			continue
		}
		if _, ok := seen[builtMethod.ID]; ok {
			composables.UseLogger(r.Context()).Warn("login method provider returned duplicate method id", "provider", provider.ID(), "method", builtMethod.ID)
			continue
		}

		methods = append(methods, builtMethod)
		seen[builtMethod.ID] = struct{}{}
	}

	return methods, nil
}

func (c *LoginController) includePasswordMethod() bool {
	if c.optionsOrDefault().IncludePasswordMethod == nil {
		return true
	}
	return *c.optionsOrDefault().IncludePasswordMethod
}

func (c *LoginController) includeGoogleMethod() bool {
	if c.optionsOrDefault().IncludeGoogleMethod == nil {
		return true
	}
	return *c.optionsOrDefault().IncludeGoogleMethod
}

func (c *LoginController) Post(w http.ResponseWriter, r *http.Request) {
	logger := composables.UseLogger(r.Context())

	// Validate the redirect URL early to prevent open redirect attacks
	nextURL := security.GetValidatedRedirect(r.URL.Query().Get("next"))
	authRequestID := r.URL.Query().Get("auth_request")
	if authRequestID == "" {
		// Backward compatibility for older OIDC login links.
		authRequestID = r.URL.Query().Get("oidc_auth_id")
	}

	postLoginRedirectURL := nextURL
	if authRequestID != "" {
		postLoginRedirectURL = fmt.Sprintf("/oidc/authorize/callback?id=%s", url.QueryEscape(authRequestID))
	}

	dto, err := composables.UseForm(&LoginDTO{}, r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
		return
	}
	if errorsMap, ok := dto.Ok(r.Context()); !ok {
		shared.SetFlashMapContext(r.Context(), w, "errorsMap", errorsMap)
		setLoginEmailFlash(w, dto.Email)
		http.Redirect(w, r, buildLoginRedirectURL(nextURL, authRequestID), http.StatusFound)
		return
	}

	authResult, err := c.authFlowService.AuthenticatePassword(r.Context(), dto.Email, dto.Password)
	if err != nil {
		logger.Error("POST /login: InTx failed", "error", err)
		if errors.Is(err, composables.ErrInvalidPassword) {
			shared.SetFlash(w, "error", []byte(intl.MustT(r.Context(), "Login.Errors.PasswordInvalid")))
		} else if errors.Is(err, persistence.ErrUserNotFound) {
			shared.SetFlash(w, "error", []byte(intl.MustT(r.Context(), "Login.Errors.PasswordInvalid")))
		} else if errors.Is(err, coreuser.ErrTemporaryPasswordExpired) || errors.Is(err, coreuser.ErrTemporaryPasswordExhausted) {
			shared.SetFlash(w, "error", []byte(intl.MustT(r.Context(), "Login.Errors.TemporaryPasswordExpired")))
		} else {
			shared.SetFlash(w, "error", []byte(intl.MustT(r.Context(), "Errors.Internal")))
		}
		setLoginEmailFlash(w, dto.Email)
		http.Redirect(w, r, buildLoginRedirectURL(nextURL, authRequestID), http.StatusFound)
		return
	}

	loginRedirectURL := buildLoginRedirectURL(nextURL, authRequestID)
	finalizeResult, err := c.authFlowService.FinalizeAuthentication(r.Context(), authResult, services.FinalizeAuthenticationOptions{
		NextURL:            postLoginRedirectURL,
		SessionCookieValue: sessionCookieValue(r, c.sidCookieName()),
		AccessCheck:        c.runLoginAccessCheck,
	})
	if err != nil {
		setLoginEmailFlash(w, dto.Email)
		c.handleFinalizeError(w, r, loginRedirectURL, err)
		return
	}

	c.applyFinalizeResult(w, r, finalizeResult)
}

// FinalizeAuthenticatedUser creates a session for an already-authenticated user and applies
// login access checks, 2FA policy, pending-2FA handling, and cookie issuance.
//
// The route calling this must include GetMiddlewares() or PostMiddlewares() so that an i18n
// localizer is present in the request context; without it, error-path translations will panic.
func (c *LoginController) FinalizeAuthenticatedUser(
	w http.ResponseWriter,
	r *http.Request,
	u coreuser.User,
	method pkgtwofactor.AuthMethod,
	nextURL string,
) {
	c.FinalizeAuthentication(w, r, &services.AuthenticationResult{
		User:            u,
		Method:          method,
		AuthenticatorID: string(method),
	}, nextURL)
}

func (c *LoginController) FinalizeAuthentication(
	w http.ResponseWriter,
	r *http.Request,
	authResult *services.AuthenticationResult,
	nextURL string,
) {
	validatedNextURL := security.GetValidatedRedirect(nextURL)
	loginRedirectURL := fmt.Sprintf("/login?next=%s", url.QueryEscape(validatedNextURL))

	finalizeResult, err := c.authFlowService.FinalizeAuthentication(r.Context(), authResult, services.FinalizeAuthenticationOptions{
		NextURL:            validatedNextURL,
		SessionCookieValue: sessionCookieValue(r, c.sidCookieName()),
		AccessCheck:        c.runLoginAccessCheck,
	})
	if err != nil {
		c.handleFinalizeError(w, r, loginRedirectURL, err)
		return
	}

	c.applyFinalizeResult(w, r, finalizeResult)
}

func (c *LoginController) SelectSession(w http.ResponseWriter, r *http.Request) {
	if c.browserSessions == nil {
		http.Error(w, "account switching unavailable", http.StatusServiceUnavailable)
		return
	}
	if err := r.ParseForm(); err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
		return
	}
	nextURL := security.GetValidatedRedirect(r.URL.Query().Get("next"))
	if _, err := c.browserSessions.Activate(w, r, r.FormValue("SessionReference")); err != nil {
		shared.SetFlash(w, "error", []byte(intl.MustT(r.Context(), "Login.Errors.SessionExpired")))
		http.Redirect(w, r, fmt.Sprintf("/login?next=%s", url.QueryEscape(nextURL)), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, nextURL, http.StatusSeeOther)
}

func sessionCookieValue(r *http.Request, name string) string {
	if cookie, err := r.Cookie(name); err == nil {
		return cookie.Value
	}
	return ""
}

func (c *LoginController) sidCookieName() string {
	if c.cookiesCfg != nil && c.cookiesCfg.SID != "" {
		return c.cookiesCfg.SID
	}
	return "sid"
}

const loginEmailFlash = "email"

// setLoginEmailFlash keeps the entered email in a one-shot flash cookie so a
// failed attempt can prefill the form without putting the email in the URL,
// browser history or access logs.
func setLoginEmailFlash(w http.ResponseWriter, email string) {
	if email != "" {
		shared.SetFlash(w, loginEmailFlash, []byte(email))
	}
}

// readLoginEmailFlash returns the email to prefill (flash cookie first, then the
// legacy ?email= query). The prefill is optional: an undecodable cookie is
// expired and ignored instead of failing the login page.
func readLoginEmailFlash(w http.ResponseWriter, r *http.Request) string {
	flash, err := composables.UseFlash(w, r, loginEmailFlash)
	if err != nil {
		http.SetCookie(w, &http.Cookie{Name: loginEmailFlash, MaxAge: -1, Expires: time.Unix(1, 0)})
		return ""
	}
	return string(flash)
}

func buildLoginRedirectURL(nextURL, authRequestID string) string {
	query := url.Values{"next": []string{security.GetValidatedRedirect(nextURL)}}
	if authRequestID != "" {
		query.Set("auth_request", authRequestID)
	}
	return "/login?" + query.Encode()
}

func (c *LoginController) handleFinalizeError(
	w http.ResponseWriter,
	r *http.Request,
	redirectURL string,
	err error,
) {
	var userVisibleErr *services.UserVisibleError
	if errors.As(err, &userVisibleErr) && strings.TrimSpace(userVisibleErr.Message) != "" {
		shared.SetFlash(w, "error", []byte(userVisibleErr.Message))
		http.Redirect(w, r, redirectURL, http.StatusFound)
		return
	}
	if messageID, ok := finalizeErrorMessageID(err); ok {
		shared.SetFlash(w, "error", []byte(intl.MustT(r.Context(), messageID)))
		http.Redirect(w, r, redirectURL, http.StatusFound)
		return
	}

	composables.UseLogger(r.Context()).Error("failed to finalize login", "error", err)
	shared.SetFlash(w, "error", []byte(intl.MustT(r.Context(), "Errors.Internal")))
	http.Redirect(w, r, redirectURL, http.StatusFound)
}

func (c *LoginController) applyFinalizeResult(
	w http.ResponseWriter,
	r *http.Request,
	result *services.FinalizeAuthenticationResult,
) {
	if result == nil {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}

	if result.Cookie != nil {
		http.SetCookie(w, result.Cookie)
	}
	http.Redirect(w, r, result.RedirectURL, http.StatusFound)
}

func finalizeErrorMessageID(err error) (string, bool) {
	switch {
	case errors.Is(err, services.ErrUserBlocked):
		return "Login.Errors.AccountBlocked", true
	case errors.Is(err, services.ErrOnboardingRequired):
		return "Login.Errors.OnboardingRequired", true
	case errors.Is(err, composables.ErrInvalidPassword):
		return "Login.Errors.PasswordInvalid", true
	}
	return "", false
}
