package account

import (
	"context"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
	"github.com/iota-uz/go-i18n/v2/i18n"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/language"
)

func TestNotificationChannelRow(t *testing.T) {
	bundle := i18n.NewBundle(language.English)
	require.NoError(t, bundle.AddMessages(language.English,
		&i18n.Message{ID: "Account.Notifications.NeedsLink", Other: "Connect {{.Channel}} first"},
		&i18n.Message{ID: "Account.Notifications.Errors.Toggle", Other: "Unable to save"},
	))
	ctx := composables.WithPageCtx(context.Background(), types.NewPageContext(language.English, nil, i18n.NewLocalizer(bundle)))

	for _, tt := range []struct {
		name     string
		channel  NotificationChannel
		checked  bool
		disabled bool
	}{
		{
			name:     "unlinked with enabled preference",
			channel:  NotificationChannel{Channel: "telegram", Label: "Telegram", Linked: true, Enabled: true},
			disabled: true,
		},
		{
			name:    "linked with enabled preference",
			channel: NotificationChannel{Channel: "telegram", Label: "Telegram", Linked: true, HasAddress: true, Enabled: true},
			checked: true,
		},
		{
			name:    "linked with disabled preference",
			channel: NotificationChannel{Channel: "telegram", Label: "Telegram", Linked: true, HasAddress: true},
		},
		{
			name:    "channel requiring no link",
			channel: NotificationChannel{Channel: "in_app", Label: "In-app", Enabled: true},
			checked: true,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var html strings.Builder
			require.NoError(t, notificationChannelRow(tt.channel).Render(ctx, &html))
			doc, err := goquery.NewDocumentFromReader(strings.NewReader(html.String()))
			require.NoError(t, err)
			toggle := doc.Find(`input[role="switch"]`)
			require.Equal(t, 1, toggle.Length())
			assert.Equal(t, tt.checked, toggle.Is("[checked]"))
			assert.Equal(t, tt.disabled, toggle.Is("[disabled]"))
			assert.Equal(t, tt.disabled, strings.Contains(doc.Text(), "Connect Telegram first"))
		})
	}
}
