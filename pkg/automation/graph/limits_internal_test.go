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
	require.Equal(t, MaxTriggers, s.Properties["triggers"].MaxItems)
	require.Equal(t, MaxNodes, s.Properties["nodes"].MaxItems)
	require.Equal(t, MaxEdges, s.Properties["edges"].MaxItems)
	require.Equal(t, MaxNodes+MaxTriggers, MaxLayoutPlaces)
	require.GreaterOrEqual(t, MaxNodes, MaxTriggers+1, "a delivery node per trigger and the end")
	require.GreaterOrEqual(t, MaxEdges, 4*MaxTriggers, "an edge from each trigger and three outcomes of each delivery node")
}
