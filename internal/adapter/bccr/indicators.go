package bccr

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"slices"

	"github.com/shopspring/decimal"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

type series struct {
	code, name, unit, frequency string
}

// From the BCCR's catalog. A code reaches a path from here only.
var indicators = map[domain.Indicator]series{
	domain.TasaBasicaPasiva: {
		"423", "Tasa básica pasiva calculada por el BCCR", "percent", domain.Daily,
	},
	domain.TasaPoliticaMonetaria: {
		"3541", "Tasa política monetaria", "percent", domain.Daily,
	},
	domain.TasaEfectivaDolares: {
		"23698", "Tasa efectiva en dólares", "percent", domain.Daily,
	},
	domain.InflacionInteranual: {
		"98407", "Índice de Precios al Consumidor (IPC), (Junio 2026 = 100) variación interanual",
		"percent, year on year", domain.Monthly,
	},
}

// Indicator returns the values of i dated from from to to, both included.
func (c *Client) Indicator(ctx context.Context, i domain.Indicator, from, to domain.Date) (domain.Series, error) {
	s, known := indicators[i]
	if !known {
		return domain.Series{}, fmt.Errorf("unknown indicator %q", i)
	}
	var r envelope[indicatorRecord]
	q := url.Values{"fechaInicio": {queryDate(from)}, "fechaFin": {queryDate(to)}, "idioma": {"ES"}}
	if err := c.get(ctx, "indicator", "/indicadoresEconomicos/"+s.code+"/series", q, &r); err != nil {
		return domain.Series{}, err
	}
	// No values can be an empty list. A missing one is not.
	if r.OK == nil || r.Data == nil || len(r.Data) > 1 {
		return domain.Series{}, c.incomplete(ctx, "indicator")
	}
	var observations []domain.Observation
	if len(r.Data) == 1 {
		var ok bool
		if observations, ok = r.Data[0].observations(s, from, to); !ok {
			return domain.Series{}, c.incomplete(ctx, "indicator")
		}
	}
	return domain.Series{
		Indicator:    i,
		Name:         s.name,
		Unit:         s.unit,
		Frequency:    s.frequency,
		Observations: observations,
		Source:       source("BCCR economic indicator " + s.code),
	}, nil
}

// observations reads the days from from to to that have a value, in the order of
// their dates. A day out of that range is left out, not refused: the BCCR may
// send tomorrow's value of a daily series, and a month's value is dated on its
// last day, which can be after to. A daily series with days and none in the range
// is doubtful: the range was ignored.
func (r indicatorRecord) observations(s series, from, to domain.Date) ([]domain.Observation, bool) {
	if r.Code != s.code || r.Series == nil {
		return nil, false
	}
	var observations []domain.Observation
	seen := map[domain.Date]bool{}
	inRange := false
	for _, day := range r.Series {
		date, err := domain.ParseDate(day.Date)
		if err != nil || seen[date] {
			return nil, false
		}
		seen[date] = true
		if date.Compare(from) < 0 || date.Compare(to) > 0 {
			continue
		}
		inRange = true
		if string(day.Value) == "null" {
			continue
		}
		value, ok := parseValue(day.Value)
		if !ok {
			return nil, false
		}
		observations = append(observations, domain.Observation{Date: date, Value: value})
	}
	if s.frequency == domain.Daily && len(r.Series) > 0 && !inRange {
		return nil, false
	}
	slices.SortFunc(observations, func(a, b domain.Observation) int { return a.Date.Compare(b.Date) })
	return observations, true
}

// maxValueText is more than any value needs, such as -1.22677730.
const maxValueText = 24

// A JSON number without an exponent.
var valueFormat = regexp.MustCompile(`^-?\d+(\.\d+)?$`)

// parseValue reads a value from the raw text of a JSON number, so that it is
// never a float.
func parseValue(raw []byte) (decimal.Decimal, bool) {
	// Before the decimal library reads anything: a long number or a huge
	// exponent can take it seconds, or all the memory.
	if len(raw) > maxValueText || !valueFormat.Match(raw) {
		return decimal.Decimal{}, false
	}
	d, err := decimal.NewFromString(string(raw))
	return d, err == nil
}
