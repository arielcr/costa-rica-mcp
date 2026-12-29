package hacienda

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

const rateReference = "BCCR reference exchange rate, as published by Hacienda"

type todayRecord struct {
	Buy  sideRecord `json:"compra"`
	Sell sideRecord `json:"venta"`
}

type sideRecord struct {
	Date  string          `json:"fecha"`
	Value json.RawMessage `json:"valor"` // as sent: a rate is never a float
}

func (r *todayRecord) UnmarshalJSON(b []byte) error {
	type plain todayRecord // without this method
	return decodeRecord(b, (*plain)(r))
}

type dayRecord struct {
	Date string          `json:"fecha"`
	Buy  json.RawMessage `json:"compra"`
	Sell json.RawMessage `json:"venta"`
}

// Name returns the institution that answers.
func (c *Client) Name() string {
	return domain.Hacienda
}

// Today returns Hacienda's current rates. Their dates are the ones Hacienda
// gives, which don't have to be today's.
func (c *Client) Today(ctx context.Context) (domain.Quote, error) {
	var r todayRecord
	if err := c.get(ctx, "rate-today", "/indicadores/tc/dolar", nil, &r); err != nil {
		return domain.Quote{}, err
	}
	buy, buyOK := r.Buy.rate()
	sell, sellOK := r.Sell.rate()
	if !buyOK || !sellOK {
		return domain.Quote{}, c.incomplete(ctx, "rate-today")
	}
	return domain.NewQuote(buy, sell, source(rateReference)), nil
}

func (r sideRecord) rate() (domain.Rate, bool) {
	value, ok := domain.ParseRate(r.Value)
	date, err := domain.ParseDate(r.Date)
	return domain.Rate{Value: value, Date: date}, ok && err == nil
}

// History returns the rates of the days from from to to, both included, in
// order. Hacienda documents these parameters and not the answer.
func (c *Client) History(ctx context.Context, from, to domain.Date) ([]domain.Quote, error) {
	var records []dayRecord
	q := url.Values{"d": {from.String()}, "h": {to.String()}}
	if err := c.get(ctx, "rate-history", "/indicadores/tc/dolar/historico", q, &records); err != nil {
		return nil, historyFailure(err)
	}
	// No rates is an empty list. A null is not one.
	if records == nil {
		return nil, c.incomplete(ctx, "rate-history")
	}

	buys := make([]domain.Rate, len(records))
	sells := make([]domain.Rate, len(records))
	for i, r := range records {
		date, dateOK := historyDate(r.Date)
		buy, buyOK := domain.ParseRate(r.Buy)
		sell, sellOK := domain.ParseRate(r.Sell)
		if !dateOK || !buyOK || !sellOK {
			return nil, c.incomplete(ctx, "rate-history")
		}
		buys[i] = domain.Rate{Value: buy, Date: date}
		sells[i] = domain.Rate{Value: sell, Date: date}
	}

	quotes, ok := domain.PairRates(buys, sells, from, to, source(rateReference))
	if !ok {
		return nil, c.incomplete(ctx, "rate-history")
	}
	return quotes, nil
}

// historyFailure replaces the message and the time to try again, which are for
// a source that fails now and then. This endpoint has never answered, and a
// model that is told when to try again does it, at two requests each time. What
// failed is in the log.
func historyFailure(err error) error {
	if domain.KindOf(err) != domain.KindSourceUnavailable {
		return err
	}
	return &domain.Error{
		Kind: domain.KindSourceUnavailable,
		Message: domain.Hacienda + "'s exchange rate history isn't available right now. " +
			"The source failed, so this doesn't mean that the date has no rate. " +
			"Asking again soon, or for the same date another way, such as a range, would most likely fail too",
		Source: domain.Hacienda,
	}
}

// historyDate reads a date alone or at midnight. With another time of day it
// could be a moment in another zone, and so another day in Costa Rica.
func historyDate(s string) (domain.Date, bool) {
	date, err := domain.ParseDate(strings.TrimSuffix(s, " 00:00:00"))
	return date, err == nil
}
