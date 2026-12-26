package cli

import (
	"encoding/json"
	"flag"
	"log/slog"
	"os"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// served connects a client to the server as it is really wired, so that a new
// tool can't be left out of these tests.
func served(t *testing.T) (*mcp.ClientSession, []*mcp.Tool) {
	t.Helper()
	srv, err := newServer(slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	clientSide, serverSide := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(t.Context(), serverSide, nil)
	require.NoError(t, err)
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(t.Context(), clientSide, nil)
	require.NoError(t, err)
	t.Cleanup(func() {
		assert.NoError(t, cs.Close())
		assert.NoError(t, ss.Wait())
	})
	listed, err := cs.ListTools(t.Context(), nil)
	require.NoError(t, err)
	require.NotEmpty(t, listed.Tools)
	return cs, listed.Tools
}

func TestToolDefinitions(t *testing.T) {
	_, listed := served(t)
	got, err := json.MarshalIndent(listed, "", "  ")
	require.NoError(t, err)
	got = append(got, '\n')

	const golden = "testdata/tools.golden.json"
	if *update {
		require.NoError(t, os.WriteFile(golden, got, 0o600))
	}
	want, err := os.ReadFile(golden)
	require.NoError(t, err)
	assert.Equal(t, string(want), string(got), "run go test ./internal/cli -update and review the diff")
}

// Instructions that named the tools would be out of date with the next one.
func TestInstructionsNameNoTool(t *testing.T) {
	cs, listed := served(t)

	for _, tool := range listed {
		assert.NotContains(t, cs.InitializeResult().Instructions, tool.Name)
	}
}

func TestResultsFitTheirSchema(t *testing.T) {
	samples := map[string][]map[string]any{
		"validate_id": {{"id": "0102340567"}, {"id": "123"}},
		// A district created by a later law has the date of the law.
		"find_territory": {{"query": "Barva"}, {"query": "Puerto Jiménez"}, {}},
	}
	cs, listed := served(t)
	require.Len(t, samples, len(listed), "give every tool a sample call, and only those")

	for _, tool := range listed {
		require.NotEmpty(t, samples[tool.Name], "no sample call for %s", tool.Name)
		raw, err := json.Marshal(tool.OutputSchema)
		require.NoError(t, err)
		var schema jsonschema.Schema
		require.NoError(t, json.Unmarshal(raw, &schema))
		resolved, err := schema.Resolve(nil)
		require.NoError(t, err)

		for _, args := range samples[tool.Name] {
			res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: tool.Name, Arguments: args})
			require.NoError(t, err)
			require.False(t, res.IsError, "%s %v", tool.Name, args)
			assert.NoError(t, resolved.Validate(res.StructuredContent), "%s %v", tool.Name, args)
		}
	}
}
