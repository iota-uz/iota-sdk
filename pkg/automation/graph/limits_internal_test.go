package graph

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

// The schema's array limits are the Go constants the rest of the engine and the notification migration
// size graphs by.
func TestSchemaLimitsAreTheConstants(t *testing.T) {
	var s struct {
		Properties map[string]struct {
			MaxItems int `json:"maxItems"`
		} `json:"properties"`
	}
	require.NoError(t, json.Unmarshal([]byte(graphSchema), &s))
	require.Equal(t, HardLimits.Triggers, s.Properties["triggers"].MaxItems)
	require.Equal(t, HardLimits.Nodes, s.Properties["nodes"].MaxItems)
	require.Equal(t, HardLimits.Edges, s.Properties["edges"].MaxItems)
	require.Equal(t, MaxLayoutPlaces, HardLimits.Nodes+HardLimits.Triggers)
	require.GreaterOrEqual(t, HardLimits.Nodes, HardLimits.Triggers+1, "a delivery node per trigger and the end")
	require.GreaterOrEqual(t, HardLimits.Edges, 4*HardLimits.Triggers, "an edge from each trigger and three outcomes of each delivery node")
	require.LessOrEqual(t, DefaultLimits.Triggers, HardLimits.Triggers)

	g := Graph{Triggers: make([]Trigger, MaxTriggers+1)}
	require.Len(t, DefaultLimits.Check(g), 1, "an ordinary graph holds MaxTriggers")
	require.Empty(t, HardLimits.Check(g))
}
