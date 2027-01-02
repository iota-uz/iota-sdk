package user_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
)

func TestSetPassword_HashCost(t *testing.T) {
	t.Parallel()
	ann := user.New("Ann", "Lee", internet.MustParseEmail("ann@example.com"), user.UILanguageEN)
	u, err := ann.SetPassword("permanent-pass")
	require.NoError(t, err)
	cost, err := bcrypt.Cost([]byte(u.Password()))
	require.NoError(t, err)
	require.GreaterOrEqual(t, cost, 12)
	require.True(t, u.CheckPassword("permanent-pass"))

	// A hash stored before the change.
	old, err := bcrypt.GenerateFromPassword([]byte("permanent-pass"), 10)
	require.NoError(t, err)
	require.True(t, ann.SetPasswordUnsafe(string(old)).CheckPassword("permanent-pass"))
}
