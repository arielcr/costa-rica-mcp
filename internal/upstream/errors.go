package upstream

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

// StatusError is any other unexpected status, such as 400, 401, 404 or 500. The
// adapter gives it a meaning, and never lets it out.
type StatusError struct {
	Code int
	Body []byte
}

// Error leaves the body out, because it can repeat the request.
func (e *StatusError) Error() string {
	return fmt.Sprintf("unexpected status %d", e.Code)
}

// Cause404 says what kind of 404 an adapter discards. A gateway's is most often
// a page, and a changed path of the API can answer anything.
func Cause404(body []byte) string {
	if json.Valid(body) {
		return "unexpected 404"
	}
	return "404 that isn't JSON"
}

func (c *Client) warnFailed(ctx context.Context, op, cause string) {
	c.log.WarnContext(ctx, "upstream call failed", "source", c.source, "op", op, "cause", cause)
}

// Discarded logs why the caller of GetJSON refused what the source sent. cause
// is a fixed text: nothing of the answer or the request goes to the log.
func (c *Client) Discarded(ctx context.Context, op, cause string) {
	c.log.WarnContext(ctx, "upstream answer discarded", "source", c.source, "op", op, "cause", cause)
}

// unavailable says what happened and when to try again.
func (c *Client) unavailable(what string, retryAfter time.Duration) *domain.Error {
	when := "later"
	if retryAfter > 0 {
		when = about(retryAfter)
	}
	return &domain.Error{
		Kind:       domain.KindSourceUnavailable,
		Message:    what + ". Try again " + when,
		Source:     c.source,
		RetryAfter: retryAfter,
	}
}

func (c *Client) paused(op string, left time.Duration) *domain.Error {
	e := c.unavailable("this server has paused these requests to "+c.source+" after errors from it", left)
	e.Message = c.hinted(e.Message, op, c.startedBy(op))
	return e
}

// hinted adds to message what the source says of op and status.
func (c *Client) hinted(message, op string, status int) string {
	if c.hint == nil {
		return message
	}
	if hint := c.hint(op, status); hint != "" {
		return message + ". " + hint
	}
	return message
}

func (c *Client) busy(wait time.Duration) *domain.Error {
	return &domain.Error{
		Kind:       domain.KindBusy,
		Message:    "too many requests to " + c.source + " are already waiting. Try again " + about(wait),
		Source:     c.source,
		RetryAfter: wait,
	}
}

// about rounds up, so that a retry after it isn't too early.
func about(d time.Duration) string {
	return fmt.Sprintf("in about %d seconds", (d+time.Second-1)/time.Second)
}
