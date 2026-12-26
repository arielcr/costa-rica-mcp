// Package bccr reads the economic indicators of the Banco Central de Costa
// Rica. An answer that isn't what the BCCR publishes is an error, never a guess
// at what it meant.
package bccr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/upstream"
)

// Client asks the BCCR. It never sees the token: the upstream client sends it.
type Client struct {
	upstream *upstream.Client
}

// New makes a Client that sends its requests through c, which has to add the
// Authorization header.
func New(c *upstream.Client) *Client {
	return &Client{upstream: c}
}

// envelope is what every answer of the BCCR comes in.
type envelope[T any] struct {
	OK   *bool `json:"estado"`
	Data []T   `json:"datos"`
}

// UnmarshalJSON refuses the answer that says it failed, which comes with a 200,
// so that the upstream client counts it as a failure of the source.
func (e *envelope[T]) UnmarshalJSON(b []byte) error {
	type plain envelope[T] // without this method
	if err := json.Unmarshal(b, (*plain)(e)); err != nil {
		return err
	}
	if e.OK != nil && !*e.OK {
		return errors.New("estado is false")
	}
	return nil
}

// get is GetJSON without a StatusError, which gets its meaning here.
func (c *Client) get(ctx context.Context, op, path string, q url.Values, out any) error {
	err := c.upstream.GetJSON(ctx, op, path, q, out)
	var status *upstream.StatusError
	if errors.As(err, &status) {
		// upstream has logged every other status of these.
		if status.Code == http.StatusNotFound {
			c.upstream.Discarded(ctx, op, upstream.Cause404(status.Body))
		}
		return statusFailure(status.Code)
	}
	return err
}

// renewHint is what the user can do about a token that doesn't work.
const renewHint = "Check BCCR_TOKEN, and create a new token on the BCCR's site if it expired"

// Hint is for the upstream client of the BCCR. A pause lasts long enough to
// read, and without this the one thing that the user can fix would disappear for
// all of it.
func Hint(_ string, status int) string {
	// A token that the BCCR can't read gets a 500, and one that it refuses, a 401.
	switch status {
	case http.StatusUnauthorized, http.StatusInternalServerError:
		return renewHint
	}
	return ""
}

// statusFailure says what the user can do. The BCCR answers 500 to a token it
// can't read, so that status has two causes.
func statusFailure(code int) *domain.Error {
	switch code {
	case http.StatusUnauthorized:
		return unavailable("refused the request: the token is missing, invalid or expired. " + renewHint)
	case http.StatusInternalServerError:
		return unavailable("answered with status 500. It does that when the token is invalid, and also when " +
			"the service fails. " + renewHint + ". Otherwise try again later")
	}
	return unavailable(fmt.Sprintf("answered with an unexpected status (%d). Try again later", code))
}

// unavailable says what the BCCR did instead of answering.
func unavailable(what string) *domain.Error {
	return &domain.Error{
		Kind:    domain.KindSourceUnavailable,
		Message: domain.BCCR + " " + what,
		Source:  domain.BCCR,
	}
}

// incomplete is for an answer that was decoded but can't be trusted. It doesn't
// ask to try again: the answer itself is the problem.
func (c *Client) incomplete(ctx context.Context, op string) *domain.Error {
	c.upstream.Discarded(ctx, op, "incomplete answer")
	return unavailable("answered with incomplete or unexpected data, so none of it is shown. " +
		"Trying again may not help. The data can be checked with the BCCR")
}

// source describes an answer that just arrived.
func source(reference string) domain.Source {
	return domain.Source{
		Name:        domain.BCCR,
		Reference:   reference,
		URL:         "https://sdd.bccr.fi.cr/es/IndicadoresEconomicos/",
		RetrievedAt: time.Now(),
	}
}
