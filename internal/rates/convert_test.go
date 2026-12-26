package rates

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

func item(t *testing.T, amount string, c domain.Currency, day string) Item {
	t.Helper()
	return Item{Amount: decimal.RequireFromString(amount), Currency: c, Date: date(t, day)}
}

func money(c Converted) string { return domain.FormatMoney(c.Amount) }

// Results are in the order of the items, whatever the order of their dates.
func TestConvertKeepsTheOrder(t *testing.T) {
	f := &fake{name: hacienda, days: []domain.Quote{
		quote(t, hacienda, "2025-01-10", "500"), quote(t, hacienda, "2026-10-01", "460"),
	}}
	items := []Item{
		item(t, "100", domain.USD, "2026-10-01"),
		item(t, "1000", domain.CRC, "2025-01-10"),
		item(t, "1.005", domain.USD, "2025-01-10"),
	}

	got, err := service(f).Convert(t.Context(), items, domain.CRC, domain.Sell)

	require.NoError(t, err)
	require.Len(t, got, 3)
	assert.Equal(t, "46000.00", money(got[0]))
	assert.Equal(t, date(t, "2026-10-01"), got[0].Applied.Requested)
	assert.Equal(t, "1000.00", money(got[1]))
	assert.Nil(t, got[1].Applied)
	assert.Equal(t, "502.50", money(got[2]))
}

func TestConvertAsksForADateOnce(t *testing.T) {
	f := &fake{name: hacienda, days: []domain.Quote{quote(t, hacienda, "2026-10-01", "460")}}
	items := []Item{
		item(t, "1", domain.USD, "2026-10-01"),
		item(t, "2", domain.USD, "2026-10-01"),
		item(t, "3", domain.USD, "2026-10-01"),
	}

	got, err := service(f).Convert(t.Context(), items, domain.CRC, domain.Sell)

	require.NoError(t, err)
	assert.Equal(t, []string{"history 2026-09-24 2026-10-05"}, f.requests())
	assert.Equal(t, "1380.00", money(got[2]))
}

func TestConvertRates(t *testing.T) {
	// Buy is 455 in every quote.
	tests := map[string]struct {
		amount string
		from   domain.Currency
		to     domain.Currency
		rate   domain.RateType
		want   string
	}{
		"dollars at sell": {"100", domain.USD, domain.CRC, domain.Sell, "46000.00"},
		"dollars at buy":  {"100", domain.USD, domain.CRC, domain.Buy, "45500.00"},
		"colones at sell": {"1000", domain.CRC, domain.USD, domain.Sell, "2.17"},
		"colones at buy":  {"1000", domain.CRC, domain.USD, domain.Buy, "2.20"},
		"same currency":   {"10.005", domain.USD, domain.USD, domain.Sell, "10.01"},
		"zero":            {"0", domain.USD, domain.CRC, domain.Sell, "0.00"},
		"the largest":     {"9999999999999.99999", domain.USD, domain.CRC, domain.Sell, "4600000000000000.00"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			f := &fake{name: hacienda, days: []domain.Quote{quote(t, hacienda, "2026-10-01", "460")}}

			got, err := service(f).Convert(t.Context(), []Item{item(t, tt.amount, tt.from, "2026-10-01")}, tt.to, tt.rate)

			require.NoError(t, err)
			require.NoError(t, got[0].Err)
			assert.Equal(t, tt.want, money(got[0]))
		})
	}
}

// An item already in the target currency needs no rate, so none is asked for.
func TestConvertPassesTheTargetCurrencyThrough(t *testing.T) {
	f := &fake{name: hacienda}
	items := []Item{item(t, "1500", domain.CRC, "2026-10-01"), item(t, "2", domain.CRC, "2026-10-06")}

	got, err := service(f).Convert(t.Context(), items, domain.CRC, domain.Sell)

	require.NoError(t, err)
	assert.Equal(t, "1500.00", money(got[0]))
	assert.Nil(t, got[0].Applied)
	assert.NoError(t, got[1].Err)
	assert.Empty(t, f.requests())
}

// A date without a rate, or one that can't have it, fails only its items.
func TestConvertFailsOnlyTheItemsOfADate(t *testing.T) {
	f := &fake{name: hacienda, days: []domain.Quote{quote(t, hacienda, "2026-10-01", "460")}}
	items := []Item{
		item(t, "1", domain.USD, "2026-10-02"),
		item(t, "1", domain.USD, "2026-10-01"),
		item(t, "1", domain.USD, "2026-10-07"),
		item(t, "1", domain.CRC, "2026-10-07"),
		item(t, "1", domain.CRC, "1899-12-31"),
	}

	got, err := service(f).Convert(t.Context(), items, domain.CRC, domain.Sell)

	require.NoError(t, err)
	assert.Equal(t, domain.KindNotFound, domain.KindOf(got[0].Err))
	assert.Nil(t, got[0].Applied)
	assert.Equal(t, "460.00", money(got[1]))
	for i := 2; i < len(items); i++ {
		assert.Equal(t, domain.KindInvalidInput, domain.KindOf(got[i].Err), i)
	}
}

// spread makes items in dollars, more than a year apart, so that each one needs
// a request of its own.
func spread(t *testing.T, years int) []Item {
	t.Helper()
	items := make([]Item, years)
	for i := range items {
		items[i] = Item{
			Amount: decimal.RequireFromString("1"), Currency: domain.USD,
			Date: date(t, "2015-06-01").AddDays(i * 400),
		}
	}
	return items
}

func TestConvertLimitsTheRequests(t *testing.T) {
	t.Run("4 are made", func(t *testing.T) {
		f := &fake{name: hacienda}

		_, err := service(f).Convert(t.Context(), spread(t, 4), domain.CRC, domain.Sell)

		require.NoError(t, err)
		assert.Len(t, f.requests(), 4)
	})
	t.Run("5 are too many", func(t *testing.T) {
		f := &fake{name: hacienda}
		items := append(spread(t, 5), item(t, "1", domain.USD, "2026-10-06"))

		got, err := service(f).Convert(t.Context(), items, domain.CRC, domain.Sell)

		assert.Nil(t, got)
		assert.Equal(t, domain.KindInvalidInput, domain.KindOf(err))
		assert.ErrorContains(t, err, "Split")
		assert.Empty(t, f.requests(), "not even today's rate is asked for")
	})
	// Items that need no rate don't count.
	t.Run("items without a rate", func(t *testing.T) {
		items := spread(t, 5)
		items[4].Currency = domain.CRC

		_, err := service(&fake{name: hacienda}).Convert(t.Context(), items, domain.CRC, domain.Sell)

		assert.NoError(t, err)
	})
}

func TestConvertStopsWithTheCall(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	f := &fake{name: hacienda, takes: time.Hour}

	got, err := service(f).Convert(ctx, []Item{item(t, "1", domain.USD, "2026-10-01")}, domain.CRC, domain.Sell)

	require.NoError(t, err)
	assert.ErrorIs(t, got[0].Err, context.Canceled)
}

// An item that needs no conversion is rounded too. Otherwise a total would not
// be the sum of what is shown: 0.005 twice would show as 0.01 and add up to 0.01.
func TestConvertRoundsWhatPassesThrough(t *testing.T) {
	items := []Item{item(t, "0.005", domain.CRC, "2026-10-01"), item(t, "0.005", domain.CRC, "2026-10-01")}

	got, err := service(&fake{name: hacienda}).Convert(t.Context(), items, domain.CRC, domain.Sell)

	require.NoError(t, err)
	// The amount itself, which FormatMoney would round on its own.
	assert.Equal(t, "0.01", got[0].Amount.String())
	assert.Equal(t, "0.02", got[0].Amount.Add(got[1].Amount).String())
}
