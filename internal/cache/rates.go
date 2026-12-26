package cache

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/rates"
)

const (
	// currentTTL is how long today's answer is kept while the source may still
	// change it.
	currentTTL = 10 * time.Minute
	missingTTL = time.Hour // of a day that the source has no rate for

	maxDays = 20_000
	// Only today's answers stay, and yesterday's has ten minutes left at most.
	maxAnswers = 2
)

// Rates asks one source of rates and keeps the answers. What it returns is
// shared with other callers, so it is read only.
//
// A rate is kept by its own date, never as the current one, so that it can't
// pass for today's after midnight.
type Rates struct {
	src  rates.Source
	now  func() time.Time
	log  *slog.Logger
	days *Store[cachedDay]
	// answers merges the requests in flight, and holds today's answer.
	answers *Store[[]domain.Quote]
	filing  sync.Mutex // makes the look and the keeping of file one step
}

// cachedDay is the rates of a day, or that the source has none.
type cachedDay struct {
	quote domain.Quote
	found bool
}

// NewRates keeps what src answers.
func NewRates(src rates.Source, now func() time.Time, log *slog.Logger) *Rates {
	return &Rates{
		src:     src,
		now:     now,
		log:     log,
		days:    NewStore[cachedDay](maxDays),
		answers: NewStore[[]domain.Quote](maxAnswers),
	}
}

// Name returns the institution that answers.
func (r *Rates) Name() string {
	return r.src.Name()
}

// Today returns the newest rates that the source shows. Once they are dated
// today, they are kept until the day ends.
func (r *Rates) Today(ctx context.Context) (domain.Quote, error) {
	const op = "rate-today"
	today := domain.DateOf(r.now())
	if d, ok := r.days.Get(today.String()); ok && d.found {
		logLookup(ctx, r.log, r.Name(), op, "hit")
		return d.quote, nil
	}
	quotes, err := logged(ctx, r.answers, r.log, r.Name(), op, "today "+today.String(),
		func(ctx context.Context) ([]domain.Quote, time.Duration, error) {
			q, err := r.src.Today(ctx)
			if err != nil {
				return nil, 0, err
			}
			if q.Buy.Date == q.Sell.Date && q.Sell.Date.Compare(today) <= 0 {
				r.file([]domain.Quote{q})
			}
			return []domain.Quote{q}, currentTTL, nil
		})
	if err != nil {
		return domain.Quote{}, err
	}
	return quotes[0], nil
}

// History returns the rates of the days from from to to, both included, in
// order. Only the span of the days that aren't in memory is asked for, with one
// day more on each side.
func (r *Rates) History(ctx context.Context, from, to domain.Date) ([]domain.Quote, error) {
	const op = "rate-history"
	// Read once: a day could have left the cache by the end.
	have := map[domain.Date]domain.Quote{}
	var lacks []domain.Date
	for d := from; d.Compare(to) <= 0; d = d.AddDays(1) {
		switch c, ok := r.days.Get(d.String()); {
		case !ok:
			lacks = append(lacks, d)
		case c.found:
			have[d] = c.quote
		}
	}

	if len(lacks) == 0 {
		logLookup(ctx, r.log, r.Name(), op, "hit")
	} else {
		// The days around show again that a day between them is missing. Alone,
		// it would get an empty answer, which keeps nothing.
		first, last := lacks[0], lacks[len(lacks)-1]
		if first.Compare(from) > 0 {
			first = first.AddDays(-1)
		}
		if last.Compare(to) < 0 {
			last = last.AddDays(1)
		}
		got, err := logged(ctx, r.answers, r.log, r.Name(), op, first.String()+" "+last.String(),
			func(ctx context.Context) ([]domain.Quote, time.Duration, error) {
				quotes, err := r.src.History(ctx, first, last)
				if err != nil {
					return nil, 0, err
				}
				// Here, so that it is kept even if every caller has left.
				r.file(quotes)
				return quotes, 0, nil // the days are what is kept
			})
		if err != nil {
			return nil, err
		}
		for _, q := range got {
			have[q.Sell.Date] = q
		}
	}

	quotes := []domain.Quote{}
	for d := from; d.Compare(to) <= 0; d = d.AddDays(1) {
		if q, ok := have[d]; ok {
			quotes = append(quotes, q)
		}
	}
	return quotes, nil
}

// file keeps the days of one answer, which are in order. The source has no rate
// for a day only if the same answer has one before it and one after it. Any
// other absent day isn't kept, because the source may not have got that far.
func (r *Rates) file(quotes []domain.Quote) {
	r.filing.Lock()
	defer r.filing.Unlock()

	var next domain.Date // the day after the rate before
	for i, q := range quotes {
		r.days.Put(q.Sell.Date.String(), cachedDay{q, true}, Forever)
		for d := next; i > 0 && d.Compare(q.Sell.Date) < 0; d = d.AddDays(1) {
			// A published rate doesn't change, so leaving it out doesn't remove it.
			if c, ok := r.days.Get(d.String()); !ok || !c.found {
				r.days.Put(d.String(), cachedDay{}, missingTTL)
			}
		}
		next = q.Sell.Date.AddDays(1)
	}
}
