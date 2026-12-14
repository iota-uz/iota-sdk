package help

import (
	"context"
	"strings"

	"github.com/a-h/templ"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"golang.org/x/text/language"
)

const (
	defaultBasePath = "/help"
	defaultLabel    = "Open help article"
	defaultLabelKey = "Common.OpenHelpArticle"
)

var fallbackHelpLabels = map[string]string{
	"en":      "Open help article",
	"ru":      "Открыть статью справки",
	"uz":      "Yordam maqolasini ochish",
	"uz-cyrl": "Ёрдам мақоласини очиш",
	"pt-br":   "Abrir artigo de ajuda",
	"zh":      "打开帮助文章",
}

func localizedFallbackLabel(locale string) string {
	normalized := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(locale), "_", "-"))
	if normalized == "" {
		return defaultLabel
	}
	if label, ok := fallbackHelpLabels[normalized]; ok {
		return label
	}
	if strings.HasPrefix(normalized, "uz-cyrl") {
		return fallbackHelpLabels["uz-cyrl"]
	}
	if base, _, found := strings.Cut(normalized, "-"); found {
		if label, ok := fallbackHelpLabels[base]; ok {
			return label
		}
	}
	return defaultLabel
}

func defaultHelpArticleLabel(ctx context.Context) string {
	if ctx == nil {
		return defaultLabel
	}
	if pageCtx, ok := composables.TryUsePageCtx(ctx); ok && pageCtx != nil {
		if translated := strings.TrimSpace(pageCtx.TSafe(defaultLabelKey)); translated != "" && translated != defaultLabelKey {
			return translated
		}
		if loc := pageCtx.GetLocale(); loc != language.Und {
			return localizedFallbackLabel(loc.String())
		}
	}
	return defaultLabel
}

// LinkProps configures a contextual Help Center link.
type LinkProps struct {
	Path     string
	BasePath string
	Label    string
	Tooltip  string
	Class    any
	NewTab   bool
	Attrs    templ.Attributes
}

// DocURL resolves a Help Center article path to the route served by the help module.
func DocURL(basePath, path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return resolveBasePath(basePath)
	}
	if strings.HasPrefix(path, "/") || strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return path
	}

	base := strings.TrimRight(resolveBasePath(basePath), "/")
	path = strings.TrimLeft(path, "/")
	if strings.HasPrefix(path, "doc/") {
		return base + "/" + path
	}
	return base + "/doc/" + path
}

func resolveBasePath(basePath string) string {
	basePath = strings.TrimSpace(basePath)
	if basePath == "" {
		return defaultBasePath
	}
	return basePath
}

func resolvedLabel(ctx context.Context, props LinkProps) string {
	if strings.TrimSpace(props.Label) != "" {
		return props.Label
	}
	return defaultHelpArticleLabel(ctx)
}

func resolvedTooltip(ctx context.Context, props LinkProps) string {
	if strings.TrimSpace(props.Tooltip) != "" {
		return props.Tooltip
	}
	return resolvedLabel(ctx, props)
}

func linkAttrs(ctx context.Context, props LinkProps) templ.Attributes {
	attrs := templ.Attributes{
		"x-tooltip.raw": resolvedTooltip(ctx, props),
	}
	if props.NewTab {
		attrs["target"] = "_blank"
		attrs["rel"] = "noopener noreferrer"
	}
	for key, value := range props.Attrs {
		attrs[key] = value
	}
	return attrs
}

func linkClass(props LinkProps) templ.CSSClasses {
	return withClass("inline-flex size-6 shrink-0 items-center justify-center rounded-full border border-default bg-white text-gray-500 shadow-sm transition-colors hover:border-brand hover:bg-blue-50 hover:text-blue-600 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-blue-500 focus-visible:ring-offset-2", props.Class)
}
