package twofactor

import (
	"context"
	"crypto/sha256"
	"maps"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	tf "github.com/iota-uz/iota-sdk/pkg/twofactor"
)

const (
	Enabled       = "core.user.two_factor_enabled"
	Changed       = "core.user.two_factor_changed"
	Disabled      = "core.user.two_factor_disabled"
	CodesReissued = "core.user.recovery_codes_reissued"
)

type Management struct {
	Lock     func(context.Context, uint) error
	Required func(context.Context, user.User) (bool, error)
	Record   func(context.Context, uint, string) error
}

func WithManagement(m Management) ServiceOption {
	return func(s *TwoFactorService) { s.management = m }
}

type EnrollmentMethods []tf.Method

func (methods EnrollmentMethods) CanEnroll(u user.User) bool {
	return methods.CanEnrollWith(u, nil)
}

func (methods EnrollmentMethods) CanEnrollWith(u user.User, eligible ContactEligibility) bool {
	for _, m := range methods {
		if eligible.allowsMethod(u, m) {
			return true
		}
	}
	return false
}

func WithMethods(methods ...tf.Method) ServiceOption {
	return func(s *TwoFactorService) {
		s.methods = make(map[tf.Method]bool)
		for _, m := range methods {
			s.methods[m] = true
		}
	}
}

func contact(u user.User, m tf.Method) string {
	if m == tf.MethodEmail && u.Email() != nil {
		return u.Email().Value()
	}
	if m == tf.MethodSMS && u.Phone() != nil {
		return u.Phone().Value()
	}
	return ""
}

func (s *TwoFactorService) Available(u user.User, m tf.Method) bool {
	if s.methods != nil && !s.methods[m] {
		return false
	}
	return s.contactEligibility.allowsMethod(u, m)
}

// ContactEligibility reports whether a stored or proposed email or phone is
// usable. The method identifies the contact kind. Nil accepts nonempty values.
type ContactEligibility func(method tf.Method, address string) bool

func (eligible ContactEligibility) allowsMethod(u user.User, method tf.Method) bool {
	return method == tf.MethodTOTP || eligible.Contact(u, method) != ""
}

func (eligible ContactEligibility) Allows(method tf.Method, address string) bool {
	return address != "" && (eligible == nil || eligible(method, address))
}

func (eligible ContactEligibility) Contact(u user.User, method tf.Method) string {
	address := contact(u, method)
	if eligible.Allows(method, address) {
		return address
	}
	return ""
}

func (s *TwoFactorService) Contact(u user.User, method tf.Method) string {
	return s.contactEligibility.Contact(u, method)
}

// PrimaryAvailable checks the enrolled contact independently of which methods
// are open for new enrollments.
func (s *TwoFactorService) PrimaryAvailable(u user.User) bool {
	method := u.TwoFactorMethod()
	return (method != tf.MethodSMS && method != tf.MethodEmail) || s.Contact(u, method) != ""
}

func (s *TwoFactorService) CanChange(u user.User) bool {
	for _, method := range []tf.Method{tf.MethodTOTP, tf.MethodSMS, tf.MethodEmail} {
		if method != u.TwoFactorMethod() && s.Available(u, method) {
			return true
		}
	}
	return false
}

func (s *TwoFactorService) CodeLength(m tf.Method) int {
	if m == tf.MethodTOTP {
		return 6
	}
	return s.otpService.length
}

func (s *TwoFactorService) Required(ctx context.Context, u user.User) (bool, error) {
	if s.management.Required == nil {
		return false, nil
	}
	return s.management.Required(ctx, u)
}

func (s *TwoFactorService) record(ctx context.Context, id uint, event string) error {
	if s.management.Record == nil {
		return nil
	}
	return s.management.Record(ctx, id, event)
}

func (s *TwoFactorService) lockedUser(ctx context.Context, id uint) (user.User, error) {
	if s.management.Lock != nil {
		if err := s.management.Lock(ctx, id); err != nil {
			return nil, err
		}
	}
	return s.userRepo.GetByID(ctx, id)
}

type enrollment struct {
	Tenant    uuid.UUID
	ID        uint
	Session   [32]byte
	Method    tf.Method
	EnabledAt time.Time
	Contact   string
}

func binding(ctx context.Context, u user.User) enrollment {
	return enrollment{u.TenantID(), u.ID(), sessionDigest(ctx), u.TwoFactorMethod(), u.TwoFactorEnabledAt(), contact(u, u.TwoFactorMethod())}
}

func sessionDigest(ctx context.Context) [32]byte {
	if sess, err := composables.UseSession(ctx); err == nil {
		return sha256.Sum256([]byte(sess.Token()))
	}
	return [32]byte{}
}

func (s *TwoFactorService) remember(data *setupChallengeData) string {
	s.challengesMu.Lock()
	defer s.challengesMu.Unlock()
	now := time.Now()
	for id, c := range s.setupChallenges {
		if now.After(c.ExpiresAt) || c.Owner == data.Owner {
			delete(s.setupChallenges, id)
		}
	}
	id := uuid.NewString()
	s.setupChallenges[id] = data
	return id
}

func (s *TwoFactorService) ChallengeFor(ctx context.Context, id string, method tf.Method) (*SetupChallenge, error) {
	sess, err := composables.UseSession(ctx)
	if err != nil {
		return nil, err
	}
	s.challengesMu.RLock()
	c := s.setupChallenges[id]
	s.challengesMu.RUnlock()
	if c == nil || c.Method != method || c.Owner.ID != sess.UserID() || c.Owner.Tenant != sess.TenantID() || c.Owner.Session != sessionDigest(ctx) {
		return nil, tf.ErrInvalidCode
	}
	if s.contactEligibility != nil && method != tf.MethodTOTP {
		u, err := s.userRepo.GetByID(ctx, sess.UserID())
		if err != nil {
			return nil, err
		}
		if !s.currentChallenge(ctx, u, c) {
			return nil, tf.ErrInvalidCode
		}
	}
	return s.GetSetupChallenge(id)
}

func (s *TwoFactorService) BeginChange(ctx context.Context, id uint, proof string, m tf.Method) (*SetupChallenge, error) {
	s.challengesMu.Lock()
	grant := s.setupChallenges[proof]
	if grant != nil && grant.Method == "" && grant.Owner.ID == id && grant.Owner.Session == sessionDigest(ctx) && time.Now().Before(grant.ExpiresAt) {
		delete(s.setupChallenges, proof)
	} else {
		grant = nil
	}
	s.challengesMu.Unlock()
	if grant == nil {
		return nil, tf.ErrInvalidCode
	}
	return s.beginSetup(ctx, id, m, grant)
}

type Action string

const (
	ChangeMethod  Action = "change"
	DisableMethod Action = "disable"
	ReplaceCodes  Action = "codes"
)

type ActionResult struct {
	Proof string
	Codes []string
}

func (s *TwoFactorService) recoveryBatch(ctx context.Context, id uint) (map[uint]bool, error) {
	codes, err := s.recoveryCodeRepo.FindUnused(ctx, id)
	if err != nil {
		return nil, err
	}
	batch := make(map[uint]bool, len(codes))
	for _, code := range codes {
		batch[code.ID()] = true
	}
	return batch, nil
}

// Manage checks the current factor before issuing a single-use change grant or applying a mutation.
func (s *TwoFactorService) Manage(ctx context.Context, id uint, action Action, code string, recovery bool) (*ActionResult, error) {
	const op serrors.Op = "TwoFactorService.Manage"
	sess, err := composables.UseSession(ctx)
	if err != nil || !sess.IsActive() || sess.UserID() != id {
		return nil, composables.ErrForbidden
	}
	u, err := s.userRepo.GetByID(ctx, id)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	if !u.Has2FAEnabled() || u.TenantID() != sess.TenantID() {
		return nil, composables.ErrForbidden
	}
	if action != ChangeMethod && action != DisableMethod && action != ReplaceCodes {
		return nil, composables.ErrForbidden
	}
	if action == ReplaceCodes && recovery {
		return nil, composables.ErrForbidden
	}
	if action == ChangeMethod && !s.CanChange(u) {
		return nil, composables.ErrForbidden
	}
	var batch map[uint]bool
	if action == ReplaceCodes {
		batch, err = s.recoveryBatch(ctx, id)
		if err != nil {
			return nil, serrors.Wrap(op, err)
		}
	}
	owner := binding(ctx, u)
	var recoveryID uint
	if recovery && action == ChangeMethod {
		recoveryID, err = s.recoveryCodeService.match(ctx, id, code)
		if err != nil {
			return nil, serrors.Wrap(op, err)
		}
	}
	// Consume the recovery code only when the credential change commits.
	if !recovery {
		if err := s.Verify(ctx, id, code); err != nil {
			return nil, serrors.Wrap(op, err)
		}
	}
	result := new(ActionResult)
	if action == ChangeMethod {
		result.Proof = s.remember(&setupChallengeData{Owner: owner, RecoveryID: recoveryID, ExpiresAt: time.Now().Add(5 * time.Minute)})
		return result, nil
	}
	err = composables.InTx(ctx, func(tx context.Context) error {
		latest, err := s.lockedUser(tx, id)
		if err != nil {
			return err
		}
		if binding(tx, latest) != owner {
			return composables.ErrForbidden
		}
		if action == ReplaceCodes {
			current, err := s.recoveryBatch(tx, id)
			if err != nil {
				return err
			}
			if !maps.Equal(batch, current) {
				return composables.ErrForbidden
			}
		}
		if recovery {
			if err := s.VerifyRecovery(tx, id, code); err != nil {
				return err
			}
		}
		if action == DisableMethod {
			return s.disable(tx, latest)
		}
		result.Codes, err = s.regenerate(tx, id)
		return err
	})
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return result, nil
}

// VerifyLogin fences activation against factor changes while keeping expensive
// proof validation outside the user lock.
func (s *TwoFactorService) VerifyLogin(ctx context.Context, id uint, code string, recovery bool, activate func(context.Context) error) error {
	return s.verifyLogin(ctx, id, code, recovery, nil, activate)
}

// VerifyRecoveryLogin replaces an exhausted recovery batch when the enrolled
// contact cannot be used. Code consumption, rotation and activation commit together.
func (s *TwoFactorService) VerifyRecoveryLogin(ctx context.Context, id uint, code string, activate func(context.Context) error) ([]string, error) {
	var codes []string
	err := s.verifyLogin(ctx, id, code, true, &codes, activate)
	if err != nil {
		return nil, err
	}
	return codes, nil
}

func (s *TwoFactorService) verifyLogin(ctx context.Context, id uint, code string, recovery bool, replacement *[]string, activate func(context.Context) error) error {
	u, err := s.userRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if !u.Has2FAEnabled() {
		return composables.ErrForbidden
	}
	owner := binding(ctx, u)
	var recoveryID uint
	if recovery {
		recoveryID, err = s.recoveryCodeService.match(ctx, id, code)
	} else {
		err = s.Verify(ctx, id, code)
	}
	if err != nil {
		return err
	}
	return composables.InTx(ctx, func(tx context.Context) error {
		latest, err := s.lockedUser(tx, id)
		if err != nil {
			return err
		}
		if binding(tx, latest) != owner || (!recovery && !s.PrimaryAvailable(latest)) {
			return composables.ErrForbidden
		}
		if recovery {
			if err := s.recoveryCodeRepo.MarkUsed(tx, recoveryID); err != nil {
				return err
			}
		}
		if replacement != nil && !s.PrimaryAvailable(latest) {
			remaining, err := s.recoveryCodeService.Remaining(tx, id)
			if err != nil {
				return err
			}
			if remaining == 0 {
				codes, err := s.regenerate(tx, id)
				if err != nil {
					return err
				}
				*replacement = codes
			}
		}
		return activate(tx)
	})
}
