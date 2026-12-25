package services_test

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/phone"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	factors "github.com/iota-uz/iota-sdk/modules/core/services/twofactor"
	"github.com/iota-uz/iota-sdk/modules/logging/domain/aggregates/businessevent"
	"github.com/iota-uz/iota-sdk/modules/logging/history"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/iota-uz/iota-sdk/pkg/eventbus"
	"github.com/iota-uz/iota-sdk/pkg/itf"
	tf "github.com/iota-uz/iota-sdk/pkg/twofactor"
	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"
)

type accountPolicy bool

func (p accountPolicy) Requires(context.Context, tf.AuthAttempt) (bool, error) { return bool(p), nil }

func (p accountPolicy) RequiresEnrollment(context.Context, uuid.UUID) (bool, error) {
	return bool(p), nil
}

type factorOutbox struct{ last tf.SendRequest }

func (o *factorOutbox) Send(_ context.Context, r tf.SendRequest) error { o.last = r; return nil }

func TestAccountSecurity_Lifecycle(t *testing.T) {
	f := setupCoreHistory(t)
	u := f.newUser(t)
	id := u.ID()
	sess := session.New("authenticated", id, u.TenantID(), "127.0.0.1", "test")
	ctx := itf.TestExecution(composables.WithSession(composables.WithUser(f.env.Ctx, u), sess))
	management, err := composition.Resolve[factors.Management](f.env.Container)
	require.NoError(t, err)
	sender := new(factorOutbox)
	svc, err := factors.NewTwoFactorService(
		persistence.NewOTPRepository(),
		persistence.NewRecoveryCodeRepository(),
		f.userRepo,
		factors.WithManagement(management),
		factors.WithMethods(tf.MethodTOTP, tf.MethodEmail),
		factors.WithOTPSender(sender),
		factors.WithSecretEncryptor(tf.NewNoopEncryptor()),
		factors.WithRecoveryCodeCount(2),
	)
	require.NoError(t, err)
	_, err = svc.BeginSetup(ctx, id, tf.MethodSMS)
	require.Error(t, err)
	challenge, err := svc.BeginSetup(ctx, id, tf.MethodTOTP)
	require.NoError(t, err)
	require.NotEmpty(t, challenge.QRCodePNG)
	uri, err := url.Parse(challenge.QRCodeURL)
	require.NoError(t, err)
	code, err := totp.GenerateCode(uri.Query().Get("secret"), time.Now())
	require.NoError(t, err)
	other := composables.WithSession(ctx, session.New("another", id, u.TenantID(), "", ""))
	_, err = svc.ChallengeFor(other, challenge.ChallengeID, tf.MethodTOTP)
	require.Error(t, err)
	_, err = svc.ConfirmSetup(other, id, challenge.ChallengeID, code)
	require.Error(t, err)
	setup, err := svc.ConfirmSetup(ctx, id, challenge.ChallengeID, code)
	require.NoError(t, err)
	require.Len(t, setup.RecoveryCodes, 2)
	enrolled, err := f.userRepo.GetByID(ctx, id)
	require.NoError(t, err)
	require.True(t, enrolled.Has2FAEnabled())
	flow := itf.GetService[services.AuthFlowService](f.env)
	login, err := flow.FinalizeAuthenticatedUser(ctx, enrolled, tf.AuthMethodPassword, services.FinalizeAuthenticationOptions{NextURL: "/account"})
	require.NoError(t, err)
	require.Contains(t, login.RedirectURL, "/login/2fa/verify?")
	for _, action := range []factors.Action{factors.ChangeMethod, factors.DisableMethod, factors.ReplaceCodes} {
		_, err = svc.Manage(ctx, id, action, "bad", false)
		require.Error(t, err)
	}
	flow.SetTwoFactorPolicy(accountPolicy(true))
	_, err = svc.Manage(ctx, id, factors.DisableMethod, code, false)
	require.ErrorIs(t, err, composables.ErrForbidden)
	fresh, err := svc.Manage(ctx, id, factors.ReplaceCodes, code, false)
	require.NoError(t, err)
	require.Len(t, fresh.Codes, 2)
	require.Error(t, svc.VerifyRecovery(ctx, id, setup.RecoveryCodes[0]))
	grant, err := svc.Manage(ctx, id, factors.ChangeMethod, fresh.Codes[0], true)
	require.NoError(t, err)
	require.NotEmpty(t, grant.Proof)
	statusBefore, err := svc.GetStatus(ctx, id)
	require.NoError(t, err)
	require.Equal(t, 2, statusBefore.RemainingRecoveryCodes)
	// Restart after losing the first grant.
	grant, err = svc.Manage(ctx, id, factors.ChangeMethod, fresh.Codes[0], true)
	require.NoError(t, err)
	_, err = svc.BeginChange(other, id, grant.Proof, tf.MethodEmail)
	require.Error(t, err)
	next, err := svc.BeginChange(ctx, id, grant.Proof, tf.MethodEmail)
	require.NoError(t, err)
	_, err = svc.BeginChange(ctx, id, grant.Proof, tf.MethodEmail)
	require.Error(t, err)
	_, err = svc.ConfirmSetup(ctx, id, next.ChallengeID, "bad")
	require.Error(t, err)
	require.NoError(t, svc.Verify(ctx, id, code))
	require.Equal(t, u.Email().Value(), sender.last.Recipient)
	changed, err := svc.ConfirmSetup(ctx, id, next.ChallengeID, sender.last.Code)
	require.NoError(t, err)
	require.Equal(t, tf.MethodEmail, changed.Method)
	require.Error(t, svc.VerifyRecovery(ctx, id, fresh.Codes[1]))
	flow.SetTwoFactorPolicy(accountPolicy(false))
	_, err = svc.BeginVerification(ctx, id)
	require.NoError(t, err)
	_, err = svc.Manage(ctx, id, factors.DisableMethod, sender.last.Code, false)
	require.NoError(t, err)
	status, err := svc.GetStatus(ctx, id)
	require.NoError(t, err)
	require.False(t, status.Enabled)
	require.Error(t, svc.VerifyRecovery(ctx, id, changed.RecoveryCodes[0]))
	want := make([]expectedEvent, 0, 4)
	for _, event := range []string{factors.Enabled, factors.CodesReissued, factors.Changed, factors.Disabled} {
		want = append(want, expectedEvent{eventType: event, subjects: []businessevent.Subject{subject(services.UserResource, id)}, fields: []string{}})
	}
	require.Equal(t, sortEvents(want), f.operationEvents(t, ctx))
}

func TestAccountSecurity_NoReplacementPreservesLastCode(t *testing.T) {
	f := setupCoreHistory(t)
	u := f.newUser(t)
	id := u.ID()
	sess := session.New("authenticated", id, u.TenantID(), "127.0.0.1", "test")
	ctx := itf.TestExecution(composables.WithSession(composables.WithUser(f.env.Ctx, u), sess))
	require.NoError(t, f.userRepo.Update2FASettings(ctx, id, user.Update2FADTO{Method: tf.MethodTOTP, EnabledAt: sql.NullTime{Time: time.Now(), Valid: true}}))
	svc, err := factors.NewTwoFactorService(
		persistence.NewOTPRepository(), persistence.NewRecoveryCodeRepository(), f.userRepo,
		factors.WithMethods(tf.MethodTOTP), factors.WithRecoveryCodeCount(1),
		factors.WithSecretEncryptor(tf.NewNoopEncryptor()), factors.WithOTPSender(new(factorOutbox)),
	)
	require.NoError(t, err)
	codes, err := svc.RegenerateRecoveryCodes(ctx, id)
	require.NoError(t, err)
	require.Len(t, codes, 1)
	_, err = svc.Manage(ctx, id, factors.ChangeMethod, codes[0], true)
	require.ErrorIs(t, err, composables.ErrForbidden)
	_, err = svc.Manage(ctx, id, factors.ReplaceCodes, codes[0], true)
	require.ErrorIs(t, err, composables.ErrForbidden)
	require.NoError(t, svc.VerifyRecovery(ctx, id, codes[0]))
}

type conditionalPolicy struct{}

func (conditionalPolicy) Requires(_ context.Context, attempt tf.AuthAttempt) (bool, error) {
	return attempt.Method == tf.AuthMethodOAuth, nil
}

func TestAccountSecurity_EnrollmentAndMutationGuards(t *testing.T) {
	f := setupCoreHistory(t)
	u := f.newUser(t)
	id := u.ID()
	ctx := itf.TestExecution(composables.WithSession(composables.WithUser(f.env.Ctx, u), session.New("review", id, u.TenantID(), "127.0.0.1", "test")))
	flow := itf.GetService[services.AuthFlowService](f.env)
	management, err := composition.Resolve[factors.Management](f.env.Container)
	require.NoError(t, err)
	t.Run("unavailable enrollment", func(t *testing.T) {
		flow.SetTwoFactorPolicy(accountPolicy(true))
		flow.SetEnrollmentMethods(nil)
		result, err := flow.FinalizeAuthenticatedUser(ctx, u, tf.AuthMethodPassword, services.FinalizeAuthenticationOptions{})
		require.Error(t, err)
		require.Nil(t, result)
		flow.SetEnrollmentMethods(factors.EnrollmentMethods{tf.MethodTOTP})
		result, err = flow.FinalizeAuthenticatedUser(ctx, u, tf.AuthMethodPassword, services.FinalizeAuthenticationOptions{})
		require.NoError(t, err)
		require.Contains(t, result.RedirectURL, "/login/2fa/setup?")
	})
	t.Run("conditional policy", func(t *testing.T) {
		flow.SetTwoFactorPolicy(conditionalPolicy{})
		required, err := management.Required(ctx, u)
		require.NoError(t, err)
		require.True(t, required)
	})
	t.Run("disabled audit", func(t *testing.T) {
		m := services.NewTwoFactorManagement(itf.GetService[services.PrivilegeGrantPolicy](f.env), flow, history.Disabled())
		require.Error(t, m.Record(ctx, id, factors.Disabled))
	})
	t.Run("competing reissue", func(t *testing.T) {
		const secret = "JBSWY3DPEHPK3PXP"
		require.NoError(t, f.userRepo.Update2FASettings(ctx, id, user.Update2FADTO{Method: tf.MethodTOTP, TOTPSecretEncrypted: secret, EnabledAt: sql.NullTime{Time: time.Now(), Valid: true}}))
		repo := persistence.NewRecoveryCodeRepository()
		// Simulate another batch being committed while this request waits for the user lock.
		m := factors.Management{Lock: func(tx context.Context, id uint) error { return repo.Create(tx, id, []string{"other-batch"}) }}
		svc, err := factors.NewTwoFactorService(persistence.NewOTPRepository(), repo, f.userRepo, factors.WithManagement(m),
			factors.WithSecretEncryptor(tf.NewNoopEncryptor()), factors.WithOTPSender(new(factorOutbox)), factors.WithRecoveryCodeCount(1))
		require.NoError(t, err)
		code, err := totp.GenerateCode(secret, time.Now())
		require.NoError(t, err)
		result, err := svc.Manage(ctx, id, factors.ReplaceCodes, code, false)
		require.Error(t, err)
		require.Nil(t, result)
	})
}

func TestAccountSecurity_RotationBeforeActivation(t *testing.T) {
	f := setupCoreHistory(t)
	u := f.newUser(t)
	id := u.ID()
	ctx := itf.TestExecution(composables.WithSession(f.env.Ctx, session.New("pending", id, u.TenantID(), "127.0.0.1", "test", session.WithStatus(session.StatusPending2FA))))
	const secret = "JBSWY3DPEHPK3PXP"
	require.NoError(t, f.userRepo.Update2FASettings(ctx, id, user.Update2FADTO{Method: tf.MethodTOTP, TOTPSecretEncrypted: secret, EnabledAt: sql.NullTime{Time: time.Now(), Valid: true}}))
	// Another request replaces the verified factor before activation obtains the lock.
	m := factors.Management{Lock: func(tx context.Context, id uint) error {
		return f.userRepo.Update2FASettings(tx, id, user.Update2FADTO{Method: tf.MethodEmail, EnabledAt: sql.NullTime{Time: time.Now(), Valid: true}})
	}}
	svc, err := factors.NewTwoFactorService(persistence.NewOTPRepository(), persistence.NewRecoveryCodeRepository(), f.userRepo,
		factors.WithManagement(m), factors.WithSecretEncryptor(tf.NewNoopEncryptor()), factors.WithOTPSender(new(factorOutbox)))
	require.NoError(t, err)
	code, err := totp.GenerateCode(secret, time.Now())
	require.NoError(t, err)
	err = svc.VerifyLogin(ctx, id, code, false, func(context.Context) error { t.Fatal("retired factor activated a session"); return nil })
	require.ErrorIs(t, err, composables.ErrForbidden)
}

func TestAccountSecurity_AdminContact(t *testing.T) {
	f := setupCoreHistory(t)
	for _, method := range []tf.Method{tf.MethodEmail, tf.MethodSMS} {
		t.Run(string(method), func(t *testing.T) {
			original, err := phone.NewFromE164("+998901234567")
			require.NoError(t, err)
			target := f.newUser(t, user.WithPhone(original))
			other, err := internet.NewEmail("changed-" + string(method) + "@example.test")
			require.NoError(t, err)
			stale := target.SetName("Edited", target.LastName(), "").SetEmail(other).SetPhone(nil)
			require.NoError(t, f.userRepo.Update2FASettings(f.admin, target.ID(), user.Update2FADTO{Method: method, EnabledAt: sql.NullTime{Time: time.Now(), Valid: true}}))
			updated, err := f.users.Update(itf.TestExecution(f.admin), stale)
			require.NoError(t, err)
			require.Equal(t, "Edited", updated.FirstName())
			if method == tf.MethodEmail {
				require.Equal(t, target.Email().Value(), updated.Email().Value())
				require.Nil(t, updated.Phone())
			} else {
				require.NotNil(t, updated.Phone())
				require.Equal(t, original.Value(), updated.Phone().Value())
				require.Equal(t, other.Value(), updated.Email().Value())
			}
		})
	}
}

func TestAccountSecurity_ActivationRollback(t *testing.T) {
	f := setupCoreHistory(t)
	base := userCommittedCtx(f.env)
	email, err := internet.NewEmail("activation-" + uuid.NewString() + "@example.test")
	require.NoError(t, err)
	u, err := f.userRepo.Create(base, user.New("Test", "Activation", email, user.UILanguageEN, user.WithTenantID(f.env.TenantID())))
	require.NoError(t, err)
	ctx := itf.TestExecution(composables.WithSession(composables.WithUser(base, u), session.New("pending-setup", u.ID(), u.TenantID(), "127.0.0.1", "test", session.WithStatus(session.StatusPending2FA))))
	sender := new(factorOutbox)
	svc, err := factors.NewTwoFactorService(persistence.NewOTPRepository(), persistence.NewRecoveryCodeRepository(), f.userRepo,
		factors.WithSecretEncryptor(tf.NewNoopEncryptor()), factors.WithOTPSender(sender), factors.WithRecoveryCodeCount(1))
	require.NoError(t, err)
	challenge, err := svc.BeginSetup(ctx, u.ID(), tf.MethodTOTP)
	require.NoError(t, err)
	uri, err := url.Parse(challenge.QRCodeURL)
	require.NoError(t, err)
	code, err := totp.GenerateCode(uri.Query().Get("secret"), time.Now())
	require.NoError(t, err)
	activationErr := errors.New("session update failed")
	result, err := svc.ConfirmSetupAndActivate(ctx, u.ID(), challenge.ChallengeID, code, func(context.Context) error { return activationErr })
	require.ErrorIs(t, err, activationErr)
	require.Nil(t, result)
	latest, err := f.userRepo.GetByID(ctx, u.ID())
	require.NoError(t, err)
	require.False(t, latest.Has2FAEnabled())
	remaining, err := persistence.NewRecoveryCodeRepository().CountRemaining(ctx, u.ID())
	require.NoError(t, err)
	require.Zero(t, remaining)
	emailChallenge, err := svc.BeginSetup(ctx, u.ID(), tf.MethodEmail)
	require.NoError(t, err)
	_, err = svc.ConfirmSetupAndActivate(ctx, u.ID(), emailChallenge.ChallengeID, sender.last.Code, func(context.Context) error { return activationErr })
	require.ErrorIs(t, err, activationErr)
	_, err = svc.ConfirmSetup(ctx, u.ID(), emailChallenge.ChallengeID, sender.last.Code)
	require.NoError(t, err)
}

func TestAccountSecurity_OTPScope(t *testing.T) {
	f := setupCoreHistory(t)
	u := f.newUser(t)
	require.NoError(t, f.userRepo.Update2FASettings(f.admin, u.ID(), user.Update2FADTO{Method: tf.MethodEmail, EnabledAt: sql.NullTime{Time: time.Now(), Valid: true}}))
	sender := new(factorOutbox)
	svc, err := factors.NewTwoFactorService(persistence.NewOTPRepository(), persistence.NewRecoveryCodeRepository(), f.userRepo, factors.WithSecretEncryptor(tf.NewNoopEncryptor()), factors.WithOTPSender(sender))
	require.NoError(t, err)
	login := composables.WithSession(f.admin, session.New("login", u.ID(), u.TenantID(), "", "", session.WithStatus(session.StatusPending2FA)))
	active := composables.WithSession(f.admin, session.New("active", u.ID(), u.TenantID(), "", ""))
	_, err = svc.BeginVerification(login, u.ID())
	require.NoError(t, err)
	first := sender.last.Code
	_, err = svc.BeginVerification(active, u.ID())
	require.NoError(t, err)
	require.NoError(t, svc.Verify(login, u.ID(), first))
	require.NoError(t, svc.Verify(active, u.ID(), sender.last.Code))
}

func TestAccountSecurity_LegacyWriter(t *testing.T) {
	f := setupCoreHistory(t)
	u := f.newUser(t)
	require.NoError(t, f.userRepo.Update2FASettings(f.admin, u.ID(), user.Update2FADTO{Method: tf.MethodEmail, EnabledAt: sql.NullTime{Time: time.Now(), Valid: true}}))
	other, err := internet.NewEmail("legacy@example.test")
	require.NoError(t, err)
	require.NoError(t, f.userRepo.Update(f.admin, u.SetEmail(other)))
	latest, err := f.userRepo.GetByID(f.admin, u.ID())
	require.NoError(t, err)
	require.Equal(t, u.Email().Value(), latest.Email().Value())
}

type sessionEvents struct {
	eventbus.EventBus
	count int
}

func (e *sessionEvents) Publish(...interface{}) { e.count++ }

func TestAccountSecurity_ActivationEvent(t *testing.T) {
	f := setupCoreHistory(t)
	ctx := userCommittedCtx(f.env)
	events := new(sessionEvents)
	repo := persistence.NewSessionRepository()
	svc := services.NewSessionService(repo, events, nil)
	email, err := internet.NewEmail("event-" + uuid.NewString() + "@example.test")
	require.NoError(t, err)
	u, err := f.userRepo.Create(ctx, user.New("Test", "Event", email, user.UILanguageEN, user.WithTenantID(f.env.TenantID())))
	require.NoError(t, err)
	pending := session.New("event", u.ID(), f.env.TenantID(), "127.0.0.1", "test", session.WithStatus(session.StatusPending2FA))
	require.NoError(t, repo.Create(ctx, pending))
	active := session.New("event", pending.UserID(), pending.TenantID(), "127.0.0.1", "test")
	stop := errors.New("rollback")
	err = composables.InTx(ctx, func(tx context.Context) error {
		if err := svc.Update(tx, active); err != nil {
			return err
		}
		return stop
	})
	require.ErrorIs(t, err, stop)
	require.Zero(t, events.count)
	require.NoError(t, svc.Update(ctx, active))
	require.Equal(t, 1, events.count)
	expired := session.New("expired", u.ID(), u.TenantID(), "127.0.0.1", "test", session.WithStatus(session.StatusPending2FA), session.WithExpiresAt(time.Now().Add(-time.Minute)))
	require.NoError(t, repo.Create(ctx, expired))
	renewed := session.New("expired", u.ID(), u.TenantID(), "127.0.0.1", "test")
	require.Error(t, svc.Update(ctx, renewed))
	require.NoError(t, repo.Update(ctx, renewed))
	stored, err := repo.GetByToken(ctx, expired.Token())
	require.NoError(t, err)
	require.True(t, stored.IsPending())
	require.True(t, stored.IsExpired())
	require.Equal(t, 1, events.count)
}
