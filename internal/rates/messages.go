package rates

// What the model reads: the note of a rate and the message of a failure.

import (
	"errors"
	"fmt"
	"strings"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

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
	with.Message = strings.TrimSuffix(e.Message, ".") + ". When it runs on your own computer, this server can also read the " +
		domain.BCCR + ", with a free token in BCCR_TOKEN"
	return &with
}

// notFound says that no source has the rate of d, and which are the closest
// ones in seen, so that the user can choose one. A rate more than margin days
// away isn't close: a source that cuts a long range short can leave the date
// out and still have rates from months before.
func (s *Service) notFound(d domain.Date, seen []domain.Quote) error {
	var before, after *domain.Quote
	for _, q := range seen {
		switch day := q.Sell.Date; {
		case day.DaysUntil(d) > margin || d.DaysUntil(day) > margin:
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
		// Every day seems to have a rate, so this says what helps.
		message += fmt.Sprintf(". None within %d days of it came back, so the answer may be incomplete: "+
			"if other dates were asked too, ask for this one alone", margin)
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

// note says that a rate isn't of today, and of which day it is. It says what
// was found, not that today's isn't out: a source can be late or fail.
func note(today domain.Date, q domain.Quote) string {
	if q.Buy.Date == q.Sell.Date {
		return fmt.Sprintf("Today's rate (%s) couldn't be found yet. This is the latest one found, dated %s", today, q.Sell.Date)
	}
	return fmt.Sprintf("Today's buy and sell rates (%s) couldn't both be found yet. The latest found has "+
		"a buy rate of %s, dated %s, and a sell rate of %s, dated %s", today, q.Buy.Value, q.Buy.Date, q.Sell.Value, q.Sell.Date)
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
