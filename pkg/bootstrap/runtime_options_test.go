package bootstrap

import (
	"crypto/ed25519"
	"testing"

	"github.com/google/uuid"

	"github.com/stretchr/testify/require"
)

func TestWithSupportedLanguagesCopiesInput(t *testing.T) {
	languages := []string{"en", "ru", "uz", "uz-Cyrl"}
	opts := &options{}

	option := WithSupportedLanguages(languages)
	languages[0] = "changed"
	option(opts)

	require.Equal(t, []string{"en", "ru", "uz", "uz-Cyrl"}, opts.supportedLanguages)
}

func TestWithSignedLicenseRejectsMissingLicenseBeforeResourceSetup(t *testing.T) {
	t.Parallel()

	publicKey, _, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	runtime, cleanup, err := NewRuntime(t.Context(), WithSignedLicense(nil, "vendor", publicKey, uuid.New()))
	require.ErrorContains(t, err, "parse signed license")
	require.Nil(t, runtime)
	require.Nil(t, cleanup)
}
