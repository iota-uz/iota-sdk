package controllers

import (
	"testing"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/phone"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/services/twofactor"
	tf "github.com/iota-uz/iota-sdk/pkg/twofactor"
	"github.com/stretchr/testify/require"
)

func TestFactorChoices_MaskedAndUnavailable(t *testing.T) {
	email, err := internet.NewEmail("person@example.test")
	require.NoError(t, err)
	number, err := phone.NewFromE164("+998901234567")
	require.NoError(t, err)
	u := user.New("Test", "User", email, user.UILanguageEN, user.WithPhone(number))
	svc, err := twofactor.NewTwoFactorService(
		persistence.NewOTPRepository(),
		persistence.NewRecoveryCodeRepository(),
		persistence.NewUserRepository(persistence.NewUploadRepository()),
		twofactor.WithMethods(tf.MethodSMS, tf.MethodEmail),
		twofactor.WithSecretEncryptor(tf.NewNoopEncryptor()),
		twofactor.WithOTPSender(tf.NewNoopSender()),
	)
	require.NoError(t, err)
	p := methodChoices(svc, u, "/account/password", "")
	require.Equal(t, "sms", p.Selected)
	require.False(t, p.Methods[0].Available)
	require.Equal(t, "••• •• 4567", p.Methods[1].Destination)
	require.Equal(t, "p•••@example.test", p.Methods[2].Destination)
	noPhone := user.New("Test", "User", email, user.UILanguageEN, user.WithTwoFactorMethod(tf.MethodEmail))
	p = methodChoices(svc, noPhone, "/account/password", "proof")
	require.Empty(t, p.Selected)
	require.False(t, p.Methods[1].Available)
	require.True(t, p.Methods[2].Current)
	require.False(t, p.Methods[2].Available)
}
