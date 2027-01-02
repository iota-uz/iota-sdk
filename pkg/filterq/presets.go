package filterq

import (
	"strings"
	"time"
)

// DatePreset is a symbolic, clock-relative date range. Presets serialize as
// `preset:<token>` inside an OpBetween condition so shared links keep their
// intent ("expiring in the next 30 days" stays correct next week) instead of
// freezing concrete dates.
type DatePreset string

const (
	PresetToday       DatePreset = "today"
	PresetYesterday   DatePreset = "yesterday"
	PresetThisWeek    DatePreset = "this_week" // Monday to Sunday
	PresetLastWeek    DatePreset = "last_week"
	PresetThisMonth   DatePreset = "this_month"
	PresetLastMonth   DatePreset = "last_month"
	PresetLast30D     DatePreset = "last_30d"
	PresetNext30D     DatePreset = "next_30d"
	PresetThisQuarter DatePreset = "this_quarter"
	PresetLastQuarter DatePreset = "last_quarter"
	// PresetYearToDate ends today; PresetThisYear ends on December 31.
	PresetYearToDate DatePreset = "year_to_date"
	PresetThisYear   DatePreset = "this_year"
	PresetLastYear   DatePreset = "last_year"
	// PresetAllTime is an editor choice, not a condition: picking it removes
	// the field's date condition. It is therefore not Valid, never appears in
	// a URL and has no Range.
	PresetAllTime DatePreset = "all_time"
)

// presetPrefix marks a symbolic preset value inside a condition.
const presetPrefix = "preset:"

// AllPresets lists every preset in canonical display order, ending with
// PresetAllTime.
func AllPresets() []DatePreset {
	return []DatePreset{
		PresetToday,
		PresetYesterday,
		PresetThisWeek,
		PresetLastWeek,
		PresetThisMonth,
		PresetLastMonth,
		PresetLast30D,
		PresetNext30D,
		PresetThisQuarter,
		PresetLastQuarter,
		PresetYearToDate,
		PresetThisYear,
		PresetLastYear,
		PresetAllTime,
	}
}

// Valid reports whether p is a known preset a condition may carry.
// PresetAllTime is not: it stands for the absence of a condition.
func (p DatePreset) Valid() bool {
	switch p {
	case PresetToday, PresetYesterday, PresetThisWeek, PresetLastWeek,
		PresetThisMonth, PresetLastMonth, PresetLast30D, PresetNext30D,
		PresetThisQuarter, PresetLastQuarter,
		PresetYearToDate, PresetThisYear, PresetLastYear:
		return true
	case PresetAllTime:
		return false
	}
	return false
}

// Value returns the codec value form of the preset (`preset:<token>`).
func (p DatePreset) Value() string { return presetPrefix + string(p) }

// Range resolves the preset to inclusive date-only bounds in now's location.
// Both bounds are day starts: to compare with timestamps use
// Condition.DayBounds. An unknown preset and PresetAllTime return zero times.
func (p DatePreset) Range(now time.Time) (time.Time, time.Time) {
	from, to := p.dates(now)
	if from.IsZero() {
		return from, to
	}
	return dayStart(from, now.Location()), dayStart(to, now.Location())
}

// dates resolves the preset to calendar dates.
func (p DatePreset) dates(now time.Time) (time.Time, time.Time) {
	y, m, d := now.Date()
	loc := time.UTC
	today := time.Date(y, m, d, 0, 0, 0, 0, loc)
	switch p {
	case PresetToday:
		return today, today
	case PresetYesterday:
		return today.AddDate(0, 0, -1), today.AddDate(0, 0, -1)
	case PresetThisWeek:
		monday := today.AddDate(0, 0, -daysSinceMonday(today))
		return monday, monday.AddDate(0, 0, 6)
	case PresetLastWeek:
		monday := today.AddDate(0, 0, -daysSinceMonday(today)-7)
		return monday, monday.AddDate(0, 0, 6)
	case PresetYearToDate:
		return time.Date(y, 1, 1, 0, 0, 0, 0, loc), today
	case PresetThisMonth:
		from := time.Date(y, m, 1, 0, 0, 0, 0, loc)
		return from, from.AddDate(0, 1, -1)
	case PresetLastMonth:
		first := time.Date(y, m, 1, 0, 0, 0, 0, loc)
		return first.AddDate(0, -1, 0), first.AddDate(0, 0, -1)
	case PresetLast30D:
		return today.AddDate(0, 0, -29), today
	case PresetNext30D:
		// Inclusive of today, symmetric with PresetLast30D: a 30-day span
		// (today + 29) rather than 31 days (today + 30).
		return today, today.AddDate(0, 0, 29)
	case PresetThisYear:
		return time.Date(y, 1, 1, 0, 0, 0, 0, loc), time.Date(y, 12, 31, 0, 0, 0, 0, loc)
	case PresetLastYear:
		return time.Date(y-1, 1, 1, 0, 0, 0, 0, loc), time.Date(y-1, 12, 31, 0, 0, 0, 0, loc)
	case PresetThisQuarter:
		from := time.Date(y, (m-1)/3*3+1, 1, 0, 0, 0, 0, loc)
		return from, from.AddDate(0, 3, -1)
	case PresetLastQuarter:
		from := time.Date(y, (m-1)/3*3+1, 1, 0, 0, 0, 0, loc).AddDate(0, -3, 0)
		return from, from.AddDate(0, 3, -1)
	case PresetAllTime:
		// No bounds: the condition is removed instead.
	}
	return time.Time{}, time.Time{}
}

// daysSinceMonday is 0 on Monday and 6 on Sunday.
func daysSinceMonday(t time.Time) int { return (int(t.Weekday()) + 6) % 7 }

// DateLayout is the codec wire format for explicit date values.
const DateLayout = "2006-01-02"

// ParsePresetValue extracts the preset from a codec value, if it is one.
func ParsePresetValue(v string) (DatePreset, bool) {
	if !strings.HasPrefix(v, presetPrefix) {
		return "", false
	}
	p := DatePreset(strings.TrimPrefix(v, presetPrefix))
	return p, p.Valid()
}

// Preset returns the condition's preset when the condition is a single
// symbolic preset value. Presets resolve to date ranges, so they are only
// meaningful for OpBetween — a "preset:" value paired with any other operator
// is not a preset (it would otherwise mis-render as one in chips).
func (c Condition) Preset() (DatePreset, bool) {
	if c.Op != OpBetween || len(c.Values) != 1 {
		return "", false
	}
	return ParsePresetValue(c.Values[0])
}

// DateRange resolves an OpBetween date condition to inclusive date-only
// bounds: either by resolving its preset against now, or by parsing two
// explicit YYYY-MM-DD values. The bool is false for any other shape.
func (c Condition) DateRange(now time.Time) (time.Time, time.Time, bool) {
	from, to, ok := c.dates(now)
	if !ok {
		return time.Time{}, time.Time{}, false
	}
	return dayStart(from, now.Location()), dayStart(to, now.Location()), true
}

// dates is DateRange as calendar dates.
func (c Condition) dates(now time.Time) (time.Time, time.Time, bool) {
	if c.Op != OpBetween {
		return time.Time{}, time.Time{}, false
	}
	if p, isPreset := c.Preset(); isPreset {
		from, to := p.dates(now)
		return from, to, true
	}
	if len(c.Values) != 2 {
		return time.Time{}, time.Time{}, false
	}
	from, err1 := parseDate(c.Values[0])
	to, err2 := parseDate(c.Values[1])
	if err1 != nil || err2 != nil {
		return time.Time{}, time.Time{}, false
	}
	return from, to, true
}
