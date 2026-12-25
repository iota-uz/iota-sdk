// Package twofactor provides this package.
package twofactor

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/twofactor"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	pkgtf "github.com/iota-uz/iota-sdk/pkg/twofactor"
)

// TwoFactorService orchestrates two-factor authentication operations
// It acts as a facade over TOTP, OTP, and Recovery code services
type TwoFactorService struct {
	management Management
	methods    map[pkgtf.Method]bool
	// Repositories
	otpRepo          twofactor.OTPRepository
	recoveryCodeRepo twofactor.RecoveryCodeRepository
	userRepo         user.Repository

	// Helper services
	totpService         *TOTPService
	otpService          *OTPService
	recoveryCodeService *RecoveryCodeService

	// Configuration
	issuer            string
	otpLength         int
	otpExpiry         time.Duration
	otpMaxAttempts    int
	totpSkew          uint
	recoveryCodeCount int
	setupExpiry       time.Duration
	qrCodeSize        int
	otpSender         pkgtf.OTPSender
	encryptor         pkgtf.SecretEncryptor

	// Setup challenges (in-memory cache, should be replaced with Redis in production)
	setupChallenges map[string]*setupChallengeData
	challengesMu    sync.RWMutex
}

// setupChallengeData holds temporary data for a setup challenge
type setupChallengeData struct {
	RecoveryID  uint
	Owner       enrollment
	Method      pkgtf.Method
	Secret      string // For TOTP
	ExpiresAt   time.Time
	Destination string // For OTP
	AccountName string // For TOTP (user's email or identifier)
}

// NewTwoFactorService creates a new TwoFactorService with all dependencies
func NewTwoFactorService(
	otpRepo twofactor.OTPRepository,
	recoveryCodeRepo twofactor.RecoveryCodeRepository,
	userRepo user.Repository,
	opts ...ServiceOption,
) (*TwoFactorService, error) {
	// Default configuration
	svc := &TwoFactorService{
		otpRepo:           otpRepo,
		recoveryCodeRepo:  recoveryCodeRepo,
		userRepo:          userRepo,
		issuer:            "IOTA",
		otpLength:         defaultOTPLength,
		otpExpiry:         defaultOTPExpiry,
		otpMaxAttempts:    defaultOTPMaxAttempts,
		totpSkew:          defaultTOTPSkew,
		recoveryCodeCount: 8,
		setupExpiry:       15 * time.Minute,
		qrCodeSize:        defaultQRCodeSize,
		setupChallenges:   make(map[string]*setupChallengeData),
	}

	// Apply options
	for _, opt := range opts {
		opt(svc)
	}

	// Validate required dependencies BEFORE creating helper services
	if svc.encryptor == nil {
		return nil, serrors.New(serrors.Invalid, "").WithOp(serrors.Op("NewTwoFactorService")).WithCause(errors.New("encryptor is required (use WithSecretEncryptor option)"))
	}
	if svc.otpSender == nil {
		return nil, serrors.New(serrors.Invalid, "").WithOp(serrors.Op("NewTwoFactorService")).WithCause(errors.New("otpSender is required (use WithOTPSender option)"))
	}

	// Initialize helper services (only after validation passes)
	totpService, err := NewTOTPService(
		svc.encryptor,
		svc.issuer,
		svc.totpSkew,
		svc.qrCodeSize,
	)
	if err != nil {
		return nil, serrors.Wrap(serrors.Op("NewTwoFactorService"), fmt.Errorf("failed to create TOTP service: %w", err))
	}
	svc.totpService = totpService

	svc.otpService = NewOTPService(
		svc.otpRepo,
		svc.otpSender,
		svc.otpLength,
		svc.otpExpiry,
		svc.otpMaxAttempts,
	)

	svc.recoveryCodeService = NewRecoveryCodeService(
		svc.recoveryCodeRepo,
	)

	return svc, nil
}

// BeginSetup starts a 2FA setup flow for a user.
// Generates method-specific setup data: QR code for TOTP, sends OTP for SMS/Email.
// The challenge must be confirmed with ConfirmSetup() within the expiry window.
// Parameters:
//   - ctx: Request context
//   - userID: The user ID setting up 2FA
//   - method: The 2FA method to set up (TOTP, SMS, or Email)
//
// Returns a SetupChallenge containing method-specific data (QR code for TOTP, expiry for OTP) and an error if setup fails.
func (s *TwoFactorService) BeginSetup(ctx context.Context, userID uint, method pkgtf.Method) (*SetupChallenge, error) {
	return s.beginSetup(ctx, userID, method, nil)
}

func (s *TwoFactorService) beginSetup(ctx context.Context, userID uint, method pkgtf.Method, previous *setupChallengeData) (*SetupChallenge, error) {
	const op serrors.Op = "TwoFactorService.BeginSetup"

	// Get user
	u, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, serrors.New(serrors.NotFound, "").WithOp(op).WithCause(fmt.Errorf("failed to get user: %w", err))
	}

	owner := binding(ctx, u)
	if !s.Available(u, method) || u.Has2FAEnabled() != (previous != nil) {
		return nil, serrors.Wrap(op, pkgtf.ErrMethodNotSupported)
	}
	if previous != nil && (previous.Owner != owner || method == owner.Method) {
		return nil, serrors.Wrap(op, pkgtf.ErrMethodNotSupported)
	}
	var recoveryID uint
	if previous != nil {
		recoveryID = previous.RecoveryID
	}
	expiresAt := time.Now().Add(s.setupExpiry)

	var challenge *SetupChallenge

	switch method {
	case pkgtf.MethodTOTP:
		// Generate TOTP secret
		secret, err := s.totpService.GenerateSecret()
		if err != nil {
			return nil, serrors.Wrap(op, fmt.Errorf("failed to generate TOTP secret: %w", err))
		}

		// Generate QR code URL
		accountName := contact(u, pkgtf.MethodEmail)
		if accountName == "" {
			accountName = fmt.Sprintf("user-%d", userID)
		}
		qrURL, err := s.totpService.GenerateQRCodeURL(accountName, secret)
		if err != nil {
			return nil, serrors.Wrap(op, fmt.Errorf("failed to generate QR URL: %w", err))
		}

		// Generate QR code PNG
		qrPNG, err := s.totpService.GenerateQRCodePNG(accountName, secret, s.qrCodeSize)
		if err != nil {
			return nil, serrors.Wrap(op, fmt.Errorf("failed to generate QR code: %w", err))
		}

		// Store challenge data
		challengeID := s.remember(&setupChallengeData{
			Owner:       owner,
			RecoveryID:  recoveryID,
			Method:      method,
			Secret:      secret,
			ExpiresAt:   expiresAt,
			AccountName: accountName,
		})

		challenge = &SetupChallenge{
			ChallengeID: challengeID,
			Method:      method,
			QRCodeURL:   qrURL,
			QRCodePNG:   qrPNG,
			ExpiresAt:   expiresAt,
		}

	case pkgtf.MethodSMS:
		// Get user's phone number
		phone := u.Phone()
		if phone == nil || phone.Value() == "" {
			return nil, serrors.New(serrors.Invalid, "").WithOp(op).WithCause(errors.New("user has no phone number configured"))
		}

		// Generate and send OTP
		_, otpExpiresAt, err := s.otpService.generate(ctx, userID, pkgtf.ChannelSMS, phone.Value(), otpKey(ctx, userID, "setup", phone.Value()))
		if err != nil {
			return nil, serrors.Wrap(op, fmt.Errorf("failed to generate SMS OTP: %w", err))
		}

		// Store challenge data
		challengeID := s.remember(&setupChallengeData{
			Owner:       owner,
			RecoveryID:  recoveryID,
			Method:      method,
			ExpiresAt:   expiresAt,
			Destination: phone.Value(),
		})

		challenge = &SetupChallenge{
			ChallengeID: challengeID,
			Method:      method,
			ExpiresAt:   otpExpiresAt,
			Destination: phone.Value(),
		}

	case pkgtf.MethodEmail:
		// Get user's email
		email := contact(u, pkgtf.MethodEmail)
		if email == "" {
			return nil, serrors.New(serrors.Invalid, "").WithOp(op).WithCause(errors.New("user has no email configured"))
		}

		// Generate and send OTP
		_, otpExpiresAt, err := s.otpService.generate(ctx, userID, pkgtf.ChannelEmail, email, otpKey(ctx, userID, "setup", email))
		if err != nil {
			return nil, serrors.Wrap(op, fmt.Errorf("failed to generate email OTP: %w", err))
		}

		// Store challenge data
		challengeID := s.remember(&setupChallengeData{
			Owner:       owner,
			RecoveryID:  recoveryID,
			Method:      method,
			ExpiresAt:   expiresAt,
			Destination: email,
		})

		challenge = &SetupChallenge{
			ChallengeID: challengeID,
			Method:      method,
			ExpiresAt:   otpExpiresAt,
			Destination: email,
		}

	case pkgtf.MethodBackupCodes:
		return nil, serrors.Wrap(op, serrors.Multi(pkgtf.ErrMethodNotSupported, errors.New("backup codes cannot be used for initial setup")))

	default:
		return nil, serrors.Wrap(op, serrors.Multi(pkgtf.ErrMethodNotSupported, fmt.Errorf("unsupported method: %s", method)))
	}

	return challenge, nil
}

// ConfirmSetup completes the 2FA setup by verifying the code.
// Validates the verification code, encrypts the TOTP secret (if applicable), enables 2FA for the user,
// and generates recovery codes. This operation is atomic - all changes happen in a transaction.
// Parameters:
//   - ctx: Request context
//   - userID: The user ID completing setup
//   - challengeID: The challenge ID from BeginSetup()
//   - code: The verification code (6-digit TOTP or OTP code)
//
// Returns a SetupResult with recovery codes (display once to user) and an error if confirmation fails.
func (s *TwoFactorService) ConfirmSetup(ctx context.Context, userID uint, challengeID, code string) (*SetupResult, error) {
	return s.ConfirmSetupAndActivate(ctx, userID, challengeID, code, nil)
}

// ConfirmSetupAndActivate commits enrollment and pending-session activation together.
// The callback runs under the user lock before the transaction commits.
func (s *TwoFactorService) ConfirmSetupAndActivate(ctx context.Context, userID uint, challengeID, code string, activate func(context.Context) error) (*SetupResult, error) {
	const op serrors.Op = "TwoFactorService.ConfirmSetup"

	// Get challenge data
	s.challengesMu.RLock()
	challengeData, exists := s.setupChallenges[challengeID]
	s.challengesMu.RUnlock()

	if !exists {
		return nil, serrors.New(serrors.NotFound, "").WithOp(op).WithCause(errors.New("invalid or expired challenge"))
	}

	// Verify user ID matches
	if challengeData.Owner.ID != userID || challengeData.Owner.Session != sessionDigest(ctx) || challengeData.Method == "" {
		return nil, serrors.New(serrors.Invalid, "").WithOp(op).WithCause(errors.New("challenge does not belong to this user"))
	}

	// Check expiration
	if time.Now().After(challengeData.ExpiresAt) {
		s.challengesMu.Lock()
		delete(s.setupChallenges, challengeID)
		s.challengesMu.Unlock()
		return nil, serrors.New(serrors.Invalid, "").WithOp(op).WithCause(errors.New("challenge has expired"))
	}

	// Verify code based on method
	var encryptedSecret string
	var otpID uint
	switch challengeData.Method {
	case pkgtf.MethodTOTP:
		// Validate TOTP code
		valid, err := s.totpService.ValidateWithSkew(challengeData.Secret, code, s.totpSkew)
		if err != nil {
			return nil, serrors.Wrap(op, fmt.Errorf("failed to validate TOTP: %w", err))
		}
		if !valid {
			return nil, serrors.Wrap(op, pkgtf.ErrInvalidCode)
		}

		// Encrypt secret for storage
		encrypted, err := s.totpService.EncryptSecret(ctx, challengeData.Secret)
		if err != nil {
			return nil, serrors.Wrap(op, fmt.Errorf("failed to encrypt secret: %w", err))
		}
		encryptedSecret = encrypted

	case pkgtf.MethodSMS, pkgtf.MethodEmail:
		// Validate OTP code
		var err error
		otpID, err = s.otpService.match(ctx, userID, otpKey(ctx, userID, "setup", challengeData.Destination), code)
		if err != nil {
			return nil, serrors.Wrap(op, fmt.Errorf("failed to validate OTP: %w", err))
		}

	case pkgtf.MethodBackupCodes:
		return nil, serrors.Wrap(op, serrors.Multi(pkgtf.ErrMethodNotSupported, errors.New("backup codes cannot be confirmed via this endpoint")))

	default:
		return nil, serrors.Wrap(op, serrors.Multi(pkgtf.ErrMethodNotSupported, fmt.Errorf("unsupported method: %s", challengeData.Method)))
	}

	// Generate recovery codes
	recoveryCodes, err := s.recoveryCodeService.Generate(s.recoveryCodeCount)
	if err != nil {
		return nil, serrors.Wrap(op, fmt.Errorf("failed to generate recovery codes: %w", err))
	}

	// Start transaction to update user and store recovery codes
	var result *SetupResult
	if err := composables.InTx(ctx, func(txCtx context.Context) error {
		// Get user
		u, err := s.lockedUser(txCtx, userID)
		if err != nil {
			return serrors.New(serrors.NotFound, "").WithOp(op).WithCause(fmt.Errorf("failed to get user: %w", err))
		}

		if binding(txCtx, u) != challengeData.Owner || !s.Available(u, challengeData.Method) || contact(u, challengeData.Method) != challengeData.Destination {
			return composables.ErrForbidden
		}
		if otpID != 0 {
			if err := s.otpRepo.MarkUsed(txCtx, otpID); err != nil {
				return serrors.Wrap(op, err)
			}
		}
		// A lost or expired setup challenge must leave the recovery credential usable.
		if challengeData.RecoveryID != 0 {
			if err := s.recoveryCodeRepo.MarkUsed(txCtx, challengeData.RecoveryID); err != nil {
				return serrors.Wrap(op, err)
			}
		}
		enabledAt := time.Now()
		if err := s.userRepo.Update2FASettings(txCtx, userID, user.Update2FADTO{
			Method:              challengeData.Method,
			TOTPSecretEncrypted: encryptedSecret,
			EnabledAt:           sql.NullTime{Time: enabledAt, Valid: true},
		}); err != nil {
			return serrors.Wrap(op, err)
		}
		event := Enabled
		if u.Has2FAEnabled() {
			event = Changed
			if err := s.recoveryCodeService.DeleteAll(txCtx, userID); err != nil {
				return serrors.Wrap(op, err)
			}
		}
		if err := s.record(composables.WithUser(txCtx, u), userID, event); err != nil {
			return serrors.Wrap(op, err)
		}
		// Store recovery codes
		if err := s.recoveryCodeService.Store(txCtx, userID, recoveryCodes); err != nil {
			return serrors.Wrap(op, fmt.Errorf("failed to store recovery codes: %w", err))
		}

		if activate != nil {
			if err := activate(txCtx); err != nil {
				return serrors.Wrap(op, err)
			}
		}
		result = &SetupResult{
			Method:        challengeData.Method,
			EnabledAt:     enabledAt,
			RecoveryCodes: recoveryCodes,
		}

		return nil
	}); err != nil {
		return nil, err
	}

	// Clean up challenge
	s.challengesMu.Lock()
	delete(s.setupChallenges, challengeID)
	s.challengesMu.Unlock()

	return result, nil
}

// BeginVerification starts a 2FA verification flow.
// For TOTP, returns a challenge immediately (no server-side action needed).
// For SMS/Email, generates and sends an OTP to the user's registered contact.
// Parameters:
//   - ctx: Request context
//   - userID: The user ID attempting verification
//
// Returns a VerifyChallenge with method-specific data and an error if verification cannot be started.
func (s *TwoFactorService) BeginVerification(ctx context.Context, userID uint) (*VerifyChallenge, error) {
	const op serrors.Op = "TwoFactorService.BeginVerification"

	// Get user
	u, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, serrors.New(serrors.NotFound, "").WithOp(op).WithCause(fmt.Errorf("failed to get user: %w", err))
	}

	// Check if 2FA is enabled
	if !u.Has2FAEnabled() {
		return nil, serrors.New(serrors.Invalid, "").WithOp(op).WithCause(errors.New("2FA is not enabled for this user"))
	}

	method := u.TwoFactorMethod()

	var challenge *VerifyChallenge

	switch method {
	case pkgtf.MethodTOTP:
		// TOTP doesn't require server-side challenge
		challenge = &VerifyChallenge{
			ChallengeID: uuid.New().String(),
			Method:      method,
		}

	case pkgtf.MethodSMS:
		// Get user's phone number
		phoneVO := u.Phone()
		if phoneVO == nil {
			return nil, serrors.New(serrors.Invalid, "").WithOp(op).WithCause(errors.New("user has no phone number configured"))
		}
		phone := phoneVO.Value()
		if phone == "" {
			return nil, serrors.New(serrors.Invalid, "").WithOp(op).WithCause(errors.New("user has no phone number configured"))
		}

		// Generate and send OTP
		_, expiresAt, err := s.otpService.generate(ctx, userID, pkgtf.ChannelSMS, phone, otpKey(ctx, userID, "verify", phone))
		if err != nil {
			return nil, serrors.Wrap(op, fmt.Errorf("failed to generate SMS OTP: %w", err))
		}

		challenge = &VerifyChallenge{
			ChallengeID: uuid.New().String(),
			Method:      method,
			ExpiresAt:   &expiresAt,
			Destination: phone,
		}

	case pkgtf.MethodEmail:
		// Get user's email
		email := contact(u, pkgtf.MethodEmail)
		if email == "" {
			return nil, serrors.New(serrors.Invalid, "").WithOp(op).WithCause(errors.New("user has no email configured"))
		}

		// Generate and send OTP
		_, expiresAt, err := s.otpService.generate(ctx, userID, pkgtf.ChannelEmail, email, otpKey(ctx, userID, "verify", email))
		if err != nil {
			return nil, serrors.Wrap(op, fmt.Errorf("failed to generate email OTP: %w", err))
		}

		challenge = &VerifyChallenge{
			ChallengeID: uuid.New().String(),
			Method:      method,
			ExpiresAt:   &expiresAt,
			Destination: email,
		}

	case pkgtf.MethodBackupCodes:
		return nil, serrors.Wrap(op, serrors.Multi(pkgtf.ErrMethodNotSupported, errors.New("backup codes use different verification flow")))

	default:
		return nil, serrors.Wrap(op, serrors.Multi(pkgtf.ErrMethodNotSupported, fmt.Errorf("unsupported method: %s", method)))
	}

	return challenge, nil
}

// Verify verifies a 2FA code (TOTP or OTP).
// Validates the code based on the user's configured 2FA method.
// For TOTP: validates against encrypted secret with time skew tolerance.
// For SMS/Email: validates against hashed OTP in database.
// Parameters:
//   - ctx: Request context
//   - userID: The user ID attempting verification
//   - code: The verification code entered by the user
//
// Returns an error if verification fails (invalid code, expired, etc.).
func (s *TwoFactorService) Verify(ctx context.Context, userID uint, code string) error {
	const op serrors.Op = "TwoFactorService.Verify"

	// Get user
	u, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return serrors.New(serrors.NotFound, "").WithOp(op).WithCause(fmt.Errorf("failed to get user: %w", err))
	}

	// Check if 2FA is enabled
	if !u.Has2FAEnabled() {
		return serrors.New(serrors.Invalid, "").WithOp(op).WithCause(errors.New("2FA is not enabled for this user"))
	}

	method := u.TwoFactorMethod()

	switch method {
	case pkgtf.MethodTOTP:
		// Decrypt secret
		secret, err := s.totpService.DecryptSecret(ctx, u.TOTPSecretEncrypted())
		if err != nil {
			return serrors.Wrap(op, fmt.Errorf("failed to decrypt TOTP secret: %w", err))
		}

		// Validate TOTP code
		valid, err := s.totpService.ValidateWithSkew(secret, code, s.totpSkew)
		if err != nil {
			return serrors.Wrap(op, fmt.Errorf("failed to validate TOTP: %w", err))
		}
		if !valid {
			return serrors.Wrap(op, pkgtf.ErrInvalidCode)
		}

	case pkgtf.MethodSMS:
		// Validate SMS OTP
		phoneVO := u.Phone()
		if phoneVO == nil {
			return serrors.New(serrors.Invalid, "").WithOp(op).WithCause(errors.New("user has no phone number configured"))
		}
		phone := phoneVO.Value()
		if phone == "" {
			return serrors.New(serrors.Invalid, "").WithOp(op).WithCause(errors.New("user has no phone number configured"))
		}
		if err := s.otpService.validate(ctx, userID, otpKey(ctx, userID, "verify", phone), code); err != nil {
			return serrors.Wrap(op, err)
		}

	case pkgtf.MethodEmail:
		// Validate email OTP
		email := contact(u, pkgtf.MethodEmail)
		if err := s.otpService.validate(ctx, userID, otpKey(ctx, userID, "verify", email), code); err != nil {
			return serrors.Wrap(op, err)
		}

	case pkgtf.MethodBackupCodes:
		return serrors.Wrap(op, serrors.Multi(pkgtf.ErrMethodNotSupported, errors.New("backup codes use VerifyRecovery method")))

	default:
		return serrors.Wrap(op, serrors.Multi(pkgtf.ErrMethodNotSupported, fmt.Errorf("unsupported method: %s", method)))
	}

	return nil
}

// VerifyRecovery verifies a recovery code.
// Used as a fallback when the user cannot access their primary 2FA method.
// The code is normalized (dashes removed) and marked as used if valid.
// Parameters:
//   - ctx: Request context
//   - userID: The user ID attempting recovery
//   - code: The recovery code entered by the user (with or without dashes)
//
// Returns an error if the code is invalid or has already been used.
func (s *TwoFactorService) VerifyRecovery(ctx context.Context, userID uint, code string) error {
	const op serrors.Op = "TwoFactorService.VerifyRecovery"

	// Get user
	u, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return serrors.New(serrors.NotFound, "").WithOp(op).WithCause(fmt.Errorf("failed to get user: %w", err))
	}

	// Check if 2FA is enabled
	if !u.Has2FAEnabled() {
		return serrors.New(serrors.Invalid, "").WithOp(op).WithCause(errors.New("2FA is not enabled for this user"))
	}

	// Validate recovery code
	if err := s.recoveryCodeService.Validate(ctx, userID, code); err != nil {
		return serrors.Wrap(op, err)
	}

	return nil
}

// GetStatus returns the current 2FA status for a user.
// Provides information about whether 2FA is enabled, which method is configured,
// when it was enabled, and how many recovery codes remain.
// Parameters:
//   - ctx: Request context
//   - userID: The user ID to check
//
// Returns a Status struct with 2FA information and an error if the query fails.
func (s *TwoFactorService) GetStatus(ctx context.Context, userID uint) (*Status, error) {
	const op serrors.Op = "TwoFactorService.GetStatus"

	// Get user
	u, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, serrors.New(serrors.NotFound, "").WithOp(op).WithCause(fmt.Errorf("failed to get user: %w", err))
	}

	status := &Status{
		Enabled:   u.Has2FAEnabled(),
		Method:    u.TwoFactorMethod(),
		EnabledAt: u.TwoFactorEnabledAt(),
	}

	// Get remaining recovery codes if 2FA is enabled
	if status.Enabled {
		remaining, err := s.recoveryCodeService.Remaining(ctx, userID)
		if err != nil {
			return nil, serrors.Wrap(op, fmt.Errorf("failed to count recovery codes: %w", err))
		}
		status.RemainingRecoveryCodes = remaining
	}

	return status, nil
}

// Disable disables 2FA for a user.
// Removes all 2FA settings from the user account and deletes all recovery codes.
// This operation is atomic - all changes happen in a transaction.
// Parameters:
//   - ctx: Request context
//   - userID: The user ID to disable 2FA for
//
// Returns an error if disabling fails or if 2FA is not currently enabled.
func (s *TwoFactorService) Disable(ctx context.Context, userID uint) error {
	const op serrors.Op = "TwoFactorService.Disable"

	return composables.InTx(ctx, func(txCtx context.Context) error {
		// Get user
		u, err := s.lockedUser(txCtx, userID)
		if err != nil {
			return serrors.New(serrors.NotFound, "").WithOp(op).WithCause(fmt.Errorf("failed to get user: %w", err))
		}

		return s.disable(txCtx, u)
	})
}

func (s *TwoFactorService) disable(ctx context.Context, u user.User) error {
	required, err := s.Required(ctx, u)
	if err != nil {
		return err
	}
	if required || !u.Has2FAEnabled() {
		return composables.ErrForbidden
	}
	if err := s.userRepo.Update2FASettings(ctx, u.ID(), user.Update2FADTO{}); err != nil {
		return err
	}
	if err := s.recoveryCodeService.DeleteAll(ctx, u.ID()); err != nil {
		return err
	}
	return s.record(ctx, u.ID(), Disabled)
}

// RegenerateRecoveryCodes generates new recovery codes and replaces existing ones.
// Deletes all existing recovery codes and generates a fresh set.
// Used when users run out of codes or want to refresh them for security.
// Parameters:
//   - ctx: Request context
//   - userID: The user ID to regenerate codes for
//
// Returns the new plaintext recovery codes (display once to user) and an error if regeneration fails.
func (s *TwoFactorService) RegenerateRecoveryCodes(ctx context.Context, userID uint) ([]string, error) {
	var codes []string
	err := composables.InTx(ctx, func(tx context.Context) error {
		u, err := s.lockedUser(tx, userID)
		if err != nil {
			return err
		}
		if !u.Has2FAEnabled() {
			return composables.ErrForbidden
		}
		codes, err = s.regenerate(tx, userID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return codes, nil
}

func (s *TwoFactorService) regenerate(ctx context.Context, id uint) ([]string, error) {
	codes, err := s.recoveryCodeService.Regenerate(ctx, id, s.recoveryCodeCount)
	if err != nil {
		return nil, err
	}
	return codes, s.record(ctx, id, CodesReissued)
}

// ResendSetupOTP resends an OTP for a setup challenge.
// Generates and sends a new OTP code for SMS/Email setup methods.
// TOTP and backup codes do not support resend (returns error).
// Parameters:
//   - ctx: Request context
//   - challengeID: The challenge ID from BeginSetup()
//
// Returns the new expiration time and an error if resend fails or method doesn't support resend.
func (s *TwoFactorService) ResendSetupOTP(ctx context.Context, challengeID string) (time.Time, error) {
	const op serrors.Op = "TwoFactorService.ResendSetupOTP"

	// Validate input
	if challengeID == "" {
		return time.Time{}, serrors.New(serrors.Invalid, "").WithOp(op).WithCause(errors.New("challenge ID cannot be empty"))
	}

	// Get challenge data
	s.challengesMu.RLock()
	challengeData, exists := s.setupChallenges[challengeID]
	s.challengesMu.RUnlock()

	if !exists {
		return time.Time{}, serrors.New(serrors.NotFound, "").WithOp(op).WithCause(errors.New("invalid or expired challenge"))
	}

	// Check expiration
	if time.Now().After(challengeData.ExpiresAt) {
		s.challengesMu.Lock()
		delete(s.setupChallenges, challengeID)
		s.challengesMu.Unlock()
		return time.Time{}, serrors.New(serrors.Invalid, "").WithOp(op).WithCause(errors.New("challenge has expired"))
	}

	// Only OTP methods support resend
	var channel pkgtf.OTPChannel
	switch challengeData.Method {
	case pkgtf.MethodSMS:
		channel = pkgtf.ChannelSMS
	case pkgtf.MethodEmail:
		channel = pkgtf.ChannelEmail
	case pkgtf.MethodTOTP, pkgtf.MethodBackupCodes:
		// TOTP and backup codes don't support resend (they don't expire during setup)
		return time.Time{}, serrors.New(serrors.Invalid, "").WithOp(op).WithCause(fmt.Errorf("resend not supported for method: %s", challengeData.Method))
	default:
		return time.Time{}, serrors.New(serrors.Invalid, "").WithOp(op).WithCause(fmt.Errorf("unknown method: %s", challengeData.Method))
	}

	// Resend OTP
	_, expiresAt, err := s.otpService.generate(ctx, challengeData.Owner.ID, channel, challengeData.Destination, otpKey(ctx, challengeData.Owner.ID, "setup", challengeData.Destination))
	if err != nil {
		return time.Time{}, serrors.Wrap(op, fmt.Errorf("failed to resend OTP: %w", err))
	}

	return expiresAt, nil
}

// GetSetupChallenge retrieves the challenge data for a setup flow.
// Used by the presentation layer to display method-specific data after navigation or page refresh.
// For TOTP: regenerates QR code from stored secret.
// For SMS/Email: returns destination and expiry information.
// Parameters:
//   - challengeID: The challenge ID from BeginSetup()
//
// Returns a SetupChallenge with method-specific data (QR code for TOTP, destination for OTP) and an error if the challenge is invalid or expired.
func (s *TwoFactorService) GetSetupChallenge(challengeID string) (*SetupChallenge, error) {
	const op serrors.Op = "TwoFactorService.GetSetupChallenge"

	// Validate input
	if challengeID == "" {
		return nil, serrors.New(serrors.Invalid, "").WithOp(op).WithCause(errors.New("challenge ID cannot be empty"))
	}

	// Get challenge data
	s.challengesMu.RLock()
	challengeData, exists := s.setupChallenges[challengeID]
	s.challengesMu.RUnlock()

	if !exists {
		return nil, serrors.New(serrors.NotFound, "").WithOp(op).WithCause(errors.New("invalid or expired challenge"))
	}

	// Check expiration
	if time.Now().After(challengeData.ExpiresAt) {
		s.challengesMu.Lock()
		delete(s.setupChallenges, challengeID)
		s.challengesMu.Unlock()
		return nil, serrors.New(serrors.Invalid, "").WithOp(op).WithCause(errors.New("challenge has expired"))
	}

	// Handle different methods
	switch challengeData.Method {
	case pkgtf.MethodTOTP:
		// Regenerate QR code PNG for display
		secret := challengeData.Secret
		accountName := challengeData.AccountName

		qrPNG, err := s.totpService.GenerateQRCodePNG(accountName, secret, s.qrCodeSize)
		if err != nil {
			return nil, serrors.Wrap(op, fmt.Errorf("failed to generate QR code: %w", err))
		}

		qrURL, err := s.totpService.GenerateQRCodeURL(accountName, secret)
		if err != nil {
			return nil, serrors.Wrap(op, fmt.Errorf("failed to generate QR URL: %w", err))
		}

		return &SetupChallenge{
			ChallengeID: challengeID,
			Method:      challengeData.Method,
			QRCodeURL:   qrURL,
			QRCodePNG:   qrPNG,
			ExpiresAt:   challengeData.ExpiresAt,
		}, nil

	case pkgtf.MethodSMS, pkgtf.MethodEmail:
		// Return OTP challenge data with destination
		return &SetupChallenge{
			ChallengeID: challengeID,
			Method:      challengeData.Method,
			ExpiresAt:   challengeData.ExpiresAt,
			Destination: challengeData.Destination,
		}, nil

	case pkgtf.MethodBackupCodes:
		// Backup codes are handled differently (not part of setup flow)
		return nil, serrors.New(serrors.Invalid, "").WithOp(op).WithCause(errors.New("backup codes do not use challenge-based setup"))

	default:
		return nil, serrors.New(serrors.Invalid, "").WithOp(op).WithCause(fmt.Errorf("unknown method: %s", challengeData.Method))
	}
}
