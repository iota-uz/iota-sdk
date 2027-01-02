package rpc

import (
	"context"
	"errors"

	"github.com/iota-uz/iota-sdk/pkg/bichat/domain"
	"github.com/iota-uz/iota-sdk/pkg/bichat/records"
	reporttools "github.com/iota-uz/iota-sdk/pkg/bichat/tools/reporting"
	"github.com/iota-uz/iota-sdk/pkg/reporting"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	"github.com/sirupsen/logrus"
)

type routerOptions struct {
	links   records.Resolver
	reports *reporttools.ReportRecords
}

// RouterOption configures the parts of the chat a host may leave out.
type RouterOption func(*routerOptions)

// WithRecordLinks turns the record numbers of result tables into links. They
// are resolved whenever a table is read, for the user who reads it, so a member
// of a shared chat gets only the links they may open themselves.
func WithRecordLinks(resolver records.Resolver) RouterOption {
	return func(o *routerOptions) { o.links = resolver }
}

// WithReportRecords lets a reader open the records behind report figures.
func WithReportRecords(reports *reporttools.ReportRecords) RouterOption {
	return func(o *routerOptions) { o.reports = reports }
}

// States of ArtifactRecordsResult. A refusal is an answer, not a failure: the
// reader sees a reason instead of an error with a request to try again.
const (
	recordsOK                = "ok"
	recordsForbidden         = "forbidden"
	recordsDefinitionChanged = "definition_changed"
	recordsUnavailable       = "unavailable"
)

// ArtifactRecordsParams points at a figure of a stored table. It carries no
// plan, filter or SQL: the server takes them from the artifact.
type ArtifactRecordsParams struct {
	ID      string `json:"id"`
	Row     int    `json:"row"`
	Measure string `json:"measure"`
}

type ArtifactRecordLink struct {
	Column   string `json:"column"`
	IDColumn string `json:"id_column"`
	Kind     string `json:"kind"`
}

type ArtifactRecordsResult struct {
	Status      string               `json:"status"`
	Columns     []string             `json:"columns"`
	Headers     []string             `json:"headers"`
	ColumnTypes []string             `json:"columnTypes"`
	Rows        [][]any              `json:"rows"`
	RecordLinks []ArtifactRecordLink `json:"recordLinks"`
	RecordURLs  map[string][]string  `json:"recordUrls"`
	// MoneyColumns are the columns with amounts of money.
	MoneyColumns []string `json:"moneyColumns"`
	Count        int      `json:"count"`
	Limit        int      `json:"limit"`
	// Total and Figure are decimal text: they are compared and shown exactly.
	Total   string `json:"total"`
	Figure  string `json:"figure"`
	Matches bool   `json:"matches"`
	Unit    string `json:"unit"`
}

func artifactRecords(ctx context.Context, reports *reporttools.ReportRecords, artifact domain.Artifact, p ArtifactRecordsParams) (ArtifactRecordsResult, error) {
	const op serrors.Op = "bichat.rpc.artifact.records"
	if reports == nil {
		return ArtifactRecordsResult{Status: recordsUnavailable}, nil
	}
	set, err := reports.Open(ctx, artifact.Metadata(), p.Row, p.Measure)
	switch {
	case errors.Is(err, reporttools.ErrRecordsForbidden):
		return ArtifactRecordsResult{Status: recordsForbidden}, nil
	case errors.Is(err, reporting.ErrVersion), errors.Is(err, reporting.ErrUnknownDataset):
		return ArtifactRecordsResult{Status: recordsDefinitionChanged}, nil
	case errors.Is(err, reporting.ErrNoRecords), errors.Is(err, reporting.ErrPlan):
		return ArtifactRecordsResult{Status: recordsUnavailable}, nil
	case err != nil:
		return ArtifactRecordsResult{}, serrors.Wrap(op, err)
	}
	out := ArtifactRecordsResult{
		Status: recordsOK, Columns: set.Columns, Headers: set.Headers, ColumnTypes: set.ColumnTypes, Rows: set.Rows,
		RecordURLs: set.URLs, MoneyColumns: set.Money, Count: set.Count, Limit: set.Limit,
		Total: set.Total.String(), Figure: set.Figure.String(), Matches: set.Matches, Unit: set.Unit,
	}
	for _, link := range set.Links {
		out.RecordLinks = append(out.RecordLinks, ArtifactRecordLink(link))
	}
	return out, nil
}

// withReaderRecords adds what the current user may open. A failure leaves the
// tables readable without links.
func withReaderRecords(ctx context.Context, o routerOptions, artifacts []Artifact, logger *logrus.Logger) []Artifact {
	metadata := make([]map[string]any, len(artifacts))
	for i, artifact := range artifacts {
		metadata[i] = artifact.Metadata
	}
	if o.links != nil {
		linked, err := records.WithURLs(ctx, o.links, metadata)
		if err != nil {
			if logger != nil {
				logger.WithError(err).Warn("bichat: record links are not available")
			}
		} else {
			metadata = linked
		}
	}
	if o.reports != nil {
		metadata = o.reports.WithFigures(ctx, metadata)
	}
	for i := range artifacts {
		artifacts[i].Metadata = metadata[i]
	}
	return artifacts
}
