package cli

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

const (
	haciendaHost = "api.hacienda.go.cr"
	bccrHost     = "apim.bccr.fi.cr"
	token        = "not-a-real-token"
)

// rateHosts answers the history of rates for both institutions and records who
// was asked. Hacienda has the days around 2026-03-13 and not that one. Both
// answers reach the ends of the window of that date, so a cache keeps every day
// of it.
type rateHosts struct {
	t          *testing.T
	bccrStatus int // of every answer of the BCCR, 200 if zero

	mu    sync.Mutex
	asked []string // hosts, in order
}

func (h *rateHosts) RoundTrip(r *http.Request) (*http.Response, error) {
	h.mu.Lock()
	h.asked = append(h.asked, r.URL.Host)
	h.mu.Unlock()

	switch r.URL.Host {
	case haciendaHost:
		assert.Empty(h.t, r.Header.Get("Authorization"), "Hacienda never sees the token")
		assert.Equal(h.t, "/indicadores/tc/dolar/historico", r.URL.Path)
		return respond(http.StatusOK, `[{"fecha":"2026-03-06","compra":499,"venta":509},`+
			`{"fecha":"2026-03-11","compra":500,"venta":510},`+
			`{"fecha":"2026-03-14","compra":501,"venta":511},`+
			`{"fecha":"2026-03-20","compra":503,"venta":513}]`)
	case bccrHost:
		assert.Equal(h.t, "Bearer "+token, r.Header.Get("Authorization"))
		assert.Equal(h.t, "/SDDE/api/Bccr.GE.SDDE.Publico.Indicadores.API/cuadro/1/series", r.URL.Path)
		if h.bccrStatus != 0 {
			return respond(h.bccrStatus, "")
		}
		return respond(http.StatusOK, `{"estado":true,"datos":[{"indicadores":[`+
			`{"codigoIndicador":"317","series":`+series("502")+`},`+
			`{"codigoIndicador":"318","series":`+series("512")+`}]}]}`)
	}
	h.t.Errorf("unknown host %s", r.URL.Host)
	return nil, errors.New("unknown host")
}

// series is an indicator of the BCCR with value on three days of the window.
func series(value string) string {
	days := make([]string, 0, 3)
	for _, day := range []string{"2026-03-06", "2026-03-13", "2026-03-20"} {
		days = append(days, `{"fecha":"`+day+`","valorDatoPorPeriodo":`+value+`}`)
	}
	return "[" + strings.Join(days, ",") + "]"
}

func (h *rateHosts) hosts() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.asked
}

// stdio connects to the server that the stdio command serves, with BCCR_TOKEN
// as given, and returns its log.
func stdio(t *testing.T, env string, transport http.RoundTripper) (*mcp.ClientSession, *bytes.Buffer) {
	t.Helper()
	t.Setenv("BCCR_TOKEN", env)
	var log bytes.Buffer
	srv, err := stdioServer(slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug})), transport)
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
	return cs, &log
}

func rateOf(t *testing.T, cs *mcp.ClientSession, date string) (*mcp.CallToolResult, string) {
	t.Helper()
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "get_exchange_rate", Arguments: map[string]any{"date": date}})
	require.NoError(t, err)
	return res, res.Content[0].(*mcp.TextContent).Text
}

func TestStdioWithoutATokenAsksHaciendaOnly(t *testing.T) {
	for name, env := range map[string]string{"unset": "", "blank": " \n"} {
		t.Run(name, func(t *testing.T) {
			h := &rateHosts{t: t}
			cs, _ := stdio(t, env, h)

			res, got := rateOf(t, cs, "2026-03-13")

			assert.True(t, res.IsError)
			assert.Contains(t, got, `"kind":"not_found"`)
			assert.Equal(t, []string{haciendaHost}, h.hosts())
		})
	}
}

// The repeat costs no request, which fails if a source is wired past its cache.
func TestStdioWithATokenAsksHaciendaThenTheBCCR(t *testing.T) {
	h := &rateHosts{t: t}
	cs, log := stdio(t, " "+token+"\n", h)

	for range 2 {
		res, got := rateOf(t, cs, "2026-03-13")

		require.False(t, res.IsError, got)
		assert.Contains(t, got, `"rate":"512"`)
		assert.Contains(t, got, `"source":"Banco Central de Costa Rica"`)
	}

	assert.Equal(t, []string{haciendaHost, bccrHost}, h.hosts())
	assert.NotContains(t, log.String(), token)
}

func TestTheTokenIsInNoLogAndNoError(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusInternalServerError} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			cs, log := stdio(t, token, &rateHosts{t: t, bccrStatus: status})

			res, got := rateOf(t, cs, "2026-03-13")

			assert.True(t, res.IsError)
			assert.Contains(t, got, `"kind":"source_unavailable"`)
			// Hacienda's part comes first. What follows is the BCCR's own error,
			// which has to name it and not another institution.
			_, central, found := strings.Cut(got, "; ")
			require.True(t, found, got)
			assert.Contains(t, central, domain.BCCR)
			assert.NotContains(t, central, domain.Hacienda)
			assert.NotContains(t, got, token)
			assert.Contains(t, log.String(), "tool call")
			assert.NotContains(t, log.String(), token)
		})
	}
}

// On Saturday 2026-10-03 Hacienda still shows Friday's rate, and the BCCR has
// Saturday's, which differs. The values are the recorded ones of the two days.
func TestALateRateOfTodayAsksTheNextSource(t *testing.T) {
	const friday = `{"venta":{"fecha":"2026-10-02","valor":462.29},"compra":{"fecha":"2026-10-02","valor":456.56}}`
	bccr := func(buy, sell string) string {
		return `{"estado":true,"datos":[{"indicadores":[` +
			`{"codigoIndicador":"317","series":[` + buy + `]},` +
			`{"codigoIndicador":"318","series":[` + sell + `]}]}]}`
	}
	const (
		buyOf2  = `{"fecha":"2026-10-02","valorDatoPorPeriodo":456.56000000}`
		sellOf2 = `{"fecha":"2026-10-02","valorDatoPorPeriodo":462.29000000}`
		buyOf3  = `{"fecha":"2026-10-03","valorDatoPorPeriodo":455.71000000}`
		sellOf3 = `{"fecha":"2026-10-03","valorDatoPorPeriodo":462.08000000}`
	)
	tests := map[string]struct {
		bccr string // its answer
		want []string
	}{
		"the BCCR has today's": {
			bccr(buyOf2+","+buyOf3, sellOf2+","+sellOf3),
			[]string{`"converted":"4620800.00"`, `"rate":"462.08"`, `"rate_date":"2026-10-03"`, `"source":"` + domain.BCCR + `"`},
		},
		// With both late, both answers are kept too.
		"the BCCR is late too": {
			bccr(buyOf2, sellOf2),
			[]string{`"converted":"4622900.00"`, `"rate_date":"2026-10-02"`, `"source":"` + domain.Hacienda + `"`, "couldn't be found yet"},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				time.Sleep(time.Until(time.Date(2026, time.October, 3, 9, 0, 0, 0, domain.Location())))
				var mu sync.Mutex
				var asked []string
				cs, _ := stdio(t, token, roundTripper(func(r *http.Request) (*http.Response, error) {
					mu.Lock()
					defer mu.Unlock()
					asked = append(asked, r.URL.Host)
					if r.URL.Host == bccrHost {
						return respond(http.StatusOK, tt.bccr)
					}
					return respond(http.StatusOK, friday)
				}))

				for range 2 {
					res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "convert_currency", Arguments: map[string]any{
						"to": "CRC", "items": []any{map[string]any{"amount": "10000", "currency": "USD"}},
					}})

					require.NoError(t, err)
					got := res.Content[0].(*mcp.TextContent).Text
					require.False(t, res.IsError, got)
					for _, part := range tt.want {
						assert.Contains(t, got, part)
					}
					time.Sleep(5 * time.Minute)
				}
				assert.Equal(t, []string{haciendaHost, bccrHost}, asked)
			})
		})
	}
}

// A tool that can't work isn't there for the model to see.
func TestGetIndicatorNeedsAToken(t *testing.T) {
	for env, want := range map[string]bool{"": false, " \n": false, token: true} {
		cs, _ := stdio(t, env, &rateHosts{t: t})

		listed, err := cs.ListTools(t.Context(), nil)

		require.NoError(t, err)
		has := slices.ContainsFunc(listed.Tools, func(tool *mcp.Tool) bool { return tool.Name == "get_indicator" })
		assert.Equal(t, want, has, "BCCR_TOKEN=%q", env)
	}
}

// The indicators and the rates share the BCCR's limit, and not its pauses.
func TestTheIndicatorsShareTheLimitOfTheBCCR(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		var paths []string
		cs, log := stdio(t, token, roundTripper(func(r *http.Request) (*http.Response, error) {
			mu.Lock()
			defer mu.Unlock()
			paths = append(paths, r.URL.Host+" "+r.URL.Path[strings.LastIndex(r.URL.Path, "API/")+1:])
			if r.URL.Host == haciendaHost {
				return respond(http.StatusOK, `[]`)
			}
			assert.Equal(t, "Bearer "+token, r.Header.Get("Authorization"))
			if strings.Contains(r.URL.Path, "indicadores") {
				return respond(http.StatusInternalServerError, "")
			}
			return respond(http.StatusOK, `{"estado":true,"datos":[]}`)
		}))
		ask := func(name string, args map[string]any) string {
			res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
			require.NoError(t, err)
			return res.Content[0].(*mcp.TextContent).Text
		}
		start := time.Now()

		// The clock of the test is in 2000.
		for range 4 {
			ask("get_indicator", map[string]any{"indicator": "tasa_basica_pasiva"})
		}
		assert.Contains(t, ask("get_indicator", map[string]any{"indicator": "tasa_basica_pasiva"}), "has paused these requests")
		got := ask("get_exchange_rate", map[string]any{"date": "1999-06-01"})

		assert.Contains(t, got, `"kind":"not_found"`)
		assert.Equal(t, 3*time.Second, time.Since(start), "one request per second to the BCCR")
		assert.Len(t, paths, 5, "three of indicators, and one of rates from each source")
		assert.NotContains(t, log.String(), token)
	})
}

// The BCCR's own limit is one request per second, with no burst.
func TestTheBCCRIsAskedOncePerSecond(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &rateHosts{t: t}
		// The clock of the test is in 2000, before the days of the answers.
		cs, _ := stdio(t, token, roundTripper(func(r *http.Request) (*http.Response, error) {
			res, err := h.RoundTrip(r)
			if r.URL.Host == bccrHost {
				return respond(http.StatusOK, `{"estado":true,"datos":[]}`)
			}
			assert.NoError(t, err)
			_ = res.Body.Close()
			return respond(http.StatusOK, `[]`)
		}))
		start := time.Now()

		_, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "convert_currency", Arguments: map[string]any{
			"to": "CRC", "items": []any{
				map[string]any{"amount": "1", "currency": "USD", "date": "1990-01-01"},
				map[string]any{"amount": "1", "currency": "USD", "date": "1995-01-01"},
			},
		}})

		require.NoError(t, err)
		assert.Len(t, h.hosts(), 4)
		assert.Equal(t, time.Second, time.Since(start))
	})
}

// The token is the one thing that the user can fix, so a pause that it may have
// caused still names it. The pause also stops the server from sending a token
// that the BCCR refuses for as long as people ask.
func TestAPausedBCCRStillNamesTheToken(t *testing.T) {
	const renew = "Check BCCR_TOKEN, and create a new token on the BCCR's site if it expired"
	for status, before := range map[int]string{
		http.StatusUnauthorized: "Banco Central de Costa Rica refused the request: the token is missing, " +
			"invalid or expired. " + renew,
		http.StatusInternalServerError: "Banco Central de Costa Rica answered with status 500. It does that when " +
			"the token is invalid, and also when the service fails. " + renew + ". Otherwise try again later",
	} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var mu sync.Mutex
				sent := 0
				cs, _ := stdio(t, token, roundTripper(func(r *http.Request) (*http.Response, error) {
					if r.URL.Host != bccrHost {
						return respond(http.StatusOK, `[]`)
					}
					mu.Lock()
					defer mu.Unlock()
					sent++
					return respond(status, "")
				}))
				// The clock of the test is in 2000.
				for range 3 {
					_, got := rateOf(t, cs, "1999-06-01")
					assert.Contains(t, got, before)
				}

				_, got := rateOf(t, cs, "1999-06-01")

				assert.Contains(t, got, "has paused these requests")
				assert.Contains(t, got, renew)
				assert.Equal(t, 3, sent)
			})
		})
	}
}

// Only this log says that a source is wrong, when another one has the rate.
func TestTheRatesServiceLogsToTheServersLog(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// The clock of the test is in 2000.
		cs, log := stdio(t, "", roundTripper(func(*http.Request) (*http.Response, error) {
			return respond(http.StatusOK, `{"venta":{"fecha":"1999-12-01","valor":510},`+
				`"compra":{"fecha":"1999-12-01","valor":500}}`)
		}))

		res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "get_exchange_rate"})

		require.NoError(t, err)
		assert.True(t, res.IsError)
		assert.Contains(t, log.String(), `msg="rate refused"`)
	})
}
