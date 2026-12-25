// Package session provides this package.
package session

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/pkg/repo"
)

type Field int

const (
	ExpiresAt Field = iota
	CreatedAt
	// UserID and Status are filter columns of the admin sessions list.
	UserID
	Status
	LastActivity
	TokenDigest
)

// ActivityCursor continues a list ordered by LastActivity and TokenDigest descending.
type ActivityCursor struct {
	At     time.Time
	Digest string
}

type ActivityPage struct {
	Sessions        []Session
	NextFingerprint string
	Restart         bool
}

// ActivityPager verifies the displayed prefix and reads the next page from the same snapshot.
// Pages are sorted by activity and digest descending. Limit includes one lookahead row.
type ActivityPager interface {
	GetActivityPage(ctx context.Context, params *FindParams, expectedPrefix string) (ActivityPage, error)
}

type SortByField = repo.SortByField[Field]
type SortBy = repo.SortBy[Field]

type FindParams struct {
	Limit          int
	Offset         int
	SortBy         SortBy
	Token          string
	ExcludeToken   string
	BeforeActivity *ActivityCursor
	Search         string // Search query for filtering by user name/email
	// Filters narrow the list by column (user, status, dates); the count of
	// CountFound applies the same filters.
	Filters []repo.FieldFilter[Field]
}

// ActivityRecorder is implemented by session repositories that track authenticated activity.
type ActivityRecorder interface {
	RecordActivity(ctx context.Context, tenantID uuid.UUID, token string, at, before time.Time) error
}

type Repository interface {
	Count(ctx context.Context) (int64, error)
	CountFiltered(ctx context.Context, search string) (int64, error)
	// CountFound counts the sessions GetPaginated returns for params, ignoring
	// limit, offset and sort.
	CountFound(ctx context.Context, params *FindParams) (int64, error)
	GetAll(ctx context.Context) ([]Session, error)
	GetPaginated(ctx context.Context, params *FindParams) ([]Session, error)
	GetByToken(ctx context.Context, token string) (Session, error)
	// GetByReference resolves a revocation identifier and requires tenant scope.
	GetByReference(ctx context.Context, reference string) (Session, error)
	GetByTokenAnyTenant(ctx context.Context, token string) (Session, error)
	GetByTokenAndAudience(ctx context.Context, token string, audience SessionAudience) (Session, error)
	GetByUserID(ctx context.Context, userID uint) ([]Session, error)
	Create(ctx context.Context, user Session) error
	Update(ctx context.Context, user Session) error
	UpdateByReference(ctx context.Context, reference string, data Session) error
	UpdateStatus(ctx context.Context, id uint, status SessionStatus) error
	Delete(ctx context.Context, token string) error
	DeleteByReference(ctx context.Context, reference string) error
	DeleteByUserID(ctx context.Context, userID uint) ([]Session, error)
	DeleteAllExceptToken(ctx context.Context, userID uint, exceptToken string) (int, error)
}
