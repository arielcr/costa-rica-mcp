package tools_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/shopspring/decimal"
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
	return rates.NewService(clock, all...)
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
