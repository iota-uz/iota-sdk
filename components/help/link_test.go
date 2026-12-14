package help

import (
	"bytes"
	"context"
	"net/url"
	"testing"

	"github.com/iota-uz/go-i18n/v2/i18n"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/types"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/language"
)

type localeTestPageCtx struct {
	locale language.Tag
	tr     map[string]string
}

func (p localeTestPageCtx) T(key string, _ ...map[string]interface{}) string {
	if v, ok := p.tr[key]; ok {
		return v
	}
	return key
}
func (p localeTestPageCtx) TSafe(key string, args ...map[string]interface{}) string {
	return p.T(key, args...)
}
func (p localeTestPageCtx) Namespace(string) types.PageContext { return p }
func (p localeTestPageCtx) ToJSLocale() string                 { return p.locale.String() }
func (p localeTestPageCtx) GetLocale() language.Tag            { return p.locale }
func (p localeTestPageCtx) GetURL() *url.URL                   { return &url.URL{Path: "/"} }
func (p localeTestPageCtx) GetLocalizer() *i18n.Localizer      { return nil }

func TestDocURL(t *testing.T) {
	tests := []struct {
		name     string
		basePath string
		path     string
		want     string
	}{
		{
			name: "default base",
			path: "modules/crm.md",
			want: "/help/doc/modules/crm.md",
		},
		{
			name:     "custom base",
			basePath: "/support",
			path:     "modules/crm.md",
			want:     "/support/doc/modules/crm.md",
		},
		{
			name: "doc-prefixed path",
			path: "doc/modules/crm.md",
			want: "/help/doc/modules/crm.md",
		},
		{
			name: "absolute local path",
			path: "/help/doc/modules/crm.md",
			want: "/help/doc/modules/crm.md",
		},
		{
			name: "absolute external path",
			path: "https://example.com/help",
			want: "https://example.com/help",
		},
		{
			name: "empty path",
			want: "/help",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, DocURL(tt.basePath, tt.path))
		})
	}
}

func TestLink_Render(t *testing.T) {
	var buf bytes.Buffer
	err := Link(LinkProps{
		Path:    "granite/osago/policy-issue.md",
		Label:   "Open OSAGO policy issuing help",
		Tooltip: "Read policy issuing guidance",
		NewTab:  true,
	}).Render(context.Background(), &buf)
	require.NoError(t, err)

	html := buf.String()
	require.Contains(t, html, `href="/help/doc/granite/osago/policy-issue.md"`)
	require.Contains(t, html, `aria-label="Open OSAGO policy issuing help"`)
	require.Contains(t, html, `x-tooltip.raw="Read policy issuing guidance"`)
	require.Contains(t, html, `target="_blank"`)
	require.Contains(t, html, `rel="noopener noreferrer"`)
}

func TestLinkAndContext_LocalizedDefaultLabel(t *testing.T) {
	cases := []struct {
		name   string
		locale language.Tag
		tr     map[string]string
		want   string
	}{
		{name: "ru fallback", locale: language.Russian, want: "Открыть статью справки"},
		{name: "en fallback", locale: language.English, want: "Open help article"},
		{name: "uz fallback", locale: language.MustParse("uz"), want: "Yordam maqolasini ochish"},
		{name: "uz-Cyrl fallback", locale: language.MustParse("uz-Cyrl"), want: "Ёрдам мақоласини очиш"},
		{name: "pt-BR fallback", locale: language.MustParse("pt-BR"), want: "Abrir artigo de ajuda"},
		{name: "pt-BR extension fallback", locale: language.MustParse("pt-BR-u-nu-latn"), want: "Abrir artigo de ajuda"},
		{name: "from PageCtx translation", locale: language.Russian, tr: map[string]string{"Common.OpenHelpArticle": "Справка по разделу"}, want: "Справка по разделу"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := composables.WithPageCtx(context.Background(), localeTestPageCtx{locale: tc.locale, tr: tc.tr})
			var linkBuf bytes.Buffer
			require.NoError(t, Link(LinkProps{Path: "claims.md"}).Render(ctx, &linkBuf))
			require.Contains(t, linkBuf.String(), `aria-label="`+tc.want+`"`)
			require.Contains(t, linkBuf.String(), `x-tooltip.raw="`+tc.want+`"`)

			var ctxBuf bytes.Buffer
			require.NoError(t, Context(ContextProps{Title: "Claims"}).Render(ctx, &ctxBuf))
			require.Contains(t, ctxBuf.String(), `aria-label="`+tc.want+`"`)
		})
	}
}
