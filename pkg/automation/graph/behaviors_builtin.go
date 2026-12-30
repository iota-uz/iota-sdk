package graph

import (
	"fmt"

	"github.com/iota-uz/iota-sdk/pkg/automation/expr"
)

type branchBehavior struct{}

func (branchBehavior) Behavior() Behavior { return BehaviorBranch }
func (branchBehavior) OutcomeRule(NodeSpec) OutcomeRule {
	return OutcomeRule{Fixed: []string{"true", "false"}}
}
func (branchBehavior) Validate(*GraphView, Node, NodeSpec) []GraphError { return nil }
func (branchBehavior) Start(s *StepContext, node Node, _ NodeSpec) Step {
	src, _ := s.Params(node)["expression"].(string)
	v, st := s.Eval(src, expr.TypeBool)
	if st != nil {
		return *st
	}
	b, ok := v.(bool)
	if !ok {
		return failed(FailExpression, "the expression is not a bool")
	}
	if b {
		return Step{Kind: StepOutcome, Outcome: "true"}
	}
	return Step{Kind: StepOutcome, Outcome: "false"}
}

type switchBehavior struct{}

func (switchBehavior) Behavior() Behavior { return BehaviorSwitch }
func (switchBehavior) OutcomeRule(NodeSpec) OutcomeRule {
	return OutcomeRule{From: &ParamRef{Param: "cases", Field: "outcome"}, Fixed: []string{"default"}}
}
func (switchBehavior) Validate(*GraphView, Node, NodeSpec) []GraphError { return nil }
func (switchBehavior) Start(s *StepContext, node Node, _ NodeSpec) Step {
	params := s.Params(node)
	src, _ := params["expression"].(string)
	v, st := s.Eval(src, expr.TypeString)
	if st != nil {
		return *st
	}
	value, err := expr.RenderValue(v, expr.DynField)
	if err != nil {
		return failed(FailExpression, "%v", err)
	}
	cases, _ := params["cases"].([]any)
	for _, c := range cases {
		m, _ := c.(map[string]any)
		if m["value"] == value {
			outcome, _ := m["outcome"].(string)
			return Step{Kind: StepOutcome, Outcome: outcome}
		}
	}
	return Step{Kind: StepOutcome, Outcome: "default"}
}

type waitBehavior struct{}

func (waitBehavior) Behavior() Behavior { return BehaviorWait }
func (waitBehavior) OutcomeRule(spec NodeSpec) OutcomeRule {
	w := spec.Wait
	if w == nil {
		return OutcomeRule{Fixed: []string{}}
	}
	if w.Event.IsZero() {
		return OutcomeRule{Fixed: []string{w.TimeoutOutcome}}
	}
	r := OutcomeRule{Fixed: []string{w.Matched}}
	if len(spec.Outcomes) > 0 {
		// A wait that resolves the event it woke on into one of several outcomes (a started run that
		// finished done or failed) declares them; Matched is one of them.
		r.Fixed = append([]string(nil), spec.Outcomes...)
	}
	if w.TimeoutParam != "" {
		r.Optional = &OptionalOutcome{Param: w.TimeoutParam, Outcome: w.TimeoutOutcome}
	}
	return r
}
func (waitBehavior) Validate(v *GraphView, node Node, spec NodeSpec) []GraphError {
	if spec.Wait == nil {
		return []GraphError{{Path: v.Path(node.ID) + ".type", Code: CodeInvalid, Message: node.Type + " declares no wait"}}
	}
	params, _ := v.Params(node.ID)
	w := waitIntent(spec, params)
	if tp := spec.Wait.TimeoutParam; tp != "" {
		if raw, set := params[tp]; set && raw != nil {
			if _, ok := DurationMs(raw); !ok {
				return []GraphError{{Path: v.Path(node.ID) + ".params." + tp, Code: CodeParams, Message: "a timeout is a duration like 30s, 20m, 2h or 7d"}}
			}
		}
	}
	if spec.Wait.Event.IsZero() {
		if w.Timeout == 0 {
			return []GraphError{{Path: v.Path(node.ID) + ".params." + spec.Wait.TimeoutParam, Code: CodeParams, Message: "a delay needs a duration"}}
		}
		return nil
	}
	if _, ok := v.catalog.Events[w.Event]; !ok {
		path := v.Path(node.ID) + ".type"
		if spec.Wait.Event.Param != "" {
			path = v.Path(node.ID) + ".params." + spec.Wait.Event.Param
		}
		return []GraphError{{Path: path, Code: CodeUnknownEvent, Message: fmt.Sprintf("%s is not an event of the catalog", w.Event)}}
	}
	return nil
}
func (waitBehavior) Start(s *StepContext, node Node, spec NodeSpec) Step {
	w := waitIntent(spec, s.Params(node))
	if w.Event == "" && w.Timeout == 0 {
		return failed(FailInvalidGraph, "node %s waits for nothing", node.ID)
	}
	st := Step{Kind: StepWait, Wait: &w}
	if spec.Wait.Effect {
		e, stop := s.Effect(node, spec)
		if stop != nil {
			return *stop
		}
		st.Effects = []Effect{e}
	}
	return st
}

type effectBehavior struct{}

func (effectBehavior) Behavior() Behavior { return BehaviorEffect }
func (effectBehavior) OutcomeRule(spec NodeSpec) OutcomeRule {
	if len(spec.Outcomes) > 0 {
		return OutcomeRule{Fixed: append([]string(nil), spec.Outcomes...)}
	}
	return OutcomeRule{Fixed: []string{doneOutcome(spec)}}
}

// Validate: an effect's done and failed outcomes are among its declared outcomes, or a run would take an
// outcome that has no edge.
func (effectBehavior) Validate(v *GraphView, node Node, spec NodeSpec) []GraphError {
	if spec.Wait != nil {
		return []GraphError{{Path: v.Path(node.ID) + ".type", Code: CodeInvalid, Message: node.Type + ": an effect does not wait"}}
	}
	if err := effectOutcomesError(spec); err != "" {
		return []GraphError{{Path: v.Path(node.ID) + ".type", Code: CodeInvalid, Message: node.Type + ": " + err}}
	}
	return nil
}

// waitOutcomesError checks the declared outcomes of a wait: they hold its matched and failed outcomes and
// not its timeout outcome, which the timeout param adds.
func waitOutcomesError(spec NodeSpec) string {
	w := spec.Wait
	switch {
	case !contains(spec.Outcomes, w.Matched):
		return "matched outcome " + w.Matched + " is not one of its outcomes"
	case spec.FailedOutcome != "" && !contains(spec.Outcomes, spec.FailedOutcome):
		return "failed_outcome " + spec.FailedOutcome + " is not one of its outcomes"
	case w.TimeoutOutcome != "" && contains(spec.Outcomes, w.TimeoutOutcome):
		return "timeout outcome " + w.TimeoutOutcome + " comes from the timeout param, not from outcomes"
	}
	return ""
}

func effectOutcomesError(spec NodeSpec) string {
	if len(spec.Outcomes) == 0 {
		if spec.FailedOutcome != "" && spec.FailedOutcome != doneOutcome(spec) {
			return "failed_outcome " + spec.FailedOutcome + " is not one of its outcomes"
		}
		return ""
	}
	if !contains(spec.Outcomes, doneOutcome(spec)) {
		return "done outcome " + doneOutcome(spec) + " is not one of its outcomes"
	}
	if spec.FailedOutcome != "" && !contains(spec.Outcomes, spec.FailedOutcome) {
		return "failed_outcome " + spec.FailedOutcome + " is not one of its outcomes"
	}
	return ""
}
func (effectBehavior) Start(s *StepContext, node Node, spec NodeSpec) Step {
	e, stop := s.Effect(node, spec)
	if stop != nil {
		return *stop
	}
	out := map[string]any{}
	if spec.OutputKeys != nil {
		// The output is the evaluated param itself (a set node's values): a dry run shows it too.
		if m, ok := e.Params[spec.OutputKeys.Param].(map[string]any); ok {
			for k, v := range m {
				out[k] = v
			}
		}
	}
	return Step{Kind: StepOutcome, Outcome: doneOutcome(spec), Output: out, Effects: []Effect{e}}
}

func doneOutcome(spec NodeSpec) string {
	if spec.DoneOutcome != "" {
		return spec.DoneOutcome
	}
	return "done"
}

type callBehavior struct{}

func (callBehavior) Behavior() Behavior { return BehaviorCall }
func (callBehavior) OutcomeRule(spec NodeSpec) OutcomeRule {
	r := OutcomeRule{Fixed: append([]string{}, spec.Outcomes...)}
	if spec.OutcomesFrom != nil {
		from := *spec.OutcomesFrom
		r.From = &from
	}
	if spec.Optional != nil {
		o := *spec.Optional
		r.Optional = &o
	}
	return r
}

// Validate: each value a call takes its outcomes from is one outcome: an id, listed once, not one of the
// node's fixed outcomes.
func (callBehavior) Validate(v *GraphView, node Node, spec NodeSpec) []GraphError {
	if params, ok := v.Params(node.ID); ok && len(OutcomesOf(callBehavior{}.OutcomeRule(spec), params)) == 0 {
		// No answer could complete the call: it has no outcome to take.
		return []GraphError{{Path: v.Path(node.ID) + ".type", Code: CodeInvalid, Message: node.Type + " is a call with no outcomes"}}
	}
	if spec.OutcomesFrom == nil {
		return nil
	}
	params, _ := v.Params(node.ID)
	list, _ := params[spec.OutcomesFrom.Param].([]any)
	var out []GraphError
	seen := map[string]bool{}
	for k, item := range list {
		val := item
		if spec.OutcomesFrom.Field != "" {
			m, _ := item.(map[string]any)
			val = m[spec.OutcomesFrom.Field]
		}
		o, ok := val.(string)
		if !ok {
			continue
		}
		at := fmt.Sprintf("%s.params.%s[%d]", v.Path(node.ID), spec.OutcomesFrom.Param, k)
		if spec.OutcomesFrom.Field != "" {
			at += "." + spec.OutcomesFrom.Field
		}
		o, mapped := spec.OutcomesFrom.outcome(o)
		if !mapped {
			out = append(out, GraphError{Path: at, Code: CodeParams, Message: "this value has no outcome"})
			continue
		}
		switch {
		case !IsID(o):
			out = append(out, GraphError{Path: at, Code: CodeParams, Message: fmt.Sprintf("%q cannot be an outcome: lowercase letters, digits and _", o)})
		case seen[o]:
			out = append(out, GraphError{Path: at, Code: CodeParams, Message: fmt.Sprintf("%q is listed twice", o)})
		case contains(spec.Outcomes, o):
			out = append(out, GraphError{Path: at, Code: CodeParams, Message: fmt.Sprintf("%q is reserved: it is already an outcome of %s", o, node.Type)})
		}
		seen[o] = true
	}
	return out
}
func (callBehavior) Start(s *StepContext, node Node, spec NodeSpec) Step {
	e, stop := s.Effect(node, spec)
	if stop != nil {
		return *stop
	}
	return Step{Kind: StepCall, Effects: []Effect{e}}
}

type endBehavior struct{}

func (endBehavior) Behavior() Behavior                               { return BehaviorEnd }
func (endBehavior) OutcomeRule(NodeSpec) OutcomeRule                 { return OutcomeRule{Fixed: []string{}} }
func (endBehavior) Validate(*GraphView, Node, NodeSpec) []GraphError { return nil }
func (endBehavior) Start(s *StepContext, node Node, spec NodeSpec) Step {
	// The output's expressions are the type's Values: rendered as an effect's are.
	e, stop := s.Effect(node, spec)
	if stop != nil {
		return *stop
	}
	params := e.Params
	if params == nil {
		params = map[string]any{}
	}
	out, ok, stop := s.endOutput(params)
	if stop != nil {
		return *stop
	}
	if ok {
		params = copyMap(params)
		params["output"] = out
	}
	return Step{Kind: StepEnd, End: params}
}
