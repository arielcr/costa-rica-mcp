// Package rates decides which exchange rate applies to a date.
package rates

import (
	"context"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

// Source gives the reference rates of one institution.
type Source interface {
	// Name returns the institution.
	Name() string
	// Today returns the newest rates that the source shows. Their dates don't
	// have to be today's.
	Today(ctx context.Context) (domain.Quote, error)
	// History returns the rates of the days from from to to, both included, in
	// order. A day that the source has no rate for is left out.
	History(ctx context.Context, from, to domain.Date) ([]domain.Quote, error)
}
