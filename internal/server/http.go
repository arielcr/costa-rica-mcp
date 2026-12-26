package server

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	maxBody   = 64 << 10
	maxHeader = 16 << 10

	// A request is at most readTimeout of arriving, headers and body, and
	// callTimeout of its call: 5 and 20 seconds, which fit in the 25 of
	// requestTimeout. So a call that runs out of time still answers with its own
	// error. A client that doesn't read its answer is cut at about 30 seconds,
	// by the write timeout.
	readTimeout    = 5 * time.Second
	requestTimeout = 25 * time.Second
)

// HTTPConfig is how the server is served over HTTP.
type HTTPConfig struct {
	PublicHost     string // the only name, besides the loopback ones, or empty
	TrustedProxies int
	Log            *slog.Logger
}

// NewHTTPServer returns the server of a public endpoint: anyone can send it
// anything, as slowly as they like.
func NewHTTPServer(s *mcp.Server, c HTTPConfig) *http.Server {
	return &http.Server{
		Handler:      NewHTTPHandler(s, c),
		ReadTimeout:  readTimeout,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  120 * time.Second,
		// The default of 1 MB, held by many connections, is a lot of memory.
		MaxHeaderBytes: maxHeader,
		ErrorLog:       log.New(httpErrors{c.Log}, "", 0),
	}
}

// httpErrors logs that net/http reported an error, and not its text, which has
// the client's address.
type httpErrors struct{ log *slog.Logger }

func (e httpErrors) Write(p []byte) (int, error) {
	e.log.Warn("an HTTP error happened")
	return len(p), nil
}

// NewHTTPHandler serves s on POST /mcp, without sessions, and GET /healthz.
func NewHTTPHandler(s *mcp.Server, c HTTPConfig) http.Handler {
	return handler(s, c, newLimits())
}

func handler(s *mcp.Server, c HTTPConfig, l *limits) http.Handler {
	streamable := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{
		Stateless:           true,
		JSONResponse:        true,
		MaxRequestBodyBytes: maxBody,
		// With a public host, a proxy on this computer sends it over loopback,
		// which the SDK would refuse. onlyHost checks it instead.
		DisableLocalhostProtection: c.PublicHost != "",
		// No Logger: its messages don't follow the rules of this server's logs,
		// and some quote what the client sent. No request can cause one of those
		// with these settings, so no test would notice a Logger here.
	})
	endpoint := http.NewServeMux()
	endpoint.Handle("/mcp", streamable)

	// From the inside out, so the last one is the first to see a request.
	// The time of a request starts before its body is read, or a slow one would
	// add to it.
	guarded := deadline(oneMessage(endpoint))
	guarded = http.NewCrossOriginProtection().Handler(guarded)
	guarded = limit(l, c.TrustedProxies, c.Log, guarded)
	if c.PublicHost != "" {
		guarded = onlyHost(c.PublicHost, guarded)
	}

	mux := http.NewServeMux()
	// A platform calls it often and by IP, so it has no check and no limit.
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ok\n") // nothing to do if the caller left
	})
	mux.Handle("/", guarded)
	return mux
}

// onlyHost refuses a request made to another name, so that a name of someone
// else that points here doesn't work. The loopback names are how one tests the
// server on its own computer.
func onlyHost(public string, next http.Handler) http.Handler {
	publicIP, _ := netip.ParseAddr(public) // not valid for a name
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil { // no port
			host = strings.Trim(r.Host, "[]")
		}
		// curl and Node send the dot of the root when the URL has it.
		host = strings.TrimSuffix(host, ".")
		ip, _ := netip.ParseAddr(host)
		// An address can be written in more than one way, so it isn't compared
		// as text.
		isPublic := strings.EqualFold(host, public) || publicIP.IsValid() && ip == publicIP
		if !isPublic && !strings.EqualFold(host, "localhost") && !ip.IsLoopback() {
			http.Error(w, "this server doesn't answer to that host", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// oneMessage reads the body, up to its limit, and refuses a batch. The SDK
// accepts one from a client that sends no protocol version, and its many calls
// would count as one request in the limits.
func oneMessage(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
		var tooLarge *http.MaxBytesError
		switch {
		case errors.As(err, &tooLarge):
			http.Error(w, "the body is over 64 KB", http.StatusRequestEntityTooLarge)
			return
		case err != nil:
			http.Error(w, "the body couldn't be read", http.StatusBadRequest)
			return
		// The spaces are those of JSON.
		case bytes.HasPrefix(bytes.TrimLeft(body, " \t\r\n"), []byte("[")):
			http.Error(w, "batches aren't supported: send one message in each request", http.StatusBadRequest)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		next.ServeHTTP(w, r)
	})
}

// deadline ends every request in time. The tools of this server don't change,
// so a subscriptions/listen ends at once. The guard is for a handler that waits
// for its context, as that one would if they did: the server's write timeout
// doesn't end a handler that isn't writing.
func deadline(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
