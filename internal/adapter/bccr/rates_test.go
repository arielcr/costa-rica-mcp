package bccr_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/adapter/bccr"
	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/upstream"
)

func date(month time.Month, day int) domain.Date {
	return domain.Date{Year: 2026, Month: month, Day: day}
}

// days writes each quote as its date, buy and sell, so that no rate is ever a
// float.
func days(quotes []domain.Quote) []string {
	out := []string{}
	for _, q := range quotes {
		out = append(out, q.Sell.Date.String()+" "+q.Buy.Value.String()+" "+q.Sell.Value.String())
	}
	return out
}

// assertSource checks the source of a quote of the date asOf, made between
// before and now.
func assertSource(t *testing.T, got domain.Source, asOf string, before time.Time) {
	t.Helper()
	assert.WithinRange(t, got.RetrievedAt, before, time.Now())
	require.NotNil(t, got.AsOf)
	assert.Equal(t, asOf, got.AsOf.String())
	got.RetrievedAt, got.AsOf = time.Time{}, nil
	assert.Equal(t, domain.Source{
		Name:      "Banco Central de Costa Rica",
		Reference: "BCCR reference exchange rate",
		URL:       "https://sdd.bccr.fi.cr/es/IndicadoresEconomicos/",
	}, got)
}

func TestName(t *testing.T) {
	assert.Equal(t, "Banco Central de Costa Rica", bccr.New(nil).Name())
}

func TestHistory(t *testing.T) {
	f := always(t, ok(fixture(t, "cuadro-1-2026-10-07.json")))
	before := time.Now()

	got, err := f.History(context.Background(), date(time.September, 30), date(time.October, 7))

	require.NoError(t, err)
	assert.Equal(t, []string{
		"2026-09-30 454.26 458.43",
		"2026-10-01 454.78 460.73",
		"2026-10-02 456.56 462.29",
		"2026-10-03 455.71 462.08",
		"2026-10-04 455.71 462.08",
		"2026-10-05 455.71 462.08",
		"2026-10-06 454.5 460.35",
		"2026-10-07 453.46 457.8",
	}, days(got))
	for _, q := range got {
		assert.Equal(t, q.Buy.Date, q.Sell.Date)
		assertSource(t, q.Source, q.Sell.Date.String(), before)
	}
}

// Christmas has a rate of its own, and the weekend after it too.
func TestHistoryOfTheYearsEnd(t *testing.T) {
	f := always(t, ok(fixture(t, "cuadro-1-2026-12-26.json")))

	got, err := f.History(context.Background(), date(time.December, 17), date(time.December, 26))

	require.NoError(t, err)
	require.Len(t, got, 10)
	assert.Equal(t, []string{
		"2026-12-24 445.01 449",
		"2026-12-25 444.6 451.81",
		"2026-12-26 444.6 451.81",
	}, days(got[7:]))
}

func TestHistoryLeavesOutDaysWithANull(t *testing.T) {
	f := always(t, ok(fixture(t, "cuadro-1-with-tomorrow-and-nulls.json")))

	got, err := f.History(context.Background(), date(time.October, 29), date(time.November, 1))

	require.NoError(t, err)
	assert.Equal(t, []string{
		"2026-10-29 450.1 456.8",
		"2026-10-30 449.7 456.04",
		"2026-11-01 448.9 455.2",
	}, days(got))
}

func TestHistoryRequest(t *testing.T) {
	f := always(t, ok(`{"estado":true,"datos":[]}`))

	_, err := f.History(context.Background(), date(time.March, 16), date(time.March, 20))

	require.NoError(t, err)
	require.Len(t, f.seen(), 1)
	r := f.seen()[0]
	assert.Equal(t, "/cuadro/1/series", r.URL.Path)
	assert.Contains(t, r.URL.RawQuery, "fechaInicio=2026%2F03%2F16")
	assert.Equal(t, url.Values{
		"fechaInicio": {"2026/03/16"},
		"fechaFin":    {"2026/03/20"},
		"idioma":      {"ES"},
	}, r.URL.Query())
	assert.Equal(t, "Bearer "+token, r.Header.Get("Authorization"))
}

// answer is a 200 with these series of buy and sell.
func answer(buy, sell string) string {
	return `{"estado":true,"datos":[{"indicadores":[` +
		`{"codigoIndicador":"317","series":` + buy + `},` +
		`{"codigoIndicador":"318","series":` + sell + `}]}]}`
}

// series is one day with the value, as JSON.
func series(value string) string {
	return `[{"fecha":"2026-03-16","valorDatoPorPeriodo":` + value + `}]`
}

func TestHistoryWithoutRates(t *testing.T) {
	bodies := map[string]string{
		"no data":      `{"estado":true,"datos":[]}`,
		"empty series": answer(`[]`, `[]`),
		"only nulls":   answer(series("null"), series("null")),
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			got, err := always(t, ok(body)).History(context.Background(), date(time.March, 14), date(time.March, 18))

			require.NoError(t, err)
			assert.Empty(t, got)
		})
	}
}

func TestHistoryFailures(t *testing.T) {
	const (
		incomplete = "incomplete or unexpected data"
		unusable   = "didn't give a usable answer"
		badToken   = "answered with status 500. It does that when the token is invalid, and also when the " +
			"service fails. Check BCCR_TOKEN"
		refused = "the token is missing, invalid or expired. Check BCCR_TOKEN, and create a new token on the " +
			"BCCR's site if it expired"
	)
	good := series("500.00000000")
	tests := map[string]struct {
		reply   reply
		message string
	}{
		"estado false":    {ok(fixture(t, "error-estado-false.json")), unusable},
		"a page in a 200": {ok("<html></html>"), unusable},
		"an invalid token": {
			reply{500, fixture(t, "error-500-invalid-token.json")}, badToken,
		},
		"no token":            {reply{status: 401}, refused},
		"another status":      {reply{status: 404}, "unexpected status (404)"},
		"null":                {ok(`null`), incomplete},
		"no estado":           {ok(`{"datos":[]}`), incomplete},
		"no data":             {ok(`{"estado":true}`), incomplete},
		"no indicators":       {ok(`{"estado":true,"datos":[{}]}`), incomplete},
		"no buy":              {ok(`{"estado":true,"datos":[{"indicadores":[{"codigoIndicador":"318","series":[]}]}]}`), incomplete},
		"no sell":             {ok(`{"estado":true,"datos":[{"indicadores":[{"codigoIndicador":"317","series":[]}]}]}`), incomplete},
		"no series":           {ok(answer(`null`, good)), incomplete},
		"no rate":             {ok(answer(`[{"fecha":"2026-03-16"}]`, good)), incomplete},
		"a rate of 0":         {ok(answer(good, series("0.00000000"))), incomplete},
		"a negative rate":     {ok(answer(series("-500"), good)), incomplete},
		"a quoted rate":       {ok(answer(good, series(`"500"`))), incomplete},
		"an exponent":         {ok(answer(good, series(`5e2`))), incomplete},
		"a rate too long":     {ok(answer(good, series("500."+strings.Repeat("0", 30)))), incomplete},
		"a bad date":          {ok(answer(`[{"fecha":"2026/03/16","valorDatoPorPeriodo":500}]`, good)), incomplete},
		"a day not asked for": {ok(answer(`[{"fecha":"2026-03-19","valorDatoPorPeriodo":500}]`, good)), incomplete},
		"two rates for a day": {ok(answer(good, `[`+strings.Trim(good, "[]")+`,`+strings.Trim(series("501"), "[]")+`]`)), incomplete},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			f := always(t, tt.reply)

			got, err := f.History(context.Background(), date(time.March, 14), date(time.March, 18))

			assert.Nil(t, got)
			assertFailure(t, err, tt.message)
			assert.NotContains(t, f.log.String(), token)
		})
	}
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// at runs test with a BCCR that answers body, at the instant given. The fake
// clock of synctest starts in 2000, so the sleep moves it there at once.
func at(t *testing.T, instant time.Time, body string, test func(*testing.T, *bccr.Client, *[]url.Values)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(time.Until(instant))
		var asked []url.Values
		transport := roundTripper(func(r *http.Request) (*http.Response, error) {
			asked = append(asked, r.URL.Query())
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		client := bccr.New(upstream.New(config("https://bccr.example.test", &bytes.Buffer{}, transport)))
		test(t, client, &asked)
	})
}

// costaRica is an instant of 2026 on the clock of Costa Rica.
func costaRica(month time.Month, day, hour int) time.Time {
	return time.Date(2026, month, day, hour, 0, 0, 0, domain.Location())
}

func TestToday(t *testing.T) {
	tests := []struct {
		name            string
		now             time.Time
		from, to        string
		asOf, buy, sell string
	}{
		{
			// Already November 1 in UTC. That day's rate is in the answer, and
			// the 31st has no buy rate.
			name: "the newest that isn't in the future",
			now:  costaRica(time.October, 31, 19),
			from: "2026/10/24", to: "2026/11/01",
			asOf: "2026-10-30", buy: "449.7", sell: "456.04",
		},
		{
			name: "today's when it is there",
			now:  costaRica(time.November, 1, 0),
			from: "2026/10/25", to: "2026/11/02",
			asOf: "2026-11-01", buy: "448.9", sell: "455.2",
		},
	}
	body := fixture(t, "cuadro-1-with-tomorrow-and-nulls.json")
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			at(t, tt.now, body, func(t *testing.T, c *bccr.Client, asked *[]url.Values) {
				before := time.Now()

				got, err := c.Today(t.Context())

				require.NoError(t, err)
				require.Len(t, *asked, 1)
				assert.Equal(t, tt.from, (*asked)[0].Get("fechaInicio"))
				assert.Equal(t, tt.to, (*asked)[0].Get("fechaFin"))
				assert.Equal(t, []string{tt.asOf + " " + tt.buy + " " + tt.sell}, days([]domain.Quote{got}))
				assertSource(t, got.Source, tt.asOf, before)
			})
		})
	}
}

func TestTodayWithoutARecentRate(t *testing.T) {
	bodies := map[string]string{
		"no rates":      `{"estado":true,"datos":[]}`,
		"only tomorrow": answer(series("500"), series("510")),
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			at(t, costaRica(time.March, 15, 17), body, func(t *testing.T, c *bccr.Client, _ *[]url.Values) {
				got, err := c.Today(t.Context())

				assert.Zero(t, got)
				assertFailure(t, err, "has no rate for the last 7 days")
			})
		})
	}
}

// Today's rate and the history fail apart, so each has its own pauses.
func TestRateOperations(t *testing.T) {
	f := always(t, reply{status: 500})

	_, todayErr := f.Today(context.Background())
	_, _ = f.History(context.Background(), date(time.March, 14), date(time.March, 18))

	assertFailure(t, todayErr, "answered with status 500")
	assert.Contains(t, f.log.String(), "op=rate-today")
	assert.Contains(t, f.log.String(), "op=rate-history")
}
