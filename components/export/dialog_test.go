package export

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSelectedColumns(t *testing.T) {
	t.Parallel()
	offered := []Column{{Key: "number"}, {Key: "client"}, {Key: "note", Unselected: true}}
	tests := []struct {
		name  string
		query string
		want  []string
		err   error
	}{
		{name: "no choice is every column", query: "", want: []string{"number", "client", "note"}},
		{name: "offered order, unknown ignored", query: "ExportColumnsMode=selected&ExportColumns=note&ExportColumns=password&ExportColumns=number", want: []string{"number", "note"}},
		{name: "nothing chosen", query: "ExportColumnsMode=selected", err: ErrNoColumns},
		{name: "only unknown", query: "ExportColumns=password", err: ErrNoColumns},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := SelectedColumns(httptest.NewRequest(http.MethodGet, "/export?"+tt.query, nil), offered)
			require.ErrorIs(t, err, tt.err)
			assert.Equal(t, tt.want, got)
		})
	}

	got, err := SelectedColumns(httptest.NewRequest(http.MethodGet, "/export?ExportColumnsMode=selected", nil), nil)
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestRenderJob(t *testing.T) {
	t.Parallel()
	rows := int64(12)
	ready := Job{ID: "1", FileName: "a.xlsx", Status: JobReady, Rows: &rows, StatusURL: "/exports/1", DownloadURL: "/exports/1/file"}

	asJSON := httptest.NewRequest(http.MethodGet, "/exports/1", nil)
	asJSON.Header.Set("Accept", "application/json")
	w := httptest.NewRecorder()
	require.NoError(t, RenderJob(w, asJSON, ready))
	assert.JSONEq(t, `{"id":"1","fileName":"a.xlsx","status":"ready","rows":12,"statusUrl":"/exports/1","downloadUrl":"/exports/1/file"}`, w.Body.String())

	w = httptest.NewRecorder()
	require.NoError(t, RenderJobs(w, asJSON, nil))
	assert.JSONEq(t, `[]`, w.Body.String())

	w = httptest.NewRecorder()
	require.NoError(t, RenderJob(w, httptest.NewRequest(http.MethodPost, "/exports", nil), Job{ID: "1", FileName: "<b>.xlsx", Status: JobPending, StatusURL: "/exports/1"}))
	assert.Contains(t, w.Body.String(), "card=floating", "a queued export keeps polling as a floating card")
	assert.Contains(t, w.Body.String(), "&lt;b&gt;.xlsx")

	w = httptest.NewRecorder()
	require.NoError(t, RenderJob(w, httptest.NewRequest(http.MethodGet, "/exports/1?card=floating", nil), ready))
	assert.NotContains(t, w.Body.String(), "hx-get", "a finished export is not polled")
	assert.Contains(t, w.Body.String(), "/exports/1/file")
}

func TestDialog(t *testing.T) {
	t.Parallel()
	props := DialogProps{ID: "policies", Formats: []ExportFormat{ExportFormatExcel, ExportFormatCSV}, Columns: []Column{{Key: "number", Label: "Number"}, {Key: "note", Label: "Note", Unselected: true}}, URL: "/export"}

	cfg, err := json.Marshal(props.config(context.Background()))
	require.NoError(t, err)
	assert.JSONEq(t, `{"id":"policies","user":"","url":"/export","background":false,"jobsUrl":"","countUrl":"","formId":"","formats":["excel","csv"],"columns":[{"key":"number","selected":true},{"key":"note","selected":false}]}`, string(cfg))

	var html bytes.Buffer
	require.NoError(t, Dialog(props).Render(context.Background(), &html))
	assert.Contains(t, html.String(), "Number")
	assert.Contains(t, html.String(), "Select all")

	html.Reset()
	props.Columns = nil
	require.NoError(t, Dialog(props).Render(context.Background(), &html))
	assert.NotContains(t, html.String(), "Select all")
}
