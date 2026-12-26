// Package server builds the MCP server.
package server

import (
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/arielcr/costa-rica-mcp/internal/tools"
)

const instructions = "Unofficial server for Costa Rican public data. " +
	"validate_id checks the format of a national ID. " +
	"find_territory searches provinces, cantons and districts. " +
	"Each result has a source: when you use its data, quote the source and its date."

// New returns a server with the tools, ready to be connected to a transport.
func New(version string, log *slog.Logger, served ...tools.Tool) *mcp.Server {
	s := mcp.NewServer(
		&mcp.Implementation{Name: "costa-rica-mcp", Title: "Costa Rica public data (unofficial)", Version: version},
		// Without this the server would offer to send log messages, and it has none.
		&mcp.ServerOptions{Instructions: instructions, Capabilities: &mcp.ServerCapabilities{}},
	)
	for _, register := range served {
		register(s, log)
	}
	s.AddReceivingMiddleware(observe(log))
	return s
}
