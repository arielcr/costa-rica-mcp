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
