//go:build integration

// These tests call the real API, one request each, and never run on a push.
// They check the shape of the answers and what can't change, not today's values.
package hacienda_test

import (
	"context"
	"log/slog"
	"net/http/httptrace"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/adapter/hacienda"
	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/upstream"
)

// live is the client as the server makes it.
func live(t *testing.T) *hacienda.Client {
	t.Helper()
	return hacienda.New(upstream.New(upstream.Config{
		Source:    domain.Hacienda,
		BaseURL:   "https://api.hacienda.go.cr",
		PerSecond: 2,
		Burst:     4,
		UserAgent: "costa-rica-mcp/integration (+https://github.com/arielcr/costa-rica-mcp)",
		Log:       slog.New(slog.NewTextHandler(t.Output(), nil)),
	}))
}

// oneRequest is a context that ends if a second request starts. The client
// retries some failures, and Hacienda blocks an IP that asks too much.
func oneRequest(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	var requests atomic.Int32
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GetConn: func(string) {
		if requests.Add(1) > 1 {
			t.Error("the first request failed, and the retry was stopped")
			cancel()
		}
	}})
}

func TestIntegrationTaxpayer(t *testing.T) {
	got, err := live(t).Taxpayer(oneRequest(t), bccr)

	require.NoError(t, err)
	assert.Equal(t, "BANCO CENTRAL DE COSTA RICA", got.Name)
	assert.Equal(t, domain.IDJuridica, got.IDType)
	assert.NotEmpty(t, got.Status)
	assert.NotEmpty(t, got.Activities)
}

func TestIntegrationSearchCabys(t *testing.T) {
	got, err := live(t).SearchCabys(oneRequest(t), "desarrollo web")

	require.NoError(t, err)
	require.NotEmpty(t, got.Items)
	assert.GreaterOrEqual(t, got.Total, len(got.Items))
	for _, item := range got.Items {
		assert.Len(t, item.Code, 13)
	}
}

func TestIntegrationCabysItem(t *testing.T) {
	got, _, err := live(t).CabysItem(oneRequest(t), webCode)

	require.NoError(t, err)
	assert.Equal(t, webCode, got.Code)
	assert.NotEmpty(t, got.Description)
	assert.NotEmpty(t, got.Categories)
}
