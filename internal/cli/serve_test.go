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
	"net/http/httptest"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/config"
	"github.com/arielcr/costa-rica-mcp/internal/server"
)

// helperEnv makes the test binary be the serve command with a slow Hacienda,
// to send real signals to a process that has a call in flight.
const helperEnv = "TEST_SLOW_SERVE"

func TestMain(m *testing.M) {
	if os.Getenv(helperEnv) != "" {
		os.Exit(slowServe())
	}
	os.Exit(m.Run())
}

// slowServe serves with a Hacienda that says when it is asked, and answers when
// stdin closes.
func slowServe() int {
	released := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, os.Stdin)
		close(released)
	}()
	cmd := newServeCmd(roundTripper(func(*http.Request) (*http.Response, error) {
		fmt.Println("asked")
		<-released
		body, err := os.ReadFile("../adapter/hacienda/testdata/taxpayer.json")
		if err != nil {
			return nil, err
		}
		return respond(http.StatusOK, string(body))
	}))
	cmd.SetArgs(os.Args[1:])
	if err := cmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return exitFailure
	}
	return exitOK
}

// noSettings keeps the variables of whoever runs the tests out of them.
func noSettings(t *testing.T) {
	t.Helper()
	for _, name := range []string{
		"BCCR_TOKEN", "COSTA_RICA_MCP_ADDR", "COSTA_RICA_MCP_PUBLIC_HOST",
		"COSTA_RICA_MCP_TRUSTED_PROXIES", "COSTA_RICA_MCP_HACIENDA_RPS", "COSTA_RICA_MCP_BCCR",
	} {
		t.Setenv(name, "")
	}
}

// taken is an address where nothing else can listen, so that a serve command
// that gets as far as listening there ends.
func taken(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, l.Close()) })
	return l.Addr().String()
}

// runServeCommand runs a serve command that should end by itself. The time limit
// is for one that listens instead, so that the test fails and doesn't hang.
func runServeCommand(t *testing.T, args ...string) (code int, stderr string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	var out, errOut bytes.Buffer
	code = run(ctx, append([]string{"serve"}, args...), strings.NewReader(""), &out, &errOut)
	assert.Empty(t, out.String(), "nothing writes to stdout")
	return code, errOut.String()
}

func TestServeSettings(t *testing.T) {
	tests := []struct {
		name string
		args []string
		env  map[string]string
		code int
		want string
	}{
		{"3 a second", []string{"--hacienda-rps", "3"}, nil, 2, "--hacienda-rps must be 1 or 2"},
		{"0 a second", []string{"--hacienda-rps", "0"}, nil, 2, "--hacienda-rps must be 1 or 2"},
		{"not a number", []string{"--hacienda-rps", "x"}, nil, 2, "--hacienda-rps"},
		{"a bad variable", nil, map[string]string{"COSTA_RICA_MCP_HACIENDA_RPS": "3"}, 2, "COSTA_RICA_MCP_HACIENDA_RPS must be 1 or 2"},
		{"the BCCR without a token", []string{"--bccr"}, nil, 2, "--bccr needs a token"},
		{"the variable of the BCCR", nil, map[string]string{"COSTA_RICA_MCP_BCCR": "true"}, 2, "COSTA_RICA_MCP_BCCR needs a token"},
		{"an argument", []string{"now"}, nil, 2, `unknown command "now"`},
		// These get as far as listening, on a port that is taken.
		{"1 a second", []string{"--hacienda-rps", "1"}, nil, 1, "address already in use"},
		{"the flag wins", []string{"--hacienda-rps", "2"}, map[string]string{"COSTA_RICA_MCP_HACIENDA_RPS": "3"}, 1, "address already in use"},
		{"the flag turns the variable off", []string{"--bccr=false"}, map[string]string{"COSTA_RICA_MCP_BCCR": "true"}, 1, "address already in use"},
		{"a variable nothing reads", nil, map[string]string{"COSTA_RICA_MCP_OTHER": "x"}, 1, "address already in use"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			noSettings(t)
			t.Setenv("COSTA_RICA_MCP_ADDR", taken(t))
			for k, v := range tt.env {
				t.Setenv(k, v)
			}

			code, got := runServeCommand(t, tt.args...)

			assert.Equal(t, tt.code, code)
			assert.Contains(t, got, tt.want)
		})
	}
}

func TestTheHelpOfServe(t *testing.T) {
	var out bytes.Buffer
	code := run(t.Context(), []string{"serve", "--help"}, strings.NewReader(""), &out, io.Discard)

	assert.Equal(t, 0, code)
	for _, want := range []string{
		"127.0.0.1:8080", "--public-host", "--trusted-proxies", "--hacienda-rps", "--bccr",
		"authorization of the BCCR", "COSTA_RICA_MCP_", "one instance",
	} {
		assert.Contains(t, out.String(), want)
	}
}

// overHTTP serves what the serve command does with c, and returns a client of
// it and the log.
func overHTTP(t *testing.T, c config.Config, transport http.RoundTripper) (*mcp.ClientSession, string, *bytes.Buffer) {
	t.Helper()
	var log bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&log, nil))
	s, err := remoteServer(logger, transport, c)
	require.NoError(t, err)
	ts := httptest.NewServer(server.NewHTTPHandler(s, server.HTTPConfig{Log: logger}))
	t.Cleanup(ts.Close)
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).
		Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: ts.URL + "/mcp"}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, cs.Close()) })
	return cs, ts.URL, &log
}

func hasIndicators(t *testing.T, cs *mcp.ClientSession) bool {
	t.Helper()
	listed, err := cs.ListTools(t.Context(), nil)
	require.NoError(t, err)
	return slices.ContainsFunc(listed.Tools, func(tool *mcp.Tool) bool { return tool.Name == "get_indicator" })
}

// A leftover variable must not start serving the BCCR's data to the public.
func TestATokenAloneDoesNothingOnTheRemoteServer(t *testing.T) {
	h := &rateHosts{t: t}
	cs, _, log := overHTTP(t, config.Config{HaciendaPerSecond: 2, BCCRToken: token}, h)

	assert.False(t, hasIndicators(t, cs))
	res, got := rateOf(t, cs, "2026-03-13")
	assert.True(t, res.IsError)
	assert.Contains(t, got, `"kind":"not_found"`)
	assert.Equal(t, []string{haciendaHost}, h.hosts())

	assert.Equal(t, 1, strings.Count(log.String(), "level=WARN"), log.String())
	assert.Contains(t, log.String(), "BCCR_TOKEN is ignored without --bccr")
	assert.NotContains(t, log.String(), token)
}

// A whole session with the SDK's client: a tool without network, and a rate
// from a fake Hacienda.
func TestASessionWithTheRemoteServer(t *testing.T) {
	cs, _, _ := overHTTP(t, config.Config{HaciendaPerSecond: 2}, fixtures(t))

	listed, err := cs.ListTools(t.Context(), nil)
	require.NoError(t, err)
	valid, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "validate_id", Arguments: map[string]any{"id": "4000004017"}})
	require.NoError(t, err)
	res, got := rateOf(t, cs, "2026-03-16")

	assert.Equal(t, "costa-rica-mcp", cs.InitializeResult().ServerInfo.Name)
	assert.Len(t, listed.Tools, 7)
	assert.False(t, valid.IsError)
	require.False(t, res.IsError, got)
	assert.Contains(t, got, `"source":"Ministerio de Hacienda"`)
}

// The tools are the same for as long as the process runs. A server that says
// they can change invites a subscription, which holds a connection, and a stop,
// for nothing.
func TestNeitherCommandSaysThatTheToolsChange(t *testing.T) {
	local, _ := stdio(t, "", &rateHosts{t: t})
	remote, _, _ := overHTTP(t, config.Config{HaciendaPerSecond: 2}, &rateHosts{t: t})

	for name, cs := range map[string]*mcp.ClientSession{"stdio": local, "serve": remote} {
		assert.Equal(t, &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}}, cs.InitializeResult().Capabilities, name)
	}
}

func TestTheBCCROnTheRemoteServer(t *testing.T) {
	h := &rateHosts{t: t}
	cs, _, log := overHTTP(t, config.Config{HaciendaPerSecond: 2, BCCRToken: token, BCCROnRemote: true}, h)

	assert.True(t, hasIndicators(t, cs))
	res, got := rateOf(t, cs, "2026-03-13")
	require.False(t, res.IsError, got)
	assert.Contains(t, got, `"source":"Banco Central de Costa Rica"`)
	assert.NotContains(t, log.String(), "level=WARN")
	assert.NotContains(t, log.String(), token)
}

func TestHealthAsksNoSource(t *testing.T) {
	down := roundTripper(func(r *http.Request) (*http.Response, error) {
		t.Errorf("a request to %s", r.URL.Host)
		return respond(http.StatusServiceUnavailable, "")
	})
	_, url, _ := overHTTP(t, config.Config{HaciendaPerSecond: 2, BCCRToken: token, BCCROnRemote: true}, down)

	res, err := http.Get(url + "/healthz") //nolint:noctx // a test server on this computer
	require.NoError(t, err)

	assert.Equal(t, http.StatusOK, res.StatusCode)
	assert.NoError(t, res.Body.Close())
}

// The burst of 4 goes at once, and the rest at the configured rate.
func TestTheRateTowardsHacienda(t *testing.T) {
	for perSecond, want := range map[int]time.Duration{1: 2 * time.Second, 2: time.Second} {
		synctest.Test(t, func(t *testing.T) {
			var mu sync.Mutex
			asked := 0
			s, err := remoteServer(slog.New(slog.DiscardHandler), roundTripper(func(*http.Request) (*http.Response, error) {
				mu.Lock()
				defer mu.Unlock()
				asked++
				return respond(http.StatusNotFound, `{"error":"Not found"}`)
			}), config.Config{HaciendaPerSecond: perSecond})
			require.NoError(t, err)
			clientSide, serverSide := mcp.NewInMemoryTransports()
			ss, err := s.Connect(t.Context(), serverSide, nil)
			require.NoError(t, err)
			cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(t.Context(), clientSide, nil)
			require.NoError(t, err)
			start := time.Now()

			for i := range 6 {
				_, err := cs.CallTool(t.Context(), &mcp.CallToolParams{
					Name: "lookup_taxpayer", Arguments: map[string]any{"id": fmt.Sprintf("400000000%d", i)},
				})
				require.NoError(t, err)
			}

			assert.Equal(t, want, time.Since(start), "%d a second", perSecond)
			assert.Equal(t, 6, asked)
			require.NoError(t, cs.Close())
			require.NoError(t, ss.Wait())
			time.Sleep(time.Hour) // the cache forgets
		})
	}
}

// servingCommand runs the serve command with args until the test ends, and
// returns its URL and the lines that it logs once it listens.
func servingCommand(t *testing.T, args ...string) (string, <-chan string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)
	read, write := io.Pipe()
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		run(ctx, append([]string{"serve", "--addr", "127.0.0.1:0"}, args...), strings.NewReader(""), io.Discard, write)
		_ = write.Close() // a pipe doesn't fail to close
	}()
	// The log is read to its end, or the command would block on writing it.
	log := bufio.NewReader(read)
	t.Cleanup(func() {
		cancel()
		<-ended
	})

	for {
		line, err := log.ReadString('\n')
		require.NoError(t, err, "it ended without listening")
		if addr := regexp.MustCompile(`addr=(\S+)`).FindStringSubmatch(line); addr != nil {
			lines := make(chan string, 100)
			go func() {
				defer close(lines)
				for {
					line, err := log.ReadString('\n')
					if err != nil {
						return
					}
					select {
					case lines <- line:
					default: // no test reads that far
					}
				}
			}()
			return "http://" + addr[1], lines
		}
	}
}

// The handler has its own tests. This one notices if the command doesn't hand
// it the settings.
func TestTheSettingsOfTheCommandReachTheHandler(t *testing.T) {
	noSettings(t)
	url, _ := servingCommand(t, "--public-host", "mcp.example.com", "--trusted-proxies", "1")
	send := func(host, client string) int {
		r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url+"/mcp", strings.NewReader(listTools))
		require.NoError(t, err)
		r.Host = host
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("X-Forwarded-For", client)
		res, err := http.DefaultClient.Do(r)
		require.NoError(t, err)
		require.NoError(t, res.Body.Close())
		return res.StatusCode
	}

	// Over loopback, another name is accepted only if it is the public host.
	assert.Equal(t, http.StatusOK, send("mcp.example.com", "198.51.100.7"))
	assert.Equal(t, http.StatusForbidden, send("other.example.com", "198.51.100.7"))

	// One client uses up its burst, and whatever came back meanwhile.
	code := http.StatusOK
	for i := 0; i < 500 && code == http.StatusOK; i++ {
		code = send("mcp.example.com", "198.51.100.7")
	}
	require.Equal(t, http.StatusTooManyRequests, code)
	// Another one behind the same proxy passes only if the proxy is trusted.
	assert.Equal(t, http.StatusOK, send("mcp.example.com", "198.51.100.8"))
}

// Without it, what the handler warns of would be lost.
func TestTheLogOfTheCommandReachesTheHandler(t *testing.T) {
	noSettings(t)
	url, log := servingCommand(t, "--trusted-proxies", "1")
	r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url+"/mcp", strings.NewReader(listTools))
	require.NoError(t, err)

	// Without the header that the proxy would add, which is warned of.
	res, err := http.DefaultClient.Do(r)
	require.NoError(t, err)
	require.NoError(t, res.Body.Close())

	// The command ends by itself in time, which closes the channel.
	for line := range log {
		if strings.Contains(line, "check the number of trusted proxies") {
			return
		}
	}
	t.Fatal("no warning in the log")
}

// process is a running serve command.
type process struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Reader
	stderr *bufio.Reader
	log    strings.Builder // what was read of stderr
}

// startServe runs a binary with args and only the variables given, and waits
// until it listens. It returns the URL.
func startServe(t *testing.T, binary string, env []string, args ...string) (*process, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	t.Cleanup(cancel) // which kills it if it is still running

	p := &process{cmd: exec.CommandContext(ctx, binary, args...)} //nolint:gosec // a binary of this test
	p.cmd.Env = env
	stdin, err := p.cmd.StdinPipe()
	require.NoError(t, err)
	p.stdin = stdin
	stdout, err := p.cmd.StdoutPipe()
	require.NoError(t, err)
	stderr, err := p.cmd.StderrPipe()
	require.NoError(t, err)
	p.stdout, p.stderr = bufio.NewReader(stdout), bufio.NewReader(stderr)
	require.NoError(t, p.cmd.Start())

	addr := regexp.MustCompile(`addr=(\S+)`).FindStringSubmatch(p.until(t, "addr="))
	require.NotNil(t, addr)
	return p, "http://" + addr[1]
}

// until reads the log up to the line that has want, and returns that line.
func (p *process) until(t *testing.T, want string) string {
	t.Helper()
	for {
		line, err := p.stderr.ReadString('\n')
		p.log.WriteString(line)
		require.NoError(t, err, "no line with %q in %q", want, p.log.String())
		if strings.Contains(line, want) {
			return line
		}
	}
}

// wait reads the rest of the output and returns how the process ended.
func (p *process) wait(t *testing.T) (stdout string, err error) {
	t.Helper()
	rest, readErr := io.ReadAll(p.stderr)
	require.NoError(t, readErr)
	p.log.Write(rest)
	out, readErr := io.ReadAll(p.stdout)
	require.NoError(t, readErr)
	return string(out), p.cmd.Wait()
}

func TestServeProcess(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no such signals")
	}
	binary := buildBinary(t)

	// Each with a token, which the log of the start must not have, used or not.
	for signal, tt := range map[os.Signal]struct {
		args []string
		want string
	}{
		os.Interrupt:    {nil, "bccr=false"},
		syscall.SIGTERM: {[]string{"--bccr"}, "bccr=true"},
	} {
		t.Run(signal.String(), func(t *testing.T) {
			args := append([]string{"serve", "--addr", "127.0.0.1:0", "--hacienda-rps", "1"}, tt.args...)
			p, url := startServe(t, binary, []string{"BCCR_TOKEN=" + token}, args...)
			r := httptest.NewRequest(http.MethodPost, url+"/mcp", strings.NewReader(goodCall))
			r.RequestURI = ""
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Accept", "application/json, text/event-stream")
			res, err := http.DefaultClient.Do(r)
			require.NoError(t, err)
			assert.Equal(t, http.StatusOK, res.StatusCode)
			assert.NoError(t, res.Body.Close())

			require.NoError(t, p.cmd.Process.Signal(signal))
			out, err := p.wait(t)

			require.NoError(t, err, p.log.String())
			assert.Empty(t, out, "nothing writes to stdout")
			got := p.log.String()
			assert.Equal(t, 1, strings.Count(got, "only one instance"), got)
			assert.Contains(t, got, "version=")
			assert.Contains(t, got, tt.want)
			assert.Contains(t, got, "tool call")
			assert.NotContains(t, got, token)
		})
	}

	t.Run("a port in use", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binary, "serve", "--addr", taken(t)) //nolint:gosec // a binary of this test
		cmd.Env = []string{}
		out, err := cmd.CombinedOutput()

		var exit *exec.ExitError
		require.ErrorAs(t, err, &exit)
		assert.Equal(t, 1, exit.ExitCode())
		assert.Contains(t, string(out), "address already in use")
		assert.NotContains(t, string(out), "only one instance")
	})

	t.Run("a bad variable", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		// The port is for a command that listens in spite of the variable.
		cmd := exec.CommandContext(ctx, binary, "serve", "--addr", "127.0.0.1:0") //nolint:gosec // a binary of this test
		cmd.Env = []string{"COSTA_RICA_MCP_HACIENDA_RPS=3"}
		out, err := cmd.CombinedOutput()

		var exit *exec.ExitError
		require.ErrorAs(t, err, &exit)
		assert.Equal(t, 2, exit.ExitCode())
		assert.Contains(t, string(out), "COSTA_RICA_MCP_HACIENDA_RPS must be 1 or 2")
	})
}

// A stop waits for the calls in flight. A second signal doesn't.
func TestStopWithAnHTTPCallInFlight(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no such signals")
	}
	self, err := os.Executable()
	require.NoError(t, err)

	// Of public institutions. As many as Hacienda is asked at once.
	ids := []string{"4000004017", "4000000001", "4000000002", "4000000003"}
	// inFlight is a server with calls that wait for Hacienda, one for each ID,
	// after a first signal. answered gets the body of each.
	inFlight := func(t *testing.T, ids ...string) (*process, <-chan string) {
		t.Helper()
		p, url := startServe(t, self, []string{helperEnv + "=1"}, "--addr", "127.0.0.1:0")
		answered := make(chan string, len(ids))
		call := func(id string) {
			lookup := `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"lookup_taxpayer","arguments":{"id":"` + id + `"}}}`
			r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url+"/mcp", strings.NewReader(lookup))
			if !assert.NoError(t, err) {
				return
			}
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Accept", "application/json, text/event-stream")
			res, err := http.DefaultClient.Do(r)
			if err != nil {
				return
			}
			defer func() { _ = res.Body.Close() }()
			body, _ := io.ReadAll(res.Body)
			answered <- res.Status + " " + string(body)
		}
		var wg sync.WaitGroup
		for _, id := range ids {
			wg.Go(func() { call(id) })
		}
		go func() {
			wg.Wait()
			close(answered)
		}()
		for range ids {
			line, err := p.stdout.ReadString('\n')
			require.NoError(t, err)
			require.Equal(t, "asked\n", line)
		}
		require.NoError(t, p.cmd.Process.Signal(syscall.SIGTERM))
		p.until(t, "stopping")
		return p, answered
	}

	t.Run("the calls finish", func(t *testing.T) {
		p, answered := inFlight(t, ids...)

		require.NoError(t, p.stdin.Close()) // Hacienda answers
		finished := 0
		for got := range answered {
			finished++
			assert.Contains(t, got, "200 OK")
			assert.Contains(t, got, "BANCO CENTRAL")
		}
		_, err := p.wait(t)

		require.NoError(t, err, p.log.String())
		assert.Equal(t, len(ids), finished)
		assert.Equal(t, len(ids), strings.Count(p.log.String(), "outcome=ok"))
		for _, id := range ids {
			assert.NotContains(t, p.log.String(), id)
		}
	})

	t.Run("a second signal ends it", func(t *testing.T) {
		p, answered := inFlight(t, ids[0])

		require.NoError(t, p.cmd.Process.Signal(syscall.SIGTERM))
		_, err := p.wait(t)

		var exit *exec.ExitError
		require.ErrorAs(t, err, &exit)
		assert.Equal(t, "signal: terminated", exit.String())
		assert.Empty(t, <-answered)
	})
}
