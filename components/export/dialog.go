package export

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"

	"github.com/a-h/templ"

	"github.com/iota-uz/iota-sdk/components/base/button"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

// Query parameters an export window sends next to the filters of the register
// and "format".
const (
	// ParamColumns repeats once per chosen column, in the order of
	// DialogProps.Columns.
	ParamColumns = "ExportColumns"
	// ParamColumnsMode is ColumnsModeSelected when the user chose columns; it
	// tells "no parameter" (every column) from "nothing chosen".
	ParamColumnsMode    = "ExportColumnsMode"
	ColumnsModeSelected = "selected"
)

// ErrNoColumns reports an export request that chose none of the columns the
// register offers.
var ErrNoColumns = errors.New("export: no known column selected")

// Column is one column offered by the export window.
type Column struct {
	Key   string
	Label string
	// Unselected leaves the column unchecked until the user picks it.
	Unselected bool
}

// SelectedColumns returns the keys of offered chosen in r, in offered order.
// Every column is returned when the request carries no choice; unknown keys
// are ignored.
func SelectedColumns(r *http.Request, offered []Column) ([]string, error) {
	query := r.URL.Query()
	chosen, present := query[ParamColumns]
	all := !present && query.Get(ParamColumnsMode) != ColumnsModeSelected
	keys := make([]string, 0, len(offered))
	for _, column := range offered {
		if all || slices.Contains(chosen, column.Key) {
			keys = append(keys, column.Key)
		}
	}
	if len(keys) == 0 && len(offered) > 0 {
		return nil, ErrNoColumns
	}
	return keys, nil
}

// WriteRowCount answers DialogProps.CountURL: how many rows the current
// filters put into the file.
func WriteRowCount(w http.ResponseWriter, count int64) error {
	return writeJSON(w, map[string]int64{"count": count})
}

// DialogProps configure Dialog.
type DialogProps struct {
	// ID names the register. It scopes the element ids and the remembered
	// choice, so it must be stable and unique among the registers.
	ID string
	// UserKey separates the remembered choices of people who share a browser;
	// by default the id of the signed-in user.
	UserKey string
	// Formats are offered in this order; the first one is the default.
	Formats []ExportFormat
	// Columns are the columns the user may choose; without them the window
	// does not show the block.
	Columns []Column
	// URL receives the filters, the format and the columns as a query: a GET
	// that answers with the file, or with Background a POST that queues an
	// export and answers with RenderJob.
	URL        string
	Background bool
	// JobsURL lists the user's exports (RenderJobs); it adds the "My exports"
	// view to the window.
	JobsURL string
	// CountURL answers a GET that carries the current filters with
	// WriteRowCount. Without it the window does not show the number of rows.
	CountURL string
	// ParamsFormID is the filter form; by default the form around the dialog.
	ParamsFormID string
	// Label is "Export" in the user's language when empty.
	Label string
	// Size of the button; SizeSM by default, as in a register toolbar.
	Size  button.Size
	Class string
	// Attrs are added to the button.
	Attrs templ.Attributes
}

type dialogColumn struct {
	Key      string `json:"key"`
	Selected bool   `json:"selected"`
}

type dialogConfig struct {
	ID         string         `json:"id"`
	User       string         `json:"user"`
	URL        string         `json:"url"`
	Background bool           `json:"background"`
	JobsURL    string         `json:"jobsUrl"`
	CountURL   string         `json:"countUrl"`
	FormID     string         `json:"formId"`
	Formats    []string       `json:"formats"`
	Columns    []dialogColumn `json:"columns"`
}

func (p DialogProps) config(ctx context.Context) dialogConfig {
	cfg := dialogConfig{
		ID:         p.ID,
		User:       p.UserKey,
		URL:        p.URL,
		Background: p.Background,
		JobsURL:    p.JobsURL,
		CountURL:   p.CountURL,
		FormID:     p.ParamsFormID,
		Formats:    make([]string, 0, len(p.Formats)),
		Columns:    make([]dialogColumn, 0, len(p.Columns)),
	}
	if cfg.User == "" {
		if u, err := composables.UseUser(ctx); err == nil && u != nil {
			cfg.User = strconv.FormatUint(uint64(u.ID()), 10)
		}
	}
	for _, format := range p.Formats {
		cfg.Formats = append(cfg.Formats, GetExportFormatString(format))
	}
	for _, column := range p.Columns {
		cfg.Columns = append(cfg.Columns, dialogColumn{Key: column.Key, Selected: !column.Unselected})
	}
	return cfg
}

func (p DialogProps) size() button.Size {
	if p.Size == 0 {
		return button.SizeSM
	}
	return p.Size
}

func (p DialogProps) triggerAttrs(label string) templ.Attributes {
	attrs := templ.Attributes{
		"title":         label,
		"type":          "button",
		"@click":        "show()",
		"aria-haspopup": "dialog",
		"data-test-id":  "export-open",
	}
	for k, v := range p.Attrs {
		attrs[k] = v
	}
	return attrs
}

// JobStatus is the state of a background export.
type JobStatus string

const (
	JobPending JobStatus = "pending"
	JobRunning JobStatus = "running"
	JobReady   JobStatus = "ready"
	JobFailed  JobStatus = "failed"
)

// Job is a background export as the user sees it. RenderJob and RenderJobs
// write it as a card for the templ window and as JSON for the solid-ui one.
type Job struct {
	ID       string    `json:"id"`
	FileName string    `json:"fileName"`
	Status   JobStatus `json:"status"`
	// CreatedAt is the formatted time of the request.
	CreatedAt string `json:"createdAt,omitempty"`
	// Rows is the number of rows in the file, once known.
	Rows *int64 `json:"rows,omitempty"`
	// Error tells the user why the export failed.
	Error string `json:"error,omitempty"`
	// StatusURL answers a GET with RenderJob; a job in progress is polled.
	StatusURL string `json:"statusUrl"`
	// DownloadURL returns the file of a ready job.
	DownloadURL string `json:"downloadUrl,omitempty"`
}

func (j Job) inProgress() bool {
	return j.Status == JobPending || j.Status == JobRunning
}

// paramCard marks the status requests of a card in the corner of the page, so
// its answers keep the close button and start the download.
const (
	paramCard    = "card"
	cardFloating = "floating"
)

// RenderJob answers the POST that queues an export and the GET of a job's
// status.
func RenderJob(w http.ResponseWriter, r *http.Request, job Job) error {
	if wantsJSON(r) {
		return writeJSON(w, job)
	}
	floating := r.Method == http.MethodPost || r.URL.Query().Get(paramCard) == cardFloating
	return renderHTML(w, r, jobCard(job, floating))
}

// RenderJobs answers DialogProps.JobsURL, newest job first.
func RenderJobs(w http.ResponseWriter, r *http.Request, jobs []Job) error {
	if wantsJSON(r) {
		if jobs == nil {
			jobs = []Job{}
		}
		return writeJSON(w, jobs)
	}
	return renderHTML(w, r, jobList(jobs))
}

func wantsJSON(r *http.Request) bool {
	return r.Header.Get("Accept") == "application/json"
}

func renderHTML(w http.ResponseWriter, r *http.Request, component templ.Component) error {
	const op serrors.Op = "export.renderHTML"
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := component.Render(r.Context(), w); err != nil {
		return serrors.Wrap(op, err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, value any) error {
	const op serrors.Op = "export.writeJSON"
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err := json.NewEncoder(w).Encode(value); err != nil {
		return serrors.Wrap(op, err)
	}
	return nil
}
