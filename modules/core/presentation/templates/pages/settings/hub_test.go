package settings

import (
	"context"
	"testing"

	"github.com/a-h/templ"
	settingsreg "github.com/iota-uz/iota-sdk/pkg/settings"
	"github.com/stretchr/testify/require"
)

func TestHubCardArtwork(t *testing.T) {
	const glyph = `<svg data-test="glyph"></svg>`
	const illustration = `<img src="/spot.svg" alt="">`
	const box = `class="flex items-center justify-center w-10 h-10 shrink-0"`
	const circle = `class="flex items-center justify-center w-10 h-10 shrink-0 rounded-full bg-primary-500/10 text-primary-600"`

	for _, tc := range []struct {
		name         string
		icon         templ.Component
		illustration templ.Component
		want         string
		absent       string
	}{
		{"illustration takes precedence", templ.Raw(glyph), templ.Raw(illustration), "<div " + box + ">" + illustration + "</div>", glyph},
		{"icon keeps tinted circle", templ.Raw(glyph), nil, "<div " + circle + ">" + glyph + "</div>", box},
		{"default gear keeps tinted circle", nil, nil, "<div " + circle + "><svg", box},
	} {
		t.Run(tc.name, func(t *testing.T) {
			html, err := templ.ToGoHTML(context.Background(), hubCard(settingsreg.ResolvedPage{
				Key: "core.users", Name: "Users", Href: "/users", Icon: tc.icon, Illustration: tc.illustration,
			}))
			require.NoError(t, err)
			require.Contains(t, string(html), tc.want)
			require.NotContains(t, string(html), tc.absent)
			if tc.illustration != nil {
				require.NotContains(t, string(html), circle)
			}
		})
	}
}
