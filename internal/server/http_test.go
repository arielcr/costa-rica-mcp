package server_test

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/rates"
	"github.com/arielcr/costa-rica-mcp/internal/server"
	"github.com/arielcr/costa-rica-mcp/internal/tools"
)

const (
	toolsList  = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	validation = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"validate_id","arguments":{"id":"4000004017"}}}`
)

// remote is a server with offline tools, and its log. None of them makes a
// request: the conversions are of colones into colones.
func remote(t *testing.T, c server.HTTPConfig) (*mcp.Server, server.HTTPConfig, *bytes.Buffer) {
	t.Helper()
	var log bytes.Buffer
	c.Log = slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	served := append(offlineTools(t), tools.ConvertCurrency(rates.NewService(time.Now, slog.New(slog.DiscardHandler)), time.Now))
	return server.New("v1.2.3", c.Log, served...), c, &log
}

// listening serves over a loopback connection and returns its URL and its log.
func listening(t *testing.T, c server.HTTPConfig) (string, *bytes.Buffer) {
	t.Helper()
	s, c, log := remote(t, c)
	ts := httptest.NewUnstartedServer(nil)
	ts.Config = server.NewHTTPServer(s, c)
	ts.Start()
	t.Cleanup(ts.Close)
	return ts.URL, log
}

// post is a request as an MCP client makes it.
func post(t *testing.T, url, body string) *http.Request {
	t.Helper()
	r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, strings.NewReader(body))
	require.NoError(t, err)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	return r
}

type reply struct {
	status int
	header http.Header
	body   string
}

func do(t *testing.T, r *http.Request) reply {
	t.Helper()
	res, err := http.DefaultClient.Do(r)
	require.NoError(t, err)
	defer func() { assert.NoError(t, res.Body.Close()) }()
	body, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	return reply{res.StatusCode, res.Header, string(body)}
}

func TestASessionOverHTTP(t *testing.T) {
	url, _ := listening(t, server.HTTPConfig{})

	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).
		Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: url + "/mcp"}, nil)
	require.NoError(t, err)
	defer func() { assert.NoError(t, cs.Close()) }()
	listed, err := cs.ListTools(t.Context(), nil)
	require.NoError(t, err)
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "validate_id", Arguments: map[string]any{"id": "4000004017"}})
	require.NoError(t, err)

	assert.Equal(t, "v1.2.3", cs.InitializeResult().ServerInfo.Version)
	assert.Len(t, listed.Tools, 3)
	assert.False(t, res.IsError)
	assert.Empty(t, cs.ID(), "no session")
}

func TestRoutes(t *testing.T) {
	url, _ := listening(t, server.HTTPConfig{})

	for _, body := range []string{toolsList, validation} {
		got := do(t, post(t, url+"/mcp", body))
		assert.Equal(t, http.StatusOK, got.status, got.body)
		assert.Equal(t, "application/json", got.header.Get("Content-Type"))
		assert.Empty(t, got.header.Get("Mcp-Session-Id"))
		assert.Contains(t, got.body, `"result"`)
	}

	tests := []struct {
		method, path string
		status       int
	}{
		{http.MethodGet, "/healthz", http.StatusOK},
		{http.MethodGet, "/mcp", http.StatusMethodNotAllowed},
		{http.MethodDelete, "/mcp", http.StatusMethodNotAllowed},
		{http.MethodGet, "/", http.StatusNotFound},
		{http.MethodPost, "/mcp/", http.StatusNotFound},
		{http.MethodPost, "/healthz", http.StatusNotFound},
	}
	for _, tt := range tests {
		r, err := http.NewRequestWithContext(t.Context(), tt.method, url+tt.path, nil)
		require.NoError(t, err)
		r.Header.Set("Accept", "application/json, text/event-stream")
		assert.Equal(t, tt.status, do(t, r).status, "%s %s", tt.method, tt.path)
	}
}

// items is a conversion of n amounts that need no rate, each with a long ref.
func items(n int) string {
	item := `{"amount":"1234567890123.12","currency":"CRC","date":"2026-01-01","ref":"` + strings.Repeat("ñ", 64) + `"}`
	return `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"convert_currency","arguments":{"to":"CRC","items":[` +
		strings.Repeat(item+",", n-1) + item + `]}}}`
}

func TestTheSizeOfABody(t *testing.T) {
	url, _ := listening(t, server.HTTPConfig{})

	got := do(t, post(t, url+"/mcp", items(100)))
	assert.Equal(t, http.StatusOK, got.status)
	assert.NotContains(t, got.body, `"isError":true`)

	padded := func(size int) string { return toolsList + strings.Repeat(" ", size-len(toolsList)) }
	assert.Equal(t, http.StatusOK, do(t, post(t, url+"/mcp", padded(64<<10))).status)
	for _, size := range []int{64<<10 + 1, 65 << 10, 8 << 20} {
		got := do(t, post(t, url+"/mcp", padded(size)))
		assert.Equal(t, http.StatusRequestEntityTooLarge, got.status, "%d bytes", size)
		assert.Equal(t, "the body is over 64 KB\n", got.body)
	}

	// Without a Content-Length, the limit is found while reading.
	r := post(t, url+"/mcp", padded(65<<10))
	r.ContentLength = -1
	assert.Equal(t, http.StatusRequestEntityTooLarge, do(t, r).status)
}

// One request with hundreds of calls would count as one in the limits.
func TestNoBatches(t *testing.T) {
	url, log := listening(t, server.HTTPConfig{})
	batch := "[" + validation + "," + strings.Replace(validation, `"id":1`, `"id":2`, 1) + "]"

	for name, version := range map[string]string{"without a version": "", "an old version": "2025-03-26", "a new one": "2025-11-25"} {
		for _, body := range []string{batch, " \t\r\n" + batch, "[]", "["} {
			r := post(t, url+"/mcp", body)
			if version != "" {
				r.Header.Set("Mcp-Protocol-Version", version)
			}

			got := do(t, r)

			assert.Equal(t, http.StatusBadRequest, got.status, name)
			assert.Equal(t, "batches aren't supported: send one message in each request\n", got.body, name)
		}
	}
	// What isn't a space in JSON can't hide a list from the check and not from
	// the SDK.
	for _, prefix := range []string{"\ufeff", "\v", "\f", "\u00a0", "\x00"} {
		assert.Equal(t, http.StatusBadRequest, do(t, post(t, url+"/mcp", prefix+batch)).status, "%q", prefix)
	}
	assert.NotContains(t, log.String(), "tool call", "nothing of a batch runs")
}

func TestHosts(t *testing.T) {
	tests := []struct {
		public, host string
		status       int
	}{
		// Without a public host, the SDK refuses any other name on a loopback
		// connection, against DNS rebinding.
		{"", "127.0.0.1:80", http.StatusOK},
		{"", "mcp.example.com", http.StatusForbidden},
		{"mcp.example.com", "mcp.example.com", http.StatusOK},
		{"mcp.example.com", "MCP.Example.com:8443", http.StatusOK},
		{"mcp.example.com", "localhost", http.StatusOK},
		{"mcp.example.com", "LocalHost:8080", http.StatusOK},
		{"mcp.example.com", "127.0.0.2:8080", http.StatusOK},
		{"mcp.example.com", "[::1]:8080", http.StatusOK},
		{"mcp.example.com", "[::1]", http.StatusOK},
		{"mcp.example.com", "other.example.com", http.StatusForbidden},
		{"mcp.example.com", "mcp.example.com.evil.example", http.StatusForbidden},
		{"mcp.example.com", "localhost.evil.example", http.StatusForbidden},
		{"mcp.example.com", "192.0.2.1", http.StatusForbidden},
		{"2001:db8::1", "[2001:db8::1]:443", http.StatusOK},
		// The same address can be written in more than one way.
		{"2001:db8:0:0::1", "[2001:db8::1]:443", http.StatusOK},
		{"2001:DB8::1", "[2001:db8:0:0:0:0:0:1]", http.StatusOK},
		{"2001:db8::1", "[2001:db8::2]", http.StatusForbidden},
		// curl and Node send the dot of the root.
		{"mcp.example.com", "mcp.example.com.", http.StatusOK},
		{"mcp.example.com", "mcp.example.com.:443", http.StatusOK},
		{"mcp.example.com", "localhost.:8080", http.StatusOK},
		{"mcp.example.com", "other.example.com.", http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.public+" "+tt.host, func(t *testing.T) {
			url, _ := listening(t, server.HTTPConfig{PublicHost: tt.public})
			r := post(t, url+"/mcp", toolsList)
			r.Host = tt.host

			assert.Equal(t, tt.status, do(t, r).status)

			// A platform calls it by IP.
			health, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url+"/healthz", nil)
			require.NoError(t, err)
			health.Host = tt.host
			assert.Equal(t, http.StatusOK, do(t, health).status)
		})
	}
}

// A page of another site must not use a visitor's browser to call the server.
func TestCrossOriginRequests(t *testing.T) {
	url, _ := listening(t, server.HTTPConfig{})
	tests := map[string]struct {
		header map[string]string
		status int
	}{
		"not a browser":  {nil, http.StatusOK},
		"the same site":  {map[string]string{"Origin": url}, http.StatusOK},
		"another site":   {map[string]string{"Origin": "https://evil.example"}, http.StatusForbidden},
		"an opaque one":  {map[string]string{"Origin": "null"}, http.StatusForbidden},
		"fetch metadata": {map[string]string{"Sec-Fetch-Site": "cross-site"}, http.StatusForbidden},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			r := post(t, url+"/mcp", toolsList)
			for k, v := range tt.header {
				r.Header.Set(k, v)
			}

			assert.Equal(t, tt.status, do(t, r).status)
		})
	}
}

func TestHealthHasNoLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, c, log := remote(t, server.HTTPConfig{PublicHost: "mcp.example.com"})
		h := server.NewHTTPHandler(s, c)
		get := func(path string) int {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://10.0.0.1"+path, nil))
			return w.Code
		}

		for range 200 {
			require.Equal(t, http.StatusOK, get("/healthz"))
		}
		// The host is checked before the limits, so a refused one uses none.
		for range 200 {
			require.Equal(t, http.StatusForbidden, get("/mcp"))
		}
		assert.Empty(t, log.String())
	})
}

const (
	listen = `{"jsonrpc":"2.0","id":1,"method":"subscriptions/listen","params":{"notifications":{"toolsListChanged":true}}}`
	// The same as the protocol of 2026-07-28 writes it.
	newListen = `{"jsonrpc":"2.0","id":1,"method":"subscriptions/listen","params":{"notifications":{"toolsListChanged":true},` +
		`"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28",` +
		`"io.modelcontextprotocol/clientInfo":{"name":"test","version":"0"},` +
		`"io.modelcontextprotocol/clientCapabilities":{}}}}`
)

// subscription is a request that waits for notifications, which never come.
func subscription(ctx context.Context, body, version string) *http.Request {
	r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/mcp", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	if version != "" {
		r.Header.Set("Mcp-Protocol-Version", version)
		r.Header.Set("Mcp-Method", "subscriptions/listen")
	}
	return r
}

// waiting is a server that says its tools can change, so it lets a client wait
// to be told. The server of this project doesn't.
func waiting(t *testing.T) *mcp.Server {
	t.Helper()
	s := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	offlineTools(t)[0](s, slog.New(slog.DiscardHandler))
	return s
}

// With nothing that can change, there is nothing to wait for.
func TestASubscriptionEndsAtOnce(t *testing.T) {
	for name, p := range map[string]struct{ body, version string }{
		"an old protocol": {listen, ""},
		"the new one":     {newListen, "2026-07-28"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, c, _ := remote(t, server.HTTPConfig{})
				h := server.NewHTTPHandler(s, c)
				w := httptest.NewRecorder()
				start := time.Now()

				h.ServeHTTP(w, subscription(t.Context(), p.body, p.version))

				assert.Zero(t, time.Since(start))
				assert.Contains(t, w.Body.String(), "subscriptions/acknowledged")
			})
		})
	}
}

// The test ends only when every goroutine of the request has ended.
func TestARequestEnds(t *testing.T) {
	protocols := map[string]struct{ body, version string }{
		"an old protocol": {listen, ""},
		"the new one":     {newListen, "2026-07-28"},
	}
	for name, p := range protocols {
		for _, tt := range []struct {
			name   string
			leaves time.Duration // when the client goes away, or never
			want   time.Duration
		}{
			{"the client stays", time.Hour, 25 * time.Second},
			{"the client leaves", time.Second, time.Second},
		} {
			t.Run(name+", "+tt.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					_, c, _ := remote(t, server.HTTPConfig{})
					h := server.NewHTTPHandler(waiting(t), c)
					w := httptest.NewRecorder()
					ctx, leave := context.WithCancel(t.Context())
					timer := time.AfterFunc(tt.leaves, leave)
					defer timer.Stop()
					start := time.Now()

					h.ServeHTTP(w, subscription(ctx, p.body, p.version))

					assert.Equal(t, tt.want, time.Since(start))
					assert.Contains(t, w.Body.String(), "subscriptions/acknowledged", "it did wait")
				})
			})
		}
	}
}

// behindAProxy is the whole handler with one proxy in front of it, and a way to
// send it a request with the X-Forwarded-For that arrives.
func behindAProxy(t *testing.T) func(forwarded string) *httptest.ResponseRecorder {
	t.Helper()
	s, c, _ := remote(t, server.HTTPConfig{TrustedProxies: 1})
	h := server.NewHTTPHandler(s, c)
	return func(forwarded string) *httptest.ResponseRecorder {
		r := post(t, "/mcp", toolsList)
		r.RemoteAddr = "192.0.2.1:1234" // of the proxy
		r.Header.Set("X-Forwarded-For", forwarded)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
}

// spend sends n requests of one client and requires that all pass.
func spend(t *testing.T, send func(string) *httptest.ResponseRecorder, client string, n int) {
	t.Helper()
	for i := range n {
		require.Equal(t, http.StatusOK, send(client).Code, "request %d of %s", i+1, client)
	}
}

func TestTheHandlerLimitsEachClient(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		send := behindAProxy(t)
		spend(t, send, "198.51.100.7", 40)

		got := send("198.51.100.7")

		assert.Equal(t, http.StatusTooManyRequests, got.Code)
		assert.Equal(t, "1", got.Header().Get("Retry-After"))
		spend(t, send, "198.51.100.8", 1)
		// What a client writes before the address its proxy adds changes nothing.
		assert.Equal(t, http.StatusTooManyRequests, send("203.0.113.9, 198.51.100.7").Code)
	})
}

func TestTheHandlerLimitsAllClients(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		send := behindAProxy(t)
		spend(t, send, "198.51.100.1", 40)
		spend(t, send, "198.51.100.2", 10)
		assert.Equal(t, http.StatusTooManyRequests, send("198.51.100.3").Code)

		// The total comes back at 50 a second. Half a second is short of its
		// burst, which would hide a faster refill.
		time.Sleep(500 * time.Millisecond)

		spend(t, send, "198.51.100.3", 25)
		assert.Equal(t, http.StatusTooManyRequests, send("198.51.100.4").Code)
	})
}

// unread is a body that says whether anything read it.
type unread struct{ read bool }

func (u *unread) Read([]byte) (int, error) {
	u.read = true
	return 0, io.EOF
}

// A refusal costs as little as it can: nothing of the body is taken in.
func TestTheBodyOfARefusedRequestIsNotRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, c, _ := remote(t, server.HTTPConfig{PublicHost: "mcp.example.com"})
		h := server.NewHTTPHandler(s, c)
		send := func(host string, body io.Reader) int {
			r := httptest.NewRequest(http.MethodPost, "http://"+host+"/mcp", body)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			return w.Code
		}

		body := &unread{}
		require.Equal(t, http.StatusForbidden, send("other.example.com", body))
		assert.False(t, body.read, "of another host")

		for range 40 {
			send("mcp.example.com", strings.NewReader(toolsList))
		}
		body = &unread{}
		require.Equal(t, http.StatusTooManyRequests, send("mcp.example.com", body))
		assert.False(t, body.read, "over the limit")
	})
}

// slow is a body that takes a while to arrive.
type slow struct {
	body  io.Reader
	delay time.Duration
}

func (s *slow) Read(p []byte) (int, error) {
	time.Sleep(s.delay)
	s.delay = 0
	return s.body.Read(p)
}

// The time a request gets counts from its arrival, or a slow body would add to
// it.
func TestTheTimeOfARequestIncludesItsBody(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, c, _ := remote(t, server.HTTPConfig{})
		h := server.NewHTTPHandler(waiting(t), c)
		r := subscription(t.Context(), "", "")
		r.Body = io.NopCloser(&slow{strings.NewReader(listen), 9 * time.Second})
		start := time.Now()

		h.ServeHTTP(httptest.NewRecorder(), r)

		assert.Equal(t, 25*time.Second, time.Since(start))
	})
}

// oneConnection is a listener with one connection in memory, whose timeouts go
// by the clock of a synctest.
type oneConnection chan net.Conn

func (l oneConnection) Accept() (net.Conn, error) {
	if c, ok := <-l; ok {
		return c, nil
	}
	return nil, net.ErrClosed
}
func (l oneConnection) Close() error { close(l); return nil }
func (oneConnection) Addr() net.Addr { return &net.TCPAddr{} }

// A request has 5 seconds to arrive, which leaves the 20 of a call inside its
// 25. So a call that runs out of time still says so.
func TestARequestArrivesInTimeForItsCall(t *testing.T) {
	const call = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"waits"}}`
	waits := func(s *mcp.Server, _ *slog.Logger) {
		mcp.AddTool(s, &mcp.Tool{Name: "waits"}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
			<-ctx.Done()
			return tools.ErrorResult(&domain.Error{Kind: domain.KindSourceUnavailable, Message: "it ran out of time"}), nil, nil
		})
	}
	tests := map[string]struct {
		arrives time.Duration // when the end of the body does
		status  int
		want    string
		takes   time.Duration
	}{
		"just in time": {4999 * time.Millisecond, http.StatusOK, "it ran out of time", 24999 * time.Millisecond},
		"too slow":     {5001 * time.Millisecond, http.StatusBadRequest, "the body couldn't be read", 5 * time.Second},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				log := slog.New(slog.DiscardHandler)
				srv := server.NewHTTPServer(server.New("v0", log, waits), server.HTTPConfig{Log: log})
				client, served := net.Pipe()
				l := make(oneConnection, 1)
				l <- served
				go func() { _ = srv.Serve(l) }() // until the Close below
				defer func() {
					assert.NoError(t, client.Close())
					assert.NoError(t, srv.Close())
				}()
				start := time.Now()
				go func() {
					// A write fails once the server has given up, which is expected.
					_, _ = fmt.Fprintf(client, "POST /mcp HTTP/1.1\r\nHost: 127.0.0.1\r\nConnection: close\r\n"+
						"Content-Type: application/json\r\nAccept: application/json, text/event-stream\r\n"+
						"Content-Length: %d\r\n\r\n%s", len(call), call[:10])
					time.Sleep(tt.arrives)
					_, _ = io.WriteString(client, call[10:])
				}()

				res, err := http.ReadResponse(bufio.NewReader(client), nil)
				require.NoError(t, err)
				body, err := io.ReadAll(res.Body)
				require.NoError(t, err)
				require.NoError(t, res.Body.Close())

				assert.Equal(t, tt.status, res.StatusCode)
				assert.Contains(t, string(body), tt.want)
				assert.Equal(t, tt.takes, time.Since(start))
				time.Sleep(time.Second) // the rest of a slow body is given up
			})
		})
	}
}

func TestTimeouts(t *testing.T) {
	s, c, _ := remote(t, server.HTTPConfig{})

	got := server.NewHTTPServer(s, c)

	// It covers the headers too.
	assert.Equal(t, 5*time.Second, got.ReadTimeout)
	assert.Zero(t, got.ReadHeaderTimeout)
	assert.Equal(t, 30*time.Second, got.WriteTimeout)
	assert.Equal(t, 120*time.Second, got.IdleTimeout)
	assert.Equal(t, 16<<10, got.MaxHeaderBytes)
}

// net/http writes the client's address in its errors.
func TestTheErrorsOfHTTPAreLoggedWithoutTheirText(t *testing.T) {
	s, c, log := remote(t, server.HTTPConfig{})

	server.NewHTTPServer(s, c).ErrorLog.Printf("http: panic serving %s: %s", "192.0.2.1:1234", "4000004017")

	assert.Contains(t, log.String(), `msg="an HTTP error happened"`)
	assert.Equal(t, 1, strings.Count(log.String(), "\n"))
	assert.NotContains(t, log.String(), "192.0.2.1")
	assert.NotContains(t, log.String(), "4000004017")
}

func TestLogsOfRequestsThatFail(t *testing.T) {
	url, log := listening(t, server.HTTPConfig{PublicHost: "mcp.example.com"})
	const id = "198760543"
	call := func(name, arguments string) string {
		return `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + name + `","arguments":` + arguments + `}}`
	}
	send := func(body string, change func(*http.Request)) {
		r := post(t, url+"/mcp", body)
		if change != nil {
			change(r)
		}
		do(t, r)
	}
	header := func(k, v string) func(*http.Request) { return func(r *http.Request) { r.Header.Set(k, v) } }

	send(call("validate_id", `{"id":"`+id+`","`+id+`":1}`), nil)
	send(call("lookup_"+id, `{}`), nil)
	send(call("find_territory", `{"query":"`+id+`"}`), nil)
	send(`{"jsonrpc":"2.0","id":1,"method":"`+id+`"}`, nil)
	send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":"`+id+`"}`, nil)
	send(`{"jsonrpc":"`+id, nil)
	send(`["`+id+`"]`, nil)
	send(id+strings.Repeat(" ", 65<<10), nil)
	send(id, header("Content-Type", id))
	send(id, header("Accept", id))
	send(id, header("Mcp-Protocol-Version", id))
	send(id, header("Last-Event-ID", id))
	send(id, header("Origin", "https://"+id+".example"))
	send(id, func(r *http.Request) { r.Host = id + ".example" })
	for range 60 {
		send(validation, header("X-Forwarded-For", id))
	}
	// Not HTTP at all, which net/http answers by itself.
	conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", strings.TrimPrefix(url, "http://"))
	require.NoError(t, err)
	_, err = io.WriteString(conn, id+"\r\n\r\n")
	require.NoError(t, err)
	_, err = io.ReadAll(conn)
	require.NoError(t, err)
	require.NoError(t, conn.Close())

	assert.Contains(t, log.String(), "tool call")
	for _, secret := range []string{id, "127.0.0.1", "example", "4000004017"} {
		assert.NotContains(t, log.String(), secret)
	}
}
