package cli

import (
	"log/slog"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/arielcr/costa-rica-mcp/internal/adapter/hacienda"
	"github.com/arielcr/costa-rica-mcp/internal/cache"
	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/server"
	"github.com/arielcr/costa-rica-mcp/internal/territory"
	"github.com/arielcr/costa-rica-mcp/internal/tools"
	"github.com/arielcr/costa-rica-mcp/internal/upstream"
)

// Hacienda blocks an IP that asks too much, so no configuration raises its
// limit.
const (
	haciendaURL       = "https://api.hacienda.go.cr"
	haciendaPerSecond = 2
	haciendaBurst     = 4
	repository        = "https://github.com/arielcr/costa-rica-mcp"
)

// newServer wires the server that every transport serves. transport is nil
// except in tests: upstream then makes one that sends each request only once.
func newServer(log *slog.Logger, transport http.RoundTripper) (*mcp.Server, error) {
	divisions, err := territory.Load()
	if err != nil {
		return nil, err
	}
	// One client for the whole process: its limit and pauses hold for all calls.
	source := hacienda.New(upstream.New(upstream.Config{
		Source:    domain.Hacienda,
		BaseURL:   haciendaURL,
		PerSecond: haciendaPerSecond,
		Burst:     haciendaBurst,
		UserAgent: "costa-rica-mcp/" + version() + " (+" + repository + ")",
		Transport: transport,
		Log:       log,
	}))
	taxpayers := cache.NewTaxpayers(source.Taxpayer, log)
	cabys := cache.NewCabys(source.SearchCabys, source.CabysItem, log)

	return server.New(version(), log,
		tools.ValidateID(),
		tools.FindTerritory(divisions),
		tools.LookupTaxpayer(taxpayers),
		tools.SearchCabys(cabys),
		tools.GetCabys(cabys),
	), nil
}
