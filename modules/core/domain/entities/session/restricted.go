package session

import (
	"errors"
	"strings"
)

// RestrictedTokenPrefix reserves a namespace disjoint from ordinary session tokens.
const RestrictedTokenPrefix = "restricted."

var ErrRestrictedSession = errors.New("restricted browser session")

func IsRestrictedToken(token string) bool {
	return strings.HasPrefix(token, RestrictedTokenPrefix)
}
