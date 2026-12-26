package tools

import (
	"context"
	"fmt"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shopspring/decimal"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

// maxSeriesDays is the most days of a range of an indicator, both ends counted.
const maxSeriesDays = 366

// No series is asked for an older date: a source that fails on a strange year
// would be paused for everyone.
var oldestObservation = domain.Date{Year: 1900, Month: time.January, Day: 1}

// IndicatorSource gives the values of economic indicators.
type IndicatorSource interface {
	// Indicator returns the values of i dated from from to to, both included.
	Indicator(ctx context.Context, i domain.Indicator, from, to domain.Date) (domain.Series, error)
}

type getIndicatorInput struct {
	Indicator domain.Indicator `json:"indicator" jsonschema:"Which indicator"`
	Date      *string          `json:"date,omitempty" jsonschema:"One day, as YYYY-MM-DD: the latest value dated that day or before is given. Today in Costa Rica if omitted along with from and to. If the year isn't given, ask the user or say which year you used: never guess it silently"`
	From      *string          `json:"from,omitempty" jsonschema:"The first day of a range, as YYYY-MM-DD. Use it with to, and without date. If from or to comes without a year, ask the user or say which year you used"`
	To        *string          `json:"to,omitempty" jsonschema:"The last day of a range, as YYYY-MM-DD. Both ends are included, and a range has at most 366 days"`
}

type getIndicatorResult struct {
	Indicator     domain.Indicator `json:"indicator"`
	Name          string           `json:"name" jsonschema:"The official name, in Spanish"`
	Unit          string           `json:"unit"`
	Frequency     string           `json:"frequency" jsonschema:"daily or monthly"`
	RequestedDate *domain.Date     `json:"requested_date,omitempty" jsonschema:"The day asked for, absent for a range"`
	Values        []indicatorValue `json:"values" jsonschema:"In the order of their dates"`
	Note          string           `json:"note,omitempty" jsonschema:"Why the value isn't of the day or month asked, or why a range's values end early"`
	Source        domain.Source    `json:"source"`
}

type indicatorValue struct {
	Date   domain.Date     `json:"date" jsonschema:"The day the value is dated"`
	Value  decimal.Decimal `json:"value" jsonschema:"As published, never rounded. It can be negative"`
	Period string          `json:"period,omitempty" jsonschema:"The month of a monthly value, as YYYY-MM"`
}

// GetIndicator is the get_indicator tool.
func GetIndicator(s IndicatorSource, now func() time.Time) Tool {
	return define(&mcp.Tool{
		Name:  "get_indicator",
		Title: "Get a key economic indicator of Costa Rica",
		Description: "Gets an economic indicator from Costa Rica's central bank (Banco Central de Costa Rica, BCCR): " +
			"tasa_basica_pasiva (tasa básica pasiva, TBP), " +
			"tasa_politica_monetaria (tasa de política monetaria, TPM), " +
			"tasa_efectiva_dolares (tasa efectiva en dólares, TED, an interest rate and not the exchange rate) " +
			"or inflacion_interanual (inflación interanual, from the consumer price index, IPC). " +
			"The first three are interest rates, in percent, with a value for every day. Inflation is the change over twelve months, in percent, " +
			"with one value for each month, dated on its last day: for a month's value, ask for its last day. " +
			"Ask without dates for the latest value, with date for the latest one up to that day, " +
			"or with from and to for the values of a range of up to 366 days. " +
			"If the value isn't of the day or month asked, or the values of a range end long before its last day, " +
			"note says so: tell the user. " +
			"Values are as published: round them for the user if that helps. " +
			"For the exchange rate of the dollar, use get_exchange_rate.",
	}, func(ctx context.Context, in getIndicatorInput) (getIndicatorResult, error) {
		if err := checkDateArguments(in.Date, in.From, in.To); err != nil {
			return getIndicatorResult{}, err
		}
		today := domain.DateOf(now())
		if in.From != nil {
			return indicatorOfRange(ctx, s, in.Indicator, *in.From, *in.To, today)
		}
		return indicatorOfDay(ctx, s, in.Indicator, in.Date, today)
	})
}

// observationDate reads a date that a series can be asked for.
func observationDate(text string, today domain.Date) (domain.Date, error) {
	d, err := domain.ParseDate(text)
	switch {
	case err != nil:
		return d, err
	case d.Compare(today) > 0:
		return d, invalidInput(fmt.Sprintf("invalid date %s: it is after today, which is %s in Costa Rica", d, today))
	case d.Compare(oldestObservation) < 0:
		return d, invalidInput(fmt.Sprintf("invalid date %s: there are no values before %s", d, oldestObservation))
	}
	return d, nil
}

func indicatorOfDay(
	ctx context.Context, s IndicatorSource, i domain.Indicator, date *string, today domain.Date,
) (getIndicatorResult, error) {
	d := today
	if date != nil {
		var err error
		if d, err = observationDate(*date, today); err != nil {
			return getIndicatorResult{}, err
		}
	}
	age := i.MaxAge()
	from := d.AddDays(-age)
	if from.Compare(oldestObservation) < 0 {
		from = oldestObservation
	}
	series, err := s.Indicator(ctx, i, from, d)
	if err != nil {
		return getIndicatorResult{}, err
	}
	if len(series.Observations) == 0 {
		return getIndicatorResult{}, noValue(series, fmt.Sprintf("in the %d days up to %s. "+
			"The BCCR may have replaced the series, so don't give an older value as the current one", age, d))
	}
	latest := series.Observations[len(series.Observations)-1]
	result := newIndicatorResult(series, []domain.Observation{latest})
	result.RequestedDate = &d
	result.Note = olderNote(series.Frequency, d, latest.Date, today)
	return result, nil
}

func indicatorOfRange(
	ctx context.Context, s IndicatorSource, i domain.Indicator, first, last string, today domain.Date,
) (getIndicatorResult, error) {
	from, err := observationDate(first, today)
	if err != nil {
		return getIndicatorResult{}, err
	}
	to, err := observationDate(last, today)
	if err != nil {
		return getIndicatorResult{}, err
	}
	if from.Compare(to) > 0 {
		return getIndicatorResult{}, invalidInput(fmt.Sprintf("invalid range: from (%s) is after to (%s)", from, to))
	}
	if days := from.DaysUntil(to) + 1; days > maxSeriesDays {
		return getIndicatorResult{}, invalidInput(fmt.Sprintf(
			"invalid range: it has %d days, and the most is %d, both ends included. Ask for it in parts", days, maxSeriesDays))
	}
	series, err := s.Indicator(ctx, i, from, to)
	if err != nil {
		return getIndicatorResult{}, err
	}
	if len(series.Observations) == 0 {
		why := fmt.Sprintf("for any day from %s to %s", from, to)
		if series.Frequency == domain.Monthly {
			why += ". A month's value is dated on its last day"
		}
		return getIndicatorResult{}, noValue(series, why)
	}
	result := newIndicatorResult(series, series.Observations)
	// A replaced series stops, and the values would seem to reach to.
	latest := series.Observations[len(series.Observations)-1].Date
	if age := i.MaxAge(); latest.DaysUntil(to) > age {
		result.Note = fmt.Sprintf("The latest value found in this range is dated %s, more than %d days before %s. "+
			"The BCCR may have replaced the series", latest, age, to)
	}
	return result, nil
}

// noValue says that the source answered without a value, and where.
func noValue(series domain.Series, where string) *domain.Error {
	return &domain.Error{
		Kind:    domain.KindNotFound,
		Message: "no value of " + string(series.Indicator) + " was found " + where,
		Source:  series.Source.Name,
	}
}

func newIndicatorResult(series domain.Series, observations []domain.Observation) getIndicatorResult {
	result := getIndicatorResult{
		Indicator: series.Indicator,
		Name:      series.Name,
		Unit:      series.Unit,
		Frequency: series.Frequency,
		Values:    make([]indicatorValue, len(observations)),
		Source:    series.Source, // a copy: the series can be a cached one
	}
	for i, o := range observations {
		result.Values[i] = indicatorValue{Date: o.Date, Value: o.Value}
		if series.Frequency == domain.Monthly {
			result.Values[i].Period = month(o.Date)
		}
	}
	result.Source.AsOf, result.Source.AsOfNote = &result.Values[0].Date, ""
	if len(observations) > 1 {
		result.Source.AsOf, result.Source.AsOfNote = nil, "Each value has its own date"
	}
	return result
}

// olderNote says that a value isn't of the day asked, or of its month, and of
// which one it is. It says what was found: a source can be late.
func olderNote(frequency string, asked, found, today domain.Date) string {
	if frequency != domain.Monthly {
		if found == asked {
			return ""
		}
		return fmt.Sprintf("No value dated %s was found. This is the latest one up to that day, dated %s", asked, found)
	}
	if month(found) == month(asked) {
		return ""
	}
	note := fmt.Sprintf("No value for %s was found up to %s. This is the latest one up to that day, for %s",
		month(asked), asked, month(found))
	// The value of the month asked may exist, dated after the day asked.
	end := domain.Date{Year: asked.Year, Month: asked.Month, Day: 1}.AddDays(31)
	end = end.AddDays(-end.Day)
	if end != asked && end.Compare(today) <= 0 {
		note += fmt.Sprintf(". A month's value is dated on its last day: ask for %s to see if there is one", end)
	}
	return note
}

// month writes the month of d as YYYY-MM.
func month(d domain.Date) string {
	return d.String()[:len("2006-01")]
}
