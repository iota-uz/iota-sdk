package graph

import (
	"context"
	"errors"
	"net/http"

	"github.com/gorilla/mux"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

// Values of extensions.code when the authenticate mutation does not return a session.
const (
	// SignInCodeTwoFactorRequired and SignInCodeOnboardingRequired come with
	// extensions.redirectUrl, where the browser that got the cookie continues.
	SignInCodeTwoFactorRequired  = "TWO_FACTOR_REQUIRED"
	SignInCodeOnboardingRequired = "ONBOARDING_REQUIRED"
	// SignInCodeInvalidCredentials does not tell an unknown email from a wrong password.
	SignInCodeInvalidCredentials       = "INVALID_CREDENTIALS"
	SignInCodeTemporaryPasswordExpired = "TEMPORARY_PASSWORD_EXPIRED"
	// SignInCodeRefused carries the message of the login access check.
	SignInCodeRefused     = "SIGN_IN_REFUSED"
	SignInCodeRateLimited = "RATE_LIMITED"
	SignInCodeUnavailable = "SIGN_IN_UNAVAILABLE"
)

// SignIn holds the rules of the web login that the authenticate mutation
// applies. The core component provides one from its ModuleOptions.
type SignIn struct {
	// Flow must be the instance the web login uses, so that a two-factor policy
	// set on it applies here too.
	Flow *services.AuthFlowService
	// AccessCheck runs for a verified user before a session is created.
	AccessCheck services.LoginAccessChecker
	// AttemptLimit runs once per attempt: an operation or a WebSocket connection
	// can carry many of them. It gets the HTTP request with the context of the
	// operation. An attempt it does not pass on is refused.
	AttemptLimit mux.MiddlewareFunc
}

// WithSignIn sets the sign-in rules of the authenticate mutation. Without it
// the resolver takes *SignIn from the composition container of the request, and
// refuses every sign-in when there is none. Flow and AttemptLimit are required.
func WithSignIn(signIn SignIn) ResolverOption {
	return func(r *Resolver) {
		r.signIn = &signIn
	}
}

type signInError struct {
	cause       error
	code        string
	redirectURL string
}

func (e *signInError) Error() string       { return e.cause.Error() }
func (e *signInError) Unwrap() error       { return e.cause }
func (e *signInError) GraphQLCode() string { return e.code }
func (e *signInError) GraphQLExtensions() map[string]serrors.Value {
	if e.redirectURL == "" {
		return nil
	}
	return map[string]serrors.Value{"redirectUrl": serrors.Text(e.redirectURL)}
}

func newSignInError(kind serrors.Code, code string, message serrors.Message, cause error) *signInError {
	return &signInError{cause: serrors.New(kind, "sign-in: "+code).WithPublic(message).WithCause(cause), code: code}
}

func (r *Resolver) signInRules(ctx context.Context) (*SignIn, error) {
	signIn := r.signIn
	if signIn == nil {
		if container, err := composition.UseContainer(ctx); err == nil && composition.Has[*SignIn](container) {
			if signIn, err = composition.Resolve[*SignIn](container); err != nil {
				return nil, err
			}
		}
	}
	if signIn == nil || signIn.Flow == nil || signIn.AttemptLimit == nil {
		return nil, newSignInError(serrors.Unavailable, SignInCodeUnavailable, serrors.Message{}, errors.New("the resolver has no sign-in rules"))
	}
	return signIn, nil
}

// authenticate returns an active session and sets its cookie. For a session
// that still needs a second factor or onboarding it returns an error instead,
// so the token never reaches the response. Over a WebSocket there is no cookie
// and the sessions of the browser stay as they are.
func (r *Resolver) authenticate(ctx context.Context, email, password string) (session.Session, error) {
	writer, ok := composables.UseWriter(ctx)
	if !ok {
		return nil, errors.New("request params not found")
	}
	request, ok := composables.UseRequest(ctx)
	if !ok || request == nil {
		return nil, errors.New("request not found")
	}
	signIn, err := r.signInRules(ctx)
	if err != nil {
		return nil, err
	}
	if !signIn.allowAttempt(request.WithContext(ctx)) {
		return nil, newSignInError(serrors.RateLimited, SignInCodeRateLimited, serrors.Message{}, nil)
	}

	auth, err := signIn.Flow.AuthenticatePassword(ctx, email, password)
	if err != nil {
		return nil, signInFailure(err)
	}
	// The response headers of an upgraded request are sent, and its operations
	// run at the same time.
	upgraded := request.Header.Get("Upgrade") != ""
	result, err := signIn.Flow.FinalizeAuthentication(ctx, auth, services.FinalizeAuthenticationOptions{
		SessionCookieValue: r.sessionCookieValue(request),
		WithoutCookie:      upgraded,
		AccessCheck:        signIn.AccessCheck,
	})
	if err != nil {
		return nil, signInFailure(err)
	}
	if !upgraded {
		http.SetCookie(writer, result.Cookie)
	}

	switch sess := result.Session; {
	case sess.IsActive():
		return sess, nil
	case sess.IsPending():
		err := newSignInError(serrors.FailedPrecondition, SignInCodeTwoFactorRequired, serrors.Message{ID: "Login.Errors.TwoFactorRequired"}, nil)
		err.redirectURL = result.RedirectURL
		return nil, err
	case sess.IsPendingOnboarding():
		err := newSignInError(serrors.FailedPrecondition, SignInCodeOnboardingRequired, serrors.Message{ID: "Login.Errors.OnboardingIncomplete"}, nil)
		err.redirectURL = result.RedirectURL
		return nil, err
	default:
		return nil, errors.New("sign-in ended with a session that is not active")
	}
}

func signInFailure(err error) error {
	refused := func(message serrors.Message) error {
		return newSignInError(serrors.PermissionDenied, SignInCodeRefused, message, err)
	}
	var visible *services.UserVisibleError
	switch {
	case errors.As(err, &visible):
		return refused(serrors.Message{Text: visible.Message})
	case errors.Is(err, services.ErrUserBlocked):
		return refused(serrors.Message{ID: "Login.Errors.AccountBlocked"})
	case errors.Is(err, services.ErrOnboardingRequired):
		return refused(serrors.Message{ID: "Login.Errors.OnboardingRequired"})
	case errors.Is(err, user.ErrTemporaryPasswordExpired):
		return newSignInError(serrors.PermissionDenied, SignInCodeTemporaryPasswordExpired, serrors.Message{ID: "Login.Errors.TemporaryPasswordExpired"}, err)
	// An exhausted temporary password is reported whatever password was sent,
	// so naming it would confirm the email.
	case errors.Is(err, composables.ErrInvalidPassword),
		errors.Is(err, persistence.ErrUserNotFound),
		errors.Is(err, user.ErrTemporaryPasswordExhausted):
		return newSignInError(serrors.PermissionDenied, SignInCodeInvalidCredentials, serrors.Message{ID: "Login.Errors.PasswordInvalid"}, err)
	}
	return err
}

func (r *Resolver) sessionCookieValue(request *http.Request) string {
	name := "sid"
	if r.cookiesCfg != nil && r.cookiesCfg.SID != "" {
		name = r.cookiesCfg.SID
	}
	if cookie, err := request.Cookie(name); err == nil {
		return cookie.Value
	}
	return ""
}

func (s *SignIn) allowAttempt(r *http.Request) bool {
	allowed := false
	s.AttemptLimit(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		allowed = true
	})).ServeHTTP(discardResponse{}, r)
	return allowed
}

// discardResponse drops the HTTP answer of the attempt limit; the mutation
// reports the refusal as a GraphQL error.
type discardResponse struct{}

func (discardResponse) Header() http.Header         { return http.Header{} }
func (discardResponse) Write(p []byte) (int, error) { return len(p), nil }
func (discardResponse) WriteHeader(int)             {}
