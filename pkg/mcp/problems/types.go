// Package problems observes MCP tool calls, buffers per-session call history,
// deduplicates automatic error/slow reports with explicit agent reports, and
// stores them in mcp.problems.
package problems

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

const (
	OriginAuto   = "auto"
	OriginAgent  = "agent"
	OriginMerged = "merged"

	KindError      = "error"
	KindSlow       = "slow"
	KindUnexpected = "unexpected"
	KindMissing    = "missing"
	KindBug        = "bug"
)

// RecentCall is one compact entry in a session's last-20-calls ring buffer.
type RecentCall struct {
	At         time.Time `json:"at"`
	Tool       string    `json:"tool"`
	Nested     bool      `json:"nested"`
	DurationMS int64     `json:"duration_ms"`
	OK         bool      `json:"ok"`
	Code       string    `json:"code,omitempty"`
}

// Problem maps one row of mcp.problems.
type Problem struct {
	ID          uuid.UUID       `json:"id"`
	TenantID    uuid.UUID       `json:"tenant_id"`
	Subject     string          `json:"subject"`
	ClientID    string          `json:"client_id"`
	DedupKey    string          `json:"dedup_key"`
	Origin      string          `json:"origin"`
	Kind        string          `json:"kind"`
	Method      string          `json:"method"`
	ErrorCode   string          `json:"error_code"`
	Summary     string          `json:"summary"`
	Details     json.RawMessage `json:"details"`
	RecentCalls []RecentCall    `json:"recent_calls"`
	Occurrences int             `json:"occurrences"`
	TotalMS     int64           `json:"total_ms"`
	MaxMS       int64           `json:"max_ms"`
	FirstSeenAt time.Time       `json:"first_seen_at"`
	LastSeenAt  time.Time       `json:"last_seen_at"`
	ResolvedAt  *time.Time      `json:"resolved_at,omitempty"`
}

// RecordInput carries one automatic or agent-reported problem occurrence to upsert.
type RecordInput struct {
	TenantID    uuid.UUID
	Subject     string
	ClientID    string
	DedupKey    string
	Origin      string
	Kind        string
	Method      string
	ErrorCode   string
	Summary     string
	Details     json.RawMessage
	RecentCalls []RecentCall
	DurationMS  int64
	SeenAt      time.Time
}

// ListFilter filters problems for a tenant in the Problems UI or API.
type ListFilter struct {
	Origin          string
	Kind            string
	Method          string
	ErrorCode       string
	IncludeResolved bool
	Limit           int
	Offset          int
}
