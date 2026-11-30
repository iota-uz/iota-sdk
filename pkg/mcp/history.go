package mcp

import (
	"context"

	"github.com/google/uuid"

	"github.com/iota-uz/iota-sdk/modules/logging/domain/aggregates/businessevent"
	"github.com/iota-uz/iota-sdk/modules/logging/history"
)

// EnsureHistoryExecution attaches a trusted history.Execution to ctx when one
// is not already present, deriving channel, request ID, and client ID from the
// authenticated Principal and request context. Actor stays nil so the
// authenticated account remains the actor.
func EnsureHistoryExecution(ctx context.Context, p Principal) context.Context {
	if _, ok := history.UseExecution(ctx); ok {
		return ctx
	}
	ch := businessevent.ChannelMCP
	if c := businessevent.Channel(p.Channel); c.Valid() {
		ch = c
	}
	reqID := RequestIDFrom(ctx)
	opID := reqID
	if opID == "" {
		opID = uuid.NewString()
	}
	return history.WithExecution(ctx, history.Execution{
		Channel:     ch,
		OperationID: opID,
		RequestID:   reqID,
		ClientID:    p.ClientID,
		Actor:       nil,
	})
}
