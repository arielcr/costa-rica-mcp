// Command costa-rica-mcp is an MCP server for official Costa Rican public data.
package main

import (
	"os"
	_ "time/tzdata" // "today" is Costa Rica's, even on a machine without a zone database

	"github.com/arielcr/costa-rica-mcp/internal/cli"
)

func main() {
	os.Exit(cli.Execute())
}
