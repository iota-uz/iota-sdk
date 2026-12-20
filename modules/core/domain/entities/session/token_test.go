package session

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestSessionCredentialsNeverInferReferences(t *testing.T) {
	for _, credential := range []string{"ordinary", "sha256:legacy", "sha256:" + strings.Repeat("a", 64), TokenReference("other-credential")} {
		t.Run(credential, func(t *testing.T) {
			reference := TokenReference(credential)
			require.Equal(t, "sha256:"+HashToken(credential), reference)
			require.Equal(t, HashToken(credential), StoredToken(credential))
			hash, err := ReferenceHash(reference)
			require.NoError(t, err)
			require.Equal(t, HashToken(credential), hash)
			authenticated := New(credential, 1, uuid.New(), "", "", WithRestricted(true))
			require.True(t, authenticated.HasCredential())
			require.Equal(t, reference, authenticated.Reference())
			listed := New(reference, 1, authenticated.TenantID(), "", "", WithReference(reference), WithRestricted(true))
			require.False(t, listed.HasCredential())
			require.Equal(t, reference, listed.Reference())
			restored := WithToken(listed, credential)
			require.True(t, restored.HasCredential())
			require.Equal(t, credential, restored.Token())
			require.Equal(t, reference, restored.Reference())
			require.True(t, restored.IsRestricted())
		})
	}
	for _, invalid := range []string{"credential", "sha256:legacy", "sha256:" + strings.Repeat("g", 64)} {
		_, err := ReferenceHash(invalid)
		require.ErrorIs(t, err, ErrInvalidReference)
	}
}
