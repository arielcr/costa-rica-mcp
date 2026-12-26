// Package server builds the MCP server.
package server

import (
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/arielcr/costa-rica-mcp/internal/tools"
)

// It names no tool: each one describes itself, and this stays true as they are
// added.
const instructions = "Unofficial server for Costa Rican public data, answered from official publications. " +
	"Each result has a source: when you use its data, quote the source and its date, if it has one. " +
	"If no tool here answers a question about this data, say that you can't look it up. " +
	"Don't answer from memory, because it can be wrong or out of date."

// New returns a server with the tools, ready to be connected to a transport.
func New(version string, log *slog.Logger, served ...tools.Tool) *mcp.Server {
	s := mcp.NewServer(
		&mcp.Implementation{Name: "costa-rica-mcp", Title: "Costa Rica public data (unofficial)", Version: version},
		// Without this the server would offer to send log messages, and it has none,
		// and to say when the tools change, which they never do.
		&mcp.ServerOptions{Instructions: instructions, Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}}},
	)
	for _, register := range served {
		register(s, log)
	}
	s.AddReceivingMiddleware(observe(log))
	return s
}
