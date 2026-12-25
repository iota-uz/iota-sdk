package services_test

import (
	"context"
	"database/sql"
	"net/url"
	"testing"
	"time"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	factors "github.com/iota-uz/iota-sdk/modules/core/services/twofactor"
	"github.com/iota-uz/iota-sdk/modules/logging/domain/aggregates/businessevent"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/iota-uz/iota-sdk/pkg/itf"
	tf "github.com/iota-uz/iota-sdk/pkg/twofactor"
	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"
)

type accountPolicy bool

func (p accountPolicy) Requires(context.Context, tf.AuthAttempt) (bool, error) { return bool(p), nil }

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
	require.Error(t, svc.VerifyRecovery(ctx, id, fresh.Codes[0]))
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
	require.NoError(t, svc.VerifyRecovery(ctx, id, codes[0]))
}
