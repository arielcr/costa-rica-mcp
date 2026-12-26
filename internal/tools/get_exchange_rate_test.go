package tools_test

import (
	"encoding/json"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/tools"
)

func exchangeRate(t *testing.T, sources ...rateSource) *mcp.ClientSession {
	t.Helper()
	cs, _ := connect(t, tools.GetExchangeRate(serviceOf(sources), clock))
	return cs
}

// dayRates is one entry of rates, of a day that has both.
func dayRates(date, buy, sell, source string) map[string]any {
	return map[string]any{
		"requested_date": date,
		"buy":            map[string]any{"rate": buy, "date": date},
		"sell":           map[string]any{"rate": sell, "date": date},
		"source":         source,
	}
}

func TestGetExchangeRateOfADay(t *testing.T) {
	tests := map[string]map[string]any{
		"without a date, today": {},
		"a null date is none":   {"date": nil, "from": nil, "to": nil},
		"by its date":           {"date": "2026-12-25"},
	}
	for name, args := range tests {
		t.Run(name, func(t *testing.T) {
			cs := exchangeRate(t, hacienda(t))

			got := structured(t, call(t, cs, "get_exchange_rate", args))

			assert.Equal(t, map[string]any{
				"rates":         []any{dayRates("2026-12-25", "444.6", "451.81", domain.Hacienda)},
				"missing_dates": []any{},
				"sources":       []any{cited(domain.Hacienda, "2026-12-25", "09")},
			}, got)
		})
	}
}

// Until today's rate is out the latest one stands for it, and it has to show.
func TestGetExchangeRateNotOutYet(t *testing.T) {
	source := hacienda(t)
	source.today = quoteOf(t, domain.Hacienda, "2026-12-23", "445", "452", 9)

	got := structured(t, call(t, exchangeRate(t, source), "get_exchange_rate", map[string]any{}))

	entry := got["rates"].([]any)[0].(map[string]any)
	assert.Equal(t, "2026-12-25", entry["requested_date"])
	assert.Equal(t, map[string]any{"rate": "452", "date": "2026-12-23"}, entry["sell"])
	assert.Contains(t, entry["note"], "couldn't be found yet")
}

// A range lists the days that no source has, and each source is written once.
func TestGetExchangeRateOfARange(t *testing.T) {
	bccr := rateSource{name: domain.BCCR, days: []domain.Quote{quoteOf(t, domain.BCCR, "2026-12-21", "447", "454", 11)}}
	cs := exchangeRate(t, hacienda(t), bccr)

	got := structured(t, call(t, cs, "get_exchange_rate", map[string]any{"from": "2026-12-20", "to": "2026-12-25"}))

	assert.Equal(t, map[string]any{
		"rates": []any{
			dayRates("2026-12-21", "447", "454", domain.BCCR),
			dayRates("2026-12-22", "446", "453", domain.Hacienda),
			dayRates("2026-12-23", "445", "452", domain.Hacienda),
			dayRates("2026-12-25", "444.6", "451.81", domain.Hacienda),
		},
		"missing_dates": []any{"2026-12-20", "2026-12-24"},
		"sources": []any{
			cited(domain.BCCR, "2026-12-21", "11"),
			// The oldest of the three, and no date stands for all of them.
			cited(domain.Hacienda, nil, "08"),
		},
	}, got)
}

func TestGetExchangeRateFailures(t *testing.T) {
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
		"a future date":       {map[string]any{"date": "2026-12-26"}, "invalid_input", "after today"},
		"a range backwards":   {map[string]any{"from": "2026-12-23", "to": "2026-12-22"}, "invalid_input", "after to"},
		"a range too long":    {map[string]any{"from": "2026-01-01", "to": "2026-12-01"}, "invalid_input", "92"},
		"a day without one":   {map[string]any{"date": "2026-12-24"}, "not_found", "2026-12-23"},
		"a range without any": {map[string]any{"from": "2025-03-01", "to": "2025-03-05"}, "not_found", "from 2025-03-01 to 2025-03-05"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			res := call(t, exchangeRate(t, hacienda(t)), "get_exchange_rate", tt.args)

			require.True(t, res.IsError)
			var got struct{ Kind, Message string }
			require.NoError(t, json.Unmarshal([]byte(text(t, res)), &got))
			assert.Equal(t, tt.kind, got.Kind)
			assert.Contains(t, got.Message, tt.want)
		})
	}
}
