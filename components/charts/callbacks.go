package charts

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/a-h/templ"
	"github.com/iota-uz/iota-sdk/pkg/js"
)

const callbackPrefix = "window.iotaCharts.callback("

// Callback references a callback factory registered by the chart runtime or by
// an application script. Arguments are JSON data passed to the factory.
func Callback(name string, args ...any) templ.JSExpression {
	ref, err := json.Marshal(append([]any{name}, args...))
	if err != nil {
		panic(fmt.Errorf("charts.Callback: %w", err))
	}
	return templ.JSExpression(callbackPrefix + string(ref) + ")")
}

type chartCallback struct {
	Path      []string        `json:"path"`
	Reference json.RawMessage `json:"reference"`
}

type chartPayload struct {
	Options   json.RawMessage `json:"options"`
	Callbacks []chartCallback `json:"callbacks,omitempty"`
	Legacy    [][]string      `json:"legacy,omitempty"`
}

func chartOptions(options ChartOptions) (string, templ.JSExpression, error) {
	var payload chartPayload
	var legacy []string
	data, err := js.ToJSON(options, func(path []string, expr string) (json.RawMessage, error) {
		if ref, ok := strings.CutPrefix(expr, callbackPrefix); ok {
			if ref, ok := strings.CutSuffix(ref, ")"); ok && strings.HasPrefix(ref, "[") && json.Valid([]byte(ref)) {
				payload.Callbacks = append(payload.Callbacks, chartCallback{Path: path, Reference: json.RawMessage(ref)})
				return json.RawMessage("null"), nil
			}
		}

		payload.Legacy = append(payload.Legacy, path)
		legacy = append(legacy, "("+expr+")")
		return json.RawMessage("null"), nil
	})
	if err != nil {
		return "", "", err
	}
	payload.Options = json.RawMessage(data)
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", "", err
	}
	if len(legacy) == 0 {
		return string(encoded), "", nil
	}
	return string(encoded), templ.JSExpression("[" + strings.Join(legacy, ",\n") + "\n]"), nil
}
