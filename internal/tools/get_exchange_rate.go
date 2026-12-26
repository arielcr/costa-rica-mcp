package tools

import (
	"context"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shopspring/decimal"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

type getExchangeRateInput struct {
	Date *string `json:"date,omitempty" jsonschema:"One day, as YYYY-MM-DD. Today in Costa Rica if omitted along with from and to. For an invoice (factura), Article 15 of the Ley del IVA asks for the rate in force at the taxable event (hecho generador), which may not be the day of the invoice. If the year isn't given, ask the user or say which year you used: never guess it silently"`
	From *string `json:"from,omitempty" jsonschema:"The first day of a range, as YYYY-MM-DD. Use it with to, and without date. If from or to comes without a year, ask the user or say which year you used"`
	To   *string `json:"to,omitempty" jsonschema:"The last day of a range, as YYYY-MM-DD. Both ends are included, and a range has at most 92 days"`
}

type getExchangeRateResult struct {
	Rates        []dayRates    `json:"rates" jsonschema:"In the order of their dates"`
	MissingDates []domain.Date `json:"missing_dates" jsonschema:"Days of the range for which no rate was found"`
	Sources      citations     `json:"sources"`
}

type dayRates struct {
	RequestedDate domain.Date `json:"requested_date"`
	Buy           datedRate   `json:"buy" jsonschema:"compra"`
	Sell          datedRate   `json:"sell" jsonschema:"venta, the one the VAT law asks for in invoices"`
	Note          string      `json:"note,omitempty" jsonschema:"Why a rate's date isn't the requested one"`
	Source        string      `json:"source" jsonschema:"The institution, described in sources"`
}

type datedRate struct {
	Rate decimal.Decimal `json:"rate" jsonschema:"Colones (CRC) per US dollar, never rounded"`
	Date domain.Date     `json:"date" jsonschema:"The day the rate is of"`
}

// GetExchangeRate is the get_exchange_rate tool.
func GetExchangeRate(s RateService, now func() time.Time) Tool {
	return define(&mcp.Tool{
		Name:  "get_exchange_rate",
		Title: "Get Costa Rica's official exchange rate of the US dollar",
		Description: "Gets the official reference exchange rate (tipo de cambio de referencia) of the US dollar " +
			"in colones from Costa Rica's central bank (Banco Central de Costa Rica, BCCR): " +
			"buy (compra) and sell (venta), each with its date. " +
			"Ask without arguments for today's, with date for one day, or with from and to for a range " +
			"of up to 92 days. " +
			"It isn't the rate of a bank's window (ventanilla), and there is no other currency. " +
			"Weekends and holidays (fines de semana y feriados) have their own rate, " +
			"so ask for a date as it is, without moving it to a business day. " +
			"If you ask for today alone and its rate can't be found yet, the latest one found is given and note says so. " +
			"If a single past date has no rate, the error says which ones are close: " +
			"let the user choose, and don't use one as if it were that day's. " +
			"In a range, missing_dates lists the days without a rate, today included if its rate can't be found yet. " +
			"To convert amounts, such as those of invoices (facturas), use convert_currency.",
	}, func(ctx context.Context, in getExchangeRateInput) (getExchangeRateResult, error) {
		switch {
		case in.Date != nil && (in.From != nil || in.To != nil):
			return getExchangeRateResult{}, invalidInput("use date for one day, or from and to for a range, not both")
		case (in.From == nil) != (in.To == nil):
			return getExchangeRateResult{}, invalidInput("a range needs both from and to. For one day, use date")
		case in.From != nil:
			return ratesOfRange(ctx, s, *in.From, *in.To)
		}
		return ratesOfDay(ctx, s, in.Date, domain.DateOf(now()))
	})
}

func ratesOfDay(ctx context.Context, s RateService, date *string, today domain.Date) (getExchangeRateResult, error) {
	d := today
	if date != nil {
		var err error
		if d, err = domain.ParseDate(*date); err != nil {
			return getExchangeRateResult{}, err
		}
	}
	applied, err := s.On(ctx, d)
	if err != nil {
		return getExchangeRateResult{}, err
	}
	result := getExchangeRateResult{MissingDates: []domain.Date{}}
	result.add(applied.Requested, applied.Quote, applied.Note)
	return result, nil
}

func ratesOfRange(ctx context.Context, s RateService, first, last string) (getExchangeRateResult, error) {
	from, err := domain.ParseDate(first)
	if err != nil {
		return getExchangeRateResult{}, err
	}
	to, err := domain.ParseDate(last)
	if err != nil {
		return getExchangeRateResult{}, err
	}
	quotes, err := s.Range(ctx, from, to)
	if err != nil {
		return getExchangeRateResult{}, err
	}
	// A result has to name its source, and without a single rate there is none.
	if len(quotes) == 0 {
		return getExchangeRateResult{}, &domain.Error{
			Kind: domain.KindNotFound,
			Message: "no rate was found for any day from " + from.String() + " to " + to.String() +
				". Ask for one of them with date to learn which published rates are close",
		}
	}

	result := getExchangeRateResult{MissingDates: []domain.Date{}}
	for d := from; d.Compare(to) <= 0; d = d.AddDays(1) {
		// The quotes are in order, one for each day that has a rate.
		if len(quotes) > 0 && quotes[0].Sell.Date == d {
			result.add(d, quotes[0], "")
			quotes = quotes[1:]
			continue
		}
		result.MissingDates = append(result.MissingDates, d)
	}
	return result, nil
}

func (r *getExchangeRateResult) add(requested domain.Date, q domain.Quote, note string) {
	r.Rates = append(r.Rates, dayRates{
		RequestedDate: requested,
		Buy:           datedRate{q.Buy.Value, q.Buy.Date},
		Sell:          datedRate{q.Sell.Value, q.Sell.Date},
		Note:          note,
		Source:        r.Sources.cite(q.Source, q.Buy.Date, q.Sell.Date),
	})
}
