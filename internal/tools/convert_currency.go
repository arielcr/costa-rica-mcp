package tools

import (
	"cmp"
	"context"
	"log/slog"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shopspring/decimal"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/rates"
)

const (
	maxItems = 100
	maxRef   = 64 // characters
)

type convertCurrencyInput struct {
	To       domain.Currency `json:"to" jsonschema:"The currency to convert every item to"`
	RateType domain.RateType `json:"rate_type,omitempty" jsonschema:"sell (venta), the default and the one the VAT law asks for in invoices, or buy (compra). It applies in both directions"`
	Items    []convertItem   `json:"items" jsonschema:"From 1 to 100 amounts. amount: a string, not a number, of up to 13 digits, then optionally a dot and up to 5 decimals, such as 1500.75, with no thousands separators, decimal commas, signs or symbols. The dot is always the decimal point, and 1.500,75 is 1500.75. Exactly three decimals are rejected, because 1.500 can mean 1500. currency: USD or CRC. date: YYYY-MM-DD. ref: up to 64 characters"`
}

// convertItem has nothing required, and takes a null, so that a wrong item fails
// alone. The schema can't check it without failing the whole call.
type convertItem struct {
	Amount   Amount  `json:"amount,omitempty" jsonschema:"Required. A string of digits, not a number. A dot is always the decimal point, never a thousands separator, so remove any thousands separator from a written amount. Exactly three decimals are rejected, because 1.500 can mean 1500"`
	Currency *string `json:"currency,omitempty" jsonschema:"Required. The currency of the amount: USD or CRC"`
	Date     *string `json:"date,omitempty" jsonschema:"The date whose rate applies, as YYYY-MM-DD. Today in Costa Rica if omitted. For an invoice (factura), Article 15 of the Ley del IVA asks for the date of the taxable event (hecho generador), which may not be the day of the invoice. If the year isn't given, ask the user or say which year you used: never guess it silently"`
	Ref      *string `json:"ref,omitempty" jsonschema:"Your own label for the item, such as an invoice number, returned as is. At most 64 characters"`
}

type convertCurrencyResult struct {
	To             domain.Currency `json:"to"`
	RateType       domain.RateType `json:"rate_type" jsonschema:"The rate that was applied"`
	Items          []convertedItem `json:"items" jsonschema:"One for each item, in the same order"`
	Total          *string         `json:"total" jsonschema:"The sum of the converted items, in the currency to. It leaves out the failed ones, and is null if all failed"`
	ConvertedItems int             `json:"converted_items"`
	FailedItems    int             `json:"failed_items" jsonschema:"Items that the total leaves out"`
	Sources        citations       `json:"sources"`
}

type convertedItem struct {
	Ref           *string          `json:"ref,omitempty"`
	Amount        string           `json:"amount,omitempty"`
	Currency      domain.Currency  `json:"currency,omitempty"`
	Converted     string           `json:"converted,omitempty" jsonschema:"In the currency to, rounded to 2 decimals"`
	Rate          *decimal.Decimal `json:"rate,omitempty" jsonschema:"Colones (CRC) per US dollar, never rounded. Absent if the item was already in the currency to"`
	RequestedDate *domain.Date     `json:"requested_date,omitempty"`
	RateDate      *domain.Date     `json:"rate_date,omitempty" jsonschema:"The day the rate is of"`
	Note          string           `json:"note,omitempty" jsonschema:"Why the rate's date isn't the requested one"`
	Source        string           `json:"source,omitempty" jsonschema:"The institution, described in sources"`
	Error         *errorBody       `json:"error,omitempty" jsonschema:"Why the item wasn't converted"`
}

// ConvertCurrency is the convert_currency tool.
func ConvertCurrency(s RateService, now func() time.Time) Tool {
	def := &mcp.Tool{
		Name:  "convert_currency",
		Title: "Convert amounts between US dollars and colones",
		Description: "Converts amounts between US dollars (USD) and Costa Rican colones (CRC) " +
			"with the official reference exchange rate (tipo de cambio de referencia) of Costa Rica's " +
			"central bank (BCCR), each amount with its own currency and date. " +
			"Send up to 100 amounts in one call instead of one call for each, " +
			"for example all the invoices (facturas) of a month. " +
			"rate_type is sell (venta) by default: Article 15 of the Ley del IVA asks for it in invoices, " +
			"at the date of the taxable event (hecho generador), which may not be the day of the invoice. " +
			"Use buy (compra) only if the user asks for it. " +
			"An amount already in the target currency passes through unchanged and counts in the total. " +
			"An item that can't be converted has an error and doesn't stop the others: " +
			"the total leaves it out, and failed_items says how many, so tell the user which ones failed. " +
			"A past date without a rate is an error. Only today can use an earlier day's rate, " +
			"and then note and rate_date say so: tell the user. " +
			"It isn't the rate of a bank's window (ventanilla), and there is no other currency.",
	}
	return defineLogging(def, func(log *slog.Logger) func(context.Context, convertCurrencyInput) (convertCurrencyResult, error) {
		return func(ctx context.Context, in convertCurrencyInput) (convertCurrencyResult, error) {
			if n := len(in.Items); n < 1 || n > maxItems {
				return convertCurrencyResult{}, invalidInput("items needs from 1 to 100 amounts. Split a longer list into several calls")
			}
			rateType := cmp.Or(in.RateType, domain.Sell)
			today := domain.DateOf(now())

			result := convertCurrencyResult{
				To: in.To, RateType: rateType, Items: make([]convertedItem, len(in.Items)), Sources: citations{},
			}
			failures := make([]error, len(in.Items))
			var valid []rates.Item
			var positions []int // of each valid item in the call
			for i, raw := range in.Items {
				item, err := raw.read(&result.Items[i], today)
				if err != nil {
					failures[i] = err
					continue
				}
				valid, positions = append(valid, item), append(positions, i)
			}

			converted, err := s.Convert(ctx, valid, in.To, rateType)
			if err != nil {
				return convertCurrencyResult{}, err
			}
			total := decimal.Zero
			for k, c := range converted {
				i := positions[k]
				if c.Err != nil {
					failures[i] = c.Err
					continue
				}
				out := &result.Items[i]
				out.Converted = domain.FormatMoney(c.Amount)
				total = total.Add(c.Amount)
				if c.Applied == nil {
					continue
				}
				rate := c.Applied.Quote.Rate(rateType)
				out.Rate, out.RateDate, out.Note = &rate.Value, &rate.Date, c.Applied.Note
				out.Source = result.Sources.cite(c.Applied.Quote.Source, rate.Date)
			}
			return finishConversion(ctx, log, def.Name, result, total, failures)
		}
	})
}

// read checks an item, in one order, and writes in out what is valid. What isn't
// valid is not written: it can be long or hold anything.
func (in convertItem) read(out *convertedItem, today domain.Date) (rates.Item, error) {
	if in.Ref != nil {
		if utf8.RuneCountInString(*in.Ref) > maxRef {
			return rates.Item{}, invalidInput("invalid ref: it has at most 64 characters")
		}
		out.Ref = in.Ref
	}
	// Never converted: the SDK has already rewritten a whole one, so 85.000 is
	// 85 by now.
	if in.Amount.number {
		return rates.Item{}, invalidInput("send the amount as text, in quotes, with only digits and a dot " +
			`for decimals, such as "1500.75": a number can lose its zeros on the way`)
	}
	amount, err := domain.ParseAmount(in.Amount.text)
	if err != nil {
		return rates.Item{}, err
	}
	out.Amount = in.Amount.text

	var currency domain.Currency
	if in.Currency != nil {
		currency = domain.Currency(*in.Currency)
	}
	if currency != domain.USD && currency != domain.CRC {
		return rates.Item{}, invalidInput("invalid currency: write USD or CRC")
	}
	out.Currency = currency

	date := today
	if in.Date != nil {
		if date, err = domain.ParseDate(*in.Date); err != nil {
			return rates.Item{}, err
		}
	}
	out.RequestedDate = &date
	return rates.Item{Amount: amount, Currency: currency, Date: date}, nil
}

// finishConversion writes the errors and the total. A batch in which every item
// failed is an error of the kind they share, or of invalid_input.
func finishConversion(
	ctx context.Context, log *slog.Logger, tool string,
	result convertCurrencyResult, total decimal.Decimal, failures []error,
) (convertCurrencyResult, error) {
	var kinds []domain.ErrorKind
	var bug error
	for i, err := range failures {
		if err == nil {
			result.ConvertedItems++
			continue
		}
		e := asDomainError(ctx, err)
		if e.Kind == domain.KindInternal {
			bug, e = err, InternalError()
		}
		body := newErrorBody(e)
		result.Items[i].Error = &body
		kinds = append(kinds, e.Kind)
	}
	// One bug can fail many items, and one line of the log is enough.
	if bug != nil {
		logBug(ctx, log, tool, bug)
	}
	result.FailedItems = len(kinds)

	if result.ConvertedItems > 0 {
		sum := domain.FormatMoney(total)
		result.Total = &sum
		return result, nil
	}
	kind := domain.KindInvalidInput
	if shared := slices.Compact(kinds); len(shared) == 1 {
		kind = shared[0]
	}
	return result, &failedResult{&domain.Error{Kind: kind, Message: "every item failed"}}
}
