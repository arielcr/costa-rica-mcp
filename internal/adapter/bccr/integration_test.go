//go:build integration

// These tests call the real API, one request each, with the token in
// BCCR_TOKEN, and are skipped without it.
package bccr_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptrace"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/adapter/bccr"
	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/upstream"
)

// live is the client as the server makes it.
func live(t *testing.T) *bccr.Client {
	t.Helper()
	token := os.Getenv("BCCR_TOKEN")
	if token == "" {
		t.Skip("set BCCR_TOKEN to call the BCCR")
	}
	return bccr.New(upstream.New(upstream.Config{
		Source:    domain.BCCR,
		BaseURL:   "https://apim.bccr.fi.cr/SDDE/api/Bccr.GE.SDDE.Publico.Indicadores.API",
		PerSecond: 1,
		Burst:     1,
		UserAgent: "costa-rica-mcp/integration (+https://github.com/arielcr/costa-rica-mcp)",
		Header:    http.Header{"Authorization": {"Bearer " + token}},
		Log:       slog.New(slog.NewTextHandler(t.Output(), nil)),
	}))
}

// oneRequest is a context that ends if a second request starts, so that a test
// never retries.
func oneRequest(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	var requests atomic.Int32
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GetConn: func(string) {
		if requests.Add(1) > 1 {
			cancel()
		}
	}})
}

func TestIntegrationRateToday(t *testing.T) {
	client := live(t)

	got, err := client.Today(oneRequest(t))

	require.NoError(t, err)
	assert.True(t, got.Buy.Value.IsPositive())
	assert.True(t, got.Sell.Value.IsPositive())
}

func TestIntegrationRateHistory(t *testing.T) {
	client := live(t)
	from := domain.Date{Year: 2026, Month: time.March, Day: 14}

	got, err := client.History(oneRequest(t), from, from.AddDays(4))

	require.NoError(t, err)
	assert.NotEmpty(t, got)
}

// The range ends in the middle of a month, which shows that the BCCR leaves out
// that month's value: it is dated on its last day.
func TestIntegrationIndicator(t *testing.T) {
	client := live(t)
	from := domain.Date{Year: 2026, Month: time.March, Day: 1}
	to := domain.Date{Year: 2026, Month: time.April, Day: 15}

	got, err := client.Indicator(oneRequest(t), domain.InflacionInteranual, from, to)

	require.NoError(t, err)
	require.Len(t, got.Observations, 1)
	assert.Equal(t, "2026-03-31", got.Observations[0].Date.String())
}
