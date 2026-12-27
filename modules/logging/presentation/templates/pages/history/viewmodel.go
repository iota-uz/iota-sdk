package history

import (
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/iota-uz/iota-sdk/components/scaffold/filterbuilder"
	"github.com/iota-uz/iota-sdk/modules/logging/domain/aggregates/businessevent"
	"github.com/iota-uz/iota-sdk/modules/logging/history"
	"github.com/iota-uz/iota-sdk/pkg/fielddiff"
	"github.com/iota-uz/iota-sdk/pkg/filterq"
)

type State string

const (
	StateReady   State = ""
	StateEmpty   State = "empty"
	StateDenied  State = "denied"
	StateInvalid State = "invalid"
	StateError   State = "error"
)

// Filter field keys of the page's chip builder; they are also the `f` parameter field names.
const (
	FieldPeriod    = "period"
	FieldResource  = "resource"
	FieldEventType = "event_type"
	FieldChannel   = "channel"
	FieldOutcome   = "outcome"
	FieldActor     = "actor"
)

// Tab narrows the timeline by who usually looks for what: people's work, calls of other
// applications, or what the system did by itself.
type Tab string

const (
	TabPeople Tab = "people"
	TabAPI    Tab = "api"
	TabAuto   Tab = "auto"
	TabAll    Tab = "all"
)

// Tabs are the tabs in display order.
var Tabs = []Tab{TabPeople, TabAPI, TabAuto, TabAll}

// PeopleChannels are the channels a person works through.
var PeopleChannels = []businessevent.Channel{
	businessevent.ChannelUI, businessevent.ChannelMCP, businessevent.ChannelChat, businessevent.ChannelImport,
}

// channels are the channels of the tab; nil means every one, the former action log included.
func (t Tab) channels() []string {
	switch t {
	case TabPeople:
		channels := make([]string, len(PeopleChannels))
		for i, c := range PeopleChannels {
			channels[i] = string(c)
		}
		return channels
	case TabAPI:
		return []string{string(businessevent.ChannelAPI)}
	case TabAuto:
		return []string{string(businessevent.ChannelJob)}
	case TabAll:
	}
	return nil
}

// Filters are the page's URL parameters. Resource and ID pin the page to one resource or object
// and come from links; the chip builder owns the rest as Conditions.
type Filters struct {
	Resource  string
	ID        string
	Actor     string
	ActorName string
	// Search is what the reader typed to find an object by.
	Search string
	// Tab is the tab the reader chose; ActiveTab is the one shown.
	Tab        Tab
	Conditions filterq.FilterSet
	Cursor     string
	// Day is the last day already on screen when the next page is appended.
	Day string
}

// ActiveTab is the chosen tab. Without a choice the journal opens on people's work, but one object, one
// actor or a search shows everything there is. A channel filter already says what the tabs do, so it
// replaces them.
func (f Filters) ActiveTab() Tab {
	if f.Conditions.Has(FieldChannel) {
		return TabAll
	}
	if slices.Contains(Tabs, f.Tab) {
		return f.Tab
	}
	if f.ID != "" || f.Actor != "" || f.Search != "" || f.Conditions.Has(FieldActor) {
		return TabAll
	}
	return TabPeople
}

// TabURL opens another tab with the same filters but the channel, which the tab decides.
func (f Filters) TabURL(basePath string, tab Tab) string {
	f.Conditions = slices.DeleteFunc(slices.Clone(f.Conditions), func(c filterq.Condition) bool { return c.Field == FieldChannel })
	f.Tab = tab
	return f.URL(basePath)
}

// ParseFilters reads the page's URL parameters; schema is the chip builder's. A bare resource
// parameter, as linked from lists, becomes a resource condition.
func ParseFilters(values url.Values, schema filterq.Schema) Filters {
	f := Filters{
		ID:         values.Get("id"),
		Actor:      values.Get("actor"),
		ActorName:  values.Get("actor_name"),
		Search:     strings.TrimSpace(values.Get("q")),
		Tab:        Tab(values.Get("tab")),
		Day:        values.Get("day"),
		Conditions: filterq.Decode(values, schema),
		Cursor:     values.Get("cursor"),
	}
	resource := values.Get("resource")
	switch {
	case f.ID != "":
		f.Resource = resource
	case resource != "" && !f.Conditions.Has(FieldResource):
		f.Conditions = append(filterq.FilterSet{{Field: FieldResource, Op: filterq.OpIs, Values: []string{resource}}}, f.Conditions...)
	}
	return f
}

// Query turns the filters into a history query; days start and end in loc, the application time zone.
func (f Filters) Query(loc *time.Location, now time.Time) history.Query {
	if loc == nil {
		loc = time.UTC
	}
	q := history.Query{Scope: history.Scope{Kind: history.ScopeAll}, Search: f.Search, ActorID: f.Actor, Channels: f.ActiveTab().channels(), Cursor: f.Cursor}
	if f.ID != "" {
		q.Scope = history.Scope{Kind: history.ScopeEntity, Resource: f.Resource, ID: f.ID}
	}
	var from, to *time.Time
	for _, c := range f.Conditions {
		switch c.Field {
		case FieldResource:
			if f.ID == "" {
				q.Resources = c.Values
			}
		case FieldEventType:
			q.EventTypes = c.Values
		case FieldChannel:
			q.Channels = c.Values
		case FieldActor:
			q.ActorIDs = c.Values
		case FieldOutcome:
			q.Outcomes = make([]businessevent.Outcome, len(c.Values))
			for i, v := range c.Values {
				q.Outcomes[i] = businessevent.Outcome(v)
			}
		case FieldPeriod:
			lo, hi, ok := c.DayBounds(now.In(loc))
			if !ok {
				continue
			}
			if lo != nil && (from == nil || lo.After(*from)) {
				from = lo
			}
			if hi != nil && (to == nil || hi.Before(*to)) {
				to = hi
			}
		}
	}
	if from != nil {
		q.From = from.Format(time.RFC3339)
	}
	if to != nil {
		q.To = to.Format(time.RFC3339)
	}
	return q
}

// URL keeps the scope and filters while replacing the given parameters; an empty value removes one.
func (f Filters) URL(basePath string, set ...string) string {
	values := url.Values{}
	for key, value := range map[string]string{"id": f.ID, "actor": f.Actor, "actor_name": f.ActorName, "q": f.Search, "tab": string(f.Tab)} {
		if value != "" {
			values.Set(key, value)
		}
	}
	if f.ID != "" && f.Resource != "" {
		values.Set("resource", f.Resource)
	}
	if len(f.Conditions) > 0 {
		values.Set(filterq.PresenceParam, "1")
		filterq.EncodeTo(f.Conditions, values)
	}
	for i := 0; i+1 < len(set); i += 2 {
		if set[i+1] == "" {
			values.Del(set[i])
		} else {
			values.Set(set[i], set[i+1])
		}
	}
	if len(values) == 0 {
		return basePath
	}
	return basePath + "?" + values.Encode()
}

// Scope drops everything but the pinned resource and object.
func (f Filters) Scope() Filters {
	return Filters{Resource: f.Resource, ID: f.ID}
}

func (f Filters) Filtered() bool {
	return f.Actor != "" || f.Search != "" || len(f.Conditions) > 0
}

type PageProps struct {
	BasePath  string
	EventsURL string
	Filters   Filters
	Scope     string
	Builder   filterbuilder.Props
}

type EventsProps struct {
	BasePath string
	RetryURL string
	Filters  Filters
	State    State
	Days     []Day
	NextURL  string
	// Location is the time zone of the days and times on the page.
	Location *time.Location
}

// Day is the events of one calendar day.
type Day struct {
	// Key is the day as 2006-01-02.
	Key string
	// Date is midnight of the day.
	Date   time.Time
	Groups [][]Event
}

type Event struct {
	history.Item
}

// Days splits events, newest first, by calendar day in loc, and joins consecutive events of one
// operation, so a bulk action reads as one entry.
func Days(items []history.Item, loc *time.Location) []Day {
	var days []Day
	for _, item := range items {
		at := item.OccurredAt.In(loc)
		key := at.Format(time.DateOnly)
		if len(days) == 0 || days[len(days)-1].Key != key {
			days = append(days, Day{Key: key, Date: time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, loc)})
		}
		day := &days[len(days)-1]
		event := Event{Item: item}
		last := len(day.Groups) - 1
		if last >= 0 && item.OperationID != nil && day.Groups[last][0].OperationID != nil && *day.Groups[last][0].OperationID == *item.OperationID {
			day.Groups[last] = append(day.Groups[last], event)
			continue
		}
		day.Groups = append(day.Groups, []Event{event})
	}
	return days
}

// maxHighlights is how many changed fields fit in an event's row.
const maxHighlights = 2

// Highlights are the first fields the event gave a new readable value, shown without opening it. The
// creation or deletion of an object has none: its title says it all. Neither has a value the row already
// shows as the name of its object, such as a number it was given.
func (e Event) Highlights() []history.FieldDisplay {
	var out []history.FieldDisplay
	for _, c := range e.Display {
		if !hasBefore(c) || !hasAfter(c) {
			continue
		}
		for _, f := range c.Fields {
			if f.Before.State == fielddiff.StateRedacted || f.After.State == fielddiff.StateRedacted || Blank(f.After) || e.names(f.After.Text) {
				continue
			}
			if out = append(out, f); len(out) == maxHighlights {
				return out
			}
		}
	}
	return out
}

func (e Event) names(text string) bool {
	return slices.ContainsFunc(e.Subjects, func(s history.Subject) bool { return s.Name == text })
}

// ChangeTable is the change of one object as a table: only the columns and rows that say something.
type ChangeTable struct {
	history.ChangeDisplay
	Before, After bool
}

// Tables drops the empty side of a created or deleted object together with the fields it left empty.
func (e Event) Tables() []ChangeTable {
	tables := make([]ChangeTable, 0, len(e.Display))
	for _, c := range e.Display {
		table := ChangeTable{ChangeDisplay: c, Before: hasBefore(c), After: hasAfter(c)}
		if !table.Before && !table.After {
			table.Before, table.After = true, true
		}
		if table.Before != table.After {
			table.Fields = slices.DeleteFunc(slices.Clone(c.Fields), func(f history.FieldDisplay) bool { return Blank(f.Before) && Blank(f.After) })
		}
		tables = append(tables, table)
	}
	return tables
}

// hasBefore reports that the object existed before the event. A field that was empty then is a value
// too: only an object that was not there has every field absent.
func hasBefore(c history.ChangeDisplay) bool {
	return slices.ContainsFunc(c.Fields, func(f history.FieldDisplay) bool { return f.Before.State != fielddiff.StateAbsent })
}

func hasAfter(c history.ChangeDisplay) bool {
	return slices.ContainsFunc(c.Fields, func(f history.FieldDisplay) bool { return f.After.State != fielddiff.StateAbsent })
}

// Blank reports a value that is not there; a hidden value is there.
func Blank(v history.ValueDisplay) bool {
	return v.State == fielddiff.StateAbsent || v.State == fielddiff.StateValue && (v.Text == "" || v.Text == "—")
}

func ActorName(a *businessevent.ActorSnapshot) string {
	if a == nil {
		return ""
	}
	if a.Kind != businessevent.ActorUser {
		return a.DisplayName
	}
	name := strings.Join(strings.Fields(a.LastName+" "+a.FirstName+" "+a.MiddleName), " ")
	if name == "" {
		return "#" + a.UserID
	}
	return name
}

// Value renders a stored field value for reading; hidden and absent values are told apart by the caller.
func Value(v fielddiff.FieldValue) string {
	return history.FormatValue(v)
}

// TimeValue is the RFC 3339 form of an event time, rendered by components.LocalDateTime.
func TimeValue(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}
