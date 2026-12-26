package upstream

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

const (
	maxFailures   = 3 // in a row, to pause an endpoint
	maxRefusals   = 5 // the same, for 403s
	endpointPause = time.Minute
	hostPause     = 10 * time.Minute // at least, after a 429
	maxHostPause  = 24 * time.Hour
)

// searchOp is the one operation with words of the user, which the firewall of
// Hacienda can dislike.
const searchOp = "cabys-search"

// kind is what a call adds towards the pause of its endpoint.
type kind int

const (
	aFailure kind = iota
	aRefusal      // a 403
)

// endpoint is what is known about one operation of the source.
//
// Refusals are apart from failures because the source's firewall answers 403 to
// input it dislikes, so anyone can cause one. They never pause more than the
// endpoint they happen on.
type endpoint struct {
	failures, refusals int
	until              time.Time // paused before this time
	// Of the failure that started the pause, and 0 if nothing answered.
	status int
}

// pauseLeft says how long op stays paused, by itself or with the whole host.
func (c *Client) pauseLeft(op string) time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()

	until := c.endpoints[op].until
	if c.hostUntil.After(until) {
		until = c.hostUntil
	}
	return max(0, time.Until(until))
}

func (c *Client) succeeded(op string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	e := c.endpoints[op]
	e.failures, e.refusals = 0, 0
	c.endpoints[op] = e
}

// failed counts a failure of the source, which answered with status.
func (c *Client) failed(ctx context.Context, op string, status int, cause string) error {
	c.warnFailed(ctx, op, cause)
	c.count(ctx, op, aFailure, status)

	what := c.source + " didn't give a usable answer"
	if cause == causeTimeout {
		what = c.source + " didn't answer in time"
	}
	return c.unavailable(what, c.pauseLeft(op))
}

// refused counts a 403.
func (c *Client) refused(ctx context.Context, op string) error {
	c.warnFailed(ctx, op, "status 403")
	c.count(ctx, op, aRefusal, http.StatusForbidden)
	// Not unavailable, which ends in "Try again": the same request would most
	// likely be refused again.
	message := c.source + " refused this request, and would probably refuse it again"
	if op == searchOp {
		message += ". In a search, simpler words may work"
	}
	return &domain.Error{
		Kind:       domain.KindSourceUnavailable,
		Message:    message,
		Source:     c.source,
		RetryAfter: c.pauseLeft(op),
	}
}

// count adds a failure or a refusal to op, and pauses it when there are enough.
func (c *Client) count(ctx context.Context, op string, k kind, status int) {
	if c.add(op, k, status) {
		c.log.WarnContext(ctx, "pausing an endpoint", "source", c.source, "op", op, "for", endpointPause)
	}
}

// add reports whether this one started a pause.
func (c *Client) add(op string, k kind, status int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := time.Now()
	e := c.endpoints[op]
	// A call that was in flight when the pause started adds nothing to it.
	if now.Before(e.until) {
		return false
	}
	switch k {
	case aFailure:
		e.failures++
		if e.failures == maxFailures {
			e.failures, e.until, e.status = 0, now.Add(endpointPause), status
		}
	case aRefusal:
		e.refusals++
		if e.refusals == maxRefusals {
			e.refusals, e.until, e.status = 0, now.Add(endpointPause), status
		}
	}
	c.endpoints[op] = e
	return now.Before(e.until)
}

// throttled pauses the whole host: the source says that this IP is over its
// limit.
func (c *Client) throttled(ctx context.Context, op string, d time.Duration) error {
	c.warnFailed(ctx, op, "status 429")
	if c.pauseHost(d) {
		c.log.WarnContext(ctx, "pausing every endpoint", "source", c.source, "for", d)
	}
	return c.unavailable(c.source+" says that this server has sent too many requests", c.pauseLeft(op))
}

// pauseHost pauses the host for d, and never makes a pause shorter. It reports
// whether that added a second or more, which is worth a log line.
func (c *Client) pauseHost(d time.Duration) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	until := time.Now().Add(d)
	if !until.After(c.hostUntil) {
		return false
	}
	added := until.Sub(c.hostUntil) // Sub saturates when there was no pause
	c.hostUntil = until
	return added >= time.Second
}

// startedBy is the status that started the pause of op, or 0 if what holds it
// is the pause of the host, which has nothing to do with that status.
func (c *Client) startedBy(op string) int {
	c.mu.Lock()
	defer c.mu.Unlock()

	e := c.endpoints[op]
	if c.hostUntil.After(e.until) {
		return 0
	}
	return e.status
}

// pauseAfter is how long a 429 pauses the host. Its Retry-After, in seconds or
// as a date, can only make that longer, and only up to a day.
func pauseAfter(retryAfter string, now time.Time) time.Duration {
	var d time.Duration
	// Out of range, ParseInt returns the closest int64, which the bounds handle.
	if s, err := strconv.ParseInt(retryAfter, 10, 64); err == nil || errors.Is(err, strconv.ErrRange) {
		// Bounded before the product, which would overflow.
		d = time.Duration(min(max(s, 0), int64(maxHostPause/time.Second))) * time.Second
	} else if at, err := http.ParseTime(retryAfter); err == nil {
		d = at.Sub(now) // Sub saturates instead of overflowing
	}
	return min(max(d, hostPause), maxHostPause)
}
