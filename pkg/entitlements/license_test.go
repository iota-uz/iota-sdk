package entitlements

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const validManifest = `{
	"customer": "Vendor <customer> & partner",
	"tenant": "92cb69bf-fc08-491e-824c-796d26eca98d",
	"edition": "starter",
	"features": ["claims", "documents.internal"],
	"issued_at": "2026-09-01T00:00:00Z",
	"expires_at": "2027-09-01T00:00:00Z",
	"key_id": "key-1"
}`

var (
	licensedTenant = uuid.MustParse("92cb69bf-fc08-491e-824c-796d26eca98d")
	issuedAt       = time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	expiresAt      = time.Date(2027, 9, 1, 0, 0, 0, 0, time.UTC)
)

func TestVerifyLicense_ValidIntervalsAndAllowlist(t *testing.T) {
	public, private := keyPair(t)
	cases := []struct {
		name     string
		manifest string
		now      time.Time
		allows   bool
	}{
		{"inclusive issuance", validManifest, issuedAt, true},
		{"immediately before expiry", validManifest, expiresAt.Add(-time.Nanosecond), true},
		{"no expiry", strings.Replace(validManifest, `"expires_at": "2027-09-01T00:00:00Z",`, "", 1), expiresAt.AddDate(100, 0, 0), true},
		{"empty feature list", strings.Replace(validManifest, `["claims", "documents.internal"]`, "[]", 1), issuedAt, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data, err := SignLicense([]byte(tc.manifest), private)
			require.NoError(t, err)
			license, err := VerifyLicense(data, "key-1", public, licensedTenant, tc.now)
			require.NoError(t, err)
			require.Equal(t, tc.allows, license.Allows("claims"))
			require.Equal(t, tc.allows, license.Allows("documents.internal"))
			require.False(t, license.Allows("billing"))
			require.Equal(t, licensedTenant, license.Tenant())
			require.NoError(t, license.ValidateAt(tc.now))
		})
	}
}

func TestVerifyLicense_FailsClosed(t *testing.T) {
	public, private := keyPair(t)
	wrongPublic, _ := keyPair(t)
	data, err := SignLicense([]byte(validManifest), private)
	require.NoError(t, err)
	cases := []struct {
		name   string
		data   []byte
		key    string
		public ed25519.PublicKey
		tenant uuid.UUID
		now    time.Time
		want   string
	}{
		{"missing license", nil, "key-1", public, licensedTenant, issuedAt, "parse signed license"},
		{"malformed envelope", []byte(`{"manifest":)`), "key-1", public, licensedTenant, issuedAt, "parse signed license"},
		{"null envelope", []byte(`null`), "key-1", public, licensedTenant, issuedAt, "parse signed license"},
		{"missing signature", []byte(`{"manifest":{}}`), "key-1", public, licensedTenant, issuedAt, "invalid license signature"},
		{"bad base64 signature", []byte(`{"manifest":{},"signature":"!"}`), "key-1", public, licensedTenant, issuedAt, "parse signed license"},
		{"short signature", []byte(`{"manifest":{},"signature":"YQ=="}`), "key-1", public, licensedTenant, issuedAt, "invalid license signature"},
		{"duplicate envelope field", append([]byte(`{"signature":"YQ==",`), data[1:]...), "key-1", public, licensedTenant, issuedAt, "duplicate JSON field"},
		{"unknown envelope field", append([]byte(`{"version":2,`), data[1:]...), "key-1", public, licensedTenant, issuedAt, "unknown JSON field"},
		{"trailing document", append(bytes.Clone(data), []byte(`{}`)...), "key-1", public, licensedTenant, issuedAt, "unexpected data"},
		{"tampered features", bytes.Replace(data, []byte(`"claims"`), []byte(`"billing"`), 1), "key-1", public, licensedTenant, issuedAt, "invalid license signature"},
		{"tampered whitespace", bytes.Replace(data, []byte(`"claims"`), []byte(` "claims"`), 1), "key-1", public, licensedTenant, issuedAt, "invalid license signature"},
		{"wrong trusted key", data, "key-1", wrongPublic, licensedTenant, issuedAt, "invalid license signature"},
		{"short public key", data, "key-1", public[:1], licensedTenant, issuedAt, "trusted key"},
		{"missing key ID", data, "", public, licensedTenant, issuedAt, "trusted key"},
		{"wrong key ID", data, "key-2", public, licensedTenant, issuedAt, "key ID does not match"},
		{"wrong tenant", data, "key-1", public, uuid.New(), issuedAt, "tenant does not match"},
		{"missing expected tenant", data, "key-1", public, uuid.Nil, issuedAt, "trusted key"},
		{"future issue time", data, "key-1", public, licensedTenant, issuedAt.Add(-time.Nanosecond), "not yet valid"},
		{"expiry boundary", data, "key-1", public, licensedTenant, expiresAt, "license expired"},
		{"after expiry", data, "key-1", public, licensedTenant, expiresAt.Add(time.Second), "license expired"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			license, err := VerifyLicense(tc.data, tc.key, tc.public, tc.tenant, tc.now)
			require.ErrorContains(t, err, tc.want)
			require.Nil(t, license)
		})
	}

	var zero VerifiedLicense
	require.ErrorContains(t, zero.ValidateAt(issuedAt), "verified license required")
	require.False(t, zero.Allows("claims"))
}

func TestVerifyLicense_ExplicitZeroExpiryIsExpired(t *testing.T) {
	public, private := keyPair(t)
	manifest := strings.NewReplacer(
		"2026-09-01T00:00:00Z", "0000-01-01T00:00:00Z",
		"2027-09-01T00:00:00Z", "0001-01-01T00:00:00Z",
	).Replace(validManifest)
	data, err := SignLicense([]byte(manifest), private)
	require.NoError(t, err)

	license, err := VerifyLicense(data, "key-1", public, licensedTenant, issuedAt)
	require.ErrorContains(t, err, "license expired")
	require.Nil(t, license)
}

func TestLicense_RejectsMalformedManifestEvenWithValidSignature(t *testing.T) {
	public, private := keyPair(t)
	cases := []struct {
		name     string
		from, to string
		want     string
	}{
		{"missing customer", `"customer": "Vendor <customer> & partner",`, "", "requires customer"},
		{"empty edition", `"starter"`, `" "`, "requires customer"},
		{"missing key ID", `"key_id": "key-1"`, `"key_id": ""`, "requires customer"},
		{"noncanonical tenant", licensedTenant.String(), strings.ToUpper(licensedTenant.String()), "canonical, nonzero UUID"},
		{"zero tenant", licensedTenant.String(), uuid.Nil.String(), "canonical, nonzero UUID"},
		{"missing features", `"features": ["claims", "documents.internal"],`, "", "requires a features array"},
		{"null features", `["claims", "documents.internal"]`, "null", "JSON field \"features\" is null"},
		{"duplicate feature", `"documents.internal"`, `"claims"`, "duplicate license feature"},
		{"invalid feature", `"claims"`, `"Claims"`, "invalid license feature"},
		{"missing issuance", `"issued_at": "2026-09-01T00:00:00Z",`, "", "requires issued_at"},
		{"malformed expiry", "2027-09-01T00:00:00Z", "never", "parse license manifest"},
		{"expiry equals issuance", "2027-09-01T00:00:00Z", "2026-09-01T00:00:00Z", "expires_at must be after issued_at"},
		{"expiry before issuance", "2027-09-01T00:00:00Z", "2025-09-01T00:00:00Z", "expires_at must be after issued_at"},
		{"duplicate key", `"key_id": "key-1"`, `"key_id": "key-2", "key_id": "key-1"`, "duplicate JSON field"},
		{"unknown field", `"edition"`, `"Edition"`, "unknown JSON field"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			manifest := []byte(strings.Replace(validManifest, tc.from, tc.to, 1))
			_, err := SignLicense(manifest, private)
			require.ErrorContains(t, err, tc.want)

			var compact bytes.Buffer
			require.NoError(t, json.Compact(&compact, manifest))
			// The issuer normally rejects these inputs. Sign manually to
			// exercise validation after verifying an otherwise valid signature.
			var escaped bytes.Buffer
			json.HTMLEscape(&escaped, compact.Bytes())
			payload := escaped.Bytes()
			signed, err := json.Marshal(licenseEnvelope{Manifest: payload, Signature: ed25519.Sign(private, licenseMessage(payload))})
			require.NoError(t, err)
			license, err := VerifyLicense(signed, "key-1", public, licensedTenant, issuedAt)
			require.ErrorContains(t, err, tc.want)
			require.Nil(t, license)
		})
	}
}

func TestSignLicense_InvalidPrivateKey(t *testing.T) {
	_, private := keyPair(t)
	tampered := bytes.Clone(private)
	tampered[len(tampered)-1] ^= 1
	for _, key := range []ed25519.PrivateKey{nil, private[:ed25519.SeedSize], tampered} {
		_, err := SignLicense([]byte(validManifest), key)
		require.ErrorContains(t, err, "invalid Ed25519 private key")
	}
}

func keyPair(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	return public, private
}
