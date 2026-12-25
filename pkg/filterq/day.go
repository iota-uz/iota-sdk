package filterq

import "time"

// Calendar dates are kept as UTC midnights: UTC has no clock changes, so day
// arithmetic never lands on another date. They become moments only at the end,
// through dayStart.

// parseDate reads a date in the codec format.
func parseDate(value string) (time.Time, error) { return time.Parse(DateLayout, value) }

// dateOf returns the calendar date t shows in its own location.
func dateOf(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// dayStart returns the moment a calendar date starts in loc. That is midnight,
// except where a clock change skips midnight: time.Date may then answer with
// the previous evening, while the day starts at the change. A date the zone
// skipped altogether starts, and ends, where the next one starts.
func dayStart(date time.Time, loc *time.Location) time.Time {
	y, m, d := date.Date()
	t := time.Date(y, m, d, 0, 0, 0, 0, loc)
	start, end := t.ZoneBounds()
	if dateOf(t).Before(date) {
		return end
	}
	_, offset := t.Zone()
	// A clock turned back over midnight repeats it. The day starts at the first
	// one, unless the clock went back into the previous evening.
	if !end.IsZero() && dateOf(end).Before(date) {
		_, after := end.Zone()
		return t.Add(time.Duration(offset-after) * time.Second)
	}
	if !start.IsZero() && dateOf(start).Equal(date) {
		_, before := start.Add(-time.Nanosecond).Zone()
		if first := t.Add(time.Duration(offset-before) * time.Second); first.Before(start) && first.Hour() == 0 && first.Minute() == 0 {
			return first
		}
	}
	return t
}

// DayBounds resolves a date condition to the moments its days take in now's
// location: from inclusive, until exclusive. A nil bound is open. The bounds
// of a day the zone skipped are equal. The bool is false when the condition is
// not a comparison with dates.
func (c Condition) DayBounds(now time.Time) (*time.Time, *time.Time, bool) {
	loc := now.Location()
	if c.Op == OpBetween {
		from, to, ok := c.dates(now)
		if !ok {
			return nil, nil, false
		}
		start, end := dayStart(from, loc), dayStart(to.AddDate(0, 0, 1), loc)
		return &start, &end, true
	}
	if len(c.Values) != 1 {
		return nil, nil, false
	}
	date, err := parseDate(c.Values[0])
	if err != nil {
		return nil, nil, false
	}
	start, next := dayStart(date, loc), dayStart(date.AddDate(0, 0, 1), loc)
	switch c.Op {
	case OpOn:
		return &start, &next, true
	case OpBefore:
		return nil, &start, true
	case OpAfter:
		return &next, nil, true
	case OpIs, OpIsNot, OpBetween, OpEq, OpGt, OpLt, OpEmpty:
		// Between is resolved above; the rest are not date operators.
	}
	return nil, nil, false
}
