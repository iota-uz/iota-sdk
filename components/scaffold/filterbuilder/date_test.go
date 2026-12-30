package filterbuilder

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/filterq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/language"
)

var christmas = time.Date(2026, 12, 25, 15, 0, 0, 0, time.UTC)

func TestPeriodCaptions(t *testing.T) {
	type captions map[filterq.DatePreset]string
	for _, tc := range []struct {
		locale string
		now    time.Time
		want   captions
	}{
		{"ru", christmas, captions{
			filterq.PresetToday:       "25.12",
			filterq.PresetThisWeek:    "21–27.12",
			filterq.PresetThisMonth:   "01–31.12",
			filterq.PresetThisQuarter: "01.10–31.12",
			filterq.PresetYearToDate:  "01.01–25.12",
			filterq.PresetThisYear:    "01.01–31.12",
			filterq.PresetLastYear:    "2025",
			filterq.PresetNext30D:     "25.12.26–23.01.27",
		}},
		// In January the previous periods belong to the past year and say so.
		{"uz", time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), captions{
			filterq.PresetYesterday:   "31.12.2026",
			filterq.PresetLastMonth:   "01–31.12.2026",
			filterq.PresetLastQuarter: "01.10–31.12.2026",
			filterq.PresetThisWeek:    "28.12.26–03.01.27",
		}},
		{"en", christmas, captions{
			filterq.PresetToday:       "Dec 25",
			filterq.PresetThisWeek:    "Dec 21–27",
			filterq.PresetThisQuarter: "Oct 1 – Dec 31",
		}},
		{"en", time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), captions{
			filterq.PresetLastMonth:   "Dec 1–31, 2026",
			filterq.PresetLastQuarter: "Oct 1 – Dec 31, 2026",
		}},
		{"pt-BR", christmas, captions{filterq.PresetThisWeek: "21–27/12"}},
		{"zh", time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), captions{
			filterq.PresetLastMonth:   "2026-12-01–31",
			filterq.PresetLastQuarter: "2026-10-01–12-31",
		}},
	} {
		style := dateStyleFor(language.Make(tc.locale))
		for preset, want := range tc.want {
			from, to := preset.Range(tc.now)
			assert.Equal(t, want, style.caption(from, to, tc.now), "%s %s", tc.locale, preset)
		}
	}
}

var presetButton = regexp.MustCompile(`data-fb-preset="([a-z0-9_]+)"`)

func offeredPresets(html string) []string {
	matches := presetButton.FindAllStringSubmatch(html, -1)
	tokens := make([]string, 0, len(matches))
	for _, m := range matches {
		tokens = append(tokens, m[1])
	}
	return tokens
}

func TestDateWindowOffersTheConsumersPeriods(t *testing.T) {
	cond := &filterq.Condition{Field: "d", Op: filterq.OpBetween, Values: []string{"preset:today"}}
	all := make([]string, 0, len(filterq.AllPresets()))
	for _, p := range filterq.AllPresets() {
		all = append(all, string(p))
	}
	field := FieldDef{Key: "d", Type: filterq.FieldTypeDate, Label: "D"}
	assert.Equal(t, all, offeredPresets(render(t, datePanel(field, cond, 0, christmas))), "nil offers every period")
	assert.Equal(t, all[:len(all)-1], offeredPresets(render(t, datePanel(field, nil, -1, christmas))),
		"there is no condition to remove while adding a filter")

	field.Presets = []filterq.DatePreset{filterq.PresetLastQuarter, filterq.PresetToday, "bogus"}
	assert.Equal(t, []string{"last_quarter", "today"}, offeredPresets(render(t, datePanel(field, cond, 0, christmas))),
		"the consumer chooses the set and its order")

	field.Presets = []filterq.DatePreset{}
	html := render(t, datePanel(field, cond, 0, christmas))
	assert.NotContains(t, html, "data-fb-presets", "an empty set leaves only the calendar")
	assert.Contains(t, html, `data-fb-date-input="from"`)

	field.Presets = []filterq.DatePreset{filterq.PresetAllTime}
	assert.Equal(t, []string{"all_time"}, offeredPresets(render(t, datePanel(field, cond, 0, christmas))),
		"all time may be the only choice")
	assert.NotContains(t, render(t, datePanel(field, nil, -1, christmas)), "data-fb-presets", "and there is nothing to clear in a new filter")

	field.Presets, field.Operators = nil, []filterq.Operator{filterq.OpOn}
	assert.Empty(t, offeredPresets(render(t, datePanel(field, nil, -1, christmas))), "periods need the between operator")
}

func TestEveryPresetHasALabel(t *testing.T) {
	for _, p := range filterq.AllPresets() {
		assert.NotEmpty(t, presetKey(p), p)
	}
}

func TestDateWindowReopensWithTheAppliedChoice(t *testing.T) {
	field := FieldDef{Key: "d", Type: filterq.FieldTypeDate, Label: "D", Nullable: true}
	for _, tc := range []struct {
		name string
		cond *filterq.Condition
		want []string
	}{
		{"relative period", &filterq.Condition{Field: "d", Op: filterq.OpBetween, Values: []string{"preset:this_year"}},
			[]string{`"op":"between"`, `"preset":"this_year"`, `"from":"2026-01-01"`, `"to":"2026-12-31"`}},
		{"year to date", &filterq.Condition{Field: "d", Op: filterq.OpBetween, Values: []string{"preset:year_to_date"}},
			[]string{`"preset":"year_to_date"`, `"from":"2026-01-01"`, `"to":"2026-12-25"`}},
		{"explicit range", &filterq.Condition{Field: "d", Op: filterq.OpBetween, Values: []string{"2026-06-01", "2026-06-05"}},
			[]string{`"preset":""`, `"from":"2026-06-01"`, `"to":"2026-06-05"`}},
		{"single date", &filterq.Condition{Field: "d", Op: filterq.OpBefore, Values: []string{"2026-06-01"}},
			[]string{`"op":"before"`, `"from":"2026-06-01"`, `"to":""`}},
		{"empty", &filterq.Condition{Field: "d", Op: filterq.OpEmpty}, []string{`"op":"empty"`, `"from":""`}},
		{"new filter", nil, []string{`"op":"between"`, `"preset":""`, `"from":""`, `"today":"2026-12-25"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := datePanelArgs(field, tc.cond, 0, christmas, "ru-RU", dateStyleFor(language.Russian))
			for _, want := range tc.want {
				assert.Contains(t, args, want)
			}
		})
	}
}

func TestRelativePeriodStaysRelativeInTheChip(t *testing.T) {
	fs := filterq.FilterSet{{Field: "issue_at", Op: filterq.OpBetween, Values: []string{"preset:this_week"}}}
	html := renderComponent(t, Props{Registry: testRegistry(), Filters: fs, Now: christmas}, false)
	assert.Contains(t, html, `name="f" value="issue_at:between:preset:this_week"`)
	assert.Contains(t, html, "Dec 21–27", "the window shows the dates it means now")
}

func TestDateWindowTodayFollowsTheApplicationZone(t *testing.T) {
	// Fourteen hours ahead and eleven behind never share a calendar day.
	for _, loc := range []*time.Location{time.FixedZone("ahead", 14*3600), time.FixedZone("behind", -11*3600)} {
		ctx := composables.WithLocation(renderCtx(), loc)
		var b strings.Builder
		before := time.Now().In(loc).Format(filterq.DateLayout)
		require.NoError(t, Builder(Props{Registry: testRegistry()}).Render(ctx, &b))
		after := time.Now().In(loc).Format(filterq.DateLayout)
		assert.True(t, strings.Contains(b.String(), `&#34;today&#34;:&#34;`+before) || strings.Contains(b.String(), `&#34;today&#34;:&#34;`+after))
	}
}
