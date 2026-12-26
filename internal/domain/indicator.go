package domain

import "github.com/shopspring/decimal"

// Indicator is one of the economic indicators that can be asked for. The list is
// short and fixed, so that nobody can ask for an arbitrary code.
type Indicator string

// The indicators.
const (
	TasaBasicaPasiva      Indicator = "tasa_basica_pasiva"
	TasaPoliticaMonetaria Indicator = "tasa_politica_monetaria"
	TasaEfectivaDolares   Indicator = "tasa_efectiva_dolares"
	InflacionInteranual   Indicator = "inflacion_interanual"
)

// MaxAge returns how many days before a date the latest value of i can be dated.
// An older one is never given as the latest: the BCCR changes the code when an
// index changes its base, and the former series keeps answering with old values.
func (i Indicator) MaxAge() int {
	// A month's value is published early the next month, so 75 days reach it.
	if i == InflacionInteranual {
		return 75
	}
	return 7
}

// How often a series has a value.
const (
	Daily   = "daily"
	Monthly = "monthly" // one value for each month, dated on its last day
)

// Observation is the value of an indicator on one date. It can be negative, and
// it is never rounded.
type Observation struct {
	Date  Date
	Value decimal.Decimal
}

// Series is the values of an indicator.
type Series struct {
	Indicator    Indicator
	Name         string // official, in Spanish
	Unit         string
	Frequency    string        // Daily or Monthly
	Observations []Observation // in the order of their dates
	Source       Source
}
