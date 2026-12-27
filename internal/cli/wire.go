package cli

import (
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/arielcr/costa-rica-mcp/internal/adapter/bccr"
	"github.com/arielcr/costa-rica-mcp/internal/adapter/hacienda"
	"github.com/arielcr/costa-rica-mcp/internal/cache"
	"github.com/arielcr/costa-rica-mcp/internal/config"
	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/rates"
	"github.com/arielcr/costa-rica-mcp/internal/server"
	"github.com/arielcr/costa-rica-mcp/internal/territory"
	"github.com/arielcr/costa-rica-mcp/internal/tools"
	"github.com/arielcr/costa-rica-mcp/internal/upstream"
)

// The limit towards Hacienda is config.MaxHaciendaPerSecond, or lower.
const (
	haciendaURL   = "https://api.hacienda.go.cr"
	haciendaBurst = 4
	repository    = "https://github.com/arielcr/costa-rica-mcp"
)

// The BCCR's threshold isn't known, so it is asked gently.
const (
	bccrURL       = "https://apim.bccr.fi.cr/SDDE/api/Bccr.GE.SDDE.Publico.Indicadores.API"
	bccrPerSecond = 1
	bccrBurst     = 1
)

// stdioServer is the server of the stdio command. The token of the BCCR comes
// from the environment only: a flag would show up in the list of processes.
func stdioServer(log *slog.Logger, transport http.RoundTripper) (*mcp.Server, error) {
	return newServer(log, transport, config.MaxHaciendaPerSecond, strings.TrimSpace(os.Getenv("BCCR_TOKEN")))
}

// newServer wires the server that every transport serves. transport is nil
// except in tests: upstream then makes one that sends each request only once.
// Without a bccrToken, the rates come from Hacienda alone and there is no tool
// for indicators.
func newServer(log *slog.Logger, transport http.RoundTripper, haciendaPerSecond int, bccrToken string) (*mcp.Server, error) {
	divisions, err := territory.Load()
	if err != nil {
		return nil, err
	}
	userAgent := "costa-rica-mcp/" + version() + " (+" + repository + ")"
	// One client for each host and the whole process: its limit and pauses hold
	// for all calls.
	source := hacienda.New(upstream.New(upstream.Config{
		Source:    domain.Hacienda,
		BaseURL:   haciendaURL,
		PerSecond: haciendaPerSecond,
		Burst:     haciendaBurst,
		UserAgent: userAgent,
		Transport: transport,
		Log:       log,
		Hint:      hacienda.Hint,
	}))
	taxpayers := cache.NewTaxpayers(source.Taxpayer, log)
	cabys := cache.NewCabys(source.SearchCabys, source.CabysItem, log)

	// In the order they are asked. Each one is cached, which also bounds the
	// time of each request.
	rateSources := []rates.Source{cache.NewRates(source, time.Now, log)}
	var served []tools.Tool
	if bccrToken != "" {
		central := bccr.New(upstream.New(upstream.Config{
			Source:    domain.BCCR,
			BaseURL:   bccrURL,
			PerSecond: bccrPerSecond,
			Burst:     bccrBurst,
			UserAgent: userAgent,
			Header:    http.Header{"Authorization": {"Bearer " + bccrToken}},
			Transport: transport,
			Log:       log,
			Hint:      bccr.Hint,
		}))
		rateSources = append(rateSources, cache.NewRates(central, time.Now, log))
		indicators := cache.NewIndicators(central.Indicator, log)
		served = append(served, tools.GetIndicator(indicators, time.Now))
	}
	exchange := rates.NewService(time.Now, log, rateSources...)

	served = append(served,
		tools.ValidateID(),
		tools.FindTerritory(divisions),
		tools.LookupTaxpayer(taxpayers),
		tools.SearchCabys(cabys),
		tools.GetCabys(cabys),
		tools.GetExchangeRate(exchange, time.Now),
		tools.ConvertCurrency(exchange, time.Now),
	)
	return server.New(version(), log, served...), nil
}
