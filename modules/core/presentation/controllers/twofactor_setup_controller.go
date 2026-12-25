// Package controllers provides this package.
package controllers

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/sirupsen/logrus"

	"github.com/a-h/templ"
	"github.com/gorilla/mux"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/templates/pages/twofactorsetup"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/modules/core/services/twofactor"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig"
	httpsession "github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/session"
	"github.com/iota-uz/iota-sdk/pkg/intl"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	"github.com/iota-uz/iota-sdk/pkg/security"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	"github.com/iota-uz/iota-sdk/pkg/serrors/serrorhttp"
	"github.com/iota-uz/iota-sdk/pkg/shared"
	pkgtwofactor "github.com/iota-uz/iota-sdk/pkg/twofactor"
)

// NewTwoFactorSetupController creates a new TwoFactorSetupController.
// Initializes the controller with required service dependencies.
// Parameters:
//   - app: The application instance providing services (localizer, middleware)
//   - twoFactorService: The two-factor authentication service
//   - sessionService: The session management service
//   - userService: The user management service
//
// Returns a configured TwoFactorSetupController implementing the Controller interface.
func NewTwoFactorSetupController(
	twoFactorService *twofactor.TwoFactorService,
	sessionService *services.SessionService,
	userService *services.UserService,
	httpCfg *httpconfig.Config,
	sessionCfg *httpsession.Config,
	browserSessions *services.BrowserSessionService,
) application.Controller {
	return &TwoFactorSetupController{
		twoFactorService: twoFactorService,
		sessionService:   sessionService,
		userService:      userService,
		httpCfg:          httpCfg,
		sessionCfg:       sessionCfg,
		browserSessions:  browserSessions,
	}
}

// TwoFactorSetupController handles HTTP endpoints for 2FA setup flows.
// Provides method selection, TOTP QR code display, OTP delivery, and setup confirmation.
// Routes are mounted at /login/2fa/setup and require authentication.
type TwoFactorSetupController struct {
	twoFactorService *twofactor.TwoFactorService
	sessionService   *services.SessionService
	userService      *services.UserService
	httpCfg          *httpconfig.Config
	sessionCfg       *httpsession.Config
	browserSessions  *services.BrowserSessionService
}

type methodChoiceDTO struct {
	Proof   string
	Method  string
	NextURL string
}

type totpConfirmDTO struct {
	ChallengeID string
	Code        string
	NextURL     string
}

type otpSendDTO struct {
	Method      string
	ChallengeID string
	NextURL     string
}

type otpConfirmDTO struct {
	ChallengeID string
	Code        string
	Method      string
	NextURL     string
}

func requireTwoFactorSetupSession(w http.ResponseWriter, logger *logrus.Entry, r *http.Request) (session.Session, bool) {
	sess, err := composables.UseSession(r.Context())
	if err != nil {
		logger.WithError(err).Error("failed to get session")
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return nil, false
	}
	if !sess.IsPending() && !sess.IsActive() {
		logger.WithField("status", sess.Status()).Error("session not in allowed status for 2FA setup")
		http.Error(w, "forbidden", http.StatusForbidden)
		return nil, false
	}
	return sess, true
}

func (c *TwoFactorSetupController) activateSession(w http.ResponseWriter, r *http.Request, sess session.Session) (session.Session, error) {
	const op serrors.Op = "TwoFactorSetupController.activateSession"
	if sess.IsActive() {
		return sess, nil
	}
	updatedSession := session.New(
		sess.Token(),
		sess.UserID(),
		sess.TenantID(),
		sess.IP(),
		sess.UserAgent(),
		session.WithStatus(session.StatusActive),
		session.WithAudience(sess.Audience()),
		session.WithExpiresAt(time.Now().Add(c.sessionCfg.Duration)),
		session.WithCreatedAt(sess.CreatedAt()),
	)

	if err := c.sessionService.Update(r.Context(), updatedSession); err != nil {
		return nil, serrors.Wrap(op, err)
	}
	cookie, err := c.browserSessions.AddFromRequest(r.Context(), r, updatedSession)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	http.SetCookie(w, cookie)

	return updatedSession, nil
}

// Descriptor returns the controller descriptor.
// Implements the Controller interface.
func (c *TwoFactorSetupController) Descriptor() application.ControllerDescriptor {
	return application.Descriptor("core.twofactor_setup", 0, application.Route("", "/login/2fa/setup"))
}

// Register registers all HTTP routes for 2FA setup flows.
// Applies authentication, localization, transaction, and page context middleware.
// Routes:
//   - GET/POST /login/2fa/setup - Method selection
//   - GET /login/2fa/setup/totp - TOTP QR code display
//   - POST /login/2fa/setup/totp/confirm - TOTP verification
//   - GET /login/2fa/setup/otp - OTP input form
//   - POST /login/2fa/setup/otp/send - Resend OTP
//   - POST /login/2fa/setup/otp/confirm - OTP verification
//
// Implements the Controller interface.
func (c *TwoFactorSetupController) Register(r *mux.Router) {
	setupRouter := r.PathPrefix("/login/2fa/setup").Subrouter()
	setupRouter.Use(
		middleware.AuthorizeAnySession(),
		factorRequests(),
		middleware.ProvideUser(),
		middleware.WithPageContext(),
	)

	// Method choice endpoints
	setupRouter.HandleFunc("", c.GetMethodChoice).Methods(http.MethodGet)
	setupRouter.HandleFunc("", c.PostMethodChoice).Methods(http.MethodPost)

	// TOTP setup endpoints
	setupRouter.HandleFunc("/totp", c.GetTOTPSetup).Methods(http.MethodGet)
	setupRouter.HandleFunc("/totp/confirm", c.PostTOTPConfirm).Methods(http.MethodPost)

	// OTP setup endpoints (SMS/Email)
	setupRouter.HandleFunc("/otp", c.GetOTPSetup).Methods(http.MethodGet)
	setupRouter.HandleFunc("/otp/send", c.PostOTPSend).Methods(http.MethodPost)
	setupRouter.HandleFunc("/otp/confirm", c.PostOTPConfirm).Methods(http.MethodPost)
}

// GetMethodChoice displays the 2FA method selection page.
// Shows available options: TOTP (authenticator app), SMS, or Email.
// GET /login/2fa/setup?next=/redirect/path
func (c *TwoFactorSetupController) GetMethodChoice(w http.ResponseWriter, r *http.Request) {
	logger := composables.UseLogger(r.Context())

	// Validate the redirect URL early to prevent open redirect attacks
	nextURL := security.GetValidatedRedirect(r.URL.Query().Get("next"))

	sess, ok := requireTwoFactorSetupSession(w, logger, r)
	if !ok {
		return
	}

	u, err := c.userService.SessionUser(r.Context())
	if err != nil {
		logger.WithError(err).Error("failed to get user")
		http.Error(w, "user not found", http.StatusNotFound)
		return
	}
	if u.Has2FAEnabled() {
		if sess.Status() == session.StatusPending2FA {
			http.Redirect(w, r, fmt.Sprintf("/login/2fa/verify?next=%s", url.QueryEscape(nextURL)), http.StatusFound)
			return
		}
		msg, _ := composables.UseFlash(w, r, "error")
		if r.URL.Query().Get("restart") == "1" || len(msg) > 0 {
			templ.Handler(twofactorsetup.RestartChange(string(msg), c.twoFactorService.CanChange(u))).ServeHTTP(w, r)
			return
		}
		http.Redirect(w, r, nextURL, http.StatusFound)
		return
	}

	p := methodChoices(c.twoFactorService, u, nextURL, "")
	p.RequirePassword = sess.IsActive()
	msg, _ := composables.UseFlash(w, r, "error")
	p.Error = string(msg)
	if err := twofactorsetup.MethodChoice(p).Render(r.Context(), w); err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
	}
}

// PostMethodChoice handles method selection and initiates the setup flow.
// Validates the selected method, begins setup via TwoFactorService, and redirects to method-specific page.
// POST /login/2fa/setup with Method and NextURL form values.
func (c *TwoFactorSetupController) PostMethodChoice(w http.ResponseWriter, r *http.Request) {
	logger := composables.UseLogger(r.Context())

	dto, err := composables.UseForm(&methodChoiceDTO{}, r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
		return
	}

	method := dto.Method
	// Validate the redirect URL to prevent open redirect attacks
	nextURL := security.GetValidatedRedirect(dto.NextURL)

	// Validate method
	validMethods := []string{string(pkgtwofactor.MethodTOTP), string(pkgtwofactor.MethodSMS), string(pkgtwofactor.MethodEmail)}
	isValid := false
	for _, valid := range validMethods {
		if method == valid {
			isValid = true
			break
		}
	}
	if !isValid {
		http.Error(w, "invalid method", http.StatusBadRequest)
		return
	}

	// Get session
	sess, ok := requireTwoFactorSetupSession(w, logger, r)
	if !ok {
		return
	}

	// Get user
	u, err := c.userService.SessionUser(r.Context())
	if err != nil {
		logger.WithError(err).Error("failed to get user")
		http.Error(w, "user not found", http.StatusNotFound)
		return
	}
	methodType := pkgtwofactor.Method(method)
	var challenge *twofactor.SetupChallenge
	if u.Has2FAEnabled() {
		if !sess.IsActive() || dto.Proof == "" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		challenge, err = c.twoFactorService.BeginChange(r.Context(), u.ID(), dto.Proof, methodType)
	} else {
		if password := r.PostForm.Get("CurrentPassword"); sess.IsActive() && (password == "" || !u.CheckPassword(password)) {
			p := methodChoices(c.twoFactorService, u, nextURL, "")
			p.RequirePassword = true
			p.Error = intl.MustT(r.Context(), "Account.ChangePassword.Errors.CurrentIncorrect")
			templ.Handler(twofactorsetup.MethodChoice(p)).ServeHTTP(w, r)
			return
		}
		challenge, err = c.twoFactorService.BeginSetup(r.Context(), u.ID(), methodType)
	}
	if err != nil {
		logger.WithError(err).WithField("method", method).Error("failed to begin 2FA setup")
		message := intl.MustT(r.Context(), "TwoFactor.Setup.Error")
		if u.Has2FAEnabled() {
			templ.Handler(twofactorsetup.RestartChange(message, c.twoFactorService.CanChange(u))).ServeHTTP(w, r)
			return
		}
		shared.SetFlash(w, "error", []byte(message))
		http.Redirect(w, r, fmt.Sprintf("/login/2fa/setup?next=%s", url.QueryEscape(nextURL)), http.StatusFound)
		return
	}

	// Redirect based on method
	var redirectURL string
	switch methodType {
	case pkgtwofactor.MethodTOTP:
		redirectURL = fmt.Sprintf("/login/2fa/setup/totp?challengeId=%s&next=%s", challenge.ChallengeID, url.QueryEscape(nextURL))
	case pkgtwofactor.MethodSMS, pkgtwofactor.MethodEmail:
		if methodType == pkgtwofactor.MethodSMS {
			shared.SetFlash(w, "success", []byte(intl.MustT(r.Context(), "TwoFactor.Setup.SMSSent")))
		} else {
			shared.SetFlash(w, "success", []byte(intl.MustT(r.Context(), "TwoFactor.Setup.EmailSent")))
		}
		redirectURL = fmt.Sprintf("/login/2fa/setup/otp?method=%s&challengeId=%s&next=%s", method, challenge.ChallengeID, url.QueryEscape(nextURL))
	case pkgtwofactor.MethodBackupCodes:
		// Backup codes are not set up directly, return error
		logger.WithField("method", method).Error("backup codes cannot be set up directly")
		shared.SetFlash(w, "error", []byte(intl.MustT(r.Context(), "TwoFactor.Setup.InvalidMethod")))
		http.Redirect(w, r, fmt.Sprintf("/login/2fa/setup?next=%s", url.QueryEscape(nextURL)), http.StatusFound)
		return
	default:
		logger.WithField("method", method).Error("unknown 2FA method")
		shared.SetFlash(w, "error", []byte(intl.MustT(r.Context(), "TwoFactor.Setup.InvalidMethod")))
		http.Redirect(w, r, fmt.Sprintf("/login/2fa/setup?next=%s", url.QueryEscape(nextURL)), http.StatusFound)
		return
	}

	http.Redirect(w, r, redirectURL, http.StatusFound)
}

// GetTOTPSetup displays the TOTP setup page with QR code.
// Retrieves the setup challenge and renders the QR code for scanning with authenticator apps.
// GET /login/2fa/setup/totp?challengeId=xxx&next=/redirect/path
func (c *TwoFactorSetupController) GetTOTPSetup(w http.ResponseWriter, r *http.Request) {
	logger := composables.UseLogger(r.Context())
	challengeID := r.URL.Query().Get("challengeId")
	// Validate the redirect URL to prevent open redirect attacks
	nextURL := security.GetValidatedRedirect(r.URL.Query().Get("next"))
	if _, ok := requireTwoFactorSetupSession(w, logger, r); !ok {
		return
	}

	if challengeID == "" {
		http.Error(w, "missing challenge ID", http.StatusBadRequest)
		return
	}

	// Retrieve challenge data to get QR code
	challenge, err := c.twoFactorService.ChallengeFor(r.Context(), challengeID, pkgtwofactor.MethodTOTP)
	if err != nil {
		logger.WithError(err).Error("failed to get setup challenge")
		shared.SetFlash(w, "error", []byte(intl.MustT(r.Context(), "TwoFactor.Setup.Error")))
		http.Redirect(w, r, fmt.Sprintf("/login/2fa/setup?next=%s", url.QueryEscape(nextURL)), http.StatusFound)
		return
	}

	// Convert base64 PNG to data URL
	qrImageURL := fmt.Sprintf("data:image/png;base64,%s", challenge.QRCodePNG)
	errorMessage, err := composables.UseFlash(w, r, "error")
	if err != nil {
		logger.WithError(err).Error("failed to read error flash")
	}

	if err := twofactorsetup.TOTPSetup(&twofactorsetup.TOTPSetupProps{
		ChallengeID:  challengeID,
		NextURL:      nextURL,
		QRImageURL:   qrImageURL,
		OTPAuthURL:   challenge.QRCodeURL,
		ErrorMessage: string(errorMessage),
	}).Render(r.Context(), w); err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
	}
}

// GetOTPSetup displays the OTP setup page for SMS/Email verification.
// Shows the destination (masked phone/email) and code input form.
// GET /login/2fa/setup/otp?method=sms&challengeId=xxx&next=/redirect/path
func (c *TwoFactorSetupController) GetOTPSetup(w http.ResponseWriter, r *http.Request) {
	logger := composables.UseLogger(r.Context())
	method := r.URL.Query().Get("method")
	challengeID := r.URL.Query().Get("challengeId")
	// Validate the redirect URL to prevent open redirect attacks
	nextURL := security.GetValidatedRedirect(r.URL.Query().Get("next"))
	if _, ok := requireTwoFactorSetupSession(w, logger, r); !ok {
		return
	}

	if challengeID == "" {
		http.Error(w, "missing challenge ID", http.StatusBadRequest)
		return
	}

	if method == "" {
		http.Error(w, "missing method", http.StatusBadRequest)
		return
	}

	// Validate method
	validMethods := []string{string(pkgtwofactor.MethodSMS), string(pkgtwofactor.MethodEmail)}
	isValid := false
	for _, valid := range validMethods {
		if method == valid {
			isValid = true
			break
		}
	}
	if !isValid {
		http.Error(w, "invalid method", http.StatusBadRequest)
		return
	}

	// Retrieve challenge data to get destination (phone/email)
	challenge, err := c.twoFactorService.ChallengeFor(r.Context(), challengeID, pkgtwofactor.Method(method))
	if err != nil {
		logger.WithError(err).Error("failed to get setup challenge")
		shared.SetFlash(w, "error", []byte(intl.MustT(r.Context(), "TwoFactor.Setup.Error")))
		http.Redirect(w, r, fmt.Sprintf("/login/2fa/setup?next=%s", url.QueryEscape(nextURL)), http.StatusFound)
		return
	}
	errorMessage, err := composables.UseFlash(w, r, "error")
	if err != nil {
		logger.WithError(err).Error("failed to read error flash")
	}
	successMessage, err := composables.UseFlash(w, r, "success")
	if err != nil {
		logger.WithError(err).Error("failed to read success flash")
	}

	u, err := c.userService.SessionUser(r.Context())
	if err != nil {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if err := twofactorsetup.OTPSetup(&twofactorsetup.OTPSetupProps{
		Method:         method,
		Digits:         c.twoFactorService.CodeLength(challenge.Method),
		ChallengeID:    challengeID,
		NextURL:        nextURL,
		Destination:    maskedContact(u, challenge.Method),
		ErrorMessage:   string(errorMessage),
		SuccessMessage: string(successMessage),
	}).Render(r.Context(), w); err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
	}
}

// PostTOTPConfirm validates the TOTP code and completes setup.
// Confirms the setup, enables 2FA, updates session to active status, and displays recovery codes.
// POST /login/2fa/setup/totp/confirm with ChallengeID, Code, and NextURL form values.
func (c *TwoFactorSetupController) PostTOTPConfirm(w http.ResponseWriter, r *http.Request) {
	logger := composables.UseLogger(r.Context())

	dto, err := composables.UseForm(&totpConfirmDTO{}, r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
		return
	}

	challengeID := dto.ChallengeID
	code := dto.Code
	// Validate the redirect URL to prevent open redirect attacks
	nextURL := security.GetValidatedRedirect(dto.NextURL)

	if challengeID == "" {
		http.Error(w, "missing challenge ID", http.StatusBadRequest)
		return
	}

	// Get session
	sess, ok := requireTwoFactorSetupSession(w, logger, r)
	if !ok {
		return
	}

	// Confirm setup
	result, err := c.twoFactorService.ConfirmSetup(r.Context(), sess.UserID(), challengeID, code)
	if err != nil {
		logger.WithError(err).Error("failed to confirm 2FA setup")
		var errorMsg string
		if errors.Is(err, pkgtwofactor.ErrInvalidCode) {
			errorMsg = "TwoFactor.Setup.InvalidCode"
		} else {
			errorMsg = "TwoFactor.Setup.Error"
		}
		shared.SetFlash(w, "error", []byte(intl.MustT(r.Context(), errorMsg)))
		http.Redirect(w, r, fmt.Sprintf("/login/2fa/setup/totp?challengeId=%s&next=%s", url.QueryEscape(challengeID), url.QueryEscape(nextURL)), http.StatusFound)
		return
	}

	if _, err := c.activateSession(w, r, sess); err != nil {
		logger.WithError(err).Error("failed to update session to active")
		http.Error(w, "failed to activate session", http.StatusInternalServerError)
		return
	}

	// Show recovery codes
	if err := twofactorsetup.SetupComplete(&twofactorsetup.SetupCompleteProps{
		Method:        result.Method,
		RecoveryCodes: result.RecoveryCodes,
		NextURL:       nextURL,
	}).Render(r.Context(), w); err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
	}
}

// PostOTPSend resends the OTP code via SMS or Email.
// Generates and sends a new code to the same destination.
// POST /login/2fa/setup/otp/send with Method, ChallengeID, and NextURL form values.
func (c *TwoFactorSetupController) PostOTPSend(w http.ResponseWriter, r *http.Request) {
	logger := composables.UseLogger(r.Context())

	dto, err := composables.UseForm(&otpSendDTO{}, r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
		return
	}

	method := dto.Method
	challengeID := dto.ChallengeID
	// Validate the redirect URL to prevent open redirect attacks
	nextURL := security.GetValidatedRedirect(dto.NextURL)

	if challengeID == "" {
		http.Error(w, "missing challenge ID", http.StatusBadRequest)
		return
	}
	if _, ok := requireTwoFactorSetupSession(w, logger, r); !ok {
		return
	}

	// Resend OTP for SMS/Email methods
	methodType := pkgtwofactor.Method(method)
	var successMsg string

	switch methodType {
	case pkgtwofactor.MethodSMS, pkgtwofactor.MethodEmail:
		if _, err := c.twoFactorService.ChallengeFor(r.Context(), challengeID, methodType); err != nil {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		// Call the resend service
		_, err := c.twoFactorService.ResendSetupOTP(r.Context(), challengeID)
		if err != nil {
			logger.WithError(err).WithField("method", method).WithField("challengeID", challengeID).Error("failed to resend OTP")
			shared.SetFlash(w, "error", []byte(intl.MustT(r.Context(), "TwoFactor.Setup.ResendFailed")))
			http.Redirect(w, r, fmt.Sprintf("/login/2fa/setup/otp?method=%s&challengeId=%s&next=%s", method, url.QueryEscape(challengeID), url.QueryEscape(nextURL)), http.StatusFound)
			return
		}

		// Set success message based on method
		if methodType == pkgtwofactor.MethodSMS {
			successMsg = "TwoFactor.Setup.SMSSent"
		} else {
			successMsg = "TwoFactor.Setup.EmailSent"
		}

	case pkgtwofactor.MethodTOTP, pkgtwofactor.MethodBackupCodes:
		// TOTP and backup codes don't use OTP send
		logger.WithField("method", method).Warn("invalid method for OTP send")
		shared.SetFlash(w, "error", []byte(intl.MustT(r.Context(), "TwoFactor.Setup.InvalidMethod")))
		http.Redirect(w, r, fmt.Sprintf("/login/2fa/setup/otp?method=%s&challengeId=%s&next=%s", method, url.QueryEscape(challengeID), url.QueryEscape(nextURL)), http.StatusFound)
		return

	default:
		// Unknown method
		logger.WithField("method", method).Warn("unknown method for OTP send")
		shared.SetFlash(w, "error", []byte(intl.MustT(r.Context(), "TwoFactor.Setup.InvalidMethod")))
		http.Redirect(w, r, fmt.Sprintf("/login/2fa/setup/otp?method=%s&challengeId=%s&next=%s", method, url.QueryEscape(challengeID), url.QueryEscape(nextURL)), http.StatusFound)
		return
	}

	shared.SetFlash(w, "success", []byte(intl.MustT(r.Context(), successMsg)))
	http.Redirect(w, r, fmt.Sprintf("/login/2fa/setup/otp?method=%s&challengeId=%s&next=%s", method, url.QueryEscape(challengeID), url.QueryEscape(nextURL)), http.StatusFound)
}

// PostOTPConfirm validates the OTP code and completes setup.
// Confirms the setup, enables 2FA, updates session to active status, and shows the recovery codes.
// POST /login/2fa/setup/otp/confirm with ChallengeID, Code, Method, and NextURL form values.
func (c *TwoFactorSetupController) PostOTPConfirm(w http.ResponseWriter, r *http.Request) {
	logger := composables.UseLogger(r.Context())

	dto, err := composables.UseForm(&otpConfirmDTO{}, r)
	if err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusBadRequest, nil)
		return
	}

	challengeID := dto.ChallengeID
	code := dto.Code
	method := dto.Method
	// Validate the redirect URL to prevent open redirect attacks
	nextURL := security.GetValidatedRedirect(dto.NextURL)

	if challengeID == "" {
		http.Error(w, "missing challenge ID", http.StatusBadRequest)
		return
	}

	// Get session
	sess, ok := requireTwoFactorSetupSession(w, logger, r)
	if !ok {
		return
	}

	// Confirm setup
	result, err := c.twoFactorService.ConfirmSetup(r.Context(), sess.UserID(), challengeID, code)
	if err != nil {
		logger.WithError(err).Error("failed to confirm 2FA setup")
		var errorMsg string
		if errors.Is(err, pkgtwofactor.ErrInvalidCode) {
			errorMsg = "TwoFactor.Setup.InvalidCode"
		} else {
			errorMsg = "TwoFactor.Setup.Error"
		}
		shared.SetFlash(w, "error", []byte(intl.MustT(r.Context(), errorMsg)))
		http.Redirect(w, r, fmt.Sprintf("/login/2fa/setup/otp?method=%s&challengeId=%s&next=%s", method, url.QueryEscape(challengeID), url.QueryEscape(nextURL)), http.StatusFound)
		return
	}

	if _, err := c.activateSession(w, r, sess); err != nil {
		logger.WithError(err).Error("failed to update session to active")
		http.Error(w, "failed to activate session", http.StatusInternalServerError)
		return
	}

	// Show recovery codes
	if err := twofactorsetup.SetupComplete(&twofactorsetup.SetupCompleteProps{
		Method:        result.Method,
		RecoveryCodes: result.RecoveryCodes,
		NextURL:       nextURL,
	}).Render(r.Context(), w); err != nil {
		serrorhttp.WriteTextContext(r.Context(), w, err, http.StatusInternalServerError, nil)
	}
}
