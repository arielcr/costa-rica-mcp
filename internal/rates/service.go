package rates

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

const (
	// maxAge is how old the latest rate can be and still stand for today's.
	maxAge = 7
	// maxRange is the most days that Range takes, both ends counted.
	maxRange = 92
	// maxWindows is the most ranges of history that one batch asks for.
	maxWindows = 4
	// sourceTime is what a source gets of a call for all that it is asked, so
	// that a slow one leaves time for the next. It covers the longest wait for a
	// turn and one whole attempt.
	sourceTime = 14 * time.Second
)

// No rate is older, and a source that fails on a strange year would be paused
// for everyone.
var oldest = domain.Date{Year: 1900, Month: time.January, Day: 1}

// Service decides which rate applies to a date. It asks its sources in order.
type Service struct {
	now     func() time.Time
	log     *slog.Logger
	sources []Source
}

// NewService makes a Service that tries the sources in the order given.
func NewService(now func() time.Time, log *slog.Logger, sources ...Source) *Service {
	return &Service{now: now, log: log, sources: sources}
}

// Applied is the rate that applies to a requested date.
type Applied struct {
	Requested domain.Date
	Quote     domain.Quote
	Note      string // set when the rate's date isn't the requested one
}

type result struct {
	applied Applied
	err     error
}

// On returns the rate of d.
//
// No source may show today's rate yet, and then the latest one found stands for
// it, with a note. A past date gets its own rate or none: every day has an official one,
// so another day's would be a wrong number.
func (s *Service) On(ctx context.Context, d domain.Date) (Applied, error) {
	today := s.today()
	if err := check(d, today); err != nil {
		return Applied{}, err
	}
	if d == today {
		return s.current(ctx, today)
	}
	w := windows([]domain.Date{d}, today.AddDays(-1))[0]
	r := s.past(ctx, w)[d]
	return r.applied, r.err
}

// Range returns the rates of the days from from to to, both included, in order.
// A day that no source has is left out. It fails rather than leave out a past
// day that a source which didn't answer might have. Today is left out when only
// an earlier day's rate is found for it.
func (s *Service) Range(ctx context.Context, from, to domain.Date) ([]domain.Quote, error) {
	today := s.today()
	for _, d := range []domain.Date{from, to} {
		if err := check(d, today); err != nil {
			return nil, err
		}
	}
	if from.Compare(to) > 0 {
		return nil, invalid("invalid range: from (%s) is after to (%s)", from, to)
	}
	if days := from.DaysUntil(to) + 1; days > maxRange {
		return nil, invalid("invalid range: it has %d days, and the most is %d, both ends included. Ask for it in parts", days, maxRange)
	}

	var past []domain.Date
	for d := from; d.Compare(to) <= 0 && d.Compare(today) < 0; d = d.AddDays(1) {
		past = append(past, d)
	}
	var ws []window
	if len(past) > 0 {
		// Exactly the days asked, without margins.
		ws = []window{{From: from, To: past[len(past)-1], Dates: past}}
	}

	got := s.ask(ctx, ws, today, to == today)
	quotes := []domain.Quote{}
	for d := from; d.Compare(to) <= 0; d = d.AddDays(1) {
		switch r := got[d]; {
		// With a note, it is an earlier day's rate.
		case r.err == nil && r.applied.Note == "":
			quotes = append(quotes, r.applied.Quote)
		case r.err != nil && domain.KindOf(r.err) != domain.KindNotFound:
			return nil, r.err
		}
	}
	return quotes, nil
}

// lookup answers many dates at once, with the past ones grouped in windows. It
// asks for nothing if they need too many.
func (s *Service) lookup(ctx context.Context, today domain.Date, dates []domain.Date) (map[domain.Date]result, error) {
	results := map[domain.Date]result{}
	var past []domain.Date
	askToday := false
	for _, d := range dates {
		switch err := check(d, today); {
		case err != nil:
			results[d] = result{err: err}
		case d == today:
			askToday = true
		default:
			past = append(past, d)
		}
	}
	ws := windows(past, today.AddDays(-1))
	if len(ws) > maxWindows {
		return nil, invalid("these dates are too far apart for one call: they need %d ranges of history, "+
			"and the most is %d. Split the items into several calls, for example one for each year", len(ws), maxWindows)
	}
	maps.Copy(results, s.ask(ctx, ws, today, askToday))
	return results, nil
}

// ask answers the dates of the windows and, if askToday, today, all at the same
// time, so that a slow source is waited for only once.
func (s *Service) ask(ctx context.Context, ws []window, today domain.Date, askToday bool) map[domain.Date]result {
	var mu sync.Mutex // guards results
	results := map[domain.Date]result{}
	var wg sync.WaitGroup
	run := func(dates []domain.Date, answer func() map[domain.Date]result) {
		wg.Go(func() {
			got := contained(dates, answer)
			mu.Lock()
			defer mu.Unlock()
			maps.Copy(results, got)
		})
	}
	for _, w := range ws {
		run(w.Dates, func() map[domain.Date]result { return s.past(ctx, w) })
	}
	if askToday {
		run([]domain.Date{today}, func() map[domain.Date]result {
			a, err := s.current(ctx, today)
			return map[domain.Date]result{today: {a, err}}
		})
	}
	wg.Wait()
	return results
}

// contained turns a panic of answer into an internal error for each date. In a
// goroutine of its own, nothing else would recover it.
func contained(dates []domain.Date, answer func() map[domain.Date]result) (got map[domain.Date]result) {
	defer func() {
		// The value of the panic is left out: it can hold anything.
		if recover() != nil {
			err := fmt.Errorf("rate lookup panicked\n%s", debug.Stack())
			got = map[domain.Date]result{}
			for _, d := range dates {
				got[d] = result{err: err}
			}
		}
	}()
	return answer()
}

// current returns the rate that applies today. A source that is late doesn't
// prove that the rate isn't out, so the next one is asked, and if none shows
// today's, the newest one found stands for it.
func (s *Service) current(ctx context.Context, today domain.Date) (Applied, error) {
	var late *domain.Quote // the newest one found that isn't of today
	var failed []error
	for i, src := range s.sources {
		q, err := s.latestInTime(ctx, src, today)
		if err == nil {
			if q.Buy.Date == today && q.Sell.Date == today {
				return Applied{Requested: today, Quote: q}, nil
			}
			// On a tie, the first source's stays.
			if late == nil || q.Sell.Date.Compare(late.Sell.Date) > 0 {
				late = &q
			}
			continue
		}
		if stop := s.stop(ctx, err, i); stop != nil {
			// Running out of time is no reason to lose a rate already found.
			if late != nil && domain.KindOf(stop) == domain.KindSourceUnavailable {
				break
			}
			return Applied{}, stop
		}
		failed = append(failed, err)
	}
	if late == nil {
		return Applied{}, s.unavailable(today, failed)
	}
	return Applied{Requested: today, Quote: *late, Note: note(today, *late)}, nil
}

// latestInTime is latest within the time of a source. Its two requests have a
// time limit each, and together they could take the whole call.
func (s *Service) latestInTime(ctx context.Context, src Source, today domain.Date) (domain.Quote, error) {
	own, cancel := context.WithTimeout(ctx, sourceTime)
	defer cancel()
	q, err := s.latest(own, src, today)
	// With the call still running, it is the time of the source that ended.
	if ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
		return domain.Quote{}, unusable(src, "didn't answer in time")
	}
	return q, err
}

// latest returns the newest rate of src that can be used today.
func (s *Service) latest(ctx context.Context, src Source, today domain.Date) (domain.Quote, error) {
	q, err := src.Today(ctx)
	if err != nil {
		return domain.Quote{}, err
	}
	// A rate dated in the future is never used. Today's was published before
	// it, so only the history can still have it.
	if q.Buy.Date.Compare(today) > 0 || q.Sell.Date.Compare(today) > 0 {
		days, err := src.History(ctx, today, today)
		if err != nil {
			return domain.Quote{}, err
		}
		for _, day := range days {
			if day.Sell.Date == today {
				return day, nil
			}
		}
		return domain.Quote{}, s.refuse(ctx, src, "a future rate, and none for today",
			"already shows a rate dated after today, and its history has none for "+
				today.String()+", so this server can't see today's rate")
	}
	older := q.Buy.Date
	if q.Sell.Date.Compare(older) < 0 {
		older = q.Sell.Date
	}
	if older.DaysUntil(today) > maxAge {
		return domain.Quote{}, s.refuse(ctx, src, "a rate that is too old",
			fmt.Sprintf("shows a rate dated %s, more than %d days old, so it isn't used", older, maxAge))
	}
	return q, nil
}

// refuse is for a rate that shows that src is wrong, and not only late. It is
// logged even if another source has the rate, with no date or anything else of
// the call.
func (s *Service) refuse(ctx context.Context, src Source, cause, what string) error {
	s.log.WarnContext(ctx, "rate refused", "source", src.Name(), "cause", cause)
	return unusable(src, what)
}

// past answers the dates of one window. Each source is asked for the whole
// window, and only while a date is missing.
func (s *Service) past(ctx context.Context, w window) map[domain.Date]result {
	results := map[domain.Date]result{}
	missing := slices.Clone(w.Dates)
	var seen []domain.Quote // every rate of the window, for the closest ones
	// What happened to each source: nil for one that answered.
	failed := make([]error, len(s.sources))
	answered := true
	for i, src := range s.sources {
		quotes, err := src.History(ctx, w.From, w.To)
		if err != nil {
			if stop := s.stop(ctx, err, i); stop != nil {
				for _, d := range missing {
					results[d] = result{err: stop}
				}
				return results
			}
			failed[i], answered = err, false
			continue
		}
		seen = append(seen, quotes...)
		for _, q := range quotes {
			if d := q.Sell.Date; slices.Contains(missing, d) {
				results[d] = result{applied: Applied{Requested: d, Quote: q}}
			}
		}
		missing = slices.DeleteFunc(missing, func(d domain.Date) bool {
			_, found := results[d]
			return found
		})
		if len(missing) == 0 {
			return results
		}
	}

	// Only if every source answered is it known that none has the date.
	for _, d := range missing {
		if answered {
			results[d] = result{err: s.notFound(d, seen)}
		} else {
			results[d] = result{err: s.unavailable(d, failed)}
		}
	}
	return results
}

// stop returns the error that ends the chain, or nil if the next source may do
// better than the one that returned err. i is the position of that source.
func (s *Service) stop(ctx context.Context, err error, i int) error {
	if ended := ctx.Err(); ended != nil && errors.Is(err, ended) {
		if errors.Is(ended, context.Canceled) {
			return err
		}
		return s.hinted(&domain.Error{
			Kind: domain.KindSourceUnavailable,
			Message: "this call ran out of time while asking " + strings.Join(s.names(i+1), " and ") +
				" for the rate. Try again later",
		})
	}
	switch domain.KindOf(err) {
	case domain.KindSourceUnavailable, domain.KindBusy:
		return nil
	}
	// A bug shouldn't hide behind another source.
	return err
}

// today is the date in Costa Rica. A call reads it once, so that it can't span
// two days.
func (s *Service) today() domain.Date {
	return domain.DateOf(s.now())
}

// check refuses a date that no source is asked for.
func check(d, today domain.Date) error {
	switch {
	case d.Compare(today) > 0:
		return invalid("invalid date %s: it is after today, which is %s in Costa Rica", d, today)
	case d.Compare(oldest) < 0:
		return invalid("invalid date %s: there are no rates before %s", d, oldest)
	}
	return nil
}
