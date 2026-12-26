package domain

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseAmount(t *testing.T) {
	valid := []string{"0", "100", "1.5", "100.10", "1.1250", "1500.0000", "0.00001", "9999999999999.99999"}
	for _, in := range valid {
		t.Run(in, func(t *testing.T) {
			got, err := ParseAmount(in)
			require.NoError(t, err)
			assert.True(t, got.Equal(decimal.RequireFromString(in)), "got %s", got)
		})
	}

	invalid := []struct{ name, in string }{
		{"thousands comma", "1,000.50"},
		{"decimal comma", "1.000,50"},
		{"minus sign", "-5"},
		{"plus sign", "+5"},
		{"exponent", "1e3"},
		{"huge exponent", "1e999999999"},
		{"no integer part", ".5"},
		{"no decimals after the dot", "5."},
		{"currency symbol", "₡100"},
		{"trailing space", "100 "},
		{"trailing newline", "100\n"},
		{"14 integer digits", "10000000000000"},
		{"6 decimals", "1.000001"},
		{"non-ASCII digits", "１００"},
		{"empty", ""},
	}
	for _, tt := range invalid {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseAmount(tt.in)

			assert.Equal(t, KindInvalidInput, KindOf(err))
			// The whole message is fixed, so it can't repeat the input.
			assert.EqualError(t, err, "invalid amount: write up to 13 digits, then optionally a dot and up to 5 decimals, "+
				"such as 1500.75. Don't use thousands separators, decimal commas, signs, exponents or currency symbols")
			assert.True(t, got.IsZero())
		})
	}
}

// 1.500 is 1500 to many people and one and a half to a program.
func TestParseAmountWithThreeDecimals(t *testing.T) {
	tests := []struct{ name, in, whole, decimal string }{
		{"a thousands dot", "1.500", "1500", "1.50"},
		{"three real decimals", "12.345", "12345", "12.3450"},
		{"no doubt for a person", "0.500", "500", "0.50"},
		{"a zero after the dot", "0.050", "50", "0.05"},
		{"four integer digits", "1234.567", "1234567", "1234.5670"},
		{"all zeros", "0.000", "0", "0.00"},
		{"largest amount", "9999999999999.999", "9999999999999999", "9999999999999.9990"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseAmount(tt.in)

			assert.Equal(t, KindInvalidInput, KindOf(err))
			assert.EqualError(t, err, "ambiguous amount "+tt.in+": it can mean "+tt.whole+" or "+tt.decimal+
				`. Send the one that is meant, as "`+tt.whole+`" or "`+tt.decimal+`", and ask the user if it isn't clear`)
			assert.True(t, got.IsZero())
		})
	}
}

func TestToCRC(t *testing.T) {
	tests := []struct{ name, usd, rate, want string }{
		{"whole dollars", "100", "451.81", "45181.00"},
		{"cents", "100.10", "462.29", "46275.23"},
		{"zero", "0", "451.81", "0.00"},
		{"x.xx4", "1.004", "1", "1.00"},
		{"x.xx5 that a binary float rounds down", "1.005", "1", "1.01"},
		{"x.xx49999", "1.00499", "1", "1.00"},
		{"half after an odd digit is not banker's", "2.675", "1", "2.68"},
		{"half after an even digit", "2.665", "1", "2.67"},
		{"largest amount", "9999999999999.99999", "451.81", "4518100000000000.00"},
		{"largest amount rounds up", "9999999999999.99999", "1", "10000000000000.00"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ToCRC(decimal.RequireFromString(tt.usd), decimal.RequireFromString(tt.rate))

			// String, not FormatMoney, so that the rounding is ToCRC's own.
			assert.True(t, got.Equal(decimal.RequireFromString(tt.want)), "got %s, want %s", got, tt.want)
		})
	}
}

func TestToUSD(t *testing.T) {
	tests := []struct{ name, crc, rate, want string }{
		{"whole colones", "1000", "451.81", "2.21"},
		// 2.21498: rounded to 3 decimals and then to 2 it would be 2.22.
		{"rounds once", "1000.75", "451.81", "2.21"},
		{"zero", "0", "451.81", "0.00"},
		{"x.xx4", "1.004", "1", "1.00"},
		{"x.xx5", "1.005", "1", "1.01"},
		{"x.xx49999", "1.00499", "1", "1.00"},
		{"exact half of a division", "1", "8", "0.13"},
		// 0.00499999999999999999995: a quotient cut at 16 decimals would round up.
		{"just under a half, far down", "999999999999.99999", "200000000000000", "0.00"},
		{"largest amount", "9999999999999.99999", "1", "10000000000000.00"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ToUSD(decimal.RequireFromString(tt.crc), decimal.RequireFromString(tt.rate))

			assert.True(t, got.Equal(decimal.RequireFromString(tt.want)), "got %s, want %s", got, tt.want)
		})
	}
}

func TestRoundMoney(t *testing.T) {
	for in, want := range map[string]string{"1.005": "1.01", "2.675": "2.68", "1.00499": "1", "7": "7"} {
		got := RoundMoney(decimal.RequireFromString(in))

		assert.True(t, got.Equal(decimal.RequireFromString(want)), "%s gave %s", in, got)
	}
}

func TestFormatMoney(t *testing.T) {
	tests := []struct{ in, want string }{
		{"0", "0.00"},
		{"5", "5.00"},
		{"2.5", "2.50"},
		{"1234567.891", "1234567.89"},
		{"1.005", "1.01"},
		{"1e3", "1000.00"},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			assert.Equal(t, tt.want, FormatMoney(decimal.RequireFromString(tt.in)))
		})
	}
}
