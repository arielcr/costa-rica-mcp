package domain

import (
	"maps"
	"regexp"
	"slices"

	"github.com/shopspring/decimal"
)

// RateType says which of the two reference rates applies.
type RateType string

// The rate types.
const (
	Sell RateType = "sell" // venta, the one the law asks for in invoices
	Buy  RateType = "buy"  // compra
)

// Rate is the colones per dollar of one day. It is never rounded.
type Rate struct {
	Value decimal.Decimal
	Date  Date
}

// Quote is both rates from one source. Each has its own date, because Hacienda
// dates them separately.
type Quote struct {
	Buy, Sell Rate
	Source    Source
}

// Rate returns the rate of type t. It is the sell rate unless t is Buy.
func (q Quote) Rate(t RateType) Rate {
	if t == Buy {
		return q.Buy
	}
	return q.Sell
}

// maxRateText is more than any rate needs, such as the BCCR's 454.26000000.
const maxRateText = 16

// A JSON number without a sign or an exponent.
var rateFormat = regexp.MustCompile(`^\d+(\.\d+)?$`)

// ParseRate reads the colones per dollar from the raw text of a JSON number, so
// that it is never a float. It reports false unless the text is a positive
// number, written plainly.
func ParseRate(raw []byte) (decimal.Decimal, bool) {
	// The length and the form go first: a long number or a huge exponent can
	// take the decimal library seconds, or all the memory.
	if len(raw) > maxRateText || !rateFormat.Match(raw) {
		return decimal.Decimal{}, false
	}
	d, err := decimal.NewFromString(string(raw))
	// A rate of zero would convert every amount to nothing.
	if err != nil || !d.IsPositive() {
		return decimal.Decimal{}, false
	}
	return d, true
}

// NewQuote puts together the two rates of one source. The quote is as of their
// date, or of none if each has its own.
func NewQuote(buy, sell Rate, source Source) Quote {
	source.AsOf, source.AsOfNote = &buy.Date, ""
	if buy.Date != sell.Date {
		source.AsOf, source.AsOfNote = nil, "The buy and sell rates have different dates. Each one has its own"
	}
	return Quote{Buy: buy, Sell: sell, Source: source}
}

// PairRates makes the history of from to to, both included, out of what a source
// sent: a quote for each day that has both rates, in order. It reports false if
// the answer can't be trusted, because it has a day that wasn't asked for, or
// the same day with two different rates.
func PairRates(buy, sell []Rate, from, to Date, source Source) ([]Quote, bool) {
	buys, buysOK := byDay(buy, from, to)
	sells, sellsOK := byDay(sell, from, to)
	if !buysOK || !sellsOK {
		return nil, false
	}
	quotes := []Quote{}
	for _, day := range slices.SortedFunc(maps.Keys(buys), Date.Compare) {
		if s, both := sells[day]; both {
			quotes = append(quotes, NewQuote(buys[day], s, source))
		}
	}
	return quotes, true
}

func byDay(rates []Rate, from, to Date) (map[Date]Rate, bool) {
	days := make(map[Date]Rate, len(rates))
	for _, r := range rates {
		if r.Date.Compare(from) < 0 || r.Date.Compare(to) > 0 {
			return nil, false
		}
		if seen, found := days[r.Date]; found && !seen.Value.Equal(r.Value) {
			return nil, false
		}
		days[r.Date] = r
	}
	return days, true
}
