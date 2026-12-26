package rpc

import (
	"context"

	"github.com/iota-uz/iota-sdk/pkg/bichat/records"
	"github.com/sirupsen/logrus"
)

type routerOptions struct {
	links records.Resolver
}

// RouterOption configures the parts of the chat a host may leave out.
type RouterOption func(*routerOptions)

// WithRecordLinks turns the record numbers of result tables into links. They
// are resolved whenever a table is read, for the user who reads it, so a member
// of a shared chat gets only the links they may open themselves.
func WithRecordLinks(resolver records.Resolver) RouterOption {
	return func(o *routerOptions) { o.links = resolver }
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
	for i := range artifacts {
		artifacts[i].Metadata = metadata[i]
	}
	return artifacts
}
