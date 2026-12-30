package filterbuilder

import (
	"slices"
	"time"

	"github.com/a-h/templ"
	"github.com/iota-uz/iota-sdk/pkg/filterq"
	"golang.org/x/text/language"
)

// dateStyle is how a locale writes dates in the date window: in its editable
// fields and in the short captions of the ready periods.
type dateStyle struct {
	// pattern is the field format for the fbDatePanel Alpine factory
	// ("dd", "mm" and "yyyy" with separators).
	pattern string
	// day, dayYear and dayShortYear are Go layouts of one caption bound.
	day, dayYear, dayShortYear string
	// tail is the layout of the second bound inside the same month when the
	// month comes first ("Dec 21–27"); empty for day-first locales, where the
	// first bound shrinks to its day instead ("21–27.12").
	tail string
	// yearFirst puts a past year on the first bound ("2025-10-01–12-31").
	yearFirst bool
	dash      string
}

func dateStyleFor(locale language.Tag) dateStyle {
	switch base, _ := locale.Base(); base.String() {
	case "ru", "uz":
		return dateStyle{pattern: "dd.mm.yyyy", day: "02.01", dayYear: "02.01.2006", dayShortYear: "02.01.06", dash: "–"}
	case "pt":
		return dateStyle{pattern: "dd/mm/yyyy", day: "02/01", dayYear: "02/01/2006", dayShortYear: "02/01/06", dash: "–"}
	case "en":
		return dateStyle{pattern: "yyyy-mm-dd", day: "Jan 2", dayYear: "Jan 2, 2006", dayShortYear: "Jan 2, 06", tail: "2", dash: " – "}
	}
	return dateStyle{pattern: "yyyy-mm-dd", day: "01-02", dayYear: "2006-01-02", dayShortYear: "06-01-02", tail: "02", yearFirst: true, dash: "–"}
}

// caption writes the actual dates of a period next to its name. The year is
// shown only when it is not the current one.
func (s dateStyle) caption(from, to, now time.Time) string {
	if from.Year() != to.Year() {
		return from.Format(s.dayShortYear) + s.dash + to.Format(s.dayShortYear)
	}
	pastYear := from.Year() != now.Year()
	if pastYear && from.YearDay() == 1 && to.Month() == time.December && to.Day() == 31 {
		return from.Format("2006")
	}
	first, last := s.day, s.day
	if pastYear {
		if s.yearFirst || from.Equal(to) {
			first = s.dayYear
		} else {
			last = s.dayYear
		}
	}
	if from.Equal(to) {
		return from.Format(first)
	}
	if from.Month() != to.Month() {
		return from.Format(first) + s.dash + to.Format(last)
	}
	if s.tail == "" {
		return from.Format("02") + "–" + to.Format(last)
	}
	end := s.tail
	if last == s.dayYear {
		end += ", 2006"
	}
	return from.Format(first) + "–" + to.Format(end)
}

// datePresets returns the field's ready periods the editor can offer, without
// PresetAllTime, which hasAllTime reports separately.
func (f FieldDef) datePresets() []filterq.DatePreset {
	return slices.DeleteFunc(slices.Clone(f.presets()), func(p filterq.DatePreset) bool { return !p.Valid() })
}

// hasAllTime reports whether the editor offers "all time". It removes the
// chip's condition, so there is nothing to offer while adding a filter.
func (f FieldDef) hasAllTime(chipIdx int) bool {
	return chipIdx >= 0 && slices.Contains(f.presets(), filterq.PresetAllTime)
}

// datePanelArgs serializes fbDatePanel's config. A relative period travels as
// its token together with the dates it means now, so a reopened window shows
// the choice while the condition stays relative.
func datePanelArgs(field FieldDef, cond *filterq.Condition, chipIdx int, now time.Time, locale string, style dateStyle) string {
	var op, preset, from, to string
	if ops := field.operators(); len(ops) > 0 {
		op = string(ops[0])
		if slices.Contains(ops, filterq.OpBetween) {
			op = string(filterq.OpBetween)
		}
	}
	if cond != nil {
		op = string(cond.Op)
		if p, ok := cond.Preset(); ok {
			preset = string(p)
		}
		if start, end, ok := cond.DateRange(now); ok {
			from, to = start.Format(filterq.DateLayout), end.Format(filterq.DateLayout)
		} else if len(cond.Values) == 1 {
			from = cond.Values[0]
		}
	}
	s, err := templ.JSONString(map[string]any{
		"field":   field.Key,
		"chip":    chipIdx,
		"op":      op,
		"preset":  preset,
		"from":    from,
		"to":      to,
		"today":   now.Format(filterq.DateLayout),
		"locale":  locale,
		"pattern": style.pattern,
	})
	if err != nil {
		return "{}"
	}
	return s
}

// dateFieldKeys lists the date fields as a JSON array: their editor needs a
// wider "add filter" popover than the others.
func dateFieldKeys(fields []FieldDef) string {
	keys := []string{}
	for _, f := range fields {
		if f.Type == filterq.FieldTypeDate {
			keys = append(keys, f.Key)
		}
	}
	s, err := templ.JSONString(keys)
	if err != nil {
		return "[]"
	}
	return s
}
