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
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/adapter/hacienda"
	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/upstream"
)

// errRetried stands for the context.Canceled of a call that oneRequest stopped,
// which says nothing by itself.
var errRetried = errors.New("the connection failed, or a gateway answered 502, 503 or 504")

// live is the client as the server makes it, with a check for its errors. The
// check tells a source that gave no usable answer from one that changed: these
// tests also run on GitHub, and Hacienda may block its IPs.
func live(t *testing.T) (*hacienda.Client, func(error)) {
	t.Helper()
	var log bytes.Buffer
	client := hacienda.New(upstream.New(liveConfig(io.MultiWriter(t.Output(), &log))))
	return client, func(err error) {
		t.Helper()
		if errors.Is(err, context.Canceled) { // oneRequest stopped a retry
			err = errRetried
		} else if !strings.Contains(log.String(), "upstream call failed") {
			require.NoError(t, err)
			return
		}
		t.Fatalf("Hacienda gave no usable answer, and wasn't asked again: %v.\n"+
			"It may be down, or blocking the IP of this computer, which is likely on GitHub. "+
			"Run make integration from another network before looking for a bug.", err)
	}
}

func liveConfig(log io.Writer) upstream.Config {
	return upstream.Config{
		Source:    domain.Hacienda,
		BaseURL:   "https://api.hacienda.go.cr",
		PerSecond: 2,
		Burst:     4,
		UserAgent: "costa-rica-mcp/integration (+https://github.com/arielcr/costa-rica-mcp)",
		Log:       slog.New(slog.NewTextHandler(log, nil)),
	}
}

// statusRecorder sends requests as upstream does by itself, and keeps the status
// of the answer, or 0 if none arrived.
type statusRecorder struct {
	transport *http.Transport
	status    int
}

// newStatusRecorder repeats the settings of upstream's transport, so that no
// request is sent again behind the back of oneRequest.
func newStatusRecorder() *statusRecorder {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DisableKeepAlives = true
	t.Protocols = new(http.Protocols)
	t.Protocols.SetHTTP1(true)
	t.TLSClientConfig = nil // the clone offers HTTP/2 in it
	return &statusRecorder{transport: t}
}

func (r *statusRecorder) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := r.transport.RoundTrip(req)
	if err == nil {
		r.status = res.StatusCode
	}
	return res, err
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

func TestIntegrationRateToday(t *testing.T) {
	client, check := live(t)

	got, err := client.Today(oneRequest(t))

	check(err)
	assert.True(t, got.Buy.Value.IsPositive())
	assert.True(t, got.Sell.Value.IsPositive())
	assert.NotZero(t, got.Buy.Date)
	assert.NotZero(t, got.Sell.Date)
}

// The history has never answered, so its fixture is synthetic. This test is
// skipped until Hacienda answers a 200, and then fails, whatever the body is, to
// have the fixture replaced.
func TestIntegrationRateHistory(t *testing.T) {
	answer := newStatusRecorder()
	config := liveConfig(t.Output())
	config.Transport = answer
	client := hacienda.New(upstream.New(config))
	from := domain.Date{Year: 2026, Month: time.March, Day: 14}

	got, err := client.History(oneRequest(t), from, from.AddDays(4))

	if errors.Is(err, context.Canceled) { // oneRequest stopped a retry
		err = errRetried
	}
	if answer.status != http.StatusOK {
		t.Skipf("Hacienda's rate history still gives no rates. It answered %d (0 is no answer): %v", answer.status, err)
	}
	t.Fatalf("Hacienda's rate history answered. Record the answer with scripts/capture-fixtures.sh, "+
		"replace testdata/rate-history.synthetic.json with it, and look at section 5.7 of the design. "+
		"This client read %d days, with the error: %v", len(got), err)
}
