package domain

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
)

func TestQuoteRate(t *testing.T) {
	// Each rate has its own date.
	q := Quote{
		Buy:  Rate{Value: decimal.RequireFromString("445.10"), Date: Date{2026, time.March, 13}},
		Sell: Rate{Value: decimal.RequireFromString("451.81"), Date: Date{2026, time.March, 16}},
	}
	assert.Equal(t, q.Buy, q.Rate(Buy))
	assert.Equal(t, q.Sell, q.Rate(Sell))
	// A type left out must never quietly become the buy rate.
	assert.Equal(t, q.Sell, q.Rate(""))
}
