package upstream

import (
	"context"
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

func (c *Client) warnFailed(ctx context.Context, op, cause string) {
	c.log.WarnContext(ctx, "upstream call failed", "source", c.source, "op", op, "cause", cause)
}

// cutShort is a request that the caller's deadline ended. It counts towards no
// pause, because the source may have been about to answer.
func (c *Client) cutShort(ctx context.Context, op string) error {
	c.warnFailed(ctx, op, "cut by the caller's deadline")
	return c.unavailable(c.source+" didn't answer in time", c.pauseLeft(op))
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

func (c *Client) paused(left time.Duration) *domain.Error {
	return c.unavailable("this server has paused these requests to "+c.source+" after errors from it", left)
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
