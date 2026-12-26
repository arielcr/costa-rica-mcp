package domain

import "github.com/shopspring/decimal"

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
