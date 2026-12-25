package filterq

import (
	"net/url"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func mustLoad(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	require.NoError(t, err)
	return loc
}

func TestDayStartAroundClockChanges(t *testing.T) {
	for _, tc := range []struct {
		zone, day, start, next string
	}{
		{"UTC", "2026-03-08", "2026-03-08T00:00:00Z", "2026-03-09T00:00:00Z"},
		{"Asia/Tashkent", "2026-12-01", "2026-12-01T00:00:00+05:00", "2026-12-02T00:00:00+05:00"},
		// Midnight is skipped: the day starts at 01:00.
		{"America/Havana", "2026-03-08", "2026-03-08T01:00:00-04:00", "2026-03-09T00:00:00-04:00"},
		{"America/Havana", "2026-03-07", "2026-03-07T00:00:00-05:00", "2026-03-08T01:00:00-04:00"},
		// Midnight happens twice: the day starts at the first one.
		{"America/Havana", "2024-11-03", "2024-11-03T00:00:00-04:00", "2024-11-04T00:00:00-05:00"},
		{"Asia/Amman", "2021-10-29", "2021-10-29T00:00:00+03:00", "2021-10-30T00:00:00+02:00"},
	} {
		start, err := ParseDay(tc.day, mustLoad(t, tc.zone))
		require.NoError(t, err)
		assert.Equal(t, tc.start, start.Format(time.RFC3339), "%s %s", tc.zone, tc.day)
		assert.Equal(t, tc.next, NextDay(start).Format(time.RFC3339), "%s after %s", tc.zone, tc.day)
	}
}

func TestPresetsKeepTheirDatesWhenMidnightIsSkipped(t *testing.T) {
	havana := mustLoad(t, "America/Havana")
	for _, tc := range []struct {
		day      int
		preset   DatePreset
		from, to string
	}{
		{8, PresetToday, "2026-03-08", "2026-03-08"},
		{8, PresetYesterday, "2026-03-07", "2026-03-07"},
		{8, PresetYearToDate, "2026-01-01", "2026-03-08"},
		{8, PresetThisWeek, "2026-03-02", "2026-03-08"},
		{9, PresetToday, "2026-03-09", "2026-03-09"},
		{9, PresetYesterday, "2026-03-08", "2026-03-08"},
		{9, PresetYearToDate, "2026-01-01", "2026-03-09"},
		{9, PresetLastWeek, "2026-03-02", "2026-03-08"},
	} {
		now := time.Date(2026, 3, tc.day, 12, 0, 0, 0, havana)
		from, to := tc.preset.Range(now)
		assert.Equal(t, tc.from, from.Format(DateLayout), "%s on March %d", tc.preset, tc.day)
		assert.Equal(t, tc.to, to.Format(DateLayout), "%s on March %d", tc.preset, tc.day)
		assert.Equal(t, havana, from.Location())
	}
	now := time.Date(2026, 3, 9, 12, 0, 0, 0, havana)
	assert.True(t, Condition{Op: OpOn, Values: []string{"2026-03-08"}}.MatchDate(time.Date(2026, 3, 8, 15, 0, 0, 0, havana), now))
}

func TestTimestampColumnsCompareDaysInTheClocksZone(t *testing.T) {
	tashkent := mustLoad(t, "Asia/Tashkent")
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, tashkent)
	first, second := time.Date(2026, 12, 1, 0, 0, 0, 0, tashkent), time.Date(2026, 12, 2, 0, 0, 0, 0, tashkent)
	for _, tc := range []struct {
		filter, sql string
		args        []any
	}{
		{"date:between:preset:today", "(x >= $1::timestamptz AND x < $2::timestamptz)", []any{first, second}},
		{"date:between:2026-12-01,2026-12-01", "(x >= $1::timestamptz AND x < $2::timestamptz)", []any{first, second}},
		{"date:on:2026-12-01", "(x >= $1::timestamptz AND x < $2::timestamptz)", []any{first, second}},
		{"date:before:2026-12-01", "(x < $1::timestamptz)", []any{first}},
		{"date:after:2026-12-01", "(x >= $1::timestamptz)", []any{second}},
	} {
		fs := Decode(url.Values{ParamName: {tc.filter}}, sqlSchema)
		require.Len(t, fs, 1, tc.filter)
		filters := RepoFilters(fs, sqlSchema, map[string]RepoField[int]{"date": {Timestamp: true}}, now)
		require.Len(t, filters, 1, tc.filter)
		assert.Equal(t, tc.sql, filters[0].Filter.String("x", 1), tc.filter)
		assert.Equal(t, tc.args, filters[0].Filter.Value(), tc.filter)

		sql, args := AppendSQL(fs, sqlSchema, map[string]Column{"date": {Expr: "x", Timestamp: true}}, now, nil)
		assert.Equal(t, " AND "+tc.sql, sql, tc.filter)
		assert.Equal(t, tc.args, args, tc.filter)
	}
}
