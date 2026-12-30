package session

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

const tokenReferencePrefix = "sha256:"

var (
	ErrInvalidReference      = errors.New("invalid session reference")
	ErrCredentialUnavailable = errors.New("session has no client credential")
)

// HashToken always hashes the entire client credential, regardless of its contents.
func HashToken(token string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(token)))
}

// TokenReference derives a management reference from a client credential.
func TokenReference(token string) string { return tokenReferencePrefix + HashToken(token) }

// ReferenceHash validates and decodes a management reference, never a credential.
func ReferenceHash(reference string) (string, error) {
	if !strings.HasPrefix(reference, tokenReferencePrefix) {
		return "", ErrInvalidReference
	}
	hash := strings.TrimPrefix(reference, tokenReferencePrefix)
	if len(hash) != sha256.Size*2 || hash != strings.ToLower(hash) {
		return "", ErrInvalidReference
	}
	if _, err := hex.DecodeString(hash); err != nil {
		return "", ErrInvalidReference
	}
	return hash, nil
}

// StoredToken hashes a client credential. Management references use ReferenceHash.
func StoredToken(token string) string { return HashToken(token) }

// WithToken restores the credential supplied by a successful authentication lookup.
func WithToken(s Session, token string) Session {
	return New(token, s.UserID(), s.TenantID(), s.IP(), s.UserAgent(),
		WithRestricted(s.IsRestricted()), WithExpiresAt(s.ExpiresAt()), WithCreatedAt(s.CreatedAt()),
		WithLastActivityAt(LastActivityAt(s)), WithAudience(s.Audience()), WithStatus(s.Status()))
}
