package entitlements

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

const licenseDomain = "iota-sdk/license/v1\x00"

type licenseManifest struct {
	Customer  string       `json:"customer"`
	Tenant    string       `json:"tenant"`
	Edition   string       `json:"edition"`
	Features  []FeatureKey `json:"features"`
	IssuedAt  time.Time    `json:"issued_at"`
	ExpiresAt *time.Time   `json:"expires_at,omitempty"`
	KeyID     string       `json:"key_id"`
}

type licenseEnvelope struct {
	Manifest  json.RawMessage `json:"manifest"`
	Signature []byte          `json:"signature"`
}

// VerifiedLicense is an immutable tenant-bound set of licensed features.
// Only VerifyLicense can create a usable value.
type VerifiedLicense struct {
	tenant    uuid.UUID
	features  map[FeatureKey]struct{}
	issuedAt  time.Time
	expiresAt time.Time
}

func (l *VerifiedLicense) Allows(key FeatureKey) bool {
	if l == nil {
		return false
	}
	_, allowed := l.features[key]
	return allowed
}

func (l *VerifiedLicense) Tenant() uuid.UUID {
	if l == nil {
		return uuid.Nil
	}
	return l.tenant
}

// ValidateAt checks the license's validity interval at startup or recompilation.
// The expiration instant itself is outside the interval.
func (l *VerifiedLicense) ValidateAt(now time.Time) error {
	switch {
	case l == nil || l.tenant == uuid.Nil || l.features == nil:
		return fmt.Errorf("entitlements: verified license required")
	case now.IsZero() || now.Before(l.issuedAt):
		return fmt.Errorf("entitlements: license is not yet valid")
	case !l.expiresAt.IsZero() && !now.Before(l.expiresAt):
		return fmt.Errorf("entitlements: license expired")
	default:
		return nil
	}
}

// SignLicense signs a JSON manifest with the vendor's Ed25519 private key.
// The returned JSON envelope contains the compact manifest and its signature.
func SignLicense(data []byte, privateKey ed25519.PrivateKey) ([]byte, error) {
	if len(privateKey) != ed25519.PrivateKeySize ||
		!bytes.Equal(privateKey, ed25519.NewKeyFromSeed(privateKey[:ed25519.SeedSize])) {
		return nil, fmt.Errorf("entitlements: invalid Ed25519 private key")
	}

	manifest, _, err := parseLicenseManifest(data)
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(manifest)
	if err != nil {
		return nil, fmt.Errorf("entitlements: encode license manifest: %w", err)
	}
	return json.Marshal(licenseEnvelope{
		Manifest:  payload,
		Signature: ed25519.Sign(privateKey, licenseMessage(payload)),
	})
}

// VerifyLicense verifies a signed manifest against the application's trusted
// key ID, public key, and deployment tenant.
func VerifyLicense(data []byte, keyID string, publicKey ed25519.PublicKey, tenant uuid.UUID, now time.Time) (*VerifiedLicense, error) {
	if len(publicKey) != ed25519.PublicKeySize || keyID == "" || tenant == uuid.Nil {
		return nil, fmt.Errorf("entitlements: license verification requires a trusted key, key ID and tenant")
	}
	var envelope licenseEnvelope
	if err := decodeLicenseObject(data, &envelope, "manifest", "signature"); err != nil {
		return nil, fmt.Errorf("entitlements: parse signed license: %w", err)
	}
	if !ed25519.Verify(publicKey, licenseMessage(envelope.Manifest), envelope.Signature) {
		return nil, fmt.Errorf("entitlements: invalid license signature")
	}

	manifest, license, err := parseLicenseManifest(envelope.Manifest)
	if err != nil {
		return nil, err
	}
	if manifest.KeyID != keyID {
		return nil, fmt.Errorf("entitlements: license key ID does not match the trusted key")
	}
	if license.tenant != tenant {
		return nil, fmt.Errorf("entitlements: license tenant does not match the deployment tenant")
	}
	if err := license.ValidateAt(now); err != nil {
		return nil, err
	}
	return license, nil
}

func licenseMessage(payload []byte) []byte {
	return append([]byte(licenseDomain), payload...)
}

func parseLicenseManifest(data []byte) (licenseManifest, *VerifiedLicense, error) {
	var manifest licenseManifest
	err := decodeLicenseObject(data, &manifest, "customer", "tenant", "edition", "features", "issued_at", "expires_at", "key_id")
	if err != nil {
		return manifest, nil, fmt.Errorf("entitlements: parse license manifest: %w", err)
	}
	if strings.TrimSpace(manifest.Customer) == "" || strings.TrimSpace(manifest.Edition) == "" ||
		manifest.KeyID == "" || strings.TrimSpace(manifest.KeyID) != manifest.KeyID {
		return manifest, nil, fmt.Errorf("entitlements: license requires customer, edition and key_id")
	}

	tenant, err := uuid.Parse(manifest.Tenant)
	if err != nil || tenant == uuid.Nil || tenant.String() != manifest.Tenant {
		return manifest, nil, fmt.Errorf("entitlements: license tenant must be a canonical, nonzero UUID")
	}
	if manifest.IssuedAt.IsZero() {
		return manifest, nil, fmt.Errorf("entitlements: license requires issued_at")
	}
	license := &VerifiedLicense{tenant: tenant, issuedAt: manifest.IssuedAt}
	if manifest.ExpiresAt != nil {
		if !manifest.ExpiresAt.After(manifest.IssuedAt) {
			return manifest, nil, fmt.Errorf("entitlements: license expires_at must be after issued_at")
		}
		license.expiresAt = *manifest.ExpiresAt
	}

	if manifest.Features == nil {
		return manifest, nil, fmt.Errorf("entitlements: license requires a features array")
	}
	license.features = make(map[FeatureKey]struct{}, len(manifest.Features))
	for _, key := range manifest.Features {
		if !key.Valid() {
			return manifest, nil, fmt.Errorf("entitlements: invalid license feature key %q", key)
		}
		if _, exists := license.features[key]; exists {
			return manifest, nil, fmt.Errorf("entitlements: duplicate license feature key %q", key)
		}
		license.features[key] = struct{}{}
	}
	return manifest, license, nil
}

// Exact field names keep the verifier and vendor tool aligned even for JSON
// inputs with duplicate keys or keys which differ only in case.
func decodeLicenseObject(data []byte, target any, fields ...string) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return fmt.Errorf("expected a JSON object")
	}
	seen := make(map[string]struct{}, len(fields))
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		key, ok := token.(string)
		if !ok || !slices.Contains(fields, key) {
			return fmt.Errorf("unknown JSON field %q", token)
		}
		if _, exists := seen[key]; exists {
			return fmt.Errorf("duplicate JSON field %q", key)
		}
		seen[key] = struct{}{}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return err
		}
		if bytes.Equal(value, []byte("null")) {
			return fmt.Errorf("JSON field %q is null", key)
		}
	}
	if _, err := decoder.Token(); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return fmt.Errorf("unexpected data after JSON object")
	}
	return json.Unmarshal(data, target)
}
