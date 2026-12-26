//go:build integration

// These tests call the real API, one request each, and never run on a push.
// They check the shape of the answers and what can't change, not today's values.
package hacienda_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http/httptrace"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/adapter/hacienda"
	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/upstream"
)

// live is the client as the server makes it, with a check for its errors. The
// check tells a source that gave no usable answer from one that changed: these
// tests also run on GitHub, and Hacienda may block its IPs.
func live(t *testing.T) (*hacienda.Client, func(error)) {
	t.Helper()
	var log bytes.Buffer
	client := hacienda.New(upstream.New(upstream.Config{
		Source:    domain.Hacienda,
		BaseURL:   "https://api.hacienda.go.cr",
		PerSecond: 2,
		Burst:     4,
		UserAgent: "costa-rica-mcp/integration (+https://github.com/arielcr/costa-rica-mcp)",
		Log:       slog.New(slog.NewTextHandler(io.MultiWriter(t.Output(), &log), nil)),
	}))
	return client, func(err error) {
		t.Helper()
		if errors.Is(err, context.Canceled) { // oneRequest stopped a retry
			err = errors.New("the connection failed, or a gateway answered 502, 503 or 504")
		} else if !strings.Contains(log.String(), "upstream call failed") {
			require.NoError(t, err)
			return
		}
		t.Fatalf("Hacienda gave no usable answer, and wasn't asked again: %v.\n"+
			"It may be down, or blocking the IP of this computer, which is likely on GitHub. "+
			"Run make integration from another network before looking for a bug.", err)
	}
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
			cancel()
		}
	}})
}

func TestIntegrationTaxpayer(t *testing.T) {
	client, check := live(t)

	got, err := client.Taxpayer(oneRequest(t), bccr)

	check(err)
	assert.Equal(t, "BANCO CENTRAL DE COSTA RICA", got.Name)
	assert.Equal(t, domain.IDJuridica, got.IDType)
	assert.NotEmpty(t, got.Status)
	assert.NotEmpty(t, got.Activities)
}

func TestIntegrationSearchCabys(t *testing.T) {
	client, check := live(t)

	got, err := client.SearchCabys(oneRequest(t), "desarrollo web")

	check(err)
	require.NotEmpty(t, got.Items)
	assert.GreaterOrEqual(t, got.Total, len(got.Items))
	for _, item := range got.Items {
		assert.Len(t, item.Code, 13)
	}
}

func TestIntegrationCabysItem(t *testing.T) {
	client, check := live(t)

	got, _, err := client.CabysItem(oneRequest(t), webCode)

	check(err)
	assert.Equal(t, webCode, got.Code)
	assert.NotEmpty(t, got.Description)
	assert.NotEmpty(t, got.Categories)
}
