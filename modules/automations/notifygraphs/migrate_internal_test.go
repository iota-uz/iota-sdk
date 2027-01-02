package notifygraphs

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/notifications"
	"github.com/iota-uz/iota-sdk/pkg/automation/graph"
)

// A module is one graph, however many of its events have rules: a notification graph holds up to
// graph.HardLimits (its scope's limits), past an ordinary graph's.
func TestPlanGraphsKeepsAModuleInOneGraph(t *testing.T) {
	rules := make([]rule, 0, 42)
	for i := range 41 {
		rules = append(rules, rule{def: notifications.Definition{Module: "kasko", Key: fmt.Sprintf("kasko.event%02d.v1", i)}, rule: notifications.Rule{Enabled: true, UserIDs: []uint{1}}})
	}
	rules = append(rules, rule{def: notifications.Definition{Module: "core", Key: "core.role.created.v1"}, rule: notifications.Rule{Enabled: true, UserIDs: []uint{1}}})
	plan := planGraphs(rules)
	require.Len(t, plan, 2, "one graph per module")
	assert.Equal(t, "core", plan[0].name)
	assert.Equal(t, "kasko", plan[1].name)
	assert.Len(t, plan[1].rules, 41)
	g, _, _ := migratedGraph("Notifications: kasko", plan[1].rules)
	assert.Len(t, g.Triggers, 41)
	deliver := 0
	for _, n := range g.Nodes {
		if n.Type == "notifications.deliver_rule" {
			deliver++
		}
	}
	assert.Equal(t, 1, deliver, "equal rules share one delivery node")
	_, errs := graph.Decode(mustJSON(t, g))
	assert.Empty(t, errs, "the module's graph is valid")

	// The most triggers a graph holds.
	most := make([]rule, 0, graph.MaxTriggers)
	for i := range graph.MaxTriggers {
		most = append(most, rule{def: notifications.Definition{Module: "big", Key: fmt.Sprintf("big.event%03d.v1", i)}, rule: notifications.Rule{Enabled: true, UserIDs: []uint{1}}})
	}
	g, _, _ = migratedGraph("Notifications: big", planGraphs(most)[0].rules)
	_, errs = graph.Decode(mustJSON(t, g))
	assert.Empty(t, errs, "a module with as many events as a graph has triggers is one valid graph")

	// Every rule to another audience: a delivery node per event, each with its three outcomes.
	for _, n := range []int{126, graph.MaxTriggers, graph.HardLimits.Triggers} {
		distinct := make([]rule, 0, n)
		for i := range n {
			distinct = append(distinct, rule{def: notifications.Definition{Module: "wide", Key: fmt.Sprintf("wide.event%03d.v1", i)}, rule: notifications.Rule{Enabled: true, UserIDs: []uint{uint(i + 1)}}})
		}
		g, layout, _ := migratedGraph("Notifications: wide", planGraphs(distinct)[0].rules)
		assert.Len(t, g.Nodes, n+1, "%d audiences: a delivery node each and the end", n)
		assert.Len(t, g.Edges, 4*n)
		_, errs := graph.Decode(mustJSON(t, g))
		assert.Empty(t, errs, "%d distinct audiences are one valid graph", n)
		assert.Empty(t, graph.ValidateLayout(layout), "and its layout")
	}
}

func mustJSON(t *testing.T, g graph.Graph) []byte {
	t.Helper()
	raw, err := json.Marshal(g)
	require.NoError(t, err)
	return raw
}
