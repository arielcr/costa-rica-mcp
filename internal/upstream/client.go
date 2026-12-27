// Package upstream is the only way out to the public services. It owns the
// timeouts, the retry, the rate limit and the pauses, so that the server is
// never blocked by a source.
package upstream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

const (
	maxWait        = 5 * time.Second // for a turn
	attemptTimeout = 8 * time.Second
	minBackoff     = 200 * time.Millisecond
	maxBackoff     = 500 * time.Millisecond
	maxBody        = 2 << 20
)

// Why an answer didn't arrive whole, as logged.
const (
	causeTimeout    = "timeout"
	causeConnection = "connection error"
	causeTooLarge   = "answer too large"
)

// Config describes one source.
type Config struct {
	Source    string // the name in errors and logs
	BaseURL   string // constant, https
	PerSecond int
	Burst     int
	UserAgent string
	Header    http.Header       // Authorization for the BCCR
	Transport http.RoundTripper // when nil, one that sends each request only once
	Log       *slog.Logger
	// Hint is what the source adds to the message of a refusal or of a pause,
	// or "". status is 403 for a refusal. For a pause it is that of the failure
	// that started it, and 0 if nothing answered or if refusals did. It may be
	// nil.
	Hint func(op string, status int) string
}

// Client makes the requests to one source. Its limit and its pauses hold for
// all callers, so a process needs one Client per source.
type Client struct {
	source  string
	baseURL string
	header  http.Header
	// The transport is used without an http.Client, so no redirect is followed
	// and the Authorization header never travels to another host.
	transport http.RoundTripper
	log       *slog.Logger
	hint      func(op string, status int) string
	limiter   *rate.Limiter

	// mu guards the pauses, and makes reserving a turn and giving it back one
	// step. It is never held during a request, a wait or a log.
	mu        sync.Mutex
	hostUntil time.Time
	endpoints map[string]endpoint
}

// New makes a client for the source that c describes.
func New(c Config) *Client {
	header := c.Header.Clone()
	if header == nil {
		header = http.Header{}
	}
	header.Set("User-Agent", c.UserAgent)
	transport := c.Transport
	if transport == nil {
		transport = newTransport()
	}
	return &Client{
		source:    c.Source,
		baseURL:   c.BaseURL,
		header:    header,
		transport: transport,
		log:       c.Log,
		hint:      c.Hint,
		limiter:   rate.NewLimiter(rate.Limit(c.PerSecond), c.Burst),
		endpoints: map[string]endpoint{},
	}
}

// newTransport makes a transport that never sends a request again by itself,
// because every request must pass the limiter. http.Transport does that when a
// reused connection drops, and HTTP/2 has its own retries, so it uses neither.
// At 2 requests per second, a handshake each is cheap.
func newTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DisableKeepAlives = true
	t.Protocols = new(http.Protocols)
	t.Protocols.SetHTTP1(true)
	// The clone brings an offer of HTTP/2 in the TLS handshake. A server would
	// accept it, and then this transport could not read the answer.
	t.TLSClientConfig = nil
	return t
}

// GetJSON decodes a 200 into out. op names the endpoint for pauses and logs.
//
// The error is a *domain.Error, a *StatusError that the caller has to give a
// meaning, or the context's error if the caller gave up before the request or
// during it. A path that makes no valid URL is a plain error, because it is a
// bug.
func (c *Client) GetJSON(ctx context.Context, op, path string, q url.Values, out any) error {
	u := c.baseURL + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		// The text of err has the URL.
		return fmt.Errorf("%s %s: invalid request URL", c.source, op)
	}
	req.Header = c.header

	if err := c.turn(ctx, op); err != nil {
		return err
	}
	a := c.send(req)
	// One retry. If it gets no turn, the first answer stands.
	if a.transient() && c.turnToRetry(ctx, op) == nil {
		a = c.send(req)
	}
	return c.settle(ctx, op, a, out)
}

// turn waits until the limit allows one request. It fails instead if the
// endpoint is paused, or if the wait would be too long.
func (c *Client) turn(ctx context.Context, op string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r, wait, err := c.reserve(ctx, op)
	if err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		r.Cancel()
		return ctx.Err()
	case <-time.After(wait):
	}
	// A pause may have started during the wait. Without this check, everything
	// in the queue would follow a 429.
	if left := c.pauseLeft(op); left > 0 {
		return c.paused(op, left)
	}
	return nil
}

// reserve books the next turn and says how long it is until then.
func (c *Client) reserve(ctx context.Context, op string) (*rate.Reservation, time.Duration, error) {
	if left := c.pauseLeft(op); left > 0 {
		return nil, 0, c.paused(op, left)
	}

	// A reservation can only be undone in full while it is the last one, so
	// nobody else may reserve until this one is accepted or given back.
	c.mu.Lock()
	defer c.mu.Unlock()

	now := time.Now()
	r := c.limiter.ReserveN(now, 1)
	wait := r.DelayFrom(now)
	deadline, ok := ctx.Deadline()
	if wait > maxWait || ok && wait >= deadline.Sub(now) {
		r.CancelAt(now)
		return nil, 0, c.busy(wait)
	}
	return r, wait, nil
}

func (c *Client) turnToRetry(ctx context.Context, op string) error {
	backoff := minBackoff + rand.N(maxBackoff-minBackoff) //nolint:gosec // jitter, not a secret
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(backoff):
	}
	return c.turn(ctx, op)
}

// answer is what came back from one attempt.
type answer struct {
	status     int // 0 if there was no response
	retryAfter string
	body       []byte
	cause      string // why the response isn't complete, or empty
}

// transient reports whether a second attempt may fare better. Timeouts aren't
// retried, because the time is needed for the next source.
func (a answer) transient() bool {
	switch a.status {
	case 0, http.StatusOK:
		return a.cause == causeConnection
	}
	return fromGateway(a.status)
}

// fromGateway reports whether status says that the source couldn't be reached
// behind what answered. The status says it all, so its body isn't read. The
// failure may be gone on a second attempt.
func fromGateway(status int) bool {
	switch status {
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// send makes one attempt. The errors of the transport stop here: their text can
// hold the URL, and so an ID.
func (c *Client) send(req *http.Request) answer {
	ctx, cancel := context.WithTimeout(req.Context(), attemptTimeout)
	defer cancel()

	res, err := c.transport.RoundTrip(req.Clone(ctx))
	if err != nil {
		return answer{cause: causeOf(ctx, err)}
	}
	defer func() { _ = res.Body.Close() }() // nothing to do about it

	a := answer{status: res.StatusCode, retryAfter: res.Header.Get("Retry-After")}
	// Waiting for a body that nothing reads would delay a pause.
	if !usesBody(a.status) {
		return a
	}
	a.body, err = io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	switch {
	case err != nil:
		a.cause = causeOf(ctx, err)
	case len(a.body) > maxBody:
		a.cause = causeTooLarge
	}
	return a
}

// usesBody reports whether settle needs the body: to decode it, or to hand it to
// the adapter in a StatusError. For the other statuses, the status says it all.
func usesBody(status int) bool {
	switch {
	case status >= 300 && status < 400,
		status == http.StatusForbidden,
		status == http.StatusTooManyRequests,
		fromGateway(status):
		return false
	}
	return true
}

func causeOf(ctx context.Context, err error) string {
	var ne net.Error
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.As(err, &ne) && ne.Timeout() {
		return causeTimeout
	}
	return causeConnection
}

// settle turns the last answer of a call into its result, and counts it for the
// pauses.
func (c *Client) settle(ctx context.Context, op string, a answer, out any) error {
	// A 429 is about this server's IP, not about this call, so it pauses the
	// host even if the caller is gone.
	if a.status == http.StatusTooManyRequests {
		return c.throttled(ctx, op, pauseAfter(a.retryAfter, time.Now()))
	}
	// A caller that gives up is not a failure of the source.
	if (a.cause != "" || a.transient()) && errors.Is(ctx.Err(), context.Canceled) {
		return ctx.Err()
	}

	status := "status " + strconv.Itoa(a.status)
	switch {
	case a.status == http.StatusForbidden:
		return c.refused(ctx, op)
	case a.cause != "":
		return c.failed(ctx, op, a.status, a.cause)
	case a.status == http.StatusOK:
		if json.Unmarshal(a.body, out) != nil {
			return c.failed(ctx, op, a.status, "unusable body")
		}
		c.succeeded(op)
		return nil
	case a.status >= 300 && a.status < 400, fromGateway(a.status):
		return c.failed(ctx, op, a.status, status)
	// A 401 is of the credentials of this server, so it is the same for every
	// request: without a pause, a token that expired would be sent for as long as
	// anyone asks. The other 4xx don't count, because odd input can cause them,
	// and nobody may switch an endpoint off on demand.
	case a.status >= http.StatusInternalServerError, a.status == http.StatusUnauthorized:
		_ = c.failed(ctx, op, a.status, status) // the caller gets the StatusError
	case a.status == http.StatusNotFound:
		c.succeeded(op) // the source answered: it has no such record
	default:
		c.warnFailed(ctx, op, status)
	}
	return &StatusError{Code: a.status, Body: a.body}
}
