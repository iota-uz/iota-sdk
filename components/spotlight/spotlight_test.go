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
	newBundle := func(t *testing.T, locale string) *i18n.Bundle {
		t.Helper()
		bundle := i18n.NewBundle(language.English)
		bundle.RegisterUnmarshalFunc("json", json.Unmarshal)
		_, err := bundle.LoadMessageFile("../../modules/core/presentation/locales/" + locale + ".json")
		require.NoError(t, err)
		return bundle
	}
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
			bundle := newBundle(t, tt.locale)
			ctx := intl.WithLocalizer(context.Background(), i18n.NewLocalizer(bundle, tt.locale))
			var html strings.Builder
			require.NoError(t, Spotlight().Render(ctx, &html))
			require.Contains(t, html.String(), "</svg>"+tt.label+"</button>")
		})
	}
	t.Run("custom label", func(t *testing.T) {
		bundle := newBundle(t, "ru")
		bundle.MustAddMessages(language.Russian, &i18n.Message{ID: "Spotlight.AI.ModeLabel", Other: "Али"})
		ctx := intl.WithLocalizer(context.Background(), i18n.NewLocalizer(bundle, "ru"))
		var html strings.Builder
		require.NoError(t, Spotlight().Render(ctx, &html))
		require.Contains(t, html.String(), "</svg>Али</button>")
	})
}
