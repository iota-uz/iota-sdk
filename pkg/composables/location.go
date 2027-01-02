package composables

import (
	"context"
	"time"

	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/intl"
)

// WithLocation returns a context that carries the application time zone.
func WithLocation(ctx context.Context, loc *time.Location) context.Context {
	return context.WithValue(ctx, constants.LocationKey, loc)
}

// UseLocation returns the application time zone configured for the request.
// The second result is false when the application does not configure one.
func UseLocation(ctx context.Context) (*time.Location, bool) {
	loc, ok := ctx.Value(constants.LocationKey).(*time.Location)
	return loc, ok && loc != nil
}

// Now returns the current time in the application time zone, or in the
// server's zone when the application does not configure one. Use it wherever
// "today" matters, e.g. to resolve relative filter periods.
func Now(ctx context.Context) time.Time {
	now := time.Now()
	if loc, ok := UseLocation(ctx); ok {
		return now.In(loc)
	}
	return now
}

// FormatDateTime formats t in the application time zone using the request
// locale's conventional layout. The second result is false when the
// application has no time zone configured, so callers can keep rendering the
// timestamp in the viewer's browser zone.
func FormatDateTime(ctx context.Context, t time.Time) (string, bool) {
	loc, ok := UseLocation(ctx)
	if !ok {
		return "", false
	}
	return t.In(loc).Format(dateLayout(ctx) + " 15:04"), true
}

// FormatDate formats the calendar day of t, as t carries it, using the request locale's conventional
// layout. It never converts between zones: a stored date has none.
func FormatDate(ctx context.Context, t time.Time) string {
	return t.Format(dateLayout(ctx))
}

func dateLayout(ctx context.Context) string {
	if locale, found := intl.UseLocale(ctx); found {
		switch base, _ := locale.Base(); base.String() {
		case "ru", "uz":
			return "02.01.2006"
		}
	}
	return time.DateOnly
}
