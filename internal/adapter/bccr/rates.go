package bccr

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

// The indicators of the dollar, which table 1 holds together.
const (
	buyIndicator  = "317"
	sellIndicator = "318"
)

type tableRecord struct {
	OK   *bool `json:"estado"`
	Data []struct {
		Indicators []indicatorRecord `json:"indicadores"`
	} `json:"datos"`
}

type indicatorRecord struct {
	Code   string      `json:"codigoIndicador"`
	Series []dayRecord `json:"series"`
}

type dayRecord struct {
	Date  string          `json:"fecha"`
	Value json.RawMessage `json:"valorDatoPorPeriodo"` // as sent: a rate is never a float
}

// UnmarshalJSON refuses the answer that says it failed, which comes with a 200,
// so that the upstream client counts it as a failure of the source.
func (r *tableRecord) UnmarshalJSON(b []byte) error {
	type plain tableRecord // without this method
	if err := json.Unmarshal(b, (*plain)(r)); err != nil {
		return err
	}
	if r.OK != nil && !*r.OK {
		return errors.New("estado is false")
	}
	return nil
}

// Name returns the institution that answers.
func (c *Client) Name() string {
	return domain.BCCR
}

// Today returns the newest rates of the last 7 days, which are today's unless
// those aren't out yet.
func (c *Client) Today(ctx context.Context) (domain.Quote, error) {
	today := domain.DateOf(time.Now())
	// Tomorrow's rate is published in the afternoon. It is asked for, so that
	// an answer with it is the one expected, and then left out.
	quotes, err := c.rates(ctx, "rate-today", today.AddDays(-7), today.AddDays(1))
	if err != nil {
		return domain.Quote{}, err
	}
	for _, q := range slices.Backward(quotes) {
		if q.Sell.Date.Compare(today) <= 0 {
			return q, nil
		}
	}
	return domain.Quote{}, unavailable("has no rate for the last 7 days. Try again later")
}

// History returns the rates of the days from from to to, both included, in
// order. A day without both rates is left out.
func (c *Client) History(ctx context.Context, from, to domain.Date) ([]domain.Quote, error) {
	return c.rates(ctx, "rate-history", from, to)
}

func (c *Client) rates(ctx context.Context, op string, from, to domain.Date) ([]domain.Quote, error) {
	var r tableRecord
	q := url.Values{"fechaInicio": {queryDate(from)}, "fechaFin": {queryDate(to)}, "idioma": {"ES"}}
	if err := c.get(ctx, op, "/cuadro/1/series", q, &r); err != nil {
		return nil, err
	}
	// No rates is an empty list. A missing one is not.
	if r.OK == nil || r.Data == nil {
		return nil, incomplete()
	}

	// By indicator. Each one has to be there, even without a day.
	rates := map[string][]domain.Rate{}
	for _, table := range r.Data {
		for _, indicator := range table.Indicators {
			days, ok := indicator.rates()
			if !ok {
				return nil, incomplete()
			}
			rates[indicator.Code] = append(rates[indicator.Code], days...)
		}
	}
	buy, hasBuy := rates[buyIndicator]
	sell, hasSell := rates[sellIndicator]
	if len(r.Data) > 0 && (!hasBuy || !hasSell) {
		return nil, incomplete()
	}

	quotes, ok := domain.PairRates(buy, sell, from, to, source("BCCR reference exchange rate"))
	if !ok {
		return nil, incomplete()
	}
	return quotes, nil
}

// rates reads the days that have a value. A null is a day without one, and
// anything else that isn't a rate makes the whole answer doubtful.
func (r indicatorRecord) rates() ([]domain.Rate, bool) {
	if r.Series == nil {
		return nil, false
	}
	var rates []domain.Rate
	for _, day := range r.Series {
		date, err := domain.ParseDate(day.Date)
		if err != nil {
			return nil, false
		}
		if string(day.Value) == "null" {
			continue
		}
		value, ok := domain.ParseRate(day.Value)
		if !ok {
			return nil, false
		}
		rates = append(rates, domain.Rate{Value: value, Date: date})
	}
	return rates, true
}

// queryDate writes a date as the BCCR's parameters take it.
func queryDate(d domain.Date) string {
	return strings.ReplaceAll(d.String(), "-", "/")
}
