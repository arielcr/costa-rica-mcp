package tools_test

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/tools"
)

// indicatorSource is a BCCR with these observations, in order, and records what
// it was asked.
type indicatorSource struct {
	observations []domain.Observation
	err          error
	asked        []string
}

func (s *indicatorSource) Indicator(_ context.Context, i domain.Indicator, from, to domain.Date) (domain.Series, error) {
	s.asked = append(s.asked, from.String()+" "+to.String())
	if s.err != nil {
		return domain.Series{}, s.err
	}
	series := domain.Series{
		Indicator: i, Name: "Tasa básica pasiva", Unit: "percent", Frequency: domain.Daily,
		Source: domain.Source{
			Name: domain.BCCR, Reference: "BCCR economic indicator", URL: "https://example.org/docs",
			RetrievedAt: time.Date(2026, time.December, 25, 9, 0, 0, 0, domain.Location()),
		},
	}
	if i == domain.InflacionInteranual {
		series.Name, series.Unit, series.Frequency = "Inflación", "percent, year on year", domain.Monthly
	}
	for _, o := range s.observations {
		if o.Date.Compare(from) >= 0 && o.Date.Compare(to) <= 0 {
			series.Observations = append(series.Observations, o)
		}
	}
	return series, nil
}

// observed makes a source out of pairs of a date and a value.
func observed(t *testing.T, pairs ...string) *indicatorSource {
	t.Helper()
	s := &indicatorSource{}
	for pair := range slices.Chunk(pairs, 2) {
		s.observations = append(s.observations, domain.Observation{
			Date: day(t, pair[0]), Value: decimal.RequireFromString(pair[1]),
		})
	}
	return s
}

// onDay serves get_indicator with a clock at the evening of today.
func onDay(t *testing.T, today string, s *indicatorSource) *mcp.ClientSession {
	t.Helper()
	d := day(t, today)
	now := time.Date(d.Year, d.Month, d.Day, 18, 30, 0, 0, domain.Location()).UTC()
	cs, _ := connect(t, tools.GetIndicator(s, func() time.Time { return now }))
	return cs
}

// indicatorResult is the result of one value, as of its date.
func indicatorResult(indicator, requested string, value map[string]any, note string) map[string]any {
	name, unit, frequency := "Tasa básica pasiva", "percent", "daily"
	if indicator == "inflacion_interanual" {
		name, unit, frequency = "Inflación", "percent, year on year", "monthly"
	}
	result := map[string]any{
		"indicator": indicator, "name": name, "unit": unit, "frequency": frequency,
		"requested_date": requested,
		"values":         []any{value},
		"source": map[string]any{
			"name": domain.BCCR, "reference": "BCCR economic indicator", "url": "https://example.org/docs",
			"as_of": value["date"], "retrieved_at": "2026-12-25T09:00:00-06:00",
		},
	}
	if note != "" {
		result["note"] = note
	}
	return result
}

func TestGetIndicatorOfADay(t *testing.T) {
	daily := []string{"2026-12-18", "3.54000000", "2026-12-23", "3.53000000"}
	monthly := []string{"2026-01-31", "-2.53074157", "2026-02-28", "-2.73022087", "2026-03-31", "-2.09312134", "2026-11-30", "0.77882153"}
	rate := func(date, value string) map[string]any { return map[string]any{"date": date, "value": value} }
	inflation := func(date, value string) map[string]any {
		return map[string]any{"date": date, "value": value, "period": date[:7]}
	}
	tests := map[string]struct {
		indicator string
		pairs     []string
		date      string // none if empty
		asked     string
		want      map[string]any
	}{
		"the day itself has a value": {
			"tasa_basica_pasiva", daily, "2026-12-23", "2026-12-16 2026-12-23",
			indicatorResult("tasa_basica_pasiva", "2026-12-23", rate("2026-12-23", "3.53"), ""),
		},
		"without a date, today": {
			"tasa_basica_pasiva", daily, "", "2026-12-18 2026-12-25",
			indicatorResult("tasa_basica_pasiva", "2026-12-25", rate("2026-12-23", "3.53"),
				"No value dated 2026-12-25 was found. This is the latest one up to that day, dated 2026-12-23"),
		},
		"a day inside a month": {
			"inflacion_interanual", monthly, "2026-03-16", "2025-12-31 2026-03-16",
			indicatorResult("inflacion_interanual", "2026-03-16", inflation("2026-02-28", "-2.73022087"),
				"No value for 2026-03 was found up to 2026-03-16. This is the latest one up to that day, for 2026-02. "+
					"A month's value is dated on its last day: ask for 2026-03-31 to see if there is one"),
		},
		"the last day of a month": {
			"inflacion_interanual", monthly, "2026-03-31", "2026-01-15 2026-03-31",
			indicatorResult("inflacion_interanual", "2026-03-31", inflation("2026-03-31", "-2.09312134"), ""),
		},
		// Its last day is still to come, so there is none to ask for.
		"a month that hasn't ended": {
			"inflacion_interanual", monthly, "", "2026-10-11 2026-12-25",
			indicatorResult("inflacion_interanual", "2026-12-25", inflation("2026-11-30", "0.77882153"),
				"No value for 2026-12 was found up to 2026-12-25. This is the latest one up to that day, for 2026-11"),
		},
		// Nothing is asked of a year that no series has.
		"the oldest date": {
			"tasa_basica_pasiva",
			[]string{"1900-01-01", "1"},
			"1900-01-01", "1900-01-01 1900-01-01",
			indicatorResult("tasa_basica_pasiva", "1900-01-01", rate("1900-01-01", "1"), ""),
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			source := observed(t, tt.pairs...)
			args := map[string]any{"indicator": tt.indicator}
			if tt.date != "" {
				args["date"] = tt.date
			}

			got := structured(t, call(t, onDay(t, "2026-12-25", source), "get_indicator", args))

			assert.Equal(t, tt.want, got)
			assert.Equal(t, []string{tt.asked}, source.asked)
		})
	}
}

// The note asks for the last day of the month only if that is another day, and
// one that can be asked for.
func TestGetIndicatorNoteOfTheLastDayOfAMonth(t *testing.T) {
	const found = "This is the latest one up to that day, for 2026-10"
	tests := map[string]struct{ today, date, want string }{
		"the day asked is the last one": {
			"2026-12-25", "2026-11-30",
			"No value for 2026-11 was found up to 2026-11-30. " + found,
		},
		"the last day is today": {
			"2026-11-30", "2026-11-15",
			"No value for 2026-11 was found up to 2026-11-15. " + found +
				". A month's value is dated on its last day: ask for 2026-11-30 to see if there is one",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			cs := onDay(t, tt.today, observed(t, "2026-10-31", "0.5"))

			got := structured(t, call(t, cs, "get_indicator",
				map[string]any{"indicator": "inflacion_interanual", "date": tt.date}))

			assert.Equal(t, tt.want, got["note"])
		})
	}
}

func TestGetIndicatorOfAMonthlyRangeWithoutValues(t *testing.T) {
	res := call(t, onDay(t, "2026-12-25", observed(t)), "get_indicator",
		map[string]any{"indicator": "inflacion_interanual", "from": "2026-03-01", "to": "2026-03-15"})

	require.True(t, res.IsError)
	assert.Contains(t, text(t, res), "for any day from 2026-03-01 to 2026-03-15. A month's value is dated on its last day")
}

// formerInflation is the recorded series of inflation that the BCCR replaced.
// Its last value is of October 2026, and it still answers.
func formerInflation(t *testing.T) *indicatorSource {
	t.Helper()
	body, err := os.ReadFile("../adapter/bccr/testdata/indicator-89638-2026-12-26.json")
	require.NoError(t, err)
	var recorded struct {
		Datos []struct {
			Series []struct {
				Fecha string
				Value json.RawMessage `json:"valorDatoPorPeriodo"`
			}
		}
	}
	require.NoError(t, json.Unmarshal(body, &recorded))
	var pairs []string
	for _, d := range recorded.Datos[0].Series {
		pairs = append(pairs, d.Fecha, string(d.Value))
	}
	return observed(t, pairs...)
}

// An old value is never given as the latest.
func TestGetIndicatorTooOld(t *testing.T) {
	tests := map[string]struct {
		indicator, today string
		source           *indicatorSource
		says             string // empty if the value is given
	}{
		"monthly, 75 days old": {"inflacion_interanual", "2027-01-14", formerInflation(t), ""},
		"monthly, 76 days old": {"inflacion_interanual", "2027-01-15", formerInflation(t), "75 days up to 2027-01-15"},
		"daily, 7 days old":    {"tasa_basica_pasiva", "2026-12-25", observed(t, "2026-12-18", "3.5"), ""},
		"daily, 8 days old":    {"tasa_basica_pasiva", "2026-12-25", observed(t, "2026-12-17", "3.5"), "7 days up to 2026-12-25"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			res := call(t, onDay(t, tt.today, tt.source), "get_indicator", map[string]any{"indicator": tt.indicator})

			if tt.says == "" {
				structured(t, res)
				return
			}
			require.True(t, res.IsError)
			var got struct{ Kind, Message, Source string }
			require.NoError(t, json.Unmarshal([]byte(text(t, res)), &got))
			assert.Equal(t, "not_found", got.Kind)
			assert.Equal(t, domain.BCCR, got.Source)
			assert.Contains(t, got.Message, tt.says)
			assert.Contains(t, got.Message, "may have replaced the series")
		})
	}
}

func TestGetIndicatorOfARange(t *testing.T) {
	source := observed(t, "2026-01-31", "-2.5", "2026-02-28", "-2.7", "2026-03-31", "-2.0")
	cs := onDay(t, "2026-12-25", source)
	ask := func(from, to string) map[string]any {
		return structured(t, call(t, cs, "get_indicator", map[string]any{"indicator": "inflacion_interanual", "from": from, "to": to}))
	}

	got := ask("2026-01-31", "2026-03-30")

	assert.Equal(t, []any{
		map[string]any{"date": "2026-01-31", "value": "-2.5", "period": "2026-01"},
		map[string]any{"date": "2026-02-28", "value": "-2.7", "period": "2026-02"},
	}, got["values"])
	assert.NotContains(t, got, "requested_date")
	assert.NotContains(t, got, "note")
	cited := got["source"].(map[string]any)
	assert.Nil(t, cited["as_of"])
	assert.Equal(t, "Each value has its own date", cited["as_of_note"])

	// One value has a date that stands for the whole answer.
	assert.Equal(t, "2026-03-31", ask("2026-03-01", "2026-12-25")["source"].(map[string]any)["as_of"])
	// 366 days, both ends included.
	ask("2025-12-25", "2026-12-25")
	assert.Equal(t, []string{
		"2026-01-31 2026-03-30", "2026-03-01 2026-12-25", "2025-12-25 2026-12-25",
	}, source.asked)
}

// A replaced series stops, and a range would end there without a word.
func TestGetIndicatorOfARangeThatEndsEarly(t *testing.T) {
	note := func(found, age, to string) string {
		return "The latest value found in this range is dated " + found + ", more than " + age +
			" days before " + to + ". The BCCR may have replaced the series"
	}
	tests := map[string]struct {
		indicator, to string
		source        *indicatorSource
		note          string
	}{
		"monthly, 75 days before": {"inflacion_interanual", "2027-01-14", formerInflation(t), ""},
		"monthly, 76 days before": {"inflacion_interanual", "2027-01-15", formerInflation(t), note("2026-10-31", "75", "2027-01-15")},
		"daily, 7 days before":    {"tasa_basica_pasiva", "2026-12-25", observed(t, "2026-12-18", "3.5"), ""},
		"daily, 8 days before":    {"tasa_basica_pasiva", "2026-12-25", observed(t, "2026-12-17", "3.5"), note("2026-12-17", "7", "2026-12-25")},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			cs := onDay(t, "2027-01-20", tt.source)

			got := structured(t, call(t, cs, "get_indicator",
				map[string]any{"indicator": tt.indicator, "from": "2026-06-01", "to": tt.to}))

			if tt.note == "" {
				assert.NotContains(t, got, "note")
				return
			}
			assert.Equal(t, tt.note, got["note"])
		})
	}
}

func TestGetIndicatorFailures(t *testing.T) {
	tests := map[string]struct {
		args map[string]any
		kind string
		want string
	}{
		"date and from":       {map[string]any{"date": "2026-12-23", "from": "2026-12-22"}, "invalid_input", "not both"},
		"date and to":         {map[string]any{"date": "2026-12-23", "to": "2026-12-23"}, "invalid_input", "not both"},
		"from without to":     {map[string]any{"from": "2026-12-22"}, "invalid_input", "both from and to"},
		"to without from":     {map[string]any{"to": "2026-12-22"}, "invalid_input", "both from and to"},
		"a wrong date":        {map[string]any{"date": "25/12/2026"}, "invalid_input", "YYYY-MM-DD"},
		"an empty date":       {map[string]any{"date": ""}, "invalid_input", "YYYY-MM-DD"},
		"a wrong from":        {map[string]any{"from": "yesterday", "to": "2026-12-22"}, "invalid_input", "YYYY-MM-DD"},
		"a wrong to":          {map[string]any{"from": "2026-12-22", "to": "12-23"}, "invalid_input", "YYYY-MM-DD"},
		"a future date":       {map[string]any{"date": "2026-12-26"}, "invalid_input", "after today, which is 2026-12-25"},
		"a future to":         {map[string]any{"from": "2026-12-22", "to": "2026-12-26"}, "invalid_input", "after today"},
		"before 1900":         {map[string]any{"date": "1899-12-31"}, "invalid_input", "before 1900-01-01"},
		"a range backwards":   {map[string]any{"from": "2026-12-23", "to": "2026-12-22"}, "invalid_input", "after to"},
		"a range of 367 days": {map[string]any{"from": "2025-12-24", "to": "2026-12-25"}, "invalid_input", "it has 367 days, and the most is 366"},
		"a range without any": {map[string]any{"from": "2025-03-01", "to": "2025-03-05"}, "not_found", "from 2025-03-01 to 2025-03-05"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			source := observed(t)
			tt.args["indicator"] = "tasa_basica_pasiva"

			res := call(t, onDay(t, "2026-12-25", source), "get_indicator", tt.args)

			require.True(t, res.IsError)
			var got struct{ Kind, Message string }
			require.NoError(t, json.Unmarshal([]byte(text(t, res)), &got))
			assert.Equal(t, tt.kind, got.Kind)
			assert.Contains(t, got.Message, tt.want)
			if tt.kind == "invalid_input" {
				assert.Empty(t, source.asked)
			}
		})
	}
}

func TestGetIndicatorSourceFailure(t *testing.T) {
	source := &indicatorSource{err: &domain.Error{Kind: domain.KindBusy, Message: "too many", Source: domain.BCCR}}

	for _, args := range []map[string]any{
		{"indicator": "tasa_basica_pasiva"},
		{"indicator": "tasa_basica_pasiva", "from": "2026-12-01", "to": "2026-12-02"},
	} {
		res := call(t, onDay(t, "2026-12-25", source), "get_indicator", args)

		require.True(t, res.IsError)
		assert.Contains(t, text(t, res), `"kind":"busy"`)
	}
}

// The schema rejects another name, and the SDK's message has the valid ones.
func TestGetIndicatorUnknown(t *testing.T) {
	source := observed(t)

	res := call(t, onDay(t, "2026-12-25", source), "get_indicator", map[string]any{"indicator": "423"})

	require.True(t, res.IsError)
	for _, name := range []string{"tasa_basica_pasiva", "tasa_politica_monetaria", "tasa_efectiva_dolares", "inflacion_interanual"} {
		assert.Contains(t, text(t, res), name)
	}
	assert.Empty(t, source.asked)
}
