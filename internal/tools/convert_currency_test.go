package tools_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/rates"
	"github.com/arielcr/costa-rica-mcp/internal/server"
	"github.com/arielcr/costa-rica-mcp/internal/tools"
)

// convert calls convert_currency with the arguments written as a model writes
// them, and returns the result and the server's log.
func convert(t *testing.T, s tools.RateService, args string) (*mcp.CallToolResult, string) {
	t.Helper()
	cs, log := connect(t, tools.ConvertCurrency(s, clock))
	res := call(t, cs, "convert_currency", json.RawMessage(args))
	return res, log.String()
}

// number is what a count decodes to, without naming its type.
func number(t *testing.T, s string) any {
	t.Helper()
	var n any
	require.NoError(t, json.Unmarshal([]byte(s), &n))
	return n
}

// decoded is the JSON that the model reads, which is also the structured one.
func decoded(t *testing.T, res *mcp.CallToolResult) map[string]any {
	t.Helper()
	var got map[string]any
	require.NoError(t, json.Unmarshal([]byte(text(t, res)), &got), text(t, res))
	structured, err := json.Marshal(res.StructuredContent)
	require.NoError(t, err)
	assert.JSONEq(t, text(t, res), string(structured))
	return got
}

func today(t *testing.T) *rates.Service {
	t.Helper()
	return serviceOf([]rateSource{hacienda(t)})
}

func TestConvertCurrency(t *testing.T) {
	tests := map[string]struct{ args, rateType, rate, want string }{
		"sell by default": {
			`{"to":"CRC","items":[{"amount":"100","currency":"USD","date":"2026-12-25"}]}`, "sell", "451.81", "45181.00",
		},
		"sell": {
			`{"to":"CRC","rate_type":"sell","items":[{"amount":"100","currency":"USD"}]}`, "sell", "451.81", "45181.00",
		},
		"buy": {
			`{"to":"CRC","rate_type":"buy","items":[{"amount":"100","currency":"USD","date":null,"ref":null}]}`,
			"buy", "444.6", "44460.00",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			res, _ := convert(t, today(t), tt.args)

			require.False(t, res.IsError, text(t, res))
			assert.Equal(t, map[string]any{
				"to":        "CRC",
				"rate_type": tt.rateType,
				"items": []any{map[string]any{
					"amount": "100", "currency": "USD", "converted": tt.want, "rate": tt.rate,
					"requested_date": "2026-12-25", "rate_date": "2026-12-25", "source": domain.Hacienda,
				}},
				"total":           tt.want,
				"converted_items": number(t, "1"),
				"failed_items":    number(t, "0"),
				"sources":         []any{cited(domain.Hacienda, "2026-12-25", "09")},
			}, decoded(t, res))
		})
	}
}

// An amount converted at an earlier day's rate has to show it, with the date of
// the rate that was applied: buy and sell can each have their own.
func TestConvertCurrencyWithAnEarlierDaysRate(t *testing.T) {
	source := hacienda(t)
	source.today.Buy.Date, source.today.Sell.Date = day(t, "2026-12-23"), day(t, "2026-12-22")
	const note = "Today's buy and sell rates (2026-12-25) couldn't both be found yet. The latest found has " +
		"a buy rate of 444.6, dated 2026-12-23, and a sell rate of 451.81, dated 2026-12-22"

	for rateType, want := range map[string]struct{ rate, converted, date string }{
		"sell": {"451.81", "45181.00", "2026-12-22"},
		"buy":  {"444.6", "44460.00", "2026-12-23"},
	} {
		t.Run(rateType, func(t *testing.T) {
			res, _ := convert(t, serviceOf([]rateSource{source}),
				`{"to":"CRC","rate_type":"`+rateType+`","items":[{"amount":"100","currency":"USD"}]}`)

			got := decoded(t, res)
			assert.Equal(t, []any{map[string]any{
				"amount": "100", "currency": "USD", "converted": want.converted, "rate": want.rate,
				"requested_date": "2026-12-25", "rate_date": want.date, "note": note, "source": domain.Hacienda,
			}}, got["items"])
			assert.Equal(t, []any{cited(domain.Hacienda, want.date, "09")}, got["sources"])
		})
	}
}

// Items already in the target currency pass through, and count in the total.
func TestConvertCurrencyMixedList(t *testing.T) {
	res, _ := convert(t, today(t), `{"to":"CRC","items":[
		{"amount":"100","currency":"USD","date":"2026-12-23","ref":"F-1"},
		{"amount":"10.50","currency":"USD","date":"2026-12-22","ref":"F-1"},
		{"amount":"1000.0050","currency":"CRC","date":"2026-12-24","ref":""}]}`)

	require.False(t, res.IsError, text(t, res))
	got := decoded(t, res)
	assert.Equal(t, []any{
		map[string]any{
			"ref": "F-1", "amount": "100", "currency": "USD", "converted": "45200.00", "rate": "452",
			"requested_date": "2026-12-23", "rate_date": "2026-12-23", "source": domain.Hacienda,
		},
		map[string]any{
			"ref": "F-1", "amount": "10.50", "currency": "USD", "converted": "4756.50", "rate": "453",
			"requested_date": "2026-12-22", "rate_date": "2026-12-22", "source": domain.Hacienda,
		},
		// No rate, so no date of one and no source. The 24th, which has no
		// rate, isn't asked for.
		map[string]any{
			"ref": "", "amount": "1000.0050", "currency": "CRC", "converted": "1000.01",
			"requested_date": "2026-12-24",
		},
	}, got["items"])
	assert.Equal(t, "50956.51", got["total"])
	// Two dates, and the oldest of their two answers.
	assert.Equal(t, []any{cited(domain.Hacienda, nil, "08")}, got["sources"])
}

func TestConvertCurrencyToDollars(t *testing.T) {
	res, _ := convert(t, today(t), `{"to":"USD","items":[{"amount":"1000","currency":"CRC"},{"amount":"2","currency":"USD"}]}`)

	got := decoded(t, res)
	assert.Equal(t, "2.21", got["items"].([]any)[0].(map[string]any)["converted"])
	assert.Equal(t, "4.21", got["total"])
}

func TestConvertCurrencyWithoutARate(t *testing.T) {
	res, _ := convert(t, today(t), `{"to":"CRC","items":[{"amount":"5","currency":"CRC"}]}`)

	got := decoded(t, res)
	assert.Equal(t, "5.00", got["total"])
	assert.Equal(t, []any{}, got["sources"])
}

// One bad item doesn't discard the rest.
func TestConvertCurrencyBadItem(t *testing.T) {
	long := strings.Repeat("x", 65)
	tests := map[string]struct {
		item string
		want map[string]any // without the error
		kind string
		says string
	}{
		"a wrong date": {
			`{"amount":"1","currency":"USD","date":"03/04/2026","ref":"b"}`,
			map[string]any{"ref": "b", "amount": "1", "currency": "USD"},
			"invalid_input", "YYYY-MM-DD",
		},
		"an unknown currency": {
			`{"amount":"1","currency":"EUR","ref":"b"}`,
			map[string]any{"ref": "b", "amount": "1"},
			"invalid_input", "USD or CRC",
		},
		"a currency in lower case": {
			`{"amount":"1","currency":"usd"}`, map[string]any{"amount": "1"}, "invalid_input", "USD or CRC",
		},
		"no currency": {`{"amount":"1"}`, map[string]any{"amount": "1"}, "invalid_input", "USD or CRC"},
		"a thousands separator": {
			`{"amount":"1,000","currency":"USD","ref":"b"}`, map[string]any{"ref": "b"}, "invalid_input", "thousands",
		},
		"three decimals": {
			`{"amount":"1.500","currency":"USD","ref":"b"}`,
			map[string]any{"ref": "b"},
			"invalid_input", "it can mean 1500 or 1.50",
		},
		"a negative amount": {`{"amount":"-5","currency":"USD"}`, map[string]any{}, "invalid_input", "invalid amount"},
		"a null amount":     {`{"amount":null,"currency":"USD"}`, map[string]any{}, "invalid_input", "invalid amount"},
		"an empty amount":   {`{"amount":"","currency":"USD"}`, map[string]any{}, "invalid_input", "invalid amount"},
		"no amount":         {`{"currency":"USD"}`, map[string]any{}, "invalid_input", "invalid amount"},
		"everything wrong": {
			`{"amount":"x","currency":"EUR","date":"x","ref":"` + long + `"}`,
			map[string]any{},
			"invalid_input", "invalid ref",
		},
		"a long ref": {
			`{"amount":"1","currency":"USD","ref":"` + long + `"}`, map[string]any{}, "invalid_input", "64",
		},
		"a date in the future": {
			`{"amount":"1","currency":"USD","date":"2026-12-26"}`,
			map[string]any{"amount": "1", "currency": "USD", "requested_date": "2026-12-26"},
			"invalid_input", "after today",
		},
		"a date without a rate": {
			`{"amount":"1","currency":"USD","date":"2026-12-24"}`,
			map[string]any{"amount": "1", "currency": "USD", "requested_date": "2026-12-24"},
			"not_found", "2026-12-23",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			res, _ := convert(t, today(t), `{"to":"CRC","items":[`+
				`{"amount":"100","currency":"USD","ref":"a"},`+tt.item+`,{"amount":"2","currency":"CRC","ref":"c"}]}`)

			require.False(t, res.IsError, text(t, res))
			got := decoded(t, res)
			items := got["items"].([]any)
			require.Len(t, items, 3)
			bad := items[1].(map[string]any)
			failure := bad["error"].(map[string]any)
			assert.Equal(t, tt.kind, failure["kind"])
			assert.Contains(t, failure["message"], tt.says)
			delete(bad, "error")
			assert.Equal(t, tt.want, bad)
			assert.Equal(t, "45183.00", got["total"])
			assert.Equal(t, number(t, "2"), got["converted_items"])
			assert.Equal(t, number(t, "1"), got["failed_items"])
		})
	}
}

// A ref has up to 64 characters, not bytes.
func TestConvertCurrencyLongestRef(t *testing.T) {
	ref := strings.Repeat("ñ", 64)

	res, _ := convert(t, today(t), `{"to":"CRC","items":[{"amount":"1","currency":"CRC","ref":"`+ref+`"}]}`)

	assert.Equal(t, ref, decoded(t, res)["items"].([]any)[0].(map[string]any)["ref"])
}

// The result has the same shape, so the model still reads each error.
func TestConvertCurrencyEveryItemFails(t *testing.T) {
	tests := map[string]struct{ items, outcome string }{
		"of one kind": {
			`{"amount":"1","currency":"USD","date":"2026-12-24"},{"amount":"2","currency":"USD","date":"2026-12-21"}`,
			"not_found",
		},
		"of two kinds": {
			`{"amount":"1","currency":"USD","date":"2026-12-24"},{"amount":"2","currency":"EUR"}`,
			"invalid_input",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			res, log := convert(t, today(t), `{"to":"CRC","items":[`+tt.items+`]}`)

			assert.True(t, res.IsError)
			got := decoded(t, res)
			assert.Nil(t, got["total"])
			assert.Contains(t, got, "total")
			assert.Equal(t, "sell", got["rate_type"])
			assert.Equal(t, number(t, "0"), got["converted_items"])
			assert.Equal(t, number(t, "2"), got["failed_items"])
			assert.Equal(t, []any{}, got["sources"])
			for _, item := range got["items"].([]any) {
				assert.Contains(t, item, "error")
			}
			assert.Contains(t, log, "outcome="+tt.outcome)
		})
	}
}

// stubRates fails every item with the same error.
type stubRates struct {
	tools.RateService
	err error
}

func (s stubRates) Convert(_ context.Context, items []rates.Item, _ domain.Currency, _ domain.RateType) ([]rates.Converted, error) {
	return slices.Repeat([]rates.Converted{{Err: s.err}}, len(items)), nil
}

func TestConvertCurrencyFailureOfASource(t *testing.T) {
	busy := stubRates{err: &domain.Error{
		Kind: domain.KindBusy, Message: "too many requests", Source: domain.Hacienda, RetryAfter: 1500 * time.Millisecond,
	}}

	res, log := convert(t, busy, `{"to":"CRC","items":[{"amount":"1","currency":"USD"}]}`)

	assert.True(t, res.IsError)
	assert.Equal(t, map[string]any{
		"kind": "busy", "message": "too many requests", "source": domain.Hacienda,
		"retry_after_seconds": number(t, "2"),
	}, decoded(t, res)["items"].([]any)[0].(map[string]any)["error"])
	assert.Contains(t, log, "outcome=busy")
}

// A bug inside one item is logged, and its text stays in the log.
func TestConvertCurrencyBug(t *testing.T) {
	res, log := convert(t, stubRates{err: errors.New("index out of range in the parser")},
		`{"to":"CRC","items":[{"amount":"1","currency":"USD"}]}`)

	assert.True(t, res.IsError)
	assert.Contains(t, text(t, res), `"kind":"internal"`)
	assert.NotContains(t, text(t, res), "parser")
	assert.Contains(t, log, `level=ERROR msg="internal error" tool=convert_currency error="index out of range in the parser"`)
	assert.Contains(t, log, "outcome=internal")
}

// batch is n items in dollars.
func batch(n int) string {
	return `{"to":"CRC","items":[` + strings.TrimSuffix(strings.Repeat(`{"amount":"1","currency":"USD"},`, n), ",") + `]}`
}

func TestConvertCurrencyRejectsTheCall(t *testing.T) {
	// Five dates, more than a year apart from each other.
	spread := make([]string, 5)
	for i, year := range []string{"2015", "2017", "2019", "2021", "2023"} {
		spread[i] = `{"amount":"1","currency":"USD","date":"` + year + `-06-01"}`
	}
	tests := map[string]struct{ args, says string }{
		"no items":            {batch(0), "1 to 100"},
		"null items":          {`{"to":"CRC","items":null}`, "1 to 100"},
		"101 items":           {batch(101), "1 to 100"},
		"dates too far apart": {`{"to":"CRC","items":[` + strings.Join(spread, ",") + `]}`, "Split"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			res, _ := convert(t, today(t), tt.args)

			require.True(t, res.IsError)
			assert.Contains(t, text(t, res), `"kind":"invalid_input"`)
			assert.Contains(t, text(t, res), tt.says)
			assert.Nil(t, res.StructuredContent)
		})
	}
}

func TestConvertCurrencyOneHundredItems(t *testing.T) {
	res, _ := convert(t, today(t), batch(100))

	got := decoded(t, res)
	assert.Equal(t, "45181.00", got["total"])
	assert.Len(t, got["sources"], 1)
}

// What doesn't match the schema fails in the SDK, which names the valid values.
func TestConvertCurrencySchema(t *testing.T) {
	for name, args := range map[string]string{
		"an unknown target":    `{"to":"EUR","items":[]}`,
		"no target":            `{"items":[]}`,
		"an unknown rate type": `{"to":"CRC","rate_type":"venta","items":[]}`,
		"an unknown field":     `{"to":"CRC","items":[{"amount":"1","currency":"USD","fecha":"2026-12-25"}]}`,
		"a list as an amount":  `{"to":"CRC","items":[{"amount":["1"],"currency":"USD"}]}`,
		"a boolean amount":     `{"to":"CRC","items":[{"amount":true,"currency":"USD"}]}`,
		"an object amount":     `{"to":"CRC","items":[{"amount":{},"currency":"USD"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			res, log := convert(t, today(t), args)

			assert.True(t, res.IsError)
			assert.Contains(t, log, "outcome=invalid_arguments")
		})
	}
}

// The SDK rewrites a whole JSON number before a tool sees it, such as 85.000 to
// 85. So a number is never converted, and the message doesn't show it: a model
// could send what it reads there.
func TestConvertCurrencyNumberAmount(t *testing.T) {
	const message = `send the amount as text, in quotes, with only digits and a dot for decimals, such as "1500.75": ` +
		"a number can lose its zeros on the way"
	for _, amount := range []string{`85.000`, `1500`, `1.5`, `1.500`, `-5`} {
		t.Run(amount, func(t *testing.T) {
			// Raw, so that the client sends the number as it is written here.
			res, _ := convert(t, today(t), `{"to":"CRC","items":[{"amount":`+amount+`,"currency":"CRC","ref":"a"},`+
				`{"amount":"2","currency":"CRC"}]}`)

			require.False(t, res.IsError, text(t, res))
			got := decoded(t, res)
			assert.Equal(t, map[string]any{
				"ref":   "a",
				"error": map[string]any{"kind": "invalid_input", "message": message},
			}, got["items"].([]any)[0])
			assert.Equal(t, "2.00", got["total"])
		})
	}

	// The SDK rejects a number this large by itself, with the whole call.
	t.Run("1e999999999", func(t *testing.T) {
		res, _ := convert(t, today(t), `{"to":"CRC","items":[{"amount":1e999999999,"currency":"CRC"},`+
			`{"amount":"2","currency":"CRC"}]}`)

		assert.True(t, res.IsError)
		assert.Nil(t, res.StructuredContent)
		assert.Contains(t, text(t, res), "cannot be represented")
	})
}

// The total is the sum of what the items show.
func TestConvertCurrencyTotalOfRoundedItems(t *testing.T) {
	res, _ := convert(t, today(t), `{"to":"CRC","items":[{"amount":"0.0050","currency":"CRC"},{"amount":"0.0050","currency":"CRC"}]}`)

	got := decoded(t, res)
	for _, item := range got["items"].([]any) {
		assert.Equal(t, "0.01", item.(map[string]any)["converted"])
	}
	assert.Equal(t, "0.02", got["total"])
}

// The SDK checks no result that is an error, so this does.
func TestConvertCurrencyFailedBatchFitsItsSchema(t *testing.T) {
	cs, _ := connect(t, tools.ConvertCurrency(today(t), clock))
	listed, err := cs.ListTools(t.Context(), nil)
	require.NoError(t, err)
	raw, err := json.Marshal(listed.Tools[0].OutputSchema)
	require.NoError(t, err)
	var schema jsonschema.Schema
	require.NoError(t, json.Unmarshal(raw, &schema))
	resolved, err := schema.Resolve(nil)
	require.NoError(t, err)

	res := call(t, cs, "convert_currency", json.RawMessage(`{"to":"CRC","items":[`+
		`{"amount":"1","currency":"USD","date":"2026-12-24","ref":"a"},{"amount":"x"}]}`))

	require.True(t, res.IsError)
	assert.NoError(t, resolved.Validate(res.StructuredContent))
}

// Registering a tool writes nothing in it, so one can serve several servers at
// once. The race detector is what fails.
func TestConvertCurrencyRegisteredTwice(t *testing.T) {
	tool := tools.ConvertCurrency(today(t), clock)
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() { server.New("test", slog.New(slog.DiscardHandler), tool) })
	}
	wg.Wait()
}
