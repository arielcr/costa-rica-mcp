package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIndicatorMaxAge(t *testing.T) {
	for indicator, want := range map[Indicator]int{
		TasaBasicaPasiva:      7,
		TasaPoliticaMonetaria: 7,
		TasaEfectivaDolares:   7,
		InflacionInteranual:   75,
	} {
		assert.Equal(t, want, indicator.MaxAge(), indicator)
	}
}
