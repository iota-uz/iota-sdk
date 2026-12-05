package automations

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// /settings/notifications leads to the section only when the graphs pages are mounted (their own bundle,
// not the integrations page's) and the section's service exists.
func TestNotificationGraphsPageNeedsTheMountedSection(t *testing.T) {
	assert.Nil(t, notificationGraphsPage(false, true, ""), "the graphs bundle failed: the section is not mounted")
	assert.Nil(t, notificationGraphsPage(true, false, ""), "no notification stack: no section")
	page := notificationGraphsPage(true, true, "")
	require.NotNil(t, page)
	assert.Equal(t, "/automations/notifications", page.Path)
	assert.Equal(t, "/flows/notifications", notificationGraphsPage(true, true, "/flows").Path)
}
