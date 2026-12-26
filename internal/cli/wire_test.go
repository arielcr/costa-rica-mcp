package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/config"
)

var update = flag.Bool("update", false, "rewrite the golden files")

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func respond(status int, body string) (*http.Response, error) {
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

// inflationRange is a request to the BCCR for the range that its fixture has.
const inflationRange = "/SDDE/api/Bccr.GE.SDDE.Publico.Indicadores.API/indicadoresEconomicos/98407/series" +
	"?fechaFin=2026%2F11%2F30&fechaInicio=2025%2F12%2F24&idioma=ES"

// fixtures answers as Hacienda and the BCCR did when the adapters' fixtures were
// recorded. Any other request fails the test, and none reaches the network.
func fixtures(t *testing.T) http.RoundTripper {
	t.Helper()
	recorded := map[string]string{
		"/fe/ae?identificacion=4000004017":  "taxpayer.json",
		"/fe/cabys?q=desarrollo+web&top=25": "cabys-search.json",
		"/fe/cabys?q=zzzqqq&top=25":         "cabys-search-empty.json",
		"/fe/cabys?codigo=8314100000200":    "cabys-code.json",

		"/indicadores/tc/dolar/historico?d=2026-03-09&h=2026-03-23": "rate-history.synthetic.json",
	}
	return roundTripper(func(r *http.Request) (*http.Response, error) {
		assert.Equal(t, "costa-rica-mcp/"+version()+" (+https://github.com/arielcr/costa-rica-mcp)", r.UserAgent())
		adapter, host := "hacienda", haciendaHost
		name, found := recorded[r.URL.RequestURI()]
		if r.URL.RequestURI() == inflationRange {
			adapter, host, name, found = "bccr", bccrHost, "indicator-98407-2026-12-26.json", true
		}
		if !found {
			t.Errorf("no fixture answers %s", r.URL.RequestURI())
			return nil, errors.New("no fixture")
		}
		assert.Equal(t, "https://"+host, r.URL.Scheme+"://"+r.URL.Host)
		body, err := os.ReadFile("../adapter/" + adapter + "/testdata/" + name)
		assert.NoError(t, err)
		return respond(http.StatusOK, string(body))
	})
}

// served connects a client to the server as it is really wired, so that a new
// tool can't be left out of these tests. It has a token, to have every tool.
func served(t *testing.T) (*mcp.ClientSession, []*mcp.Tool) {
	t.Helper()
	return connect(t, fixtures(t), token)
}

// connect is served with the answers of transport and the token of the BCCR.
func connect(t *testing.T, transport http.RoundTripper, bccrToken string) (*mcp.ClientSession, []*mcp.Tool) {
	t.Helper()
	srv, err := newServer(slog.New(slog.DiscardHandler), transport, config.MaxHaciendaPerSecond, bccrToken)
	require.NoError(t, err)
	clientSide, serverSide := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(t.Context(), serverSide, nil)
	require.NoError(t, err)
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(t.Context(), clientSide, nil)
	require.NoError(t, err)
	t.Cleanup(func() {
		assert.NoError(t, cs.Close())
		assert.NoError(t, ss.Wait())
	})
	listed, err := cs.ListTools(t.Context(), nil)
	require.NoError(t, err)
	require.NotEmpty(t, listed.Tools)
	return cs, listed.Tools
}

func TestToolDefinitions(t *testing.T) {
	_, listed := served(t)
	got, err := json.MarshalIndent(listed, "", "  ")
	require.NoError(t, err)
	got = append(got, '\n')

	const golden = "testdata/tools.golden.json"
	if *update {
		require.NoError(t, os.WriteFile(golden, got, 0o600))
	}
	want, err := os.ReadFile(golden)
	require.NoError(t, err)
	assert.Equal(t, string(want), string(got), "run go test ./internal/cli -update and review the diff")
}

// Instructions that named the tools would be out of date with the next one.
func TestInstructionsNameNoTool(t *testing.T) {
	cs, listed := served(t)

	for _, tool := range listed {
		assert.NotContains(t, cs.InitializeResult().Instructions, tool.Name)
	}
}

func TestResultsFitTheirSchema(t *testing.T) {
	samples := map[string][]map[string]any{
		"validate_id": {{"id": "0198760543"}, {"id": "123"}},
		// A district created by a later law has the date of the law.
		"find_territory":  {{"query": "Barva"}, {"query": "Puerto Jiménez"}, {}},
		"lookup_taxpayer": {{"id": "4-000-004017"}},
		"search_cabys":    {{"query": "desarrollo web"}, {"query": "zzzqqq", "limit": 25}},
		"get_cabys":       {{"code": "83141 0000 0200"}},
		// Past days only: a rate of today would be too old sooner or later.
		"get_exchange_rate": {{"date": "2026-03-16"}, {"from": "2026-03-14", "to": "2026-03-18"}},
		"get_indicator":     {{"indicator": "inflacion_interanual", "from": "2025-12-24", "to": "2026-11-30"}},
		"convert_currency": {
			{"to": "CRC", "items": []any{
				map[string]any{"amount": "100", "currency": "USD", "date": "2026-03-16", "ref": "a"},
				map[string]any{"amount": "1500", "currency": "CRC"},
				map[string]any{"amount": "1,000", "currency": "USD"},
			}},
			{"to": "USD", "items": []any{map[string]any{"amount": "1", "currency": "USD"}}},
		},
	}
	cs, listed := served(t)
	require.Len(t, samples, len(listed), "give every tool a sample call, and only those")

	for _, tool := range listed {
		require.NotEmpty(t, samples[tool.Name], "no sample call for %s", tool.Name)
		raw, err := json.Marshal(tool.OutputSchema)
		require.NoError(t, err)
		var schema jsonschema.Schema
		require.NoError(t, json.Unmarshal(raw, &schema))
		resolved, err := schema.Resolve(nil)
		require.NoError(t, err)

		for _, args := range samples[tool.Name] {
			res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: tool.Name, Arguments: args})
			require.NoError(t, err)
			require.False(t, res.IsError, "%s %v", tool.Name, args)
			assert.NoError(t, resolved.Validate(res.StructuredContent), "%s %v", tool.Name, args)
		}
	}
}

// Anyone can make Hacienda's firewall answer 403 with an odd search. That stops
// the searches, and nothing else.
func TestAttackThroughTheTools(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var searches int
		recorded := fixtures(t)
		cs, _ := connect(t, roundTripper(func(r *http.Request) (*http.Response, error) {
			if r.URL.Query().Has("q") {
				searches++
				return respond(http.StatusForbidden, "<html>Forbidden</html>")
			}
			return recorded.RoundTrip(r)
		}), "")
		call := func(name string, args map[string]any) *mcp.CallToolResult {
			res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
			require.NoError(t, err)
			return res
		}
		start := time.Now()

		for i, query := range []string{"uno", "dos", "tres", "cuatro", "cinco", "seis"} {
			res := call("search_cabys", map[string]any{"query": query})

			require.True(t, res.IsError)
			want := "refused this request"
			if i == 5 {
				want = "has paused these requests"
			}
			got := res.Content[0].(*mcp.TextContent).Text
			assert.Contains(t, got, want, query)
			assert.Equal(t, i < 5, strings.Contains(got, "simpler words may work"), query)
		}
		assert.Equal(t, 5, searches, "a paused search is not sent")

		assert.False(t, call("lookup_taxpayer", map[string]any{"id": "4000004017"}).IsError)
		assert.False(t, call("get_cabys", map[string]any{"code": "8314100000200"}).IsError)
		// Seven requests: a burst of 4, then 2 per second.
		assert.Equal(t, 1500*time.Millisecond, time.Since(start))
	})
}

// The adapter has the same methods as the caches, so only this notices if the
// tools are wired past them, and then every repeat costs Hacienda a request.
func TestRepeatedCallsAskHaciendaOnce(t *testing.T) {
	requests := map[string]int{}
	var mu sync.Mutex
	recorded := fixtures(t)
	cs, _ := connect(t, roundTripper(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		requests[r.URL.RequestURI()]++
		mu.Unlock()
		return recorded.RoundTrip(r)
	}), token)

	for name, args := range map[string]map[string]any{
		"lookup_taxpayer": {"id": "4000004017"},
		"search_cabys":    {"query": "desarrollo web"},
		"get_cabys":       {"code": "8314100000200"},
		"get_indicator":   {"indicator": "inflacion_interanual", "from": "2025-12-24", "to": "2026-11-30"},
	} {
		for range 2 {
			res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
			require.NoError(t, err)
			require.False(t, res.IsError, name)
		}
	}

	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, map[string]int{
		"/fe/ae?identificacion=4000004017":  1,
		"/fe/cabys?q=desarrollo+web&top=25": 1,
		"/fe/cabys?codigo=8314100000200":    1,
		inflationRange:                      1,
	}, requests)
}
