package execute

import (
	"context"
	"time"

	"github.com/iota-uz/iota-sdk/pkg/mcp"
)

// RunRequest carries everything a script Runtime needs to execute one bounded
// script against the shared MCP Engine.
type RunRequest struct {
	RunID          string
	NamespaceID    string
	Code           string
	Timeout        time.Duration
	MaxOutputBytes int
	Engine         *mcp.Engine
	Operations     []mcp.Spec
}

// Runtime executes model-authored scripts inside an isolated sandbox and routes
// all tool calls back through RunRequest.Engine.
type Runtime interface {
	Name() string
	Run(ctx context.Context, req RunRequest) (Result, error)
	Close(ctx context.Context) error
}
