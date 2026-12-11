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
		Series: []Series{{Name: label, Data: []any{12}}},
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
		"chart":{"type":"bar","toolbar":{"show":false},"events":{"dataPointSelection":{"$iotaChartCallback":["reports.drilldown",42,"</script><quoted \"label\">"]}}},
		"series":[{"name":"</script><quoted \"label\">","data":[12]}],
		"xaxis":{},
		"yaxis":[],
		"responsive":[{"breakpoint":500,"options":{"yaxis":[{"labels":{"formatter":{"$iotaChartLegacy":0}}}]}}]
	}`, data)
	require.Equal(t, "[("+raw+")\n]", string(legacy))
	require.NotContains(t, data, "</script>")
}
