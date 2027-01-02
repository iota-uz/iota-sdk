// Package session provides this package.
package session

import (
	"time"

	"github.com/google/uuid"
)

// defaultSessionDuration is the fallback session lifetime when the caller
// does not pass WithExpiresAt. Services that inject session config should
// pass WithExpiresAt explicitly.
const defaultSessionDuration = 720 * time.Hour

// SessionAudience represents the audience/context for which the session is valid
type SessionAudience string

// SessionStatus represents the status of a session
type SessionStatus string

const (
	// StatusActive indicates the session is active and valid
	StatusActive SessionStatus = "active"

	// StatusPending2FA indicates the session is pending 2FA verification
	StatusPending2FA SessionStatus = "pending_2fa"

	// StatusPendingOnboarding limits a temporary-password session to onboarding
	StatusPendingOnboarding SessionStatus = "pending_onboarding"
)

// Option is a functional option for configuring Session
type Option func(*session)

// --- Option setters ---

func WithExpiresAt(expiresAt time.Time) Option {
	return func(s *session) {
		s.expiresAt = expiresAt
	}
}

func WithCreatedAt(createdAt time.Time) Option {
	return func(s *session) {
		s.createdAt = createdAt
	}
}

func WithLastActivityAt(at time.Time) Option {
	return func(s *session) {
		s.lastActivityAt = at
	}
}

// LastActivityAt falls back to sign-in time for sessions without recorded activity.
func LastActivityAt(s Session) time.Time {
	if activity, ok := s.(interface{ LastActivityAt() time.Time }); ok {
		if at := activity.LastActivityAt(); !at.IsZero() {
			return at
		}
	}
	return s.CreatedAt()
}

func WithAudience(audience SessionAudience) Option {
	return func(s *session) {
		s.audience = audience
	}
}

func WithStatus(status SessionStatus) Option {
	return func(s *session) {
		s.status = status
	}
}

func WithRestricted(restricted bool) Option {
	return func(s *session) { s.restricted = restricted }
}

// WithReference explicitly constructs a management-only session representation.
func WithReference(reference string) Option {
	return func(s *session) { s.token = reference; s.reference = reference; s.hasCredential = false }
}

// --- Interface ---

// Session represents a user session
type Session interface {
	// Token is the client credential after authentication, or a non-authenticating
	// reference on sessions returned by list methods.
	Token() string
	Reference() string
	HasCredential() bool
	UserID() uint
	TenantID() uuid.UUID
	IP() string
	UserAgent() string
	ExpiresAt() time.Time
	CreatedAt() time.Time
	Audience() SessionAudience
	Status() SessionStatus

	IsRestricted() bool
	IsExpired() bool
	IsPending() bool
	IsPendingOnboarding() bool
	IsActive() bool
}

// --- Implementation ---

// New creates a new Session with required fields
func New(token string, userID uint, tenantID uuid.UUID, ip, userAgent string, opts ...Option) Session {
	s := &session{
		token:          token,
		reference:      TokenReference(token),
		hasCredential:  true,
		restricted:     IsRestrictedToken(token),
		userID:         userID,
		tenantID:       tenantID,
		ip:             ip,
		userAgent:      userAgent,
		expiresAt:      time.Now().Add(defaultSessionDuration),
		createdAt:      time.Now(),
		lastActivityAt: time.Time{},
		audience:       "",
		status:         StatusActive,
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

type session struct {
	token          string
	reference      string
	hasCredential  bool
	restricted     bool
	userID         uint
	tenantID       uuid.UUID
	ip             string
	userAgent      string
	expiresAt      time.Time
	createdAt      time.Time
	lastActivityAt time.Time
	audience       SessionAudience
	status         SessionStatus
}

func (s *session) Reference() string   { return s.reference }
func (s *session) HasCredential() bool { return s.hasCredential }

func (s *session) IsRestricted() bool { return s.restricted }

func (s *session) Token() string {
	return s.token
}

func (s *session) UserID() uint {
	return s.userID
}

func (s *session) TenantID() uuid.UUID {
	return s.tenantID
}

func (s *session) IP() string {
	return s.ip
}

func (s *session) UserAgent() string {
	return s.userAgent
}

func (s *session) ExpiresAt() time.Time {
	return s.expiresAt
}

func (s *session) CreatedAt() time.Time {
	return s.createdAt
}

func (s *session) LastActivityAt() time.Time {
	return s.lastActivityAt
}

func (s *session) Audience() SessionAudience {
	return s.audience
}

func (s *session) Status() SessionStatus {
	return s.status
}

func (s *session) IsExpired() bool {
	return s.expiresAt.Before(time.Now())
}

func (s *session) IsPending() bool {
	return s.status == StatusPending2FA
}

func (s *session) IsPendingOnboarding() bool {
	return s.status == StatusPendingOnboarding
}

func (s *session) IsActive() bool {
	return s.status == StatusActive && !s.IsExpired()
}

// --- DTOs ---

type CreateDTO struct {
	Token     string
	UserID    uint
	TenantID  uuid.UUID
	IP        string
	UserAgent string
	Audience  SessionAudience
	Status    SessionStatus
	// ExpiresAt overrides the ordinary interactive-session lifetime. It is
	// used by trusted background flows that need a narrowly bounded session.
	ExpiresAt time.Time
}

func (d *CreateDTO) ToEntity() Session {
	opts := []Option{}
	if !d.ExpiresAt.IsZero() {
		opts = append(opts, WithExpiresAt(d.ExpiresAt))
	}
	if d.Audience != "" {
		opts = append(opts, WithAudience(d.Audience))
	}
	if d.Status == "" {
		opts = append(opts, WithStatus(StatusActive))
	} else {
		opts = append(opts, WithStatus(d.Status))
	}
	return New(d.Token, d.UserID, d.TenantID, d.IP, d.UserAgent, opts...)
}
