package server_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/server"
	"github.com/arielcr/costa-rica-mcp/internal/territory"
	"github.com/arielcr/costa-rica-mcp/internal/tools"
)

// connect serves the tools and returns a client session and the server's log.
func connect(t *testing.T, served ...tools.Tool) (*mcp.ClientSession, *bytes.Buffer) {
	t.Helper()
	var log bytes.Buffer
	clientSide, serverSide := mcp.NewInMemoryTransports()
	srv := server.New("v1.2.3", slog.New(slog.NewTextHandler(&log, nil)), served...)
	ss, err := srv.Connect(t.Context(), serverSide, nil)
	require.NoError(t, err)
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(t.Context(), clientSide, nil)
	require.NoError(t, err)
	t.Cleanup(func() {
		assert.NoError(t, cs.Close())
		assert.NoError(t, ss.Wait())
	})
	return cs, &log
}

// offlineTools are two real tools to call.
func offlineTools(t *testing.T) []tools.Tool {
	t.Helper()
	d, err := territory.Load()
	require.NoError(t, err)
	return []tools.Tool{tools.ValidateID(), tools.FindTerritory(d)}
}

func panicking(s *mcp.Server, _ *slog.Logger) {
	mcp.AddTool(s, &mcp.Tool{Name: "panics"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
		panic("the ID is 1-9876-0543")
	})
}

// failing is a tool that always fails with e.
func failing(e *domain.Error) tools.Tool {
	return func(s *mcp.Server, _ *slog.Logger) {
		mcp.AddTool(s, &mcp.Tool{Name: "fails"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
			return tools.ErrorResult(e), nil, nil
		})
	}
}

func TestServerIdentity(t *testing.T) {
	cs, _ := connect(t)

	got := cs.InitializeResult()

	assert.Equal(t, "costa-rica-mcp", got.ServerInfo.Name)
	assert.Equal(t, "Costa Rica public data (unofficial)", got.ServerInfo.Title)
	assert.Equal(t, "v1.2.3", got.ServerInfo.Version)
	assert.Contains(t, got.Instructions, "nofficial")
	assert.Contains(t, got.Instructions, "say that you can't look it up")
}

func TestPanicIsContained(t *testing.T) {
	cs, log := connect(t, append(offlineTools(t), panicking)...)

	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "panics"})

	require.NoError(t, err)
	assert.True(t, res.IsError)
	require.Len(t, res.Content, 1)
	assert.Contains(t, res.Content[0].(*mcp.TextContent).Text, `"kind":"internal"`)
	assert.NotContains(t, res.Content[0].(*mcp.TextContent).Text, "1-9876-0543")

	res, err = cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "validate_id", Arguments: map[string]any{"id": "4000004017"}})
	require.NoError(t, err)
	assert.False(t, res.IsError)

	assert.Contains(t, log.String(), "server_test.go", "the stack")
	assert.Contains(t, log.String(), "outcome=internal")
	assert.NotContains(t, log.String(), "1-9876-0543")
}

func TestLogsHaveNoParameters(t *testing.T) {
	tests := map[string]struct {
		tool    string
		args    map[string]any
		outcome string
	}{
		"success":       {"validate_id", map[string]any{"id": "1-9876-0543"}, "ok"},
		"tool error":    {"find_territory", map[string]any{"query": "198760543"}, "not_found"},
		"wrong type":    {"validate_id", map[string]any{"id": 198760543}, "invalid_arguments"},
		"unknown field": {"validate_id", map[string]any{"id": "1-9876-0543", "198760543": true}, "invalid_arguments"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			cs, log := connect(t, offlineTools(t)...)

			_, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: tt.tool, Arguments: tt.args})

			require.NoError(t, err)
			lines := strings.Split(strings.TrimSpace(log.String()), "\n")
			require.Len(t, lines, 1)
			assert.Contains(t, lines[0], "tool="+tt.tool+" ")
			assert.Contains(t, lines[0], "duration=")
			assert.Contains(t, lines[0], "outcome="+tt.outcome)
			assert.NotContains(t, lines[0], "198760543")
			assert.NotContains(t, lines[0], "1-9876-0543")
		})
	}
}

func TestLogsOfAnUnknownTool(t *testing.T) {
	cs, log := connect(t, offlineTools(t)...)

	_, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "lookup_198760543"})

	require.Error(t, err)
	assert.Contains(t, log.String(), "outcome=unknown_tool")
	assert.NotContains(t, log.String(), "198760543")
	assert.NotContains(t, log.String(), "tool=")
}

func TestLogsHaveTheSourceOfAFailure(t *testing.T) {
	tests := map[string]struct{ source, want string }{
		"from a source":  {"Ministerio de Hacienda", `source="Ministerio de Hacienda"`},
		"from no source": {},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			cs, log := connect(t, failing(&domain.Error{Kind: domain.KindNotFound, Message: "no such thing", Source: tt.source}))

			_, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "fails"})

			require.NoError(t, err)
			assert.Contains(t, log.String(), "outcome=not_found")
			if tt.want == "" {
				assert.NotContains(t, log.String(), "source=")
			} else {
				assert.Contains(t, log.String(), tt.want)
			}
		})
	}
}
