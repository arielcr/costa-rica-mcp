package domain

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
)

// The currencies and the kinds of rate are part of what a client sends.
func TestCurrenciesAndRateTypes(t *testing.T) {
	assert.Equal(t, []Currency{"USD", "CRC"}, []Currency{USD, CRC})
	assert.Equal(t, []RateType{"sell", "buy"}, []RateType{Sell, Buy})
}

func TestQuoteRate(t *testing.T) {
	// Each rate has its own date.
	q := Quote{
		Buy:  Rate{Value: decimal.RequireFromString("445.10"), Date: Date{2026, time.March, 13}},
		Sell: Rate{Value: decimal.RequireFromString("451.81"), Date: Date{2026, time.March, 16}},
	}
	assert.Equal(t, q.Buy, q.Rate(Buy))
	assert.Equal(t, q.Sell, q.Rate(Sell))
}
