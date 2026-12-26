package domain

import (
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestQuoteRate(t *testing.T) {
	// Each rate has its own date.
	q := Quote{
		Buy:  Rate{Value: decimal.RequireFromString("445.10"), Date: Date{2026, time.March, 13}},
		Sell: Rate{Value: decimal.RequireFromString("451.81"), Date: Date{2026, time.March, 16}},
	}
	assert.Equal(t, q.Buy, q.Rate(Buy))
	assert.Equal(t, q.Sell, q.Rate(Sell))
	// A type left out must never quietly become the buy rate.
	assert.Equal(t, q.Sell, q.Rate(""))
}

func TestParseRate(t *testing.T) {
	tests := []struct{ raw, want string }{
		{"451.81", "451.81"},
		{"444.6", "444.6"},
		{"500", "500"},
		{"454.26000000", "454.26"}, // as the BCCR writes it
		{"0.00001", "0.00001"},
	}
	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			got, ok := ParseRate([]byte(tt.raw))

			require.True(t, ok)
			assert.Equal(t, tt.want, got.String())
		})
	}
}

func TestParseRateRefuses(t *testing.T) {
	tests := map[string]string{
		"nothing":                 "",
		"a null":                  "null",
		"zero":                    "0",
		"zero with decimals":      "0.00000000",
		"a negative number":       "-451.81",
		"a plus sign":             "+451.81",
		"a quoted number":         `"451.81"`,
		"an exponent":             "4.5181e2",
		"a huge exponent":         "1E999999999",
		"a decimal comma":         "451,81",
		"no integer part":         ".5",
		"no decimals after a dot": "451.",
		"a list":                  "[451.81]",
		"a number too long":       "451." + strings.Repeat("0", 30),
	}
	for name, raw := range tests {
		t.Run(name, func(t *testing.T) {
			_, ok := ParseRate([]byte(raw))

			assert.False(t, ok)
		})
	}
}

// march is the rate of a day of March 2026.
func march(day int, value string) Rate {
	return Rate{Value: decimal.RequireFromString(value), Date: Date{2026, time.March, day}}
}

func TestNewQuote(t *testing.T) {
	source := Source{Name: "x", AsOfNote: "replaced"}

	same := NewQuote(march(16, "444.6"), march(16, "451.81"), source)

	assert.Equal(t, march(16, "444.6"), same.Buy)
	assert.Equal(t, march(16, "451.81"), same.Sell)
	assert.Equal(t, Source{Name: "x", AsOf: &Date{2026, time.March, 16}}, same.Source)

	different := NewQuote(march(13, "444.6"), march(16, "451.81"), source)

	assert.Equal(t, march(13, "444.6"), different.Buy)
	assert.Equal(t, march(16, "451.81"), different.Sell)
	assert.Equal(t, Source{Name: "x", AsOfNote: "The buy and sell rates have different dates. Each one has its own"}, different.Source)
}

// days writes each quote as its date, buy and sell.
func days(quotes []Quote) []string {
	out := []string{}
	for _, q := range quotes {
		out = append(out, q.Source.AsOf.String()+" "+q.Buy.Value.String()+" "+q.Sell.Value.String())
	}
	return out
}

func TestPairRates(t *testing.T) {
	from, to := Date{2026, time.March, 14}, Date{2026, time.March, 18}
	tests := []struct {
		name      string
		buy, sell []Rate
		want      []string
	}{
		{name: "no rates", want: []string{}},
		{
			name: "in order, both ends included",
			buy:  []Rate{march(18, "3"), march(14, "1"), march(16, "2")},
			sell: []Rate{march(16, "20"), march(18, "30"), march(14, "10")},
			want: []string{"2026-03-14 1 10", "2026-03-16 2 20", "2026-03-18 3 30"},
		},
		{
			name: "only days with both rates",
			buy:  []Rate{march(14, "1"), march(15, "2")},
			sell: []Rate{march(15, "20"), march(16, "30")},
			want: []string{"2026-03-15 2 20"},
		},
		{
			name: "a day twice with the same rates is one day",
			buy:  []Rate{march(14, "1"), march(14, "1.00000000")},
			sell: []Rate{march(14, "10"), march(14, "10")},
			want: []string{"2026-03-14 1 10"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := PairRates(tt.buy, tt.sell, from, to, Source{Name: "x"})

			require.True(t, ok)
			assert.NotNil(t, got, "no rates is an empty list")
			assert.Equal(t, tt.want, days(got))
		})
	}
}

func TestPairRatesRefuses(t *testing.T) {
	from, to := Date{2026, time.March, 14}, Date{2026, time.March, 18}
	tests := map[string][]Rate{
		"a day twice with different rates": {march(16, "1"), march(16, "2")},
		"a day before the range":           {march(13, "1")},
		"a day after the range":            {march(19, "1")},
	}
	for name, rates := range tests {
		// The other list is empty: a day without both rates is checked too.
		t.Run("buy/"+name, func(t *testing.T) {
			got, ok := PairRates(rates, nil, from, to, Source{})

			assert.False(t, ok)
			assert.Nil(t, got)
		})
		t.Run("sell/"+name, func(t *testing.T) {
			got, ok := PairRates(nil, rates, from, to, Source{})

			assert.False(t, ok)
			assert.Nil(t, got)
		})
	}
}
