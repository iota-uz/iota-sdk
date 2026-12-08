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

// TokenReference is a non-authenticating identifier for listing and revocation.
func TokenReference(token string) string {
	if strings.HasPrefix(token, tokenReferencePrefix) {
		return token
	}
	return tokenReferencePrefix + HashToken(token)
}

func StoredToken(token string) string {
	return strings.TrimPrefix(TokenReference(token), tokenReferencePrefix)
}

func WithToken(s Session, token string) Session {
	return New(token, s.UserID(), s.TenantID(), s.IP(), s.UserAgent(),
		WithExpiresAt(s.ExpiresAt()), WithCreatedAt(s.CreatedAt()), WithAudience(s.Audience()), WithStatus(s.Status()))
}
