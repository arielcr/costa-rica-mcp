package cli

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/config"
	"github.com/arielcr/costa-rica-mcp/internal/server"
)

// connections is a listener of connections in memory, so that a stop goes by
// the clock of a synctest. They hold nothing: a write waits until it is read.
type connections chan net.Conn

func (l connections) Accept() (net.Conn, error) {
	if c, ok := <-l; ok {
		return c, nil
	}
	return nil, net.ErrClosed
}
func (l connections) Close() error { close(l); return nil }
func (connections) Addr() net.Addr { return &net.TCPAddr{} }

// stopping is a server whose Hacienda never answers, with one request that was
// just sent. stop asks it to stop, and ended gets what serveUntil returned.
func stopping(t *testing.T, message string) (client net.Conn, stop func(), ended <-chan error, log *bytes.Buffer) {
	t.Helper()
	log = &bytes.Buffer{}
	logger := slog.New(slog.NewTextHandler(log, nil))
	s, err := remoteServer(logger, roundTripper(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	}), config.Config{HaciendaPerSecond: config.MaxHaciendaPerSecond})
	require.NoError(t, err)

	client, served := net.Pipe()
	l := make(connections, 1)
	l <- served
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- serveUntil(ctx, stop, server.NewHTTPServer(s, server.HTTPConfig{Log: logger}), l, logger)
	}()
	t.Cleanup(func() { // so that a test that fails says why, and not that this was left running
		stop()
		_ = client.Close()
		time.Sleep(time.Minute)
	})
	_, err = fmt.Fprintf(client, "POST /mcp HTTP/1.1\r\nHost: 127.0.0.1\r\nContent-Type: application/json\r\n"+
		"Accept: application/json, text/event-stream\r\nContent-Length: %d\r\n\r\n%s", len(message), message)
	require.NoError(t, err)
	synctest.Wait()
	return client, stop, done, log
}

// A stop waits as long as a call can last, so none is cut.
func TestAStopWaitsForASlowCall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client, stop, ended, log := stopping(t, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":`+
			`{"name":"lookup_taxpayer","arguments":{"id":"4-000-004017"}}}`)
		start := time.Now()
		stop()

		res, err := http.ReadResponse(bufio.NewReader(client), nil)
		require.NoError(t, err)
		body, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		require.NoError(t, res.Body.Close())

		assert.Contains(t, string(body), "didn't answer in time")
		assert.Greater(t, time.Since(start), 5*time.Second, "the call was in flight for a while")
		assert.NoError(t, <-ended)
		assert.NotContains(t, log.String(), "still in flight")
	})
}

// A client that doesn't read its answer can't hold the process: the stop ends
// in its time, says so, and isn't a failure.
func TestAStopDoesNotWaitForever(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client, stop, ended, log := stopping(t, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
		start := time.Now()
		stop()

		assert.NoError(t, <-ended)

		assert.Equal(t, drainTimeout, time.Since(start))
		assert.Contains(t, log.String(), "stopped with requests still in flight")
		assert.NoError(t, client.Close())
	})
}

// A platform can change its mind while the process starts.
func TestAStopDuringTheStart(t *testing.T) {
	noSettings(t)
	for _, addr := range []string{"127.0.0.1:0", "localhost:0"} {
		t.Run(addr, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			var log bytes.Buffer
			cmd := newServeCmd(nil)
			cmd.SetArgs([]string{"--addr", addr})
			cmd.SetErr(&log)

			assert.NoError(t, cmd.ExecuteContext(ctx), log.String())
		})
	}
}

// A stop doesn't hide what was wrong before it.
func TestAStopDuringTheStartKeepsAnError(t *testing.T) {
	noSettings(t)
	taken, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { assert.NoError(t, taken.Close()) }()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	cmd := newServeCmd(nil)
	cmd.SetArgs([]string{"--addr", taken.Addr().String()})
	cmd.SetErr(io.Discard)
	cmd.SetOut(io.Discard)

	assert.ErrorContains(t, cmd.ExecuteContext(ctx), "serve: listen tcp")
}
