package cli

import (
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/arielcr/costa-rica-mcp/internal/server"
	"github.com/arielcr/costa-rica-mcp/internal/territory"
	"github.com/arielcr/costa-rica-mcp/internal/tools"
)

// newServer wires the server that every transport serves.
func newServer(log *slog.Logger) (*mcp.Server, error) {
	divisions, err := territory.Load()
	if err != nil {
		return nil, err
	}
	return server.New(version(), log,
		tools.ValidateID(),
		tools.FindTerritory(divisions),
	), nil
}
