package integrations

import (
	"html/template"
	"net/http"
	"net/url"

	"github.com/a-h/templ"

	"github.com/iota-uz/iota-sdk/pkg/intl"
	"github.com/iota-uz/iota-sdk/pkg/listext"
)

var oauthReceiptPage = template.Must(template.New("oauth-receipt").Parse(`<!doctype html>
<html lang="{{.Language}}">
<head><meta charset="utf-8"><title>{{.Message}}</title></head>
<body data-receipt="{{.Receipt}}" data-connected-id="{{.ConnectedID}}" data-error="{{.Error}}">
<p>{{.Message}}</p>
<script nonce="{{.Nonce}}">
const {receipt, connectedId, error} = document.body.dataset;
if (receipt && (connectedId || error) && typeof BroadcastChannel !== 'undefined') {
  const channel = new BroadcastChannel('automations.oauth.' + receipt);
  channel.postMessage(connectedId ? {connectedId} : {error});
  channel.close();
}
</script>
</body>
</html>`))

func (c *Controller) serveOAuthReceipt(w http.ResponseWriter, r *http.Request, receipt string, params url.Values) {
	ctx := r.Context()
	code := params.Get("oauth_error")
	message := intl.TWithDefault(ctx, "Automations.Integrations.OAuth.Connected", "The account is connected.")
	if code != "" {
		message = intl.TWithDefault(ctx, "Automations.Integrations.OAuth."+code, "Sign-in failed.")
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if err := oauthReceiptPage.Execute(w, struct {
		Language, Message, Receipt, ConnectedID, Error, Nonce string
	}{listext.LangFromContext(ctx), message, receipt, params.Get("connected"), code, templ.GetNonce(ctx)}); err != nil {
		c.log.ErrorContext(ctx, "automations: render OAuth receipt", "error", err)
	}
}
