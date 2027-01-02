package charts

import (
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/require"
)

func TestChartOptionsCallbackEncoding(t *testing.T) {
	t.Parallel()

	const label = `</script><quoted "label">`
	const raw = `function(value) { return value * 2; }`
	options := ChartOptions{
		Chart: ChartConfig{
			Type: BarChartType,
			Events: &ChartEvents{
				DataPointSelection: Callback("reports.drilldown", 42, label),
			},
		},
		Series: []Series{{Name: label, Data: []any{
			map[string]any{"x": "April", "y": 12, "$iotaChartCallback": []string{"count"}, "$iotaChartLegacy": "metadata"},
		}}},
		Responsive: []ResponsiveBreakpoint{{
			Breakpoint: 500,
			Options: ResponsiveOptions{
				YAxis: []YAxisConfig{{Labels: &YAxisLabelsConfig{Formatter: templ.JSExpression(raw)}}},
			},
		}},
	}
	data, legacy, err := chartOptions(options)
	require.NoError(t, err)
	require.JSONEq(t, `{
		"options":{
			"chart":{"type":"bar","toolbar":{"show":false},"events":{"dataPointSelection":null}},
			"series":[{"name":"</script><quoted \"label\">","data":[{"x":"April","y":12,"$iotaChartCallback":["count"],"$iotaChartLegacy":"metadata"}]}],
			"xaxis":{},
			"yaxis":[],
			"responsive":[{"breakpoint":500,"options":{"yaxis":[{"labels":{"formatter":null}}]}}]
		},
		"callbacks":[{"path":["chart","events","dataPointSelection"],"reference":["reports.drilldown",42,"</script><quoted \"label\">"]}],
		"legacy":[["responsive","0","options","yaxis","0","labels","formatter"]]
	}`, data)
	require.Equal(t, "[("+raw+")\n]", string(legacy))
	require.NotContains(t, data, "</script>")
}
