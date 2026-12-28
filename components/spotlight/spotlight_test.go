package spotlight

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/iota-uz/go-i18n/v2/i18n"
	"github.com/iota-uz/iota-sdk/pkg/intl"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/language"
)

func TestSpotlight_LocalizesAIModeLabel(t *testing.T) {
	bundle := i18n.NewBundle(language.English)
	bundle.RegisterUnmarshalFunc("json", json.Unmarshal)
	for _, tt := range []struct {
		locale string
		label  string
	}{
		{"en", "AI"},
		{"ru", "ИИ"},
		{"uz", "AI"},
		{"uz-Cyrl", "AI"},
		{"pt-BR", "IA"},
		{"zh", "AI"},
	} {
		t.Run(tt.locale, func(t *testing.T) {
			_, err := bundle.LoadMessageFile("../../modules/core/presentation/locales/" + tt.locale + ".json")
			require.NoError(t, err)
			ctx := intl.WithLocalizer(context.Background(), i18n.NewLocalizer(bundle, tt.locale))
			var html strings.Builder
			require.NoError(t, Spotlight().Render(ctx, &html))
			require.Contains(t, html.String(), "</svg>"+tt.label+"</button>")
		})
	}
	t.Run("custom label", func(t *testing.T) {
		bundle.MustAddMessages(language.Russian, &i18n.Message{ID: "Spotlight.AI.ModeLabel", Other: "Али"})
		ctx := intl.WithLocalizer(context.Background(), i18n.NewLocalizer(bundle, "ru"))
		var html strings.Builder
		require.NoError(t, Spotlight().Render(ctx, &html))
		require.Contains(t, html.String(), "</svg>Али</button>")
	})
}
