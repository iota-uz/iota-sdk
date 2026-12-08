package session

import (
	"crypto/sha256"
	"fmt"
	"strings"
)

const tokenReferencePrefix = "sha256:"

// HashToken always hashes a client credential, including values that look like references.
func HashToken(token string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(token)))
}

func IsTokenReference(token string) bool {
	return strings.HasPrefix(token, tokenReferencePrefix)
}

// TokenReference is a non-authenticating identifier for listing and revocation.
func TokenReference(token string) string {
	if IsTokenReference(token) {
		return token
	}
	return tokenReferencePrefix + HashToken(token)
}

// StoredToken resolves a credential or management reference to its stored hash.
// Authentication must use HashToken instead, so references cannot authenticate.
func StoredToken(token string) string {
	return strings.TrimPrefix(TokenReference(token), tokenReferencePrefix)
}

// WithToken copies session metadata with the credential supplied by a successful lookup.
func WithToken(s Session, token string) Session {
	return New(token, s.UserID(), s.TenantID(), s.IP(), s.UserAgent(),
		WithRestricted(s.IsRestricted()), WithExpiresAt(s.ExpiresAt()), WithCreatedAt(s.CreatedAt()), WithAudience(s.Audience()), WithStatus(s.Status()))
}
