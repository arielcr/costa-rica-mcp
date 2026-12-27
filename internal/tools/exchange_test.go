package tools_test

import (
	"context"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/rates"
)

// rateSource is a source of rates for the real Service.
type rateSource struct {
	name  string
	today domain.Quote
	days  []domain.Quote // its history, in order
	err   error
}

func (s rateSource) Name() string { return s.name }

func (s rateSource) Today(context.Context) (domain.Quote, error) { return s.today, s.err }

func (s rateSource) History(_ context.Context, from, to domain.Date) ([]domain.Quote, error) {
	return slices.DeleteFunc(slices.Clone(s.days), func(q domain.Quote) bool {
		return q.Sell.Date.Compare(from) < 0 || q.Sell.Date.Compare(to) > 0
	}), s.err
}

// clock makes it 2026-12-25 in Costa Rica.
func clock() time.Time {
	return time.Date(2026, time.December, 25, 18, 30, 0, 0, domain.Location()).UTC()
}

func day(t *testing.T, s string) domain.Date {
	t.Helper()
	d, err := domain.ParseDate(s)
	require.NoError(t, err)
	return d
}

// quoteOf makes the rates of a day, fetched at the given hour of 2026-12-25.
func quoteOf(t *testing.T, name, date, buy, sell string, hour int) domain.Quote {
	t.Helper()
	d := day(t, date)
	return domain.NewQuote(
		domain.Rate{Value: decimal.RequireFromString(buy), Date: d},
		domain.Rate{Value: decimal.RequireFromString(sell), Date: d},
		domain.Source{
			Name: name, Reference: "Reference rate", URL: "https://example.org/docs",
			RetrievedAt: time.Date(2026, time.December, 25, hour, 0, 0, 0, domain.Location()),
		},
	)
}

// hacienda has today's rate and those of the 22nd and the 23rd. It lacks the
// 24th.
func hacienda(t *testing.T) rateSource {
	t.Helper()
	const name = domain.Hacienda
	return rateSource{
		name:  name,
		today: quoteOf(t, name, "2026-12-25", "444.60", "451.81", 9),
		days: []domain.Quote{
			quoteOf(t, name, "2026-12-22", "446", "453", 8),
			quoteOf(t, name, "2026-12-23", "445", "452", 10),
		},
	}
}

// serviceOf is the real Service with the sources.
func serviceOf(sources []rateSource) *rates.Service {
	all := make([]rates.Source, len(sources))
	for i, s := range sources {
		all[i] = s
	}
	return rates.NewService(clock, slog.New(slog.DiscardHandler), all...)
}

// cited is one entry of sources. asOf is nil when its rates have several dates.
func cited(name string, asOf any, hour string) map[string]any {
	source := map[string]any{
		"name": name, "reference": "Reference rate", "url": "https://example.org/docs",
		"as_of": asOf, "retrieved_at": "2026-12-25T" + hour + ":00:00-06:00",
	}
	if asOf == nil {
		source["as_of_note"] = "Each rate has its own date"
	}
	return source
}

// A rate is shown and applied with all its decimals.
func TestARateIsNeverRounded(t *testing.T) {
	source := hacienda(t)
	source.today = quoteOf(t, domain.Hacienda, "2026-12-25", "444.6025", "451.8125", 9)

	t.Run("get_exchange_rate", func(t *testing.T) {
		got := structured(t, call(t, exchangeRate(t, source), "get_exchange_rate", map[string]any{}))

		entry := got["rates"].([]any)[0].(map[string]any)
		assert.Equal(t, "444.6025", entry["buy"].(map[string]any)["rate"])
		assert.Equal(t, "451.8125", entry["sell"].(map[string]any)["rate"])
	})
	t.Run("convert_currency", func(t *testing.T) {
		res, _ := convert(t, serviceOf([]rateSource{source}), `{"to":"CRC","items":[{"amount":"100","currency":"USD"}]}`)

		item := decoded(t, res)["items"].([]any)[0].(map[string]any)
		assert.Equal(t, "451.8125", item["rate"])
		assert.Equal(t, "45181.25", item["converted"])
	})
}
