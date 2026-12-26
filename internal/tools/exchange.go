package tools

// What the two exchange rate tools share.

import (
	"context"
	"slices"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/rates"
)

// RateService says which exchange rate applies to a date.
type RateService interface {
	On(ctx context.Context, d domain.Date) (rates.Applied, error)
	Range(ctx context.Context, from, to domain.Date) ([]domain.Quote, error)
	Convert(ctx context.Context, items []rates.Item, to domain.Currency, t domain.RateType) ([]rates.Converted, error)
}

// citations gathers the sources of a result, each institution once. A copy of
// the source in each of 100 items would be most of the answer.
type citations []domain.Source

// cite adds the source of rates with the dates given, and returns its name. Its
// as_of is the date that all its rates share, and its retrieved_at the oldest.
func (c *citations) cite(s domain.Source, dates ...domain.Date) string {
	i := slices.IndexFunc(*c, func(seen domain.Source) bool { return seen.Name == s.Name })
	if i < 0 {
		first := dates[0]
		s.AsOf, s.AsOfNote = &first, ""
		i = len(*c)
		*c = append(*c, s)
	}
	cited := &(*c)[i]
	if s.RetrievedAt.Before(cited.RetrievedAt) {
		cited.RetrievedAt = s.RetrievedAt
	}
	for _, d := range dates {
		if cited.AsOf != nil && *cited.AsOf != d {
			cited.AsOf, cited.AsOfNote = nil, "Each rate has its own date"
		}
	}
	return s.Name
}
