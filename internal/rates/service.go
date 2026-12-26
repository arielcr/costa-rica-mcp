package rates

import (
	"context"
	"errors"
	"fmt"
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
)

// No rate is older, and a source that fails on a strange year would be paused
// for everyone.
var oldest = domain.Date{Year: 1900, Month: time.January, Day: 1}

// Service decides which rate applies to a date. It asks its sources in order.
type Service struct {
	now     func() time.Time
	sources []Source
}

// NewService makes a Service that tries the sources in the order given.
func NewService(now func() time.Time, sources ...Source) *Service {
	return &Service{now: now, sources: sources}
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
// Today's rate may not be out yet, and then the latest one stands for it, with
// a note. A past date gets its own rate or none: every day has an official one,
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
	r := s.past(ctx, w, []domain.Date{d})[d]
	return r.applied, r.err
}

// Range returns the rates of the days from from to to, both included, in order.
// A day that no source has is left out. It fails rather than leave out a day
// that a source which didn't answer might have.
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
	quotes := []domain.Quote{}
	if len(past) > 0 {
		got := s.past(ctx, window{From: from, To: past[len(past)-1]}, past)
		for _, d := range past {
			switch r := got[d]; {
			case r.err == nil:
				quotes = append(quotes, r.applied.Quote)
			case domain.KindOf(r.err) != domain.KindNotFound:
				return nil, r.err
			}
		}
	}
	if to == today {
		a, err := s.current(ctx, today)
		if err != nil {
			return nil, err
		}
		// With a note, it is an earlier day's rate.
		if a.Note == "" {
			quotes = append(quotes, a.Quote)
		}
	}
	return quotes, nil
}

// lookup answers many dates at once. Past dates are asked in windows, and all
// of them and today at the same time.
func (s *Service) lookup(ctx context.Context, dates []domain.Date) map[domain.Date]result {
	today := s.today()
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

	var mu sync.Mutex // guards results from here on
	var wg sync.WaitGroup
	ask := func(dates []domain.Date, answer func() map[domain.Date]result) {
		wg.Go(func() {
			got := contained(dates, answer)
			mu.Lock()
			defer mu.Unlock()
			maps.Copy(results, got)
		})
	}

	ws := windows(past, today.AddDays(-1))
	inWindow := make([][]domain.Date, len(ws))
	for _, d := range past {
		// The last window that starts early enough for the date's margin. An
		// earlier one may reach the date too, but not the days after it.
		i := len(ws) - 1
		for ws[i].From.Compare(d.AddDays(-margin)) > 0 {
			i--
		}
		inWindow[i] = append(inWindow[i], d)
	}
	for i, w := range ws {
		ask(inWindow[i], func() map[domain.Date]result { return s.past(ctx, w, inWindow[i]) })
	}
	if askToday {
		ask([]domain.Date{today}, func() map[domain.Date]result {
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

// current returns the rate that applies today: today's, or the latest one if
// today's isn't out yet. The first source that has either decides.
func (s *Service) current(ctx context.Context, today domain.Date) (Applied, error) {
	var failed []error
	for i, src := range s.sources {
		q, err := latest(ctx, src, today)
		if err == nil {
			return Applied{Requested: today, Quote: q, Note: note(today, q)}, nil
		}
		if err := s.stop(ctx, err, i); err != nil {
			return Applied{}, err
		}
		failed = append(failed, err)
	}
	return Applied{}, s.unavailable(today, failed)
}

// latest returns the newest rate of src that can be used today.
func latest(ctx context.Context, src Source, today domain.Date) (domain.Quote, error) {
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
			if day.Buy.Date == today && day.Sell.Date == today {
				return day, nil
			}
		}
		return domain.Quote{}, unusable(src, "already shows a rate dated after today, and its history has none for "+
			today.String()+", so this server can't see today's rate")
	}
	older := q.Buy.Date
	if q.Sell.Date.Compare(older) < 0 {
		older = q.Sell.Date
	}
	if older.DaysUntil(today) > maxAge {
		return domain.Quote{}, unusable(src, fmt.Sprintf("shows a rate dated %s, more than %d days old, so it isn't used",
			older, maxAge))
	}
	return q, nil
}

// past answers the dates of one window. Each source is asked for the whole
// window, and only while a date is missing.
func (s *Service) past(ctx context.Context, w window, dates []domain.Date) map[domain.Date]result {
	results := map[domain.Date]result{}
	missing := slices.Clone(dates)
	var seen []domain.Quote // every rate of the window, for the closest ones
	// What happened to each source: nil for one that answered.
	failed := make([]error, len(s.sources))
	for i, src := range s.sources {
		quotes, err := src.History(ctx, w.From, w.To)
		if err != nil {
			if stop := s.stop(ctx, err, i); stop != nil {
				for _, d := range missing {
					results[d] = result{err: stop}
				}
				return results
			}
			failed[i] = err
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
	answered := !slices.ContainsFunc(failed, func(err error) bool { return err != nil })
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

// unavailable says why no source gave the rate of d. failed has what happened to
// each source, in order, and nil for one that answered without the date.
func (s *Service) unavailable(d domain.Date, failed []error) error {
	if len(s.sources) == 1 {
		return s.hinted(failed[0])
	}
	all := &domain.Error{Kind: domain.KindSourceUnavailable}
	why := make([]string, len(failed))
	for i, err := range failed {
		var e *domain.Error
		if !errors.As(err, &e) {
			why[i] = s.sources[i].Name() + " has no rate for that date"
			continue
		}
		why[i] = e.Message
		if e.RetryAfter > 0 && (all.RetryAfter == 0 || e.RetryAfter < all.RetryAfter) {
			all.RetryAfter = e.RetryAfter
		}
	}
	all.Message = fmt.Sprintf("no source could give the rate for %s: %s", d, strings.Join(why, "; "))
	return all
}

// hinted adds to the failure of the only source how to have a second one.
func (s *Service) hinted(err error) error {
	var e *domain.Error
	if len(s.sources) > 1 || !errors.As(err, &e) || e.Kind != domain.KindSourceUnavailable {
		return err
	}
	// A copy: a source can give the same error to other calls.
	with := *e
	with.Message = strings.TrimSuffix(e.Message, ".") + ". A copy of this server run on your own computer can also read the " +
		domain.BCCR + ", with a free token in BCCR_TOKEN"
	return &with
}

// notFound says that no source has the rate of d, and which are the closest
// ones in seen, so that the user can choose one.
func (s *Service) notFound(d domain.Date, seen []domain.Quote) error {
	var before, after *domain.Quote
	for _, q := range seen {
		switch day := q.Sell.Date; {
		case day.Compare(d) < 0 && (before == nil || day.Compare(before.Sell.Date) > 0):
			before = &q
		case day.Compare(d) > 0 && (after == nil || day.Compare(after.Sell.Date) < 0):
			after = &q
		}
	}

	message := fmt.Sprintf("there is no rate for %s from %s, and no other day's rate takes its place",
		d, strings.Join(s.names(len(s.sources)), " or "))
	if before != nil {
		message += ". The closest published before it: " + describe(*before)
	}
	if after != nil {
		message += ". The closest published after it: " + describe(*after)
	}
	switch {
	case before != nil && after != nil:
		message += ". To use one of them, ask for its date"
	case before != nil || after != nil:
		message += ". To use it, ask for its date"
	default:
		message += ". There is none around it either"
	}
	e := &domain.Error{Kind: domain.KindNotFound, Message: message}
	if len(s.sources) == 1 {
		e.Source = s.sources[0].Name()
	}
	return e
}

func describe(q domain.Quote) string {
	return fmt.Sprintf("buy %s, sell %s, dated %s, from %s", q.Buy.Value, q.Sell.Value, q.Sell.Date, q.Source.Name)
}

// names returns the names of the first n sources.
func (s *Service) names(n int) []string {
	names := make([]string, n)
	for i := range names {
		names[i] = s.sources[i].Name()
	}
	return names
}

// today is the date in Costa Rica. A call reads it once, so that it can't span
// two days.
func (s *Service) today() domain.Date {
	return domain.DateOf(s.now())
}

// note says that a rate isn't of today, and of which day it is.
func note(today domain.Date, q domain.Quote) string {
	switch {
	case q.Buy.Date == today && q.Sell.Date == today:
		return ""
	case q.Buy.Date == q.Sell.Date:
		return fmt.Sprintf("The rate for %s isn't out yet. This is the latest one published, dated %s", today, q.Sell.Date)
	}
	return fmt.Sprintf("Not both rates for %s are out yet. The latest published buy rate is %s, dated %s, "+
		"and the latest sell rate is %s, dated %s", today, q.Buy.Value, q.Buy.Date, q.Sell.Value, q.Sell.Date)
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

func invalid(format string, args ...any) error {
	return &domain.Error{Kind: domain.KindInvalidInput, Message: fmt.Sprintf(format, args...)}
}

// unusable is for an answer that a source gave and can't be used today.
func unusable(src Source, what string) error {
	return &domain.Error{
		Kind:    domain.KindSourceUnavailable,
		Message: src.Name() + " " + what + ". Try again later",
		Source:  src.Name(),
	}
}
