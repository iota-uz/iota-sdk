package filterq

import "time"

// DayStart returns the first instant of a calendar date in loc. That is
// midnight, except where a clock change skips midnight: time.Date may then
// answer with the previous evening, while the day starts at the change.
// Out-of-range days normalize as in time.Date.
func DayStart(year int, month time.Month, day int, loc *time.Location) time.Time {
	want := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	t := time.Date(year, month, day, 0, 0, 0, 0, loc)
	start, end := t.ZoneBounds()
	if t.Day() != want.Day() {
		return end
	}
	if !start.IsZero() {
		// A clock turned back over midnight repeats it: take the first one.
		_, before := start.Add(-time.Nanosecond).Zone()
		_, offset := t.Zone()
		first := t.Add(time.Duration(offset-before) * time.Second)
		if first.Before(start) && first.Day() == t.Day() && first.Hour() == 0 && first.Minute() == 0 {
			return first
		}
	}
	return t
}

// NextDay returns the first instant of the calendar date after t's, in t's
// location: the exclusive upper bound of a range that includes t's day.
func NextDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return DayStart(y, m, d+1, t.Location())
}

// ParseDay returns the first instant in loc of a date in the codec format.
func ParseDay(value string, loc *time.Location) (time.Time, error) {
	date, err := time.Parse(DateLayout, value)
	if err != nil {
		return time.Time{}, err
	}
	return startIn(date, loc), nil
}

// startIn returns the first instant in loc of date's calendar date.
func startIn(date time.Time, loc *time.Location) time.Time {
	y, m, d := date.Date()
	return DayStart(y, m, d, loc)
}
