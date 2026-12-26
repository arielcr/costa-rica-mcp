package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	initialize = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"0"}}}`
	listTools  = `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`
	goodCall   = `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"validate_id","arguments":{"id":"4000004017"}}}`
	badCall    = `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"find_territory","arguments":{"query":"Atlantis"}}}`
)

// checkProtocol checks that every line of stdout is a JSON-RPC message and
// returns the IDs that were answered.
func checkProtocol(t *testing.T, stdout string) []int {
	t.Helper()
	var ids []int
	for line := range strings.Lines(stdout) {
		var message struct {
			Version string `json:"jsonrpc"`
			ID      int    `json:"id"`
		}
		require.NoError(t, json.Unmarshal([]byte(line), &message), "stdout line %q", line)
		assert.Equal(t, "2.0", message.Version, "stdout line %q", line)
		ids = append(ids, message.ID)
	}
	return ids
}

// Without arguments the command serves until stdin closes.
func TestServeUntilStdinCloses(t *testing.T) {
	var out, errOut bytes.Buffer

	code := run(t.Context(), []string{}, strings.NewReader(""), &out, &errOut)

	assert.Equal(t, 0, code)
	assert.Empty(t, out.String())
	assert.Empty(t, errOut.String(), "stdin is not a terminal, so there is no hint")
}

func TestServeUntilCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	stdin, open := io.Pipe()
	defer func() { _ = open.Close() }() // stdin stays open while it runs
	cancel()

	code := run(ctx, []string{}, stdin, io.Discard, io.Discard)

	assert.Equal(t, 0, code)
}

// The SDK quotes what it can't read, and that can be an ID.
func TestStreamErrors(t *testing.T) {
	broken := &fs.PathError{Op: "read", Path: "/dev/stdin", Err: errors.New("input/output error")}
	tests := map[string]struct {
		stdin io.Reader
		want  string
	}{
		"invalid message": {strings.NewReader(`"112340567"` + "\n"), "costa-rica-mcp: the client sent an invalid message\n"},
		"input failure":   {iotest.ErrReader(broken), "costa-rica-mcp: read /dev/stdin: input/output error\n"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			var out, errOut bytes.Buffer

			code := run(t.Context(), []string{}, tt.stdin, &out, &errOut)

			assert.Equal(t, 1, code)
			assert.Empty(t, out.String())
			assert.Equal(t, tt.want, errOut.String())
		})
	}
}

// A stop signal must not wait for Hacienda, which may take seconds to answer.
func TestStopWithACallInFlight(t *testing.T) {
	const lookup = `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"lookup_taxpayer","arguments":{"id":"4000004017"}}}`
	tests := map[string]struct {
		takes time.Duration // how long Hacienda takes to answer; 0 is never
		want  []int         // the requests that were answered
	}{
		"an answer in time is sent":   {500 * time.Millisecond, []int{1, 3}},
		"a source that never answers": {0, []int{1}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				asked := make(chan struct{})
				recorded := fixtures(t)
				srv, err := newServer(slog.New(slog.DiscardHandler), roundTripper(func(r *http.Request) (*http.Response, error) {
					close(asked)
					var answer <-chan time.Time
					if tt.takes > 0 {
						answer = time.After(tt.takes)
					}
					select {
					case <-answer:
						return recorded.RoundTrip(r)
					case <-r.Context().Done():
						return nil, r.Context().Err()
					}
				}))
				require.NoError(t, err)

				ctx, stop := context.WithCancel(t.Context())
				stdin, client := io.Pipe()
				var out bytes.Buffer
				served := make(chan error)
				go func() { served <- serve(ctx, srv, stdin, &out) }()
				_, err = io.WriteString(client, initialize+"\n"+lookup+"\n")
				require.NoError(t, err)
				<-asked
				start := time.Now()

				stop()

				require.NoError(t, <-served)
				assert.Equal(t, time.Second, time.Since(start))
				synctest.Wait() // orders the writes to out before this read
				assert.ElementsMatch(t, tt.want, checkProtocol(t, out.String()))

				// The process would end here. The test has to let the call end.
				require.NoError(t, client.Close())
				time.Sleep(time.Minute)
				synctest.Wait()
			})
		})
	}
}

func TestStdioProcess(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()

	binary := filepath.Join(t.TempDir(), "costa-rica-mcp")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	out, err := exec.CommandContext(ctx, "go", "build", "-o", binary, "../../cmd/costa-rica-mcp").CombinedOutput() //nolint:gosec // the output path is a temporary directory
	require.NoError(t, err, string(out))

	// start runs the binary and sends the messages.
	start := func(t *testing.T, messages ...string) (*exec.Cmd, io.WriteCloser, *bufio.Reader, *strings.Builder) {
		t.Helper()
		cmd := exec.CommandContext(ctx, binary)
		stdin, err := cmd.StdinPipe()
		require.NoError(t, err)
		stdout, err := cmd.StdoutPipe()
		require.NoError(t, err)
		cmd.Stderr = &bytes.Buffer{}
		require.NoError(t, cmd.Start())

		_, err = io.WriteString(stdin, strings.Join(messages, "\n")+"\n")
		require.NoError(t, err)
		return cmd, stdin, bufio.NewReader(stdout), &strings.Builder{}
	}
	// finish reads the rest of stdout and waits for the process to exit.
	finish := func(t *testing.T, cmd *exec.Cmd, reader *bufio.Reader, seen *strings.Builder) error {
		t.Helper()
		kill := time.AfterFunc(5*time.Second, func() { _ = cmd.Process.Kill() })
		_, err := io.Copy(seen, reader)
		require.NoError(t, err)
		err = cmd.Wait()
		require.True(t, kill.Stop(), "it did not exit within 5 seconds")
		return err
	}
	answers := func(t *testing.T, reader *bufio.Reader, seen *strings.Builder, n int) {
		t.Helper()
		for range n {
			line, err := reader.ReadString('\n')
			require.NoError(t, err)
			seen.WriteString(line)
		}
	}

	for name, toolCall := range map[string]string{"a result": goodCall, "a tool error": badCall} {
		t.Run(name, func(t *testing.T) {
			cmd, stdin, reader, seen := start(t, initialize, listTools, toolCall)
			answers(t, reader, seen, 3)
			require.NoError(t, stdin.Close())

			require.NoError(t, finish(t, cmd, reader, seen))

			assert.ElementsMatch(t, []int{1, 2, 3}, checkProtocol(t, seen.String()))
			assert.Contains(t, cmd.Stderr.(*bytes.Buffer).String(), "tool call")
		})
	}

	// A client that closes stdin without waiting gets no answer at all, and the
	// exit code is still 0. That is how the SDK behaves. What matters here is
	// that it neither hangs nor writes half a message.
	t.Run("stdin closed at once", func(t *testing.T) {
		cmd, stdin, reader, seen := start(t, initialize, listTools, goodCall)
		require.NoError(t, stdin.Close())

		require.NoError(t, finish(t, cmd, reader, seen))
		checkProtocol(t, seen.String())
	})

	for name, message := range map[string]string{"invalid JSON": `{"jsonrpc": nonsense`, "not a message": `"112340567"`} {
		t.Run(name, func(t *testing.T) {
			cmd, stdin, reader, seen := start(t, initialize, message)
			require.NoError(t, stdin.Close())

			_ = finish(t, cmd, reader, seen)

			checkProtocol(t, seen.String())
			assert.NotContains(t, cmd.Stderr.(*bytes.Buffer).String(), "112340567")
		})
	}

	for _, signal := range []os.Signal{os.Interrupt, syscall.SIGTERM} {
		t.Run(signal.String(), func(t *testing.T) {
			if runtime.GOOS == "windows" {
				t.Skip("Windows has no such signals")
			}
			cmd, _, reader, seen := start(t, initialize)
			answers(t, reader, seen, 1) // the signal handler is in place
			require.NoError(t, cmd.Process.Signal(signal))

			require.NoError(t, finish(t, cmd, reader, seen))
			checkProtocol(t, seen.String())
		})
	}
}
