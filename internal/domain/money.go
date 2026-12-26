package domain

import (
	"cmp"
	"fmt"
	"regexp"
	"strings"

	"github.com/shopspring/decimal"
)

// Currency is a currency that amounts are converted between.
type Currency string

// The currencies.
const (
	USD Currency = "USD"
	CRC Currency = "CRC"
)

// moneyPlaces is the decimals of a converted amount, in both currencies.
const moneyPlaces = 2

// The 13 integers and 5 decimals of an amount in Hacienda's invoices.
var amountFormat = regexp.MustCompile(`^\d{1,13}(\.\d{1,5})?$`)

// ParseAmount reads an amount written as digits, with an optional decimal dot.
func ParseAmount(s string) (decimal.Decimal, error) {
	// Before the decimal library reads anything: an exponent such as
	// 1e999999999 can exhaust the memory.
	if !amountFormat.MatchString(s) {
		return decimal.Decimal{}, &Error{
			Kind: KindInvalidInput,
			Message: "invalid amount: write up to 13 digits, then optionally a dot and up to 5 decimals, " +
				"such as 1500.75. Don't use thousands separators, decimal commas, signs, exponents or currency symbols",
		}
	}
	if _, decimals, _ := strings.Cut(s, "."); len(decimals) == 3 {
		return decimal.Decimal{}, ambiguousAmount(s)
	}
	return decimal.NewFromString(s)
}

// ambiguousAmount rejects an amount with three decimals, such as 1.500, whose
// dot separates thousands for many people in Costa Rica. A guess would be off by
// a thousand, so both readings are given.
func ambiguousAmount(s string) *Error {
	// Without the zeros at the start, so that 0.500 reads as 500.
	thousands := cmp.Or(strings.TrimLeft(strings.Replace(s, ".", "", 1), "0"), "0")
	// The same value with two or four decimals, so that it can be sent again.
	decimals, zero := strings.CutSuffix(s, "0")
	if !zero {
		decimals += "0"
	}
	return &Error{
		Kind: KindInvalidInput,
		// The input passed the format, so it is short and safe to repeat.
		Message: fmt.Sprintf("ambiguous amount %s: it can mean %s or %s. Send the one that is meant, "+
			`as "%[2]s" or "%[3]s", and ask the user if it isn't clear`, s, thousands, decimals),
	}
}

// RoundMoney rounds an amount that needs no conversion the way a converted one
// is, so that a total is the sum of what the reader sees.
func RoundMoney(d decimal.Decimal) decimal.Decimal {
	return d.Round(moneyPlaces)
}

// ToCRC converts dollars to colones at a rate in colones per dollar, rounding
// once, half-up.
func ToCRC(usd, rate decimal.Decimal) decimal.Decimal {
	return usd.Mul(rate).Round(moneyPlaces)
}

// ToUSD converts colones to dollars at a rate in colones per dollar, rounding
// once, half-up. The rate must not be zero, or it panics: whoever reads rates
// from a source rejects a zero there.
func ToUSD(crc, rate decimal.Decimal) decimal.Decimal {
	// Not Div and then Round, which would round twice.
	return crc.DivRound(rate, moneyPlaces)
}

// FormatMoney writes an amount with 2 decimals and no separators, rounding
// half-up.
func FormatMoney(d decimal.Decimal) string {
	return d.StringFixed(moneyPlaces)
}
