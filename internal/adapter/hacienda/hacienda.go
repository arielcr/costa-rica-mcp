// Package hacienda reads the public API of the Ministry of Finance. An answer
// that isn't what the API documents is an error, never a guess at what it meant.
package hacienda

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

// Client asks Hacienda. It doesn't keep answers: internal/cache does that.
type Client struct {
	upstream *upstream.Client
}

// New makes a Client that sends its requests through c.
func New(c *upstream.Client) *Client {
	return &Client{upstream: c}
}

// searchOp is the one operation with words of the user, which Hacienda's
// firewall can dislike.
const searchOp = "cabys-search"

// Hint is what the upstream client of Hacienda adds to the message of a refusal
// or of a pause.
func Hint(op string, status int) string {
	if op == searchOp && status == http.StatusForbidden {
		return "In a search, simpler words may work"
	}
	return ""
}

// get is GetJSON without a StatusError: a status that reaches it means that the
// source failed. A caller for which a status means more has to look first.
func (c *Client) get(ctx context.Context, op, path string, q url.Values, out any) error {
	err := c.upstream.GetJSON(ctx, op, path, q, out)
	var status *upstream.StatusError
	if errors.As(err, &status) {
		return c.statusFailure(ctx, op, status)
	}
	return err
}

// statusFailure is for a status that nothing gives a meaning to. upstream has
// logged all of them but a 404, which can be an answer.
func (c *Client) statusFailure(ctx context.Context, op string, e *upstream.StatusError) *domain.Error {
	if e.Code == http.StatusNotFound {
		c.upstream.Discarded(ctx, op, upstream.Cause404(e.Body))
	}
	return unavailable(fmt.Sprintf("answered with an unexpected status (%d)", e.Code))
}

// unavailable says what Hacienda did instead of answering.
func unavailable(what string) *domain.Error {
	return &domain.Error{
		Kind:    domain.KindSourceUnavailable,
		Message: domain.Hacienda + " " + what + ". Try again later",
		Source:  domain.Hacienda,
	}
}

// incomplete is for an answer that was decoded but can't be trusted. It isn't
// counted towards a pause, because anyone could ask for the same bad record
// again and again. It doesn't ask to try again: the record itself is the
// problem, and each repeat costs a request.
func (c *Client) incomplete(ctx context.Context, op string) *domain.Error {
	c.upstream.Discarded(ctx, op, "incomplete answer")
	return &domain.Error{
		Kind: domain.KindSourceUnavailable,
		Message: domain.Hacienda + " answered with incomplete or unexpected data, so none of it is shown. " +
			"Trying again may not help. The data can be checked with Hacienda",
		Source: domain.Hacienda,
	}
}

func notFound(message string) *domain.Error {
	return &domain.Error{Kind: domain.KindNotFound, Message: message, Source: domain.Hacienda}
}

// decodeRecord decodes b into v, unless b is the envelope that Hacienda uses for
// errors, which can come with a 200. Failing while decoding makes the upstream
// client count it as a failure of the source.
func decodeRecord(b []byte, v any) error {
	var envelope struct{ Code, Status json.RawMessage }
	if err := json.Unmarshal(b, &envelope); err != nil {
		return err
	}
	if envelope.Code != nil && envelope.Status != nil {
		return errors.New("an error envelope instead of a record")
	}
	return json.Unmarshal(b, v)
}

// source describes an answer that just arrived. Its URL is the documentation,
// never the request, which can have an ID.
func source(reference string) domain.Source {
	return domain.Source{
		Name:        domain.Hacienda,
		Reference:   reference,
		URL:         "https://api.hacienda.go.cr/docs/",
		AsOfNote:    "The source doesn't publish a date",
		RetrievedAt: time.Now(),
	}
}
