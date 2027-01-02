package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/pkg/entitlements"
	"github.com/stretchr/testify/require"
)

func TestVendorCommands(t *testing.T) {
	dir := t.TempDir()
	privatePath := filepath.Join(dir, "vendor.key")
	publicPath := filepath.Join(dir, "vendor.pub")
	keygen := []string{"keygen", "-private", privatePath, "-public", publicPath}
	require.NoError(t, run(keygen, io.Discard))
	info, err := os.Stat(privatePath)
	require.NoError(t, err)
	require.Zero(t, info.Mode().Perm()&0o077)

	originalKey, err := os.ReadFile(privatePath)
	require.NoError(t, err)
	require.ErrorIs(t, run(keygen, io.Discard), os.ErrExist)
	key, err := os.ReadFile(privatePath)
	require.NoError(t, err)
	require.Equal(t, originalKey, key)

	const tenant = "92cb69bf-fc08-491e-824c-796d26eca98d"
	manifestPath := filepath.Join(dir, "manifest.json")
	manifest := `{
		"customer":"test","tenant":"` + tenant + `","edition":"starter",
		"features":["claims"],"issued_at":"2026-09-01T00:00:00Z","key_id":"key-1"
	}`
	require.NoError(t, os.WriteFile(manifestPath, []byte(manifest), 0o600))
	output := filepath.Join(dir, "license.json")
	signArgs := []string{"sign", "-private", privatePath, "-manifest", manifestPath, "-out", output}
	require.NoError(t, run(signArgs, io.Discard))
	require.ErrorIs(t, run(signArgs, io.Discard), os.ErrExist)

	signed, err := os.ReadFile(output)
	require.NoError(t, err)
	encoded, err := os.ReadFile(publicPath)
	require.NoError(t, err)
	publicKey, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(encoded)))
	require.NoError(t, err)
	license, err := entitlements.VerifyLicense(signed, "key-1", ed25519.PublicKey(publicKey), uuid.MustParse(tenant), time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	require.True(t, license.Allows("claims"))
}

func TestKeygen_CleansUpIfPublicFileExists(t *testing.T) {
	dir := t.TempDir()
	privatePath := filepath.Join(dir, "vendor.key")
	publicPath := filepath.Join(dir, "vendor.pub")
	require.NoError(t, os.WriteFile(publicPath, []byte("existing"), 0o600))
	err := run([]string{"keygen", "-private", privatePath, "-public", publicPath}, io.Discard)
	require.ErrorIs(t, err, os.ErrExist)
	require.NoFileExists(t, privatePath)
	contents, err := os.ReadFile(publicPath)
	require.NoError(t, err)
	require.Equal(t, "existing", string(contents))
}
