package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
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

	code := run(t.Context(), nil, strings.NewReader(""), &out, &errOut)

	assert.Equal(t, 0, code)
	assert.Empty(t, out.String())
	assert.Empty(t, errOut.String(), "stdin is not a terminal, so there is no hint")
}

func TestServeUntilCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	stdin, open := io.Pipe()
	defer func() { _ = open.Close() }() // stdin stays open while it runs
	cancel()

	code := run(ctx, nil, stdin, io.Discard, io.Discard)

	assert.Equal(t, 0, code)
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

	// start runs the binary, sends the messages and returns once the first
	// answers to them have been read.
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

	// A client that closes stdin without waiting must not hang the server.
	t.Run("stdin closed at once", func(t *testing.T) {
		cmd, stdin, reader, seen := start(t, initialize, listTools, goodCall)
		require.NoError(t, stdin.Close())

		require.NoError(t, finish(t, cmd, reader, seen))
		checkProtocol(t, seen.String())
	})

	t.Run("invalid JSON", func(t *testing.T) {
		cmd, stdin, reader, seen := start(t, initialize, `{"jsonrpc": nonsense`)
		require.NoError(t, stdin.Close())

		_ = finish(t, cmd, reader, seen)
		checkProtocol(t, seen.String())
	})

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
