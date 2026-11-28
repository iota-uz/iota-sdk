package graph

import (
	"context"

	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
)

// uploadRejectionError is a refused upload as a GraphQL error whose
// extensions carry upload.RejectionCode and the reason.
func uploadRejectionError(ctx context.Context, rejection *upload.RejectionError) *gqlerror.Error {
	return &gqlerror.Error{
		Message: rejection.Message(ctx),
		Extensions: map[string]interface{}{
			"code":   upload.RejectionCode,
			"reason": string(rejection.Reason),
		},
	}
}
