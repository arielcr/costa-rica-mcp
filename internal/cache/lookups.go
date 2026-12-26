package cache

import (
	"context"
	"log/slog"
	"math/rand/v2"
	"sync/atomic"
	"time"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

const (
	// A taxpayer is kept for a random time between each two.
	minTaxpayerTTL   = 6 * time.Hour
	maxTaxpayerTTL   = 12 * time.Hour
	minNoTaxpayerTTL = 30 * time.Minute // of an ID that isn't found
	maxNoTaxpayerTTL = time.Hour

	cabysTTL   = 24 * time.Hour
	noCabysTTL = time.Hour
	// The rates change daily at most, and inflation monthly.
	indicatorTTL = 6 * time.Hour

	maxTaxpayers = 5000
	maxSearches  = 2000
	maxCodes     = 2000
	// Any range of dates can be asked for, and a long one is large: 2,000 of
	// them would take 76 MB.
	maxSeries = 300
)

// Taxpayers looks up taxpayers and keeps the answers. What it returns is shared
// with other callers, so it is read only.
type Taxpayers struct {
	find  func(context.Context, string) (domain.Taxpayer, error)
	store *Store[answer[domain.Taxpayer]]
	log   *slog.Logger
}

// NewTaxpayers keeps what find answers.
func NewTaxpayers(find func(context.Context, string) (domain.Taxpayer, error), log *slog.Logger) *Taxpayers {
	return &Taxpayers{find: find, store: NewStore[answer[domain.Taxpayer]](maxTaxpayers), log: log}
}

// Taxpayer returns the taxpayer with that ID number.
func (t *Taxpayers) Taxpayer(ctx context.Context, number string) (domain.Taxpayer, error) {
	a, err := logged(ctx, t.store, t.log, domain.Hacienda, "taxpayer", number,
		func(ctx context.Context) (answer[domain.Taxpayer], time.Duration, error) {
			found, err := t.find(ctx, number)
			return answered(found, err, between(minTaxpayerTTL, maxTaxpayerTTL), between(minNoTaxpayerTTL, maxNoTaxpayerTTL))
		})
	if err != nil {
		return domain.Taxpayer{}, err
	}
	return a.value, a.notFound
}

// between is a random time, because the cache is shared: whoever keeps asking for
// an ID sees when its answer is dropped, and a fixed time would tell them when
// someone else looked it up.
func between(least, most time.Duration) time.Duration {
	return least + rand.N(most-least) //nolint:gosec // the runtime's ChaCha8, which can't be predicted
}

// Cabys searches the catalog and keeps the answers. What it returns is shared
// with other callers, so it is read only.
type Cabys struct {
	search   func(context.Context, string) (domain.CabysPage, error)
	item     func(context.Context, string) (domain.CabysItem, domain.Source, error)
	searches *Store[domain.CabysPage]
	codes    *Store[answer[sourcedItem]]
	log      *slog.Logger
}

type sourcedItem struct {
	item   domain.CabysItem
	source domain.Source
}

// NewCabys keeps what search and item answer.
func NewCabys(search func(context.Context, string) (domain.CabysPage, error),
	item func(context.Context, string) (domain.CabysItem, domain.Source, error), log *slog.Logger,
) *Cabys {
	return &Cabys{
		search:   search,
		item:     item,
		searches: NewStore[domain.CabysPage](maxSearches),
		codes:    NewStore[answer[sourcedItem]](maxCodes),
		log:      log,
	}
}

// SearchCabys returns what matches query. Case, accents and spacing don't
// matter: the source is asked the folded query, which is also the key.
func (c *Cabys) SearchCabys(ctx context.Context, query string) (domain.CabysPage, error) {
	query = domain.Fold(query)
	return logged(ctx, c.searches, c.log, domain.Hacienda, "cabys-search", query,
		func(ctx context.Context) (domain.CabysPage, time.Duration, error) {
			page, err := c.search(ctx, query)
			return page, cabysTTL, err
		})
}

// CabysItem returns the item with that code.
func (c *Cabys) CabysItem(ctx context.Context, code string) (domain.CabysItem, domain.Source, error) {
	a, err := logged(ctx, c.codes, c.log, domain.Hacienda, "cabys-code", code,
		func(ctx context.Context) (answer[sourcedItem], time.Duration, error) {
			item, source, err := c.item(ctx, code)
			return answered(sourcedItem{item, source}, err, cabysTTL, noCabysTTL)
		})
	if err != nil {
		return domain.CabysItem{}, domain.Source{}, err
	}
	return a.value.item, a.value.source, a.notFound
}

// Indicators reads economic indicators and keeps the answers. What it returns
// is shared with other callers, so it is read only.
type Indicators struct {
	indicator func(context.Context, domain.Indicator, domain.Date, domain.Date) (domain.Series, error)
	store     *Store[domain.Series]
	log       *slog.Logger
}

// NewIndicators keeps what indicator answers.
func NewIndicators(indicator func(context.Context, domain.Indicator, domain.Date, domain.Date) (domain.Series, error),
	log *slog.Logger,
) *Indicators {
	return &Indicators{indicator: indicator, store: NewStore[domain.Series](maxSeries), log: log}
}

// Indicator returns the values of i dated from from to to, both included.
func (c *Indicators) Indicator(ctx context.Context, i domain.Indicator, from, to domain.Date) (domain.Series, error) {
	key := string(i) + " " + from.String() + " " + to.String()
	return logged(ctx, c.store, c.log, domain.BCCR, "indicator", key,
		func(ctx context.Context) (domain.Series, time.Duration, error) {
			series, err := c.indicator(ctx, i, from, to)
			// An answer without values is not_found to the model, which is kept
			// for no time: the value can be published at any moment.
			ttl := indicatorTTL
			if len(series.Observations) == 0 {
				ttl = 0
			}
			return series, ttl, err
		})
}

// answer is what a source said about a key: a record, or that it has none. The
// second is kept too, and a Store never keeps an error, so it travels as a
// value.
type answer[T any] struct {
	value    T
	notFound error
}

// answered keeps value for ttl, or that there is none for noneTTL.
func answered[T any](value T, err error, ttl, noneTTL time.Duration) (answer[T], time.Duration, error) {
	switch {
	case err == nil:
		return answer[T]{value: value}, ttl, nil
	case domain.KindOf(err) == domain.KindNotFound:
		return answer[T]{notFound: err}, noneTTL, nil
	}
	return answer[T]{}, 0, err
}

// logged is s.Do with a line that says whether this call made the request. A
// call that ended before it asked or joined anything has no line. The line never
// has the key, which can be an ID.
func logged[V any](ctx context.Context, s *Store[V], log *slog.Logger, source, op, key string,
	load func(context.Context) (V, time.Duration, error),
) (V, error) {
	// Atomic, because a caller that gives up reads it while its load goes on.
	var asked atomic.Bool
	v, reached, err := s.Do(ctx, key, func(ctx context.Context) (V, time.Duration, error) {
		asked.Store(true)
		return load(ctx)
	})
	if !reached {
		return v, err
	}
	cache := "hit"
	if asked.Load() {
		cache = "miss"
	}
	logLookup(ctx, log, source, op, cache)
	return v, err
}

func logLookup(ctx context.Context, log *slog.Logger, source, op, cache string) {
	log.InfoContext(ctx, "cache lookup", "source", source, "op", op, "cache", cache)
}
