package rbac_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/rbac"
)

func TestAccessLevels_LinksBothSetsToTheSection(t *testing.T) {
	t.Parallel()

	sets := rbac.AccessLevels(
		rbac.PermissionSection{Key: "ali", Label: "Sections.Ali"},
		rbac.PermissionSet{Key: "ali_view"},
		rbac.PermissionSet{Key: "ali_manage"},
	)

	require.Len(t, sets, 2)
	assert.Equal(t, "ali_view", sets[0].Key)
	assert.Equal(t, rbac.AccessView, sets[0].Level)
	assert.Equal(t, "ali_manage", sets[1].Key)
	assert.Equal(t, rbac.AccessManage, sets[1].Level)
	assert.Equal(t, "ali", sets[0].Section.Key)
	assert.Equal(t, sets[0].Section, sets[1].Section)
}
