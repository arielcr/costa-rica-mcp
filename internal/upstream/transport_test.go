package upstream

// These tests are inside the package to reach the transport that New makes.
// They use real connections to this machine, so they aren't in a synctest
// bubble.

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func localClient(baseURL string) *Client {
	return New(Config{
		Source:    "Hacienda",
		BaseURL:   baseURL,
		PerSecond: 100,
		Burst:     100,
		Log:       slog.New(slog.DiscardHandler),
	})
}

// A transport that reuses connections sends a GET again, by itself, when the
// server drops the connection. That request never passes the limiter.
func TestEveryRequestPassesTheLimiter(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	var requests atomic.Int32
	var wg sync.WaitGroup
	// It answers one request per connection and drops it on a second one.
	serve := func(conn net.Conn) {
		defer func() { _ = conn.Close() }()
		r := bufio.NewReader(conn)
		if _, err := http.ReadRequest(r); err != nil {
			return
		}
		requests.Add(1)
		if _, err := io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\n{}"); err != nil {
			return
		}
		if _, err := http.ReadRequest(r); err == nil {
			requests.Add(1)
		}
	}
	wg.Go(func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			wg.Go(func() { serve(conn) })
		}
	})
	c := localClient("http://" + l.Addr().String())
	t.Cleanup(func() {
		c.transport.(*http.Transport).CloseIdleConnections()
		_ = l.Close()
		wg.Wait()
	})

	const calls = 10
	for range calls {
		var out struct{}
		require.NoError(t, c.GetJSON(t.Context(), "taxpayer", "/x", nil, &out))
	}
	assert.EqualValues(t, calls, requests.Load())
}

// HTTP/2 has its own retry loop, so it is off even for a server that offers it.
func TestHTTP1Only(t *testing.T) {
	var proto atomic.Value
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proto.Store(r.Proto)
		_, _ = io.WriteString(w, "{}")
	}))
	s.EnableHTTP2 = true
	s.StartTLS()
	t.Cleanup(s.Close)

	c := localClient(s.URL)
	transport := c.transport.(*http.Transport)
	// Trust the test server, and leave the rest of the TLS setup as New made it.
	if transport.TLSClientConfig == nil {
		transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	transport.TLSClientConfig.RootCAs = x509.NewCertPool()
	transport.TLSClientConfig.RootCAs.AddCert(s.Certificate())

	var out struct{}
	require.NoError(t, c.GetJSON(t.Context(), "taxpayer", "/x", nil, &out))
	assert.Equal(t, "HTTP/1.1", proto.Load())
}
