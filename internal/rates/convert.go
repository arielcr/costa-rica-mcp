package rates

import (
	"context"

	"github.com/shopspring/decimal"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

// Item is an amount to convert, with the date whose rate applies to it.
type Item struct {
	Amount   decimal.Decimal
	Currency domain.Currency
	Date     domain.Date
}

// Converted is what became of one item: an amount or an error.
type Converted struct {
	Amount  decimal.Decimal
	Applied *Applied // nil when the item was already in the target currency
	Err     error
}

// Convert converts each item to the currency to, with the rate of type t of its
// date. The results are in the order of the items. An item that can't be
// converted has its own error, and the call fails only if the whole batch needs
// more requests than one call makes.
func (s *Service) Convert(ctx context.Context, items []Item, to domain.Currency, t domain.RateType) ([]Converted, error) {
	today := s.today()
	var dates []domain.Date
	for _, item := range items {
		if item.Currency != to {
			dates = append(dates, item.Date)
		}
	}
	found, err := s.lookup(ctx, today, dates)
	if err != nil {
		return nil, err
	}

	converted := make([]Converted, len(items))
	for i, item := range items {
		if item.Currency == to {
			// It needs no rate, but a date that can't be is still a mistake.
			if err := check(item.Date, today); err != nil {
				converted[i].Err = err
				continue
			}
			converted[i].Amount = domain.RoundMoney(item.Amount)
			continue
		}
		r := found[item.Date]
		if r.err != nil {
			converted[i].Err = r.err
			continue
		}
		convert := domain.ToUSD
		if to == domain.CRC {
			convert = domain.ToCRC
		}
		converted[i] = Converted{Amount: convert(item.Amount, r.applied.Quote.Rate(t).Value), Applied: &r.applied}
	}
	return converted, nil
}
