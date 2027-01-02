// Package graph is the automation graph format: one JSON document is the source of truth of a graph
// version. It holds the format (Graph, Decode, JSONSchema), the catalog types a product registers (events,
// node types, subjects), the save-time validator and the pure interpreter of one step and of dry run.
//
// The package is pure: no database, no IO, no SDK modules. Engines, editors and catalogs build on it.
package graph

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/big"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Graph is the content of one immutable version. Its id, version number, enabled flag and layout are kept
// by its owner, outside the version.
type Graph struct {
	Name        string    `json:"name"`                  // 1..120 after trim
	Description string    `json:"description,omitempty"` // ≤ 2000
	RunAs       RunAs     `json:"run_as"`                // owner (default) | initiator
	Triggers    []Trigger `json:"triggers"`              // 1..SizeLimits.Triggers
	Nodes       []Node    `json:"nodes"`                 // ≤ 200
	Edges       []Edge    `json:"edges"`                 // ≤ 500
	// OutputSchema is the JSON Schema (an object) of the run's output: what each end node's output gives,
	// checked when the graph is saved and when an end node ends the run. A run_automation of the graph
	// reads it as nodes.<id>.output.output. Empty: the output is untyped.
	OutputSchema map[string]any `json:"output_schema,omitempty"`
}

// RunAs is whose rights a run has.
type RunAs string

const (
	RunAsOwner     RunAs = "owner"
	RunAsInitiator RunAs = "initiator"
)

// Trigger starts a run on an event of the catalog.
type Trigger struct {
	ID     string         `json:"id"`               // ^[a-z][a-z0-9_]{0,39}$
	Event  string         `json:"event"`            // an event key of the catalog
	Filter string         `json:"filter,omitempty"` // CEL bool, ≤ 2000
	Params map[string]any `json:"params,omitempty"` // by EventSpec.TriggerParams or Match
	// IncludeSelf lets the trigger start on events the graph caused itself: an event published by a step
	// of a run of this graph (its Origin) or an inbound message the connector sent itself (event.by_self).
	// By default such events start nothing, so a graph does not loop on its own effects.
	IncludeSelf bool `json:"include_self,omitempty"`
	// Collect merges inbound events with one key inside a window into one run (an inbound trigger only).
	Collect *Collect `json:"collect,omitempty"`
}

// Collect is how a trigger merges inbound events: events whose Key (CEL over event) is the same inside
// Window start one run, in which event is the last one and events all of them in order. Each new event
// extends the window, up to 2×Window from the first one and Max events.
type Collect struct {
	Key    string `json:"key"`           // CEL, the merge key; its value is turned into a string
	Window string `json:"window"`        // duration as in timeouts (30s, 5m), 10s..30m
	Max    int    `json:"max,omitempty"` // 1..50, default 50
}

// Limits of Collect.
const (
	CollectMinWindow = 10 * time.Second
	CollectMaxWindow = 30 * time.Minute
	CollectMaxEvents = 50
)

// WindowDuration is the parsed window; ok is false for a window that is not a duration in range.
func (c Collect) WindowDuration() (time.Duration, bool) {
	ms, ok := DurationMs(c.Window)
	d := time.Duration(ms) * time.Millisecond
	if !ok || d < CollectMinWindow || d > CollectMaxWindow {
		return 0, false
	}
	return d, true
}

// MaxEvents is Max with its default.
func (c Collect) MaxEvents() int {
	if c.Max <= 0 || c.Max > CollectMaxEvents {
		return CollectMaxEvents
	}
	return c.Max
}

// Node is one step of the graph: a node type of the catalog with its params.
type Node struct {
	ID     string         `json:"id"` // the trigger id pattern; one namespace with triggers
	Type   string         `json:"type"`
	Params map[string]any `json:"params"`
}

// Edge connects an outcome of a node (or a trigger's `fired`) to a node or to `ignore`.
type Edge struct {
	From EdgeFrom `json:"from"`
	To   string   `json:"to"` // a node id or "ignore"
}

// EdgeFrom is the outcome an edge leaves from.
type EdgeFrom struct {
	Node    string `json:"node"`    // a node or trigger id
	Outcome string `json:"outcome"` // "fired" for a trigger
}

// Layout is where an editor draws each node and trigger, by id. Not part of a version: moving a node makes
// no version.
type Layout map[string]XY

// XY is a place on the canvas.
type XY struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

const (
	// Ignore is the edge target that ends a run on an outcome on purpose.
	Ignore = "ignore"
	// TriggerOutcome is the one outcome of a trigger.
	TriggerOutcome = "fired"
	// MaxTriggers, MaxNodes and MaxEdges bound an ordinary graph (DefaultLimits); an author scope may allow
	// more, up to HardLimits (engine.AuthorScope.Limits).
	MaxTriggers = 200
	MaxNodes    = 250
	MaxEdges    = 1000
	// MaxLayoutPlaces is the most places a layout holds: one per node and trigger of the largest graph.
	MaxLayoutPlaces = hardNodes + hardTriggers

	// The largest graph the format holds (HardLimits): a notification graph of a module with that many events,
	// whatever their audiences: a delivery node per trigger and the end, an edge from each trigger and the
	// three outcomes of each delivery node (#1351).
	hardTriggers = 1000
	hardNodes    = hardTriggers + 1
	hardEdges    = 4 * hardTriggers
)

var idRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

// IsID reports whether s is a valid node, trigger or outcome id.
func IsID(s string) bool { return idRe.MatchString(s) }

// GraphError is one reason a graph, a layout or a catalog is refused.
type GraphError struct {
	Path    string `json:"path"` // "nodes[2].params.expression", "edges[0].to", "graph"
	Code    string `json:"code"`
	Message string `json:"message"`
	Line    int    `json:"line,omitempty"` // for CEL: the position inside the expression
	Column  int    `json:"column,omitempty"`
	// Fix is an action that resolves the issue, which an editor may offer (nil: none).
	Fix *Fix `json:"fix,omitempty"`
}

// Fix resolves an issue by removing a value of the graph: Remove is its path ("nodes[2].params.tool_schema"),
// Label what the action is called. A save after it fills the value again (a schema pinned anew).
type Fix struct {
	Remove string `json:"remove"`
	Label  string `json:"label"`
	// Split, instead of Remove, gives a trigger its own copy of a node: the copy takes the node's type,
	// current params (without the values Drop names) and outgoing edges, and the trigger's direct edges to
	// the node go to the copy.
	Split *SplitFix `json:"split,omitempty"`
}

// SplitFix moves Trigger off Node onto a copy of it. Drop names, by the path of a list param
// ("recipients.recipient_keys"), the values the copy leaves out of the node's params as they are when the
// fix is applied, so edits made after the check are kept.
type SplitFix struct {
	Trigger string `json:"trigger"`
	// Event is the trigger's event the check judged: a split of a trigger whose event changed since is not applied.
	Event string              `json:"event"`
	Node  string              `json:"node"`
	Drop  map[string][]string `json:"drop"`
	// Require names list params ("recipients.users") of which the copy must keep at least one non-empty
	// once Drop is applied; otherwise the split resolves nothing and is not applied. Empty: no condition.
	Require []string `json:"require,omitempty"`
}

func (e GraphError) Error() string { return e.Path + ": " + e.Message }

// Error codes. The list is open: behaviors and product rules add their own.
const (
	CodeInvalid             = "invalid"
	CodeUnknownEvent        = "unknown_event"
	CodeUnknownNodeType     = "unknown_node_type"
	CodeUnsupportedBehavior = "unsupported_behavior"
	CodeUnknownOutcome      = "unknown_outcome"
	CodeDuplicateID         = "duplicate_id"
	CodeUnconnected         = "unconnected"
	// CodeUnknownVariableForTrigger: a node reads a variable that a trigger leading to it does not have.
	CodeUnknownVariableForTrigger = "unknown_variable_for_trigger"
	CodeUnreachable               = "unreachable"
	CodeCycleWithoutWait          = "cycle_without_wait"
	CodeExpressionType            = "expression_type"
	CodeExpressionSyntax          = "expression_syntax"
	CodeParams                    = "params"
	CodeLimit                     = "limit"
)

const graphSchema = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "Automation graph",
  "description": "The content of one immutable version of an automation graph.",
  "type": "object",
  "properties": {
    "name": {"type": "string", "pattern": "^[\t\n\u000b\f\r \u0085   -     　]*[^\t\n\u000b\f\r \u0085   -     　](?:[\\s\\S]{0,118}[^\t\n\u000b\f\r \u0085   -     　])?[\t\n\u000b\f\r \u0085   -     　]*$", "description": "1 to 120 characters (code points; validate the pattern in Unicode mode) once whitespace at the edges is trimmed: the Unicode White_Space characters, as Go strings.TrimSpace. The graph keeps the trimmed name. The pattern uses no engine-specific escapes: the whitespace characters are literal."},
    "description": {"type": "string", "maxLength": 2000},
    "run_as": {"enum": ["owner", "initiator"], "default": "owner"},
    "triggers": {
      "type": "array", "minItems": 1, "maxItems": 1000,
      "items": {
        "type": "object",
        "properties": {
          "id": {"$ref": "#/$defs/id"},
          "event": {"$ref": "#/$defs/key"},
          "filter": {"type": "string", "maxLength": 2000, "description": "CEL of type bool."},
          "params": {"type": "object", "description": "By the event's trigger_params or match fields."},
          "include_self": {"type": "boolean", "description": "Start also on events this graph caused itself (its own steps, its connector's own messages)."},
          "collect": {
            "type": "object",
            "description": "Inbound triggers: events with one key inside the window start one run (event: the last, events: all).",
            "properties": {
              "key": {"type": "string", "minLength": 1, "maxLength": 2000, "description": "CEL, the merge key."},
              "window": {"type": "string", "pattern": "^[1-9][0-9]{0,5}(s|m|h)$", "description": "10s..30m"},
              "max": {"type": "integer", "minimum": 1, "maximum": 50}
            },
            "required": ["key", "window"],
            "additionalProperties": false
          }
        },
        "required": ["id", "event"],
        "additionalProperties": false
      }
    },
    "nodes": {
      "type": "array", "maxItems": 1001,
      "items": {
        "type": "object",
        "properties": {
          "id": {"$ref": "#/$defs/id"},
          "type": {"$ref": "#/$defs/key"},
          "params": {"type": "object", "description": "By the node type's params schema."}
        },
        "required": ["id", "type", "params"],
        "additionalProperties": false
      }
    },
    "edges": {
      "type": "array", "maxItems": 4000,
      "items": {
        "type": "object",
        "properties": {
          "from": {
            "type": "object",
            "properties": {
              "node": {"$ref": "#/$defs/id"},
              "outcome": {"type": "string", "minLength": 1, "maxLength": 40}
            },
            "required": ["node", "outcome"],
            "additionalProperties": false
          },
          "to": {"$ref": "#/$defs/id", "description": "A node id, or ignore."}
        },
        "required": ["from", "to"],
        "additionalProperties": false
      }
    },
    "output_schema": {"type": "object", "description": "JSON Schema (type object) of the run's output, which end nodes give by their output param."}
  },
  "required": ["name", "triggers", "nodes", "edges"],
  "additionalProperties": false,
  "$defs": {
    "id": {"type": "string", "pattern": "^[a-z][a-z0-9_]{0,39}$"},
    "key": {"type": "string", "minLength": 1, "maxLength": 120}
  }
}`

// JSONSchema is the graph format as JSON Schema, for clients in other languages.
func JSONSchema() json.RawMessage { return json.RawMessage(graphSchema) }

var (
	compiledGraph     *jsonschema.Schema
	compiledGraphOnce sync.Once
)

func graphValidator() *jsonschema.Schema {
	compiledGraphOnce.Do(func() {
		s, err := compileSchema(json.RawMessage(graphSchema))
		if err != nil {
			panic(fmt.Sprintf("automation graph schema: %v", err))
		}
		compiledGraph = s
	})
	return compiledGraph
}

// Decode reads a graph strictly: unknown keys, wrong types, lengths and limits are errors with their paths.
// Numbers inside params are json.Number.
func Decode(raw []byte) (Graph, []GraphError) {
	var doc any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		return Graph{}, []GraphError{{Path: "graph", Code: CodeInvalid, Message: "not JSON: " + err.Error()}}
	}
	if _, err := dec.Token(); err != io.EOF {
		return Graph{}, []GraphError{{Path: "graph", Code: CodeInvalid, Message: "unexpected data after the graph"}}
	}
	if errs := structureErrors(doc); len(errs) > 0 {
		return Graph{}, errs
	}
	o := doc.(map[string]any)
	g := Graph{Name: TrimName(o["name"].(string)), RunAs: RunAsOwner}
	if d, ok := o["description"].(string); ok {
		g.Description = d
	}
	if r, ok := o["run_as"].(string); ok {
		g.RunAs = RunAs(r)
	}
	if os, ok := o["output_schema"].(map[string]any); ok && len(os) > 0 {
		g.OutputSchema = os
	}
	for _, t := range o["triggers"].([]any) {
		tm := t.(map[string]any)
		tr := Trigger{ID: tm["id"].(string), Event: tm["event"].(string)}
		if f, ok := tm["filter"].(string); ok {
			tr.Filter = f
		}
		if p, ok := tm["params"].(map[string]any); ok {
			tr.Params = p
		}
		if b, ok := tm["include_self"].(bool); ok {
			tr.IncludeSelf = b
		}
		if c, ok := tm["collect"].(map[string]any); ok {
			col := &Collect{}
			col.Key, _ = c["key"].(string)
			col.Window, _ = c["window"].(string)
			if n, ok := c["max"].(json.Number); ok {
				// 4, 4.0 and 4e0 are the same integer (the schema checked it is one); a value that is not an
				// integer stays out of range, so validation refuses it.
				col.Max = -1
				if r, ok := new(big.Rat).SetString(string(n)); ok && r.IsInt() && r.Num().IsInt64() && r.Num().Int64() <= CollectMaxEvents {
					col.Max = int(r.Num().Int64())
				}
			}
			tr.Collect = col
		}
		g.Triggers = append(g.Triggers, tr)
	}
	g.Nodes = []Node{}
	for _, n := range o["nodes"].([]any) {
		nm := n.(map[string]any)
		g.Nodes = append(g.Nodes, Node{ID: nm["id"].(string), Type: nm["type"].(string), Params: nm["params"].(map[string]any)})
	}
	g.Edges = []Edge{}
	for _, e := range o["edges"].([]any) {
		em := e.(map[string]any)
		from := em["from"].(map[string]any)
		g.Edges = append(g.Edges, Edge{From: EdgeFrom{Node: from["node"].(string), Outcome: from["outcome"].(string)}, To: em["to"].(string)})
	}
	if errs := nameErrors(g.Name); len(errs) > 0 {
		return Graph{}, errs
	}
	return g, nil
}

// structureErrors checks a decoded document against the format's schema. A string name is checked by
// nameErrors (invalid when blank, limit when too long), not by the pattern that mirrors that rule for clients.
func structureErrors(doc any) []GraphError {
	found := validateInstance(graphValidator(), doc)
	out := make([]GraphError, 0, len(found)+1)
	nameIsString := false
	if o, ok := doc.(map[string]any); ok {
		if name, ok := o["name"].(string); ok {
			nameIsString = true
			out = append(out, nameErrors(name)...)
		}
	}
	for _, i := range found {
		path := pathOf("", i.Path)
		if path == "name" && nameIsString {
			continue
		}
		code := CodeInvalid
		if i.Limit {
			code = CodeLimit
		}
		if path == "" {
			path = "graph"
		}
		out = append(out, GraphError{Path: path, Code: code, Message: i.Message})
		if len(out) >= maxErrors {
			break
		}
	}
	return out
}

// TrimName is a graph name as the graph keeps it: whitespace at the edges trimmed (strings.TrimSpace; the
// schema's name pattern uses the same class).
func TrimName(name string) string { return strings.TrimSpace(name) }

func nameErrors(name string) []GraphError {
	n := utf8.RuneCountInString(TrimName(name))
	if n == 0 {
		return []GraphError{{Path: "name", Code: CodeInvalid, Message: "a graph has a name"}}
	}
	if n > 120 {
		return []GraphError{{Path: "name", Code: CodeLimit, Message: "a name has at most 120 characters"}}
	}
	return nil
}

// ValidateLayout checks a layout: at most 240 places, ids of the id pattern, finite coordinates.
func ValidateLayout(l Layout) []GraphError {
	var out []GraphError
	if len(l) > MaxLayoutPlaces {
		out = append(out, GraphError{Path: "layout", Code: CodeLimit, Message: fmt.Sprintf("at most %d places, one per node and trigger", MaxLayoutPlaces)})
	}
	for _, id := range sortedKeys(l) {
		xy := l[id]
		if !IsID(id) {
			out = append(out, GraphError{Path: "layout." + id, Code: CodeInvalid, Message: "not a node or trigger id"})
		}
		if math.IsNaN(xy.X) || math.IsInf(xy.X, 0) || math.IsNaN(xy.Y) || math.IsInf(xy.Y, 0) {
			out = append(out, GraphError{Path: "layout." + id, Code: CodeInvalid, Message: "coordinates are finite numbers"})
		}
	}
	return out
}

// LayoutOf keeps only the places of the graph's triggers and nodes: what an owner keeps after a save.
func LayoutOf(g Graph, l Layout) Layout {
	out := Layout{}
	for _, t := range g.Triggers {
		if xy, ok := l[t.ID]; ok {
			out[t.ID] = xy
		}
	}
	for _, n := range g.Nodes {
		if xy, ok := l[n.ID]; ok {
			out[n.ID] = xy
		}
	}
	return out
}

// FreeID is a readable id for a new trigger or node: base, else base_2, base_3, … — the first one the graph
// does not use. Existing ids are never renamed: schedules, run keys and journals name them.
func FreeID(g Graph, base string) string {
	taken := map[string]bool{Ignore: true} // ignore ends a run: no node may take it
	for _, t := range g.Triggers {
		taken[t.ID] = true
	}
	for _, n := range g.Nodes {
		taken[n.ID] = true
	}
	if !taken[base] {
		return base
	}
	for n := 2; ; n++ {
		suffix := fmt.Sprintf("_%d", n)
		stem := base
		if len(stem)+len(suffix) > 40 {
			stem = stem[:40-len(suffix)] // ids are ASCII: a byte is a character
		}
		if id := stem + suffix; !taken[id] {
			return id
		}
	}
}

// SizeLimits bound the triggers, nodes and edges of a graph.
type SizeLimits struct {
	Triggers int
	Nodes    int
	Edges    int
}

var (
	// DefaultLimits bound an ordinary graph.
	DefaultLimits = SizeLimits{Triggers: MaxTriggers, Nodes: MaxNodes, Edges: MaxEdges}
	// HardLimits are the largest graph the format holds (the schema's): what a scope may allow at most.
	HardLimits = SizeLimits{Triggers: hardTriggers, Nodes: hardNodes, Edges: hardEdges}
)

// Check reports, with CodeLimit, each of the graph's lists longer than the limits allow.
func (l SizeLimits) Check(g Graph) []GraphError {
	var out []GraphError
	for _, c := range []struct {
		path, what string
		n, most    int
	}{{"triggers", "triggers", len(g.Triggers), l.Triggers}, {"nodes", "nodes", len(g.Nodes), l.Nodes}, {"edges", "edges", len(g.Edges), l.Edges}} {
		if c.most > 0 && c.n > c.most {
			out = append(out, GraphError{Path: c.path, Code: CodeLimit, Message: fmt.Sprintf("%d %s, at most %d", c.n, c.what, c.most)})
		}
	}
	return out
}
