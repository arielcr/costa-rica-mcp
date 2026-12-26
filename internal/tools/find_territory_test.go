package tools_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/territory"
	"github.com/arielcr/costa-rica-mcp/internal/tools"
)

func TestFindTerritory(t *testing.T) {
	d, err := territory.Load()
	require.NoError(t, err)
	cs, _ := connect(t, tools.FindTerritory(d))

	got := structured(t, call(t, cs, "find_territory", map[string]any{"query": "Barva", "level": "canton"}))

	places := got["places"].([]any)
	require.Len(t, places, 1)
	assert.Len(t, places[0].(map[string]any)["children"], 7)
	assert.Equal(t, json.Number("1"), got["total"])
	source := got["source"].(map[string]any)
	assert.Equal(t, d.Source().URL, source["url"])
	assert.Equal(t, "2025-05-30", source["as_of"])

	res := call(t, cs, "find_territory", map[string]any{"query": "Atlantis"})
	assert.True(t, res.IsError)
	assert.Contains(t, text(t, res), `"kind":"not_found"`)
}
