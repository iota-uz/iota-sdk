// Package runtimesettings provides a typed, code-registered runtime settings
// store backed by PostgreSQL with an in-memory TTL cache and PostgreSQL
// LISTEN/NOTIFY cross-replica invalidation.
package runtimesettings

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
)

// ValueType identifies the typed schema of a runtime setting.
type ValueType string

const (
	TypeBool     ValueType = "bool"
	TypeInt64    ValueType = "int64"
	TypeFloat64  ValueType = "float64"
	TypeDuration ValueType = "duration"
	TypeString   ValueType = "string"
	TypeEnum     ValueType = "enum"
)

// Valid reports whether t is a supported ValueType.
func (t ValueType) Valid() bool {
	switch t {
	case TypeBool, TypeInt64, TypeFloat64, TypeDuration, TypeString, TypeEnum:
		return true
	default:
		return false
	}
}

// Action identifies an audit history event type.
type Action string

const (
	ActionSet   Action = "set"
	ActionReset Action = "reset"
)

// Group describes a logical module/section grouping for settings.
type Group struct {
	Key      string
	LabelKey string
	Order    int
}

// EnumOption describes one allowed value for a TypeEnum setting.
type EnumOption struct {
	Value    string
	LabelKey string
}

// Definition declares a single code-registered runtime setting.
// Only registered definitions may be read or written (strict allow-list).
type Definition struct {
	Key             string
	Group           Group
	LabelKey        string
	DescriptionKey  string
	Unit            string
	Order           int
	Type            ValueType
	Options         []EnumOption
	Default         any
	Validate        func(any) error
	ReadPermission  permission.Permission
	WritePermission permission.Permission
	RequireReason   bool
}

// CanRead reports whether u may inspect this setting and its history.
// A setting without ReadPermission is readable by any authenticated user.
func (d Definition) CanRead(u user.User) bool {
	if u == nil {
		return false
	}
	if d.ReadPermission == nil {
		return true
	}
	return u.Can(d.ReadPermission)
}

// CanWrite reports whether u may update or reset this setting via user-facing APIs.
// Writes fail closed when WritePermission is nil to prevent accidental exposure
// of operational switches to unprivileged users.
func (d Definition) CanWrite(u user.User) bool {
	if u == nil || d.WritePermission == nil {
		return false
	}
	if !d.CanRead(u) {
		return false
	}
	return u.Can(d.WritePermission)
}

// ResolvedSetting is a registered setting paired with its effective tenant value
// and override metadata.
type ResolvedSetting struct {
	Definition    Definition
	Value         any
	DefaultValue  any
	IsOverridden  bool
	Revision      int64
	UpdatedBy     *int64
	UpdatedByName string
	UpdatedAt     *time.Time
}

// HistoryEntry is one append-only audit record from runtime_settings_history.
type HistoryEntry struct {
	ID            int64
	TenantID      uuid.UUID
	Key           string
	Action        Action
	OldValue      any
	NewValue      any
	Reason        string
	ChangedBy     *int64
	ChangedByName string
	ChangedAt     time.Time
}

// ListOptions filters Store.List results.
type ListOptions struct {
	Group          string
	OverriddenOnly bool
}

// HistoryOptions controls pagination for Store.History.
type HistoryOptions struct {
	Limit  int
	Offset int
}

// HistoryPage is a paginated slice of history entries (newest first).
type HistoryPage struct {
	Items   []HistoryEntry
	Total   int64
	Limit   int
	Offset  int
	HasMore bool
}

// WriteOption configures optional behavior for Store.Set and Store.Reset.
type WriteOption func(*writeConfig)

type writeConfig struct {
	hasExpectedRevision bool
	expectedRevision    int64
	hasActor            bool
	actorID             *int64
	actorName           string
}

// WithExpectedRevision enables optimistic concurrency checking.
// A value of 0 asserts that the setting currently has no DB override.
func WithExpectedRevision(revision int64) WriteOption {
	return func(c *writeConfig) {
		c.hasExpectedRevision = true
		c.expectedRevision = revision
	}
}

// WithActor overrides the audit actor recorded on Set and Reset instead of
// deriving it from the user in ctx.
func WithActor(userID *int64, name string) WriteOption {
	return func(c *writeConfig) {
		c.hasActor = true
		c.actorID = userID
		c.actorName = name
	}
}

// Reader exposes typed tenant-scoped read access to registered runtime settings.
type Reader interface {
	GetBool(ctx context.Context, key string) (bool, error)
	GetInt64(ctx context.Context, key string) (int64, error)
	GetFloat64(ctx context.Context, key string) (float64, error)
	GetDuration(ctx context.Context, key string) (time.Duration, error)
	GetString(ctx context.Context, key string) (string, error)
}

// Store is the full runtime settings API for reading, mutating, listing, and
// inspecting audit history of tenant-scoped runtime settings.
type Store interface {
	Reader
	Registry() *Registry
	Get(ctx context.Context, key string) (ResolvedSetting, error)
	List(ctx context.Context, opts ListOptions) ([]ResolvedSetting, error)
	ListOverrides(ctx context.Context) ([]ResolvedSetting, error)
	Set(ctx context.Context, key string, value any, reason string, opts ...WriteOption) (ResolvedSetting, error)
	Reset(ctx context.Context, key string, reason string, opts ...WriteOption) (ResolvedSetting, error)
	History(ctx context.Context, key string, opts HistoryOptions) (HistoryPage, error)
}

// Sentinel errors returned (wrapped in serrors.Error) by Registry and Store operations.
var (
	ErrKeyNotRegistered  = errors.New("runtime setting key is not registered")
	ErrTypeMismatch      = errors.New("runtime setting type mismatch")
	ErrValidationFailed  = errors.New("runtime setting validation failed")
	ErrReasonRequired    = errors.New("change reason is required for this setting")
	ErrRevisionConflict  = errors.New("runtime setting was modified concurrently")
	ErrPermissionDenied  = errors.New("permission denied for runtime setting")
	ErrDuplicateKey      = errors.New("duplicate runtime setting key")
	ErrInvalidDefinition = errors.New("invalid runtime setting definition")
	ErrMissingTenant     = errors.New("tenant id is required in context")
)
