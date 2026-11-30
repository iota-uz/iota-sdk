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

// A module with more rules than a graph has triggers is split into graphs within the limit, the same way on
// every run.
func TestPlanGraphsSplitsAModuleAtTheTriggerLimit(t *testing.T) {
	rules := make([]rule, 0, 42)
	for i := range 41 {
		rules = append(rules, rule{def: notifications.Definition{Module: "kasko", Key: fmt.Sprintf("kasko.event%02d.v1", i)}, rule: notifications.Rule{Enabled: true, UserIDs: []uint{1}}})
	}
	rules = append(rules, rule{def: notifications.Definition{Module: "core", Key: "core.role.created.v1"}, rule: notifications.Rule{Enabled: true, UserIDs: []uint{1}}})
	plan := planGraphs(rules)
	require.Len(t, plan, 3)
	assert.Equal(t, "core", plan[0].name)
	assert.Equal(t, "kasko", plan[1].name)
	assert.Equal(t, "kasko (2)", plan[2].name)
	assert.Len(t, plan[1].rules, maxTriggers)
	assert.Len(t, plan[2].rules, 1)
	assert.Equal(t, "kasko.event40.v1", plan[2].rules[0].def.Key, "parts follow the event keys")
	for _, p := range plan {
		g, _, _ := migratedGraph("Notifications: "+p.name, p.rules)
		_, errs := graph.Decode(mustJSON(t, g))
		assert.Empty(t, errs, "every part is a valid graph")
	}
}

func mustJSON(t *testing.T, g graph.Graph) []byte {
	t.Helper()
	raw, err := json.Marshal(g)
	require.NoError(t, err)
	return raw
}
