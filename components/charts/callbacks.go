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

func chartOptions(options ChartOptions) (string, templ.JSExpression, error) {
	var legacy []string
	data, err := js.ToJSON(options, func(expr string) (json.RawMessage, error) {
		if ref, ok := strings.CutPrefix(expr, callbackPrefix); ok {
			if ref, ok := strings.CutSuffix(ref, ")"); ok && json.Valid([]byte(ref)) {
				return json.Marshal(struct {
					Callback json.RawMessage `json:"$iotaChartCallback"`
				}{json.RawMessage(ref)})
			}
		}

		index := len(legacy)
		legacy = append(legacy, "("+expr+")")
		return json.Marshal(struct {
			Index int `json:"$iotaChartLegacy"`
		}{index})
	})
	if err != nil {
		return "", "", err
	}
	if len(legacy) == 0 {
		return data, "", nil
	}
	return data, templ.JSExpression("[" + strings.Join(legacy, ",\n") + "\n]"), nil
}
