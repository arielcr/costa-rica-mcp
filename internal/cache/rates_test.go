package cache

import (
	"bytes"
	"context"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/rates"
)

var _ rates.Source = (*Rates)(nil)

func day(s string) domain.Date {
	d, err := domain.ParseDate(s)
	if err != nil {
		panic(err)
	}
	return d
}

func quoteOf(buyDay, sellDay string) domain.Quote {
	rate := func(d string) domain.Rate {
		return domain.Rate{Value: decimal.RequireFromString("462.29"), Date: day(d)}
	}
	return domain.NewQuote(rate(buyDay), rate(sellDay), domain.Source{Name: domain.BCCR})
}

// fakeRates is a source of rates that records what it was asked.
type fakeRates struct {
	takes time.Duration
	hangs bool // its history answers only when its time ends

	mu    sync.Mutex // guards what follows
	today domain.Quote
	days  []string // the days that its history has
	err   error
	asked []string
}

func (f *fakeRates) Name() string { return domain.BCCR }

func (f *fakeRates) ask(what string) {
	f.mu.Lock()
	f.asked = append(f.asked, what)
	f.mu.Unlock()
	time.Sleep(f.takes)
}

func (f *fakeRates) Today(context.Context) (domain.Quote, error) {
	f.ask("today")
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return domain.Quote{}, f.err
	}
	return f.today, nil
}

func (f *fakeRates) History(ctx context.Context, from, to domain.Date) ([]domain.Quote, error) {
	f.ask(from.String() + " " + to.String())
	if f.hangs {
		<-ctx.Done()
		return nil, errDown
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	quotes := []domain.Quote{}
	for _, d := range slices.Sorted(slices.Values(f.days)) {
		if day(d).Compare(from) >= 0 && day(d).Compare(to) <= 0 {
			quotes = append(quotes, quoteOf(d, d))
		}
	}
	return quotes, nil
}

func (f *fakeRates) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func (f *fakeRates) requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.asked)
}

var errDown = &domain.Error{Kind: domain.KindSourceUnavailable, Message: "down", Source: domain.BCCR}

// clockAt runs from the given time of 2026-10-06 in Costa Rica with the time of
// the test, so it is only for use in a synctest.
func clockAt(hour, minute int) func() time.Time {
	start := time.Now()
	base := time.Date(2026, 10, 6, hour, minute, 0, 0, domain.Location())
	return func() time.Time { return base.Add(time.Since(start)) }
}

func history(t *testing.T, r *Rates, from, to string) []string {
	t.Helper()
	quotes, err := r.History(t.Context(), day(from), day(to))
	require.NoError(t, err)
	require.NotNil(t, quotes)
	days := []string{}
	for _, q := range quotes {
		days = append(days, q.Sell.Date.String())
	}
	return days
}

func newRates(f *fakeRates, now func() time.Time) *Rates {
	return NewRates(f, now, slog.New(slog.DiscardHandler))
}

func TestCachedRatesKeepPublishedDays(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeRates{days: []string{"2026-10-02"}}
		r := newRates(f, clockAt(12, 0))
		history(t, r, "2026-10-02", "2026-10-02")

		time.Sleep(1000 * time.Hour)

		assert.Equal(t, []string{"2026-10-02"}, history(t, r, "2026-10-02", "2026-10-02"))
		assert.Len(t, f.requests(), 1)
	})
}

// Only an answer with a rate on each side of a day says that the source has
// none for it.
func TestCachedRatesKeepAGapBetweenTwoRatesForAnHour(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeRates{days: []string{"2026-09-01", "2026-09-04"}}
		r := newRates(f, clockAt(12, 0))
		history(t, r, "2026-09-01", "2026-09-04")

		time.Sleep(time.Hour - time.Nanosecond)
		assert.Equal(t, []string{}, history(t, r, "2026-09-02", "2026-09-03"))
		assert.Len(t, f.requests(), 1)

		time.Sleep(time.Nanosecond)
		history(t, r, "2026-09-02", "2026-09-03")
		assert.Len(t, f.requests(), 2)
	})
}

// A gap whose hour has ended is asked with the days around it, so that the
// answer can show again that it is between two rates. Asked alone, it would be
// asked on every call from then on.
func TestCachedRatesAskForAGapOnceEachHour(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeRates{days: []string{"2026-09-01", "2026-09-04"}}
		r := newRates(f, clockAt(12, 0))
		for hour := range 3 {
			for range 3 {
				assert.Equal(t, []string{"2026-09-01", "2026-09-04"}, history(t, r, "2026-09-01", "2026-09-04"))
			}
			assert.Len(t, f.requests(), hour+1)
			time.Sleep(time.Hour)
		}
		assert.Equal(t, "2026-09-01 2026-09-04", f.requests()[2])
	})
}

// A source can cut a long range short, or be asked for a day too early. A day
// that it may not have got to is asked again.
func TestCachedRatesAskAgainForADayThatTheAnswerMayNotHaveReached(t *testing.T) {
	tests := map[string]struct {
		has      []string // at first
		from, to string
		later    string // the day that shows up
		wait     time.Duration
	}{
		"after a cut answer":        {has: []string{"2026-09-01", "2026-09-02"}, from: "2026-09-01", to: "2026-09-05", later: "2026-09-05"},
		"before a cut answer":       {has: []string{"2026-09-04", "2026-09-05"}, from: "2026-09-01", to: "2026-09-05", later: "2026-09-01"},
		"after an empty answer":     {from: "2026-09-03", to: "2026-09-03", later: "2026-09-03"},
		"today, after midnight":     {has: []string{"2026-10-05"}, from: "2026-10-05", to: "2026-10-06", later: "2026-10-06", wait: time.Minute},
		"today alone, after a time": {from: "2026-10-06", to: "2026-10-06", later: "2026-10-06", wait: time.Minute},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := &fakeRates{days: tt.has}
				r := newRates(f, clockAt(23, 59))
				history(t, r, tt.from, tt.to)

				f.set(func() { f.days = append(slices.Clone(tt.has), tt.later) })
				time.Sleep(tt.wait)

				assert.Equal(t, []string{tt.later}, history(t, r, tt.later, tt.later))
				assert.Len(t, f.requests(), 2)
			})
		})
	}
}

func TestCachedRatesAskOnlyForTheDaysTheyLack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		all := []string{"2026-09-01", "2026-09-02", "2026-09-03", "2026-09-04", "2026-09-05", "2026-09-06"}
		f := &fakeRates{days: all}
		r := newRates(f, clockAt(12, 0))
		history(t, r, "2026-09-01", "2026-09-02")
		history(t, r, "2026-09-04", "2026-09-04")

		assert.Equal(t, all, history(t, r, "2026-09-01", "2026-09-06"))
		// One day more on each side, but none outside what was asked.
		assert.Equal(t, "2026-09-02 2026-09-06", f.requests()[2])

		assert.Equal(t, all[1:5], history(t, r, "2026-09-02", "2026-09-05"))
		assert.Len(t, f.requests(), 3)
	})
}

// A day in the middle of the span that is asked again is already cached. A
// source that now leaves it out doesn't take it away.
func TestCachedRatesDoNotForgetAPublishedDay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeRates{days: []string{"2026-09-02"}}
		r := newRates(f, clockAt(12, 0))
		history(t, r, "2026-09-02", "2026-09-02")
		// The next answer has a rate on each side of the day, and not the day.
		f.set(func() { f.days = []string{"2026-09-01", "2026-09-03"} })

		assert.Equal(t, []string{"2026-09-01", "2026-09-02", "2026-09-03"}, history(t, r, "2026-09-01", "2026-09-03"))
		assert.Equal(t, []string{"2026-09-02"}, history(t, r, "2026-09-02", "2026-09-02"))
		assert.Len(t, f.requests(), 2)
	})
}

// What was read at the start is in the answer, even if it has left the cache by
// the end.
func TestCachedRatesAnswerWithADayThatExpiresMeanwhile(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeRates{days: []string{"2026-09-02"}}
		r := newRates(f, clockAt(12, 0))
		history(t, r, "2026-09-02", "2026-09-02")
		kept, ok := r.days.Get("2026-09-02")
		require.True(t, ok)
		r.days.Put("2026-09-02", kept, time.Second)
		f.takes = 2 * time.Second
		f.set(func() { f.days = nil })

		assert.Equal(t, []string{"2026-09-02"}, history(t, r, "2026-09-02", "2026-09-03"))
	})
}

func TestCachedRatesKeepWhatALoadBringsForACallerThatLeft(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeRates{takes: time.Second, days: []string{"2026-09-02"}}
		r := newRates(f, clockAt(12, 0))
		ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
		defer cancel()

		_, err := r.History(ctx, day("2026-09-02"), day("2026-09-02"))
		require.ErrorIs(t, err, context.DeadlineExceeded)
		time.Sleep(time.Second)

		assert.Equal(t, []string{"2026-09-02"}, history(t, r, "2026-09-02", "2026-09-02"))
		assert.Len(t, f.requests(), 1)
	})
}

func TestCachedRatesMakeOneRequestForTwoCallsAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeRates{takes: time.Second, today: quoteOf("2026-10-06", "2026-10-06"), days: []string{"2026-09-02"}}
		r := newRates(f, clockAt(12, 0))

		var wg sync.WaitGroup
		for range 2 {
			wg.Go(func() {
				q, err := r.Today(t.Context())
				assert.NoError(t, err)
				assert.Equal(t, f.today, q)
			})
			wg.Go(func() {
				assert.Equal(t, []string{"2026-09-02"}, history(t, r, "2026-09-02", "2026-09-02"))
			})
		}
		wg.Wait()

		assert.ElementsMatch(t, []string{"today", "2026-09-02 2026-09-02"}, f.requests())
	})
}

func TestCachedRatesKeepNoFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeRates{err: errDown, today: quoteOf("2026-10-06", "2026-10-06"), days: []string{"2026-09-02"}}
		r := newRates(f, clockAt(12, 0))
		for range 2 {
			_, err := r.Today(t.Context())
			assert.ErrorIs(t, err, errDown)
			_, err = r.History(t.Context(), day("2026-09-02"), day("2026-09-02"))
			assert.ErrorIs(t, err, errDown)
		}
		assert.Len(t, f.requests(), 4)

		f.set(func() { f.err = nil })

		q, err := r.Today(t.Context())
		require.NoError(t, err)
		assert.Equal(t, f.today, q)
		assert.Equal(t, []string{"2026-09-02"}, history(t, r, "2026-09-02", "2026-09-02"))
	})
}

func TestCachedRatesToday(t *testing.T) {
	tests := map[string]struct {
		quote domain.Quote
		kept  time.Duration // from 23:00
	}{
		"dated today, until midnight": {quote: quoteOf("2026-10-06", "2026-10-06"), kept: time.Hour},
		"dated earlier":               {quote: quoteOf("2026-10-05", "2026-10-05"), kept: 10 * time.Minute},
		"with one rate of today":      {quote: quoteOf("2026-10-05", "2026-10-06"), kept: 10 * time.Minute},
		"dated tomorrow":              {quote: quoteOf("2026-10-07", "2026-10-07"), kept: 10 * time.Minute},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := &fakeRates{today: tt.quote}
				r := newRates(f, clockAt(23, 0))
				call := func() {
					q, err := r.Today(t.Context())
					require.NoError(t, err)
					assert.Equal(t, tt.quote, q)
				}

				call()
				time.Sleep(tt.kept - time.Nanosecond)
				call()
				assert.Len(t, f.requests(), 1)
				time.Sleep(time.Nanosecond)
				call()
				assert.Len(t, f.requests(), 2)

				// A rate dated in the future isn't kept as that day's.
				_, filed := r.days.Get("2026-10-07")
				assert.False(t, filed)
			})
		})
	}
}

func TestCachedRatesNeverGiveAnOldRateAsTodaysAfterMidnight(t *testing.T) {
	tests := map[string]domain.Quote{
		"dated that day": quoteOf("2026-10-06", "2026-10-06"),
		"dated earlier":  quoteOf("2026-10-05", "2026-10-05"),
	}
	for name, quote := range tests {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := &fakeRates{today: quote}
				r := newRates(f, clockAt(23, 59))
				_, err := r.Today(t.Context())
				require.NoError(t, err)

				f.set(func() { f.err = errDown })
				time.Sleep(time.Minute)
				q, err := r.Today(t.Context())

				assert.ErrorIs(t, err, errDown)
				assert.Zero(t, q)
			})
		})
	}
}

// A dated-today answer is also a day of the history, and the other way around.
func TestCachedRatesShareDaysBetweenTodayAndHistory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeRates{today: quoteOf("2026-10-05", "2026-10-05")}
		r := newRates(f, clockAt(12, 0))
		_, err := r.Today(t.Context())
		require.NoError(t, err)

		assert.Equal(t, []string{"2026-10-05"}, history(t, r, "2026-10-05", "2026-10-05"))
		assert.Equal(t, []string{"today"}, f.requests())

		f.set(func() { f.days = []string{"2026-10-06"} })
		history(t, r, "2026-10-06", "2026-10-06")
		q, err := r.Today(t.Context())

		require.NoError(t, err)
		assert.Equal(t, day("2026-10-06"), q.Sell.Date)
		assert.Len(t, f.requests(), 2)
	})
}

func TestCachedRatesAskForTodayEvenIfTheDayIsKeptAsMissing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeRates{today: quoteOf("2026-10-06", "2026-10-06"), days: []string{"2026-10-05", "2026-10-07"}}
		r := newRates(f, clockAt(12, 0))
		history(t, r, "2026-10-05", "2026-10-07") // a gap on today

		q, err := r.Today(t.Context())

		require.NoError(t, err)
		assert.Equal(t, f.today, q)
		assert.Len(t, f.requests(), 2)
	})
}

func TestCachedRatesLogEachCall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var log bytes.Buffer
		f := &fakeRates{today: quoteOf("2026-10-06", "2026-10-06"), days: []string{"2026-09-02", "2026-09-03"}}
		r := NewRates(f, clockAt(12, 0), slog.New(slog.NewJSONHandler(&log, nil)))

		for range 2 {
			_, err := r.Today(t.Context())
			require.NoError(t, err)
			history(t, r, "2026-09-02", "2026-09-03")
		}

		source := domain.BCCR
		assert.Equal(t, []string{
			source + " rate-today miss", source + " rate-history miss",
			source + " rate-today hit", source + " rate-history hit",
		}, loggedLines(t, &log))
		assert.NotContains(t, log.String(), "2026-09", "no dates")
	})
}

func TestCachedRatesSizes(t *testing.T) {
	r := newRates(&fakeRates{}, time.Now)

	assert.Equal(t, 20000, r.days.size)
	assert.Equal(t, domain.BCCR, r.Name())
}

// The service gives each source a request of its own, with its own time, so
// that a source that hangs leaves time for the next one.
func TestASourceThatHangsLeavesTimeForTheNextOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		now := clockAt(12, 0)
		hung := &fakeRates{hangs: true}
		next := &fakeRates{takes: time.Second, days: []string{"2026-10-02"}}
		s := rates.NewService(now, slog.New(slog.DiscardHandler), newRates(hung, now), newRates(next, now))
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		start := time.Now()

		got, err := s.On(ctx, day("2026-10-02"))

		require.NoError(t, err)
		assert.Equal(t, day("2026-10-02"), got.Quote.Sell.Date)
		assert.Equal(t, 15*time.Second, time.Since(start), "14 for the first and 1 for the second")
	})
}

// Today's rate comes from the cache when the source moves on to tomorrow's.
func TestTomorrowsRateDoesNotHideTodaysThatWasSeen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		now := clockAt(12, 0)
		f := &fakeRates{today: quoteOf("2026-10-06", "2026-10-06")}
		s := rates.NewService(now, slog.New(slog.DiscardHandler), newRates(f, now))
		_, err := s.On(t.Context(), day("2026-10-06"))
		require.NoError(t, err)
		f.set(func() { f.today = quoteOf("2026-10-07", "2026-10-07") })
		time.Sleep(time.Hour)

		got, err := s.On(t.Context(), day("2026-10-06"))

		require.NoError(t, err)
		assert.Equal(t, day("2026-10-06"), got.Quote.Sell.Date)
		assert.Equal(t, []string{"today"}, f.requests())
	})
}

// Two loads can overlap, one with a day and one with a gap on it. In whatever
// order they file, the published day stays. There is no hook between the look
// and the keeping of file, so the race is run many times over.
func TestCachedRatesDoNotLoseADayToALoadThatOverlaps(t *testing.T) {
	first, last := day("2020-01-01"), day("2020-12-31")
	ends := []domain.Quote{quoteOf(first.String(), first.String()), quoteOf(last.String(), last.String())}
	var between []domain.Quote
	for d := first.AddDays(1); d.Compare(last) < 0; d = d.AddDays(1) {
		between = append(between, quoteOf(d.String(), d.String()))
	}

	for range 200 {
		r := newRates(&fakeRates{}, time.Now)
		var wg sync.WaitGroup
		wg.Go(func() { r.file(ends) })
		wg.Go(func() { r.file(between) })
		wg.Wait()

		for _, q := range between {
			c, ok := r.days.Get(q.Sell.Date.String())
			require.True(t, ok && c.found, "lost %s", q.Sell.Date)
		}
	}
}
