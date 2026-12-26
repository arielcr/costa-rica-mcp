package bccr_test

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

// The range that the fixtures of 2026-12-26 were recorded with.
var (
	recordedFrom = domain.Date{Year: 2025, Month: time.December, Day: 24}
	recordedTo   = domain.Date{Year: 2026, Month: time.December, Day: 27}
)

// values writes each observation as its date and value, so that no value is ever
// a float.
func values(s domain.Series) []string {
	out := []string{}
	for _, o := range s.Observations {
		out = append(out, o.Date.String()+" "+o.Value.String())
	}
	return out
}

func TestIndicator(t *testing.T) {
	tests := []struct {
		indicator        domain.Indicator
		code, name, unit string
		frequency        string
		count            int
		first, last      string
	}{
		{
			domain.TasaBasicaPasiva, "423", "Tasa básica pasiva calculada por el BCCR", "percent",
			domain.Daily, 13, "2026-12-15 3.54", "2026-12-27 3.53",
		},
		{
			domain.TasaPoliticaMonetaria, "3541", "Tasa política monetaria", "percent",
			domain.Daily, 13, "2026-12-15 2.75", "2026-12-27 2.75",
		},
		{
			domain.TasaEfectivaDolares, "23698", "Tasa efectiva en dólares", "percent",
			domain.Daily, 13, "2026-12-15 3.02", "2026-12-27 3.11",
		},
		{
			domain.InflacionInteranual, "98407",
			"Índice de Precios al Consumidor (IPC), (Junio 2026 = 100) variación interanual",
			"percent, year on year", domain.Monthly, 12, "2025-12-31 -1.2267773", "2026-11-30 0.77882153",
		},
	}
	for _, tt := range tests {
		t.Run(tt.code, func(t *testing.T) {
			f := always(t, ok(fixture(t, "indicator-"+tt.code+"-2026-12-26.json")))
			before := time.Now()

			got, err := f.Indicator(context.Background(), tt.indicator, recordedFrom, recordedTo)

			require.NoError(t, err)
			assert.Equal(t, tt.indicator, got.Indicator)
			assert.Equal(t, tt.name, got.Name)
			assert.Equal(t, tt.unit, got.Unit)
			assert.Equal(t, tt.frequency, got.Frequency)
			days := values(got)
			require.Len(t, days, tt.count)
			assert.Equal(t, tt.first, days[0])
			assert.Equal(t, tt.last, days[len(days)-1])

			assert.WithinRange(t, got.Source.RetrievedAt, before, time.Now())
			got.Source.RetrievedAt = time.Time{}
			assert.Equal(t, domain.Source{
				Name:      domain.BCCR,
				Reference: "BCCR economic indicator " + tt.code,
				URL:       "https://sdd.bccr.fi.cr/es/IndicadoresEconomicos/",
			}, got.Source)

			require.Len(t, f.seen(), 1)
			r := f.seen()[0]
			assert.Equal(t, "/indicadoresEconomicos/"+tt.code+"/series", r.URL.Path)
			assert.Equal(t, url.Values{
				"fechaInicio": {"2025/12/24"}, "fechaFin": {"2026/12/27"}, "idioma": {"ES"},
			}, r.URL.Query())
			assert.Equal(t, "Bearer "+token, r.Header.Get("Authorization"))
		})
	}
}

// indicatorAnswer is a 200 with this series of the basic rate.
func indicatorAnswer(series string) string {
	return `{"estado":true,"datos":[{"codigoIndicador":"423","series":` + series + `}]}`
}

// basicRate asks for the basic rate of March 14 to 18.
func basicRate(t *testing.T, a reply) (domain.Series, *fake, error) {
	t.Helper()
	f := always(t, a)
	got, err := f.Indicator(context.Background(), domain.TasaBasicaPasiva, date(time.March, 14), date(time.March, 18))
	return got, f, err
}

func TestIndicatorValues(t *testing.T) {
	tests := map[string]struct {
		body string
		want []string
	}{
		"no data":      {`{"estado":true,"datos":[]}`, []string{}},
		"empty series": {indicatorAnswer(`[]`), []string{}},
		"a null is a day without one": {
			indicatorAnswer(`[{"fecha":"2026-03-16","valorDatoPorPeriodo":null}]`), []string{},
		},
		"in the order of their dates": {
			indicatorAnswer(`[{"fecha":"2026-03-18","valorDatoPorPeriodo":-0.00000001},` +
				`{"fecha":"2026-03-14","valorDatoPorPeriodo":0.00000000},` +
				`{"fecha":"2026-03-16","valorDatoPorPeriodo":12}]`),
			[]string{"2026-03-14 0", "2026-03-16 12", "2026-03-18 -0.00000001"},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, _, err := basicRate(t, ok(tt.body))

			require.NoError(t, err)
			assert.Equal(t, tt.want, values(got))
		})
	}
}

func TestIndicatorFailures(t *testing.T) {
	const (
		incomplete = "incomplete or unexpected data"
		unusable   = "didn't give a usable answer"
	)
	value := func(v string) reply { return ok(indicatorAnswer(series(v))) }
	day := func(d string) string { return `{"fecha":"` + d + `","valorDatoPorPeriodo":3.5}` }
	tests := map[string]struct {
		reply   reply
		message string
	}{
		"estado false":     {ok(fixture(t, "error-estado-false.json")), unusable},
		"an invalid token": {reply{500, fixture(t, "error-500-invalid-token.json")}, "answered with status 500"},
		"null":             {ok(`null`), incomplete},
		"no estado":        {ok(`{"datos":[]}`), incomplete},
		"no data":          {ok(`{"estado":true}`), incomplete},
		"no series":        {ok(`{"estado":true,"datos":[{"codigoIndicador":"423"}]}`), incomplete},
		"no code":          {ok(`{"estado":true,"datos":[{"series":[]}]}`), incomplete},
		// The former series of inflation answers for its own code only.
		"another code": {ok(fixture(t, "indicator-89638-2026-12-26.json")), incomplete},
		"two indicators": {
			ok(`{"estado":true,"datos":[{"codigoIndicador":"423","series":[]},{"codigoIndicador":"423","series":[]}]}`),
			incomplete,
		},
		"a bad date": {ok(indicatorAnswer(`[` + day("2026/03/16") + `]`)), incomplete},
		// A daily series with days, and none of the range: the range was ignored.
		"only a day before":                {ok(indicatorAnswer(`[` + day("2026-03-13") + `]`)), incomplete},
		"only other days":                  {ok(indicatorAnswer(`[` + day("2026-03-13") + `,` + day("2026-03-19") + `]`)), incomplete},
		"a repeated day outside the range": {ok(indicatorAnswer(`[` + day("2026-03-19") + `,` + day("2026-03-19") + `]`)), incomplete},
		"a repeated date":                  {ok(indicatorAnswer(`[` + day("2026-03-16") + `,` + day("2026-03-16") + `]`)), incomplete},
		"a repeated null":                  {ok(indicatorAnswer(`[` + day("2026-03-16") + `,{"fecha":"2026-03-16","valorDatoPorPeriodo":null}]`)), incomplete},
		"no value":                         {ok(indicatorAnswer(`[{"fecha":"2026-03-16"}]`)), incomplete},
		"a quoted value":                   {value(`"3.5"`), incomplete},
		"an exponent":                      {value(`35e-1`), incomplete},
		"a huge exponent":                  {value(`1e999999999`), incomplete},
		"a value too long":                 {value("3." + strings.Repeat("0", 30)), incomplete},
		"a value of a string":              {value(`true`), incomplete},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, f, err := basicRate(t, tt.reply)

			assert.Zero(t, got)
			assertFailure(t, err, tt.message)
			assert.NotContains(t, f.log.String(), token)
		})
	}
}

// The daily series already have tomorrow's value, and the BCCR may send it when
// asked up to today.
func TestDailyIndicatorLeavesOutDaysOutOfTheRange(t *testing.T) {
	f := always(t, ok(fixture(t, "indicator-423-2026-12-26.json")))

	got, err := f.Indicator(context.Background(), domain.TasaBasicaPasiva, recordedFrom, recordedTo.AddDays(-1))

	require.NoError(t, err)
	days := values(got)
	require.Len(t, days, 12)
	assert.Equal(t, "2026-12-26 3.53", days[len(days)-1])
}

// Unlike a daily one, a monthly series can have no day in the range: its days
// are the last of each month.
func TestAMonthlyIndicatorWithEveryDayOutOfTheRange(t *testing.T) {
	f := always(t, ok(`{"estado":true,"datos":[{"codigoIndicador":"98407","series":[`+
		`{"fecha":"2026-02-28","valorDatoPorPeriodo":1.5},{"fecha":"2026-03-31","valorDatoPorPeriodo":2.5}]}]}`))

	got, err := f.Indicator(context.Background(), domain.InflacionInteranual, date(time.March, 14), date(time.March, 18))

	require.NoError(t, err)
	assert.Empty(t, got.Observations)
}

// A month's value is dated on its last day, which can be after the range asked.
// Whatever a day out of the range holds, it is left out, and the others are not
// lost with it.
func TestMonthlyIndicatorLeavesOutDaysOutOfTheRange(t *testing.T) {
	f := always(t, ok(`{"estado":true,"datos":[{"codigoIndicador":"98407","series":[`+
		`{"fecha":"2026-02-28","valorDatoPorPeriodo":"x"},`+
		`{"fecha":"2026-03-31","valorDatoPorPeriodo":-2.09312134},`+
		`{"fecha":"2026-04-30","valorDatoPorPeriodo":-1.63898115}]}]}`))

	got, err := f.Indicator(context.Background(), domain.InflacionInteranual, date(time.March, 1), date(time.April, 15))

	require.NoError(t, err)
	assert.Equal(t, []string{"2026-03-31 -2.09312134"}, values(got))
}

// Indicators have their own pauses, so that they don't pause the rates.
func TestIndicatorOperation(t *testing.T) {
	_, f, err := basicRate(t, reply{status: 500})

	require.Error(t, err)
	assert.Contains(t, f.log.String(), "op=indicator")
}

// A code comes from the table alone, so another name asks for nothing.
func TestUnknownIndicator(t *testing.T) {
	f := always(t, ok(`{"estado":true,"datos":[]}`))

	_, err := f.Indicator(context.Background(), "../../cuadro/1", date(time.March, 14), date(time.March, 18))

	assert.Equal(t, domain.KindInternal, domain.KindOf(err))
	assert.Empty(t, f.seen())
}
