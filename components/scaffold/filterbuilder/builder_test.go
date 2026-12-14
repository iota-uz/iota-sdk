package filterbuilder

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/iota-uz/go-i18n/v2/i18n"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/filterq"
	"github.com/iota-uz/iota-sdk/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/language"
)

// stubPageCtx satisfies types.PageContext returning the key itself for every
// translation, which is enough to assert markup structure.
type stubPageCtx struct{}

func (stubPageCtx) T(key string, _ ...map[string]interface{}) string     { return key }
func (stubPageCtx) TSafe(key string, _ ...map[string]interface{}) string { return key }
func (s stubPageCtx) Namespace(string) types.PageContext                 { return s }
func (stubPageCtx) ToJSLocale() string                                   { return "en-US" }
func (stubPageCtx) GetLocale() language.Tag                              { return language.English }
func (stubPageCtx) GetURL() *url.URL                                     { return &url.URL{Path: "/"} }
func (stubPageCtx) GetLocalizer() *i18n.Localizer                        { return nil }

func renderCtx() context.Context {
	return composables.WithPageCtx(context.Background(), stubPageCtx{})
}

func testRegistry() *Registry {
	return NewRegistry(
		FieldDef{Key: "status", Type: filterq.FieldTypeReference, Label: "Status", Group: "References", Options: []Option{
			{Value: "1", Label: "Active", Count: 120},
			{Value: "2", Label: "Annulled", Count: 0, Disabled: true},
		}},
		FieldDef{Key: "seria", Type: filterq.FieldTypeReference, Label: "Seria", Group: "References", Options: []Option{
			{Value: "EEIU", Label: "EEIU", Count: 12403, Group: "Mandatory"},
			{Value: "GBO", Label: "GBO", Count: 0, Disabled: true, Group: "Voluntary"},
		}},
		FieldDef{Key: "issue_at", Type: filterq.FieldTypeDate, Label: "Issue date", Group: "Dates"},
		FieldDef{Key: "premium", Type: filterq.FieldTypeNumber, Label: "Premium", Group: "Numbers"},
		FieldDef{Key: "reissued", Type: filterq.FieldTypeBool, Label: "Reissued only", Group: "Flags"},
	)
}

func render(t *testing.T, c templ.Component) string {
	t.Helper()
	var buf strings.Builder
	require.NoError(t, c.Render(renderCtx(), &buf))
	return buf.String()
}

func renderComponent(t *testing.T, p Props, oob bool) string {
	t.Helper()
	var buf strings.Builder
	if oob {
		require.NoError(t, BuilderOOB(p).Render(renderCtx(), &buf))
	} else {
		require.NoError(t, Builder(p).Render(renderCtx(), &buf))
	}
	return buf.String()
}

func TestBuilderRendersChipsAndHiddenInputs(t *testing.T) {
	fs := filterq.FilterSet{
		{Field: "status", Op: filterq.OpIs, Values: []string{"1", "2"}},
		{Field: "issue_at", Op: filterq.OpBetween, Values: []string{"preset:this_year"}},
		{Field: "reissued", Op: filterq.OpIs, Values: []string{"true"}},
	}
	html := renderComponent(t, Props{Registry: testRegistry(), Filters: fs}, false)

	// Presence marker always submits.
	assert.Contains(t, html, `name="fb" value="1"`)
	// One hidden codec input per chip, indexed for Alpine edits.
	assert.Contains(t, html, `name="f" value="status:is:1,2" data-fb-chip="0"`)
	assert.Contains(t, html, `name="f" value="issue_at:between:preset:this_year" data-fb-chip="1"`)
	assert.Contains(t, html, `name="f" value="reissued:is:true" data-fb-chip="2"`)
	// Chip summaries resolve option labels and preset locale keys.
	assert.Contains(t, html, "Active, Annulled")
	assert.Contains(t, html, "Scaffold.FilterBuilder.Presets.ThisYear")
	// Default OpIs chip renders "Field: Value" without the calque operator label.
	firstChipEnd := strings.Index(html, `data-fb-chip="1"`)
	require.Positive(t, firstChipEnd)
	firstChip := html[:firstChipEnd]
	assert.Contains(t, firstChip, ">Status:<")
	assert.NotContains(t, firstChip[:strings.Index(firstChip, "data-fb-popover")], "Scaffold.FilterBuilder.Operators.Is")
	// Alpine root + add button.
	assert.Contains(t, html, `x-data="filterBuilder"`)
	assert.Contains(t, html, "Scaffold.FilterBuilder.AddFilter")
	// Clear all appears with >1 chip.
	assert.Contains(t, html, "Scaffold.FilterBuilder.ClearAll")
}

func TestDateEditorEmitsExplicitFlatpickrFormat(t *testing.T) {
	// Regression for eai#3080: the date editor's pickers (single + range) must
	// pass an explicit DateFormat. An empty value serializes as "" and the
	// datePicker Alpine component falls back to the bogus 'z' flatpickr token
	// (dateFormat || 'z'), so the hidden input holds a value filterq.Decode
	// cannot time.Parse against DateLayout (2006-01-02). The condition is then
	// silently dropped and the date filter never applies. "Y-m-d" == DateLayout.
	html := renderComponent(t, Props{Registry: testRegistry()}, false)

	// The date field ("issue_at") draft editor renders both flatpickr pickers
	// (single + range). Each must serialize an explicit Y-m-d dateFormat into
	// its x-data; assert on the serialized field for BOTH (count >= 2), not just
	// a loose "Y-m-d" substring, so a regression on one picker is still caught.
	// HTML-attribute escaping of the JSON quotes is &#34; (verified).
	const wantFmt = `&#34;dateFormat&#34;:&#34;Y-m-d&#34;`
	assert.Contains(t, html, "datePicker(")
	assert.GreaterOrEqual(t, strings.Count(html, wantFmt), 2)
	// Never the empty value that triggers the bogus 'z' flatpickr fallback.
	assert.NotContains(t, html, `&#34;dateFormat&#34;:&#34;&#34;`)
}

func TestBuilderUnknownFieldChipSkipped(t *testing.T) {
	fs := filterq.FilterSet{{Field: "ghost", Op: filterq.OpIs, Values: []string{"1"}}}
	html := renderComponent(t, Props{Registry: testRegistry(), Filters: fs}, false)
	assert.NotContains(t, html, "ghost")
}

func TestBuilderOOBMarksSwap(t *testing.T) {
	html := renderComponent(t, Props{Registry: testRegistry()}, true)
	assert.Contains(t, html, `hx-swap-oob="outerHTML"`)
	assert.Contains(t, html, `id="filter-builder"`)

	// Non-OOB render has no swap marker.
	plain := renderComponent(t, Props{Registry: testRegistry()}, false)
	assert.NotContains(t, plain, "hx-swap-oob")
}

func TestEditorControlsAreNameless(t *testing.T) {
	fs := filterq.FilterSet{
		{Field: "status", Op: filterq.OpIs, Values: []string{"1"}},
		{Field: "issue_at", Op: filterq.OpOn, Values: []string{"2026-06-01"}},
		{Field: "premium", Op: filterq.OpBetween, Values: []string{"100", "200"}},
	}
	html := renderComponent(t, Props{Registry: testRegistry(), Filters: fs}, false)

	// The only named controls are the codec inputs and the presence marker:
	// editor internals must never serialize into the HTMX form request, and must
	// not even carry an empty name="" (the date editors omit the attribute).
	for _, frag := range strings.Split(html, "name=\"")[1:] {
		name := frag[:strings.Index(frag, "\"")]
		assert.Contains(t, []string{"f", "fb"}, name, "unexpected named control %q", name)
	}
	// Guard the templ `else if` trap: omitting the empty name must not leave a
	// stray literal `else` token in the date editor's hidden inputs.
	assert.NotContains(t, html, " else", "stray literal else leaked into rendered markup")
}

func TestGroupedOptionsMarkup(t *testing.T) {
	field, _ := testRegistry().Field("seria")
	html := render(t, GroupedOptions(field.Options, []string{"EEIU"}))

	// Group headers are disabled marker options.
	assert.Contains(t, html, `disabled data-fb-header="1" value="__group:Mandatory"`)
	// Counts travel via data attribute; selection is server-marked.
	assert.Contains(t, html, `value="EEIU" selected data-fb-count="12403"`)
	// Zero-count options are disabled (dimmed).
	assert.Contains(t, html, `value="GBO" disabled data-fb-count="0"`)
}

func referenceOptions(n int) []Option {
	options := make([]Option, n)
	for i := range options {
		options[i] = Opt(strconv.Itoa(i), "Option "+strconv.Itoa(i))
	}
	return options
}

func TestUsesCheckboxList(t *testing.T) {
	grouped := referenceOptions(2)
	grouped[1].Group = "Voluntary"

	tests := []struct {
		name    string
		options []Option
		want    bool
	}{
		{name: "no options keep the empty state", options: nil, want: false},
		{name: "one option", options: referenceOptions(1), want: true},
		{name: "just under the limit", options: referenceOptions(4), want: true},
		{name: "at the limit", options: referenceOptions(5), want: false},
		{name: "any grouped option", options: grouped, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, usesCheckboxList(tt.options))
		})
	}
}

func TestReferenceEditorPicksControlByOptions(t *testing.T) {
	registry := NewRegistry(
		FieldDef{Key: "short", Type: filterq.FieldTypeReference, Label: "Short", Options: referenceOptions(4)},
		FieldDef{Key: "long", Type: filterq.FieldTypeReference, Label: "Long", Options: referenceOptions(5)},
		FieldDef{Key: "seria", Type: filterq.FieldTypeReference, Label: "Seria", Options: []Option{
			{Value: "EEIU", Label: "EEIU", Count: 1, Group: "Mandatory"},
		}},
	)
	editor := func(key string) string {
		field, ok := registry.Field(key)
		require.True(t, ok)
		return render(t, editorPanel(field, nil, -1))
	}

	short := editor("short")
	assert.Equal(t, 4, strings.Count(short, `type="checkbox"`))
	assert.NotContains(t, short, " multiple", "the combobox renders a multiple select")

	for _, key := range []string{"long", "seria"} {
		html := editor(key)
		assert.Contains(t, html, " multiple", key)
		assert.NotContains(t, html, "data-fb-checkboxes", key)
	}
}

func TestCheckboxOptionsMarkup(t *testing.T) {
	html := render(t, CheckboxOptions([]Option{
		{Value: "1", Label: "Active", Count: 12403},
		{Value: "2", Label: "Annulled", Count: 0, Disabled: true},
		Opt("3", "Draft"),
	}, []string{"1"}))

	inputs := checkboxInputs(t, html)
	require.Len(t, inputs, 3)

	assert.Contains(t, inputs[0], ` checked`, "selected values are pre-checked")
	assert.NotContains(t, inputs[1], ` checked`)
	assert.NotContains(t, inputs[2], ` checked`)

	assert.Contains(t, inputs[1], ` disabled`, "zero-count options stay unselectable")
	assert.NotContains(t, inputs[0], ` disabled`)

	for i, value := range []string{"1", "2", "3"} {
		assert.Contains(t, inputs[i], `value="`+value+`"`)
		assert.Contains(t, inputs[i], `data-fb-value`, "fbPanel.collect reads this marker")
		assert.NotContains(t, inputs[i], `name=`, "editor controls must not serialize into the form")
	}

	assert.Contains(t, html, `has-[input:focus-visible]:ring-2`, "the hidden input needs a visible keyboard focus state")
	assert.Contains(t, html, `Number(12403)`, "a counter renders as a badge")
	assert.Contains(t, html, `Number(0)`, "a zero counter is still a counter")
	assert.Equal(t, 2, strings.Count(html, `toLocaleString`), "a negative count means no counter")
}

func TestCheckboxOptionsKeepSelectedDisabledOptionRemovable(t *testing.T) {
	html := render(t, CheckboxOptions([]Option{
		{Value: "1", Label: "Retired", Count: 0, Disabled: true},
		{Value: "2", Label: "Annulled", Count: 0, Disabled: true},
	}, []string{"1"}))

	inputs := checkboxInputs(t, html)
	require.Len(t, inputs, 2)
	assert.Contains(t, inputs[0], ` checked`)
	assert.NotContains(t, inputs[0], ` disabled`, "a selected option must stay removable")
	assert.Contains(t, inputs[1], ` disabled`, "a fresh selection stays blocked")
}

func TestCheckboxOptionsKeepMissingSelectedValues(t *testing.T) {
	html := render(t, CheckboxOptions([]Option{
		{Value: "1", Label: "Active", Count: -1},
	}, []string{"9", "1", "9"}))

	inputs := checkboxInputs(t, html)
	require.Len(t, inputs, 2, "the missing value is rendered once")
	assert.Contains(t, inputs[0], `value="1"`)
	assert.Contains(t, inputs[1], `value="9"`)
	assert.Contains(t, inputs[1], ` checked`, "a missing selected value stays checked so it can be removed")
}

func TestChipEditorPreChecksConditionValues(t *testing.T) {
	fs := filterq.FilterSet{{Field: "status", Op: filterq.OpIs, Values: []string{"2"}}}
	html := renderComponent(t, Props{Registry: testRegistry(), Filters: fs}, false)

	var checked []string
	for _, tag := range checkboxInputs(t, html) {
		if strings.Contains(tag, ` checked`) {
			checked = append(checked, tag)
		}
	}
	require.Len(t, checked, 1)
	assert.Contains(t, checked[0], `value="2"`)
}

// checkboxInputs returns the opening tag of every option checkbox in html.
func checkboxInputs(t *testing.T, html string) []string {
	t.Helper()
	var tags []string
	for _, frag := range strings.Split(html, "<input")[1:] {
		end := strings.Index(frag, ">")
		require.GreaterOrEqual(t, end, 0)
		if tag := frag[:end]; strings.Contains(tag, `type="checkbox"`) && strings.Contains(tag, "data-fb-value") {
			tags = append(tags, tag)
		}
	}
	return tags
}

func TestRegistryDecode(t *testing.T) {
	q := url.Values{filterq.ParamName: []string{"status:is:1", "bogus:is:1"}}
	fs := testRegistry().Decode(q)
	require.Len(t, fs, 1)
	assert.Equal(t, "status", fs[0].Field)
}

func TestPanelArgsEmptyOperatorsNoPanic(t *testing.T) {
	// A field with an explicit empty operator slice and an unknown type would
	// otherwise index operators()[0] out of range and panic at chip render.
	field := FieldDef{Key: "x", Type: filterq.FieldType("mystery"), Operators: []filterq.Operator{}}
	assert.NotPanics(t, func() {
		_ = panelArgs(field, nil, -1)
	})
}

func TestChipValueSummaryCollapsesLongLists(t *testing.T) {
	reg := NewRegistry(FieldDef{Key: "r", Type: filterq.FieldTypeReference, Label: "R", Options: []Option{
		Opt("1", "One"), Opt("2", "Two"), Opt("3", "Three"), Opt("4", "Four"), Opt("5", "Five"),
	}})
	f, _ := reg.Field("r")
	got := chipValueSummary(stubPageCtx{}, f, filterq.Condition{
		Field: "r", Op: filterq.OpIs, Values: []string{"1", "2", "3", "4", "5"},
	})
	assert.Equal(t, "One, Two, Three +2", got)
}

func TestNewRegistryDeduplicatesKeys(t *testing.T) {
	reg := NewRegistry(
		FieldDef{Key: "status", Type: filterq.FieldTypeReference, Label: "First"},
		FieldDef{Key: "agency", Type: filterq.FieldTypeReference, Label: "Agency"},
		FieldDef{Key: "status", Type: filterq.FieldTypeReference, Label: "Second"},
	)

	// Fields(), Field() and Schema() must agree: the duplicate "status" key keeps
	// only its first registration, so no view of the registry diverges.
	require.Len(t, reg.Fields(), 2)
	assert.Equal(t, []string{"status", "agency"}, []string{reg.Fields()[0].Key, reg.Fields()[1].Key})

	f, ok := reg.Field("status")
	require.True(t, ok)
	assert.Equal(t, "First", f.Label, "Field() must resolve to the same entry Fields() keeps")

	assert.Len(t, reg.Schema().Fields, 2, "Schema() must not emit duplicate fields")
}

func TestPopoversStayInsideNarrowScreens(t *testing.T) {
	fs := filterq.FilterSet{{Field: "status", Op: filterq.OpIs, Values: []string{"1"}}}
	html := renderComponent(t, Props{Registry: testRegistry(), Filters: fs}, false)

	// Below the sm breakpoint a popover spans the builder row instead of a fixed 20rem
	// column anchored to its button, which would run off the right edge.
	popovers := strings.Count(html, "data-fb-popover")
	require.Positive(t, popovers)
	assert.Equal(t, popovers, strings.Count(html, "w-full sm:w-80"), "every popover is full width on mobile")
	assert.NotContains(t, html, " w-80 ", "a fixed popover width overflows phones")
	assert.Contains(t, html, `class="relative flex flex-wrap`, "the builder row anchors the popovers on mobile")
	assert.Contains(t, html, `class="sm:relative"`, "button wrappers only anchor popovers from sm up")
}

func TestNullableFieldOffersEmptyOperator(t *testing.T) {
	reg := NewRegistry(
		FieldDef{Key: "project", Type: filterq.FieldTypeReference, Label: "Project", Nullable: true,
			Options: []Option{Opt("p1", "Alpha")}},
		FieldDef{Key: "flag", Type: filterq.FieldTypeBool, Label: "Flag", Nullable: true},
	)
	fs := reg.Decode(url.Values{filterq.ParamName: {"project:empty:", "flag:empty:"}})
	require.Equal(t, filterq.FilterSet{{Field: "project", Op: filterq.OpEmpty}}, fs, "bool flags never take the empty operator")

	html := renderComponent(t, Props{Registry: reg, Filters: fs}, false)
	assert.Contains(t, html, `value="project:empty:"`)
	assert.Contains(t, html, "Scaffold.FilterBuilder.Operators.Empty")
	assert.Contains(t, html, `x-show="op !== &#39;empty&#39;"`, "value controls hide for the empty operator")
}

func TestSingleReferenceFieldTakesOneValue(t *testing.T) {
	reg := NewRegistry(FieldDef{Key: "account", Type: filterq.FieldTypeReference, Label: "Account", Single: true,
		Options: []Option{Opt("a", "A"), Opt("b", "B")}})
	fs := reg.Decode(url.Values{filterq.ParamName: {"account:is:a,b", "account:is:b", "account:is:a"}})
	require.Equal(t, filterq.FilterSet{{Field: "account", Op: filterq.OpIs, Values: []string{"b"}}}, fs,
		"a multi-value condition is dropped and duplicates are not merged for a single-value field")

	html := renderComponent(t, Props{Registry: reg, Filters: fs}, false)
	assert.NotContains(t, html, "data-fb-checkboxes", "a single-value field never uses the checkbox list")
	assert.NotContains(t, html, " multiple", "a single-value field uses a plain select")
}

func TestFlagChipShowsItsValueAndOpensAnEditor(t *testing.T) {
	reg := NewRegistry(FieldDef{Key: "overdue", Type: filterq.FieldTypeBool, Label: "Overdue"})
	for _, tc := range []struct{ value, label, other string }{
		{"true", "Scaffold.FilterBuilder.Yes", "Scaffold.FilterBuilder.No"},
		{"false", "Scaffold.FilterBuilder.No", "Scaffold.FilterBuilder.Yes"},
	} {
		fs := reg.Decode(url.Values{filterq.ParamName: {"overdue:is:" + tc.value}})
		html := renderComponent(t, Props{Registry: reg, Filters: fs}, false)
		chip := html[strings.Index(html, "data-fb-chip-wrapper"):strings.Index(html, "data-fb-popover")]
		assert.Contains(t, chip, tc.label, "the chip names its value")
		assert.NotContains(t, chip, tc.other)
		assert.Contains(t, chip, `x-on:click="edit(0)"`, "a flag chip opens for editing")
		assert.Contains(t, html, `applyBool(&#39;false&#39;)`)
		assert.Contains(t, html, `&#34;value&#34;:&#34;`+tc.value+`&#34;`, "the editor knows the current value")
	}
}

func TestNegatedFlagChipShowsWhatItMeans(t *testing.T) {
	reg := NewRegistry(FieldDef{Key: "overdue", Type: filterq.FieldTypeBool, Label: "Overdue",
		Operators: []filterq.Operator{filterq.OpIsNot}})
	fs := reg.Decode(url.Values{filterq.ParamName: {"overdue:isnot:false"}})
	html := renderComponent(t, Props{Registry: reg, Filters: fs}, false)
	chip := html[strings.Index(html, "data-fb-chip-wrapper"):strings.Index(html, "data-fb-popover")]
	assert.Contains(t, chip, "Scaffold.FilterBuilder.Yes", "is not false reads as Yes")
	assert.NotContains(t, chip, "Scaffold.FilterBuilder.No")
	assert.Contains(t, html, `&#34;value&#34;:&#34;true&#34;`, "the editor presses Yes")
	assert.Contains(t, html, `&#34;op&#34;:&#34;isnot&#34;`, "the editor keeps the chip's operator")
}

func TestOpIsChipUsesAttachedColonAndEditorUsesOperatorLabel(t *testing.T) {
	for _, tc := range []struct{ locale, label string }{
		{"en", "is"}, {"ru", "является"}, {"uz", "ga teng"}, {"uz-Cyrl", "га тенг"},
	} {
		t.Run(tc.locale, func(t *testing.T) {
			bundle := i18n.NewBundle(language.English)
			_, err := bundle.LoadMessageFile("../../../modules/core/presentation/locales/" + tc.locale + ".json")
			require.NoError(t, err)
			ctx := composables.WithPageCtx(t.Context(), types.NewPageContext(
				language.Make(tc.locale), &url.URL{Path: "/"}, i18n.NewLocalizer(bundle, tc.locale),
			))
			reg := testRegistry()
			field, ok := reg.Field("status")
			require.True(t, ok)
			cond := filterq.Condition{Field: field.Key, Op: filterq.OpIs, Values: []string{"1"}}
			var chip strings.Builder
			require.NoError(t, Chip(Props{Registry: reg}, 0, cond).Render(ctx, &chip))
			assert.Regexp(t, `>Status:</span>\s*<span[^>]*>Active</span>`, chip.String())
			var panel strings.Builder
			require.NoError(t, editorPanel(field, &cond, 0).Render(ctx, &panel))
			assert.Contains(t, panel.String(), `<option value="is" selected>`+tc.label+`</option>`)
		})
	}
}
