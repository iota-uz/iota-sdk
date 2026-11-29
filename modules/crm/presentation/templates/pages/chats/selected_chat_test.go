package chatsui

import (
	"bytes"
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/iota-uz/go-i18n/v2/i18n"
	"github.com/iota-uz/iota-sdk/modules/crm/presentation/viewmodels"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/types"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/language"
)

// htmx swaps the selected chat in as a fragment rendered by its own request,
// whose nonce the page policy does not allow: the fragment must not depend on
// an inline script.
func TestSelectedChat_FragmentNeedsNoInlineScript(t *testing.T) {
	t.Parallel()
	bundle := i18n.NewBundle(language.English)
	bundle.RegisterUnmarshalFunc("json", json.Unmarshal)
	for _, file := range []string{"../../../locales/en.json", "../../../../../core/presentation/locales/en.json"} {
		data, err := os.ReadFile(file)
		require.NoError(t, err)
		_, err = bundle.ParseMessageFileBytes(data, "en.json")
		require.NoError(t, err)
	}
	ctx := composables.WithPageCtx(templ.WithNonce(t.Context(), "fragment-nonce"),
		types.NewPageContext(language.English, &url.URL{Path: "/crm/chats"}, i18n.NewLocalizer(bundle, "en")))

	var buf bytes.Buffer
	require.NoError(t, SelectedChat(SelectedChatProps{
		BaseURL:    "/crm/chats",
		ClientsURL: "/crm/clients",
		Chat:       &viewmodels.Chat{ID: "1", Client: &viewmodels.Client{ID: "2"}},
		Templates:  []*viewmodels.MessageTemplate{{ID: "3", Template: `Hello "there" </script>`}},
	}).Render(ctx, &buf))
	html := buf.String()
	require.NotContains(t, html, "<script")
	require.NotContains(t, html, "fragment-nonce")
	require.Contains(t, html, `data-template="Hello &#34;there&#34; &lt;/script&gt;"`)
	require.Equal(t, 2, strings.Count(html, UseTemplateEvent), "a button dispatches it and the input listens for it")
}
