package filterq_test

import (
	"testing"
	"time"

	"github.com/iota-uz/iota-sdk/pkg/filterq"
)

func date(loc *time.Location, y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, loc)
}

func TestPresetRange(t *testing.T) {
	t.Parallel()
	tashkent, err := time.LoadLocation("Asia/Tashkent")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name     string
		preset   filterq.DatePreset
		now      time.Time
		from, to time.Time
	}{
		{
			name:   "this month mid-month",
			preset: filterq.PresetThisMonth,
			now:    time.Date(2026, 6, 12, 15, 30, 0, 0, time.UTC),
			from:   date(time.UTC, 2026, 6, 1),
			to:     date(time.UTC, 2026, 6, 30),
		},
		{
			name:   "this month February leap year",
			preset: filterq.PresetThisMonth,
			now:    time.Date(2024, 2, 29, 23, 59, 0, 0, time.UTC),
			from:   date(time.UTC, 2024, 2, 1),
			to:     date(time.UTC, 2024, 2, 29),
		},
		{
			name:   "last month across year boundary",
			preset: filterq.PresetLastMonth,
			now:    time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC),
			from:   date(time.UTC, 2025, 12, 1),
			to:     date(time.UTC, 2025, 12, 31),
		},
		{
			name:   "last month after 31st (March 31 -> February)",
			preset: filterq.PresetLastMonth,
			now:    time.Date(2026, 3, 31, 12, 0, 0, 0, time.UTC),
			from:   date(time.UTC, 2026, 2, 1),
			to:     date(time.UTC, 2026, 2, 28),
		},
		{
			name:   "last 30 days inclusive of today",
			preset: filterq.PresetLast30D,
			now:    time.Date(2026, 6, 12, 9, 0, 0, 0, time.UTC),
			from:   date(time.UTC, 2026, 5, 14),
			to:     date(time.UTC, 2026, 6, 12),
		},
		{
			name:   "next 30 days inclusive of today",
			preset: filterq.PresetNext30D,
			now:    time.Date(2026, 6, 12, 9, 0, 0, 0, time.UTC),
			from:   date(time.UTC, 2026, 6, 12),
			to:     date(time.UTC, 2026, 7, 11),
		},
		{
			name:   "this year",
			preset: filterq.PresetThisYear,
			now:    time.Date(2026, 6, 12, 0, 0, 0, 0, time.UTC),
			from:   date(time.UTC, 2026, 1, 1),
			to:     date(time.UTC, 2026, 12, 31),
		},
		{
			name:   "last year",
			preset: filterq.PresetLastYear,
			now:    time.Date(2026, 1, 1, 0, 0, 1, 0, time.UTC),
			from:   date(time.UTC, 2025, 1, 1),
			to:     date(time.UTC, 2025, 12, 31),
		},
		{
			name:   "non-UTC location preserved",
			preset: filterq.PresetThisMonth,
			now:    time.Date(2026, 6, 12, 1, 0, 0, 0, tashkent),
			from:   date(tashkent, 2026, 6, 1),
			to:     date(tashkent, 2026, 6, 30),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			from, to := tc.preset.Range(tc.now)
			if !from.Equal(tc.from) || from.Location() != tc.from.Location() {
				t.Errorf("from = %v, want %v", from, tc.from)
			}
			if !to.Equal(tc.to) || to.Location() != tc.to.Location() {
				t.Errorf("to = %v, want %v", to, tc.to)
			}
		})
	}
}

func TestParsePresetValue(t *testing.T) {
	t.Parallel()
	if p, ok := filterq.ParsePresetValue("preset:this_year"); !ok || p != filterq.PresetThisYear {
		t.Errorf("ParsePresetValue = %v, %v", p, ok)
	}
	if _, ok := filterq.ParsePresetValue("preset:bogus"); ok {
		t.Error("bogus preset must not parse")
	}
	if _, ok := filterq.ParsePresetValue("2026-06-01"); ok {
		t.Error("plain date must not parse as preset")
	}
}

func TestConditionPresetRequiresBetween(t *testing.T) {
	t.Parallel()
	// A preset value only counts as a preset under OpBetween; with any other
	// operator it must not resolve (it would otherwise mis-render in chips).
	if _, ok := (filterq.Condition{Op: filterq.OpBetween, Values: []string{"preset:next_30d"}}).Preset(); !ok {
		t.Error("OpBetween preset must resolve")
	}
	for _, op := range []filterq.Operator{filterq.OpOn, filterq.OpBefore, filterq.OpAfter, filterq.OpIs} {
		if _, ok := (filterq.Condition{Op: op, Values: []string{"preset:next_30d"}}).Preset(); ok {
			t.Errorf("preset must not resolve for operator %q", op)
		}
	}
}

func TestConditionDateRange(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 6, 12, 10, 0, 0, 0, time.UTC)

	c := filterq.Condition{Field: "d", Op: filterq.OpBetween, Values: []string{"preset:this_year"}}
	from, to, ok := c.DateRange(now)
	if !ok || !from.Equal(date(time.UTC, 2026, 1, 1)) || !to.Equal(date(time.UTC, 2026, 12, 31)) {
		t.Errorf("preset DateRange = %v..%v ok=%v", from, to, ok)
	}

	c = filterq.Condition{Field: "d", Op: filterq.OpBetween, Values: []string{"2026-06-01", "2026-06-30"}}
	from, to, ok = c.DateRange(now)
	if !ok || !from.Equal(date(time.UTC, 2026, 6, 1)) || !to.Equal(date(time.UTC, 2026, 6, 30)) {
		t.Errorf("explicit DateRange = %v..%v ok=%v", from, to, ok)
	}

	for _, bad := range []filterq.Condition{
		{Field: "d", Op: filterq.OpOn, Values: []string{"2026-06-01"}},
		{Field: "d", Op: filterq.OpBetween, Values: []string{"2026-06-01"}},
		{Field: "d", Op: filterq.OpBetween, Values: []string{"junk", "2026-06-30"}},
	} {
		if _, _, ok := bad.DateRange(now); ok {
			t.Errorf("DateRange(%#v) must not resolve", bad)
		}
	}
}

func TestDefaultOperators(t *testing.T) {
	t.Parallel()
	cases := map[filterq.FieldType][]filterq.Operator{
		filterq.FieldTypeReference: {filterq.OpIs, filterq.OpIsNot},
		filterq.FieldTypeDate:      {filterq.OpOn, filterq.OpBefore, filterq.OpAfter, filterq.OpBetween},
		filterq.FieldTypeNumber:    {filterq.OpEq, filterq.OpGt, filterq.OpLt, filterq.OpBetween},
		filterq.FieldTypeBool:      {filterq.OpIs},
	}
	for ft, want := range cases {
		got := filterq.DefaultOperators(ft)
		if len(got) != len(want) {
			t.Errorf("DefaultOperators(%s) = %v, want %v", ft, got, want)
			continue
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("DefaultOperators(%s)[%d] = %v, want %v", ft, i, got[i], want[i])
			}
		}
	}
}

func TestQuarterPresets(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 2, 10, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		p        filterq.DatePreset
		from, to string
	}{
		{filterq.PresetThisQuarter, "2026-01-01", "2026-03-31"},
		{filterq.PresetLastQuarter, "2025-10-01", "2025-12-31"},
	}
	for _, c := range cases {
		from, to := c.p.Range(now)
		if from.Format(filterq.DateLayout) != c.from || to.Format(filterq.DateLayout) != c.to {
			t.Errorf("%s: %s..%s", c.p, from.Format(filterq.DateLayout), to.Format(filterq.DateLayout))
		}
		if !c.p.Valid() {
			t.Errorf("%s not valid", c.p)
		}
	}
}

func TestPresetBoundaries(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		preset   filterq.DatePreset
		now      string
		from, to string
	}{
		{"today", filterq.PresetToday, "2026-12-25", "2026-12-25", "2026-12-25"},
		{"yesterday across year", filterq.PresetYesterday, "2026-01-01", "2025-12-31", "2025-12-31"},
		{"yesterday is leap day", filterq.PresetYesterday, "2024-03-01", "2024-02-29", "2024-02-29"},
		{"yesterday in a common year", filterq.PresetYesterday, "2026-03-01", "2026-02-28", "2026-02-28"},
		{"this week mid-week", filterq.PresetThisWeek, "2026-12-25", "2026-12-21", "2026-12-27"},
		{"this week on Monday", filterq.PresetThisWeek, "2026-12-21", "2026-12-21", "2026-12-27"},
		{"this week on Sunday", filterq.PresetThisWeek, "2026-12-27", "2026-12-21", "2026-12-27"},
		{"this week across year", filterq.PresetThisWeek, "2026-01-01", "2025-12-29", "2026-01-04"},
		{"this week over leap day", filterq.PresetThisWeek, "2024-02-28", "2024-02-26", "2024-03-03"},
		{"last week on Monday", filterq.PresetLastWeek, "2026-12-21", "2026-12-14", "2026-12-20"},
		{"last week on Sunday", filterq.PresetLastWeek, "2026-12-27", "2026-12-14", "2026-12-20"},
		{"last week across year", filterq.PresetLastWeek, "2026-01-05", "2025-12-29", "2026-01-04"},
		{"this month on last day", filterq.PresetThisMonth, "2026-12-31", "2026-12-01", "2026-12-31"},
		{"last month is leap February", filterq.PresetLastMonth, "2024-03-31", "2024-02-01", "2024-02-29"},
		{"this quarter on first day", filterq.PresetThisQuarter, "2026-10-01", "2026-10-01", "2026-12-31"},
		{"this quarter on last day", filterq.PresetThisQuarter, "2026-09-30", "2026-07-01", "2026-09-30"},
		{"first quarter of a leap year", filterq.PresetThisQuarter, "2024-02-29", "2024-01-01", "2024-03-31"},
		{"last quarter across year", filterq.PresetLastQuarter, "2026-03-31", "2025-10-01", "2025-12-31"},
		{"last quarter after 31st", filterq.PresetLastQuarter, "2026-05-31", "2026-01-01", "2026-03-31"},
		{"year to date ends today", filterq.PresetYearToDate, "2026-12-25", "2026-01-01", "2026-12-25"},
		{"year to date on January 1", filterq.PresetYearToDate, "2026-01-01", "2026-01-01", "2026-01-01"},
		{"year to date on leap day", filterq.PresetYearToDate, "2024-02-29", "2024-01-01", "2024-02-29"},
		{"this year ends on December 31", filterq.PresetThisYear, "2026-01-01", "2026-01-01", "2026-12-31"},
		{"last year on leap day", filterq.PresetLastYear, "2024-02-29", "2023-01-01", "2023-12-31"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			now, err := time.Parse(filterq.DateLayout, tc.now)
			if err != nil {
				t.Fatal(err)
			}
			// The last minute of the day must resolve like its first one.
			for _, at := range []time.Time{now, now.Add(24*time.Hour - time.Second)} {
				from, to := tc.preset.Range(at)
				if got := from.Format(filterq.DateLayout) + ".." + to.Format(filterq.DateLayout); got != tc.from+".."+tc.to {
					t.Errorf("at %v: %s, want %s..%s", at, got, tc.from, tc.to)
				}
			}
		})
	}
}

// One instant is two different days, weeks, months, quarters and years in two zones.
func TestPresetsFollowTheTimeZone(t *testing.T) {
	t.Parallel()
	zone := func(name string) *time.Location {
		loc, err := time.LoadLocation(name)
		if err != nil {
			t.Fatal(err)
		}
		return loc
	}
	tashkent, newYork := zone("Asia/Tashkent"), zone("America/New_York")
	newYear := time.Date(2025, 12, 31, 20, 0, 0, 0, time.UTC) // January 1, 01:00 in Tashkent
	monday := time.Date(2026, 6, 7, 20, 0, 0, 0, time.UTC)    // Monday, 01:00 in Tashkent
	dst := time.Date(2026, 3, 9, 3, 30, 0, 0, time.UTC)       // Sunday 23:30 in New York, a 23-hour day
	cases := []struct {
		name     string
		preset   filterq.DatePreset
		now      time.Time
		from, to string
	}{
		{"today UTC", filterq.PresetToday, newYear, "2025-12-31", "2025-12-31"},
		{"today Tashkent", filterq.PresetToday, newYear.In(tashkent), "2026-01-01", "2026-01-01"},
		{"month UTC", filterq.PresetThisMonth, newYear, "2025-12-01", "2025-12-31"},
		{"month Tashkent", filterq.PresetThisMonth, newYear.In(tashkent), "2026-01-01", "2026-01-31"},
		{"quarter UTC", filterq.PresetThisQuarter, newYear, "2025-10-01", "2025-12-31"},
		{"quarter Tashkent", filterq.PresetThisQuarter, newYear.In(tashkent), "2026-01-01", "2026-03-31"},
		{"year UTC", filterq.PresetThisYear, newYear, "2025-01-01", "2025-12-31"},
		{"year Tashkent", filterq.PresetThisYear, newYear.In(tashkent), "2026-01-01", "2026-12-31"},
		{"week UTC", filterq.PresetThisWeek, monday, "2026-06-01", "2026-06-07"},
		{"week Tashkent", filterq.PresetThisWeek, monday.In(tashkent), "2026-06-08", "2026-06-14"},
		{"week over a DST change", filterq.PresetThisWeek, dst.In(newYork), "2026-03-02", "2026-03-08"},
		{"yesterday over a DST change", filterq.PresetYesterday, dst.In(newYork), "2026-03-07", "2026-03-07"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			from, to := tc.preset.Range(tc.now)
			if got := from.Format(filterq.DateLayout) + ".." + to.Format(filterq.DateLayout); got != tc.from+".."+tc.to {
				t.Errorf("%s, want %s..%s", got, tc.from, tc.to)
			}
			for _, bound := range []time.Time{from, to} {
				if h, m, s := bound.Clock(); h+m+s != 0 || bound.Location() != tc.now.Location() {
					t.Errorf("bound %v is not midnight in %v", bound, tc.now.Location())
				}
			}
		})
	}
}

func TestAllPresetsRoundTripExceptAllTime(t *testing.T) {
	t.Parallel()
	schema := filterq.Schema{Fields: []filterq.Field{{
		Key: "d", Type: filterq.FieldTypeDate, Operators: filterq.DefaultOperators(filterq.FieldTypeDate),
	}}}
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	for _, p := range filterq.AllPresets() {
		c := filterq.Condition{Field: "d", Op: filterq.OpBetween, Values: []string{p.Value()}}
		decoded := filterq.Decode(filterq.Encode(filterq.FilterSet{c}), schema)
		if p == filterq.PresetAllTime {
			if len(decoded) != 0 || p.Valid() {
				t.Errorf("all time must never be a condition, got %v", decoded)
			}
			continue
		}
		if len(decoded) != 1 || decoded[0].Values[0] != "preset:"+string(p) {
			t.Errorf("%s did not stay symbolic: %v", p, decoded)
			continue
		}
		if from, to, ok := decoded[0].DateRange(now); !ok || from.IsZero() || to.Before(from) {
			t.Errorf("%s resolves to %v..%v ok=%v", p, from, to, ok)
		}
	}
}
