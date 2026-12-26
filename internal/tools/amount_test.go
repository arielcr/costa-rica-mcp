package tools_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/tools"
)

func TestAmountJSON(t *testing.T) {
	kept := []struct{ name, in, want string }{
		{"number", `100.10`, "100.10"},
		{"string", `"100.10"`, "100.10"},
		{"exponent", `1e999999999`, "1e999999999"},
		{"negative", `-5`, "-5"},
		{"escaped string", `"1\u0030"`, "10"},
		{"string that is no number", `"1,000.50"`, "1,000.50"},
		{"empty string", `""`, ""},
		{"null", `null`, ""},
	}
	for _, tt := range kept {
		t.Run(tt.name, func(t *testing.T) {
			var a tools.Amount
			require.NoError(t, json.Unmarshal([]byte(tt.in), &a))
			assert.Equal(t, tt.want, a.Raw())
		})
	}

	for _, in := range []string{`true`, `false`, `{}`, `[]`} {
		t.Run(in, func(t *testing.T) {
			var a tools.Amount
			assert.Error(t, json.Unmarshal([]byte(in), &a))
		})
	}
}

type amountInput struct {
	// Inside a list, as in the batch of a conversion.
	Items []struct {
		Amount tools.Amount `json:"amount,omitempty"`
	} `json:"items"`
}

type amountOutput struct {
	Raw []string `json:"raw"`
}

func amounts() tools.Tool {
	return tools.Define(&mcp.Tool{Name: "amounts"}, func(_ context.Context, in amountInput) (amountOutput, error) {
		out := amountOutput{Raw: []string{}}
		for _, item := range in.Items {
			out.Raw = append(out.Raw, item.Amount.Raw())
		}
		return out, nil
	})
}

// The SDK decodes and writes the arguments again before Amount sees them, so
// this pins what it does to each form of a number.
func TestAmountArguments(t *testing.T) {
	cs, _ := connect(t, amounts())
	send := func(t *testing.T, amount string) *mcp.CallToolResult {
		t.Helper()
		// Raw, so that the client sends the number as it is written here.
		return call(t, cs, "amounts", json.RawMessage(`{"items":[{"amount":`+amount+`}]}`))
	}

	reaches := []struct{ sent, want string }{
		{`100.10`, "100.10"},
		{`"100.10"`, "100.10"},
		{`9999999999999.99999`, "9999999999999.99999"},
		{`1.000001`, "1.000001"},
		{`-5`, "-5"},
		{`"1e3"`, "1e3"},
		{`"1e999999999"`, "1e999999999"},
		// A number that is a whole one is rewritten, with the same value.
		{`1e3`, "1000"},
		{`100.00`, "100"},
		// So a whole number with three zeros loses them before ParseAmount.
		{`85.000`, "85"},
		{`1.500`, "1.500"},
		{`-0`, "0"},
		// Neither a whole number nor too large for a float: kept, so that
		// ParseAmount rejects the exponent before decimal reads it.
		{`1e-999999999`, "1e-999999999"},
		{`1e300`, "1e300"},
	}
	for _, tt := range reaches {
		t.Run(tt.sent, func(t *testing.T) {
			got := structured(t, send(t, tt.sent))
			assert.Equal(t, []any{tt.want}, got["raw"])
		})
	}

	// The SDK rejects these itself, so no handler runs.
	rejected := []struct{ sent, want string }{
		{`1e999999999`, "cannot be represented"},
		{`true`, `validating`},
		{`{}`, `validating`},
		{`[1]`, `validating`},
	}
	for _, tt := range rejected {
		t.Run(tt.sent, func(t *testing.T) {
			res := send(t, tt.sent)
			assert.True(t, res.IsError)
			assert.Contains(t, text(t, res), tt.want)
		})
	}
}

// One bad item doesn't discard the rest of a batch: a null or missing amount
// arrives empty, and domain.ParseAmount gives that item its own error.
func TestAmountMissingFromAnItem(t *testing.T) {
	cs, _ := connect(t, amounts())
	tests := map[string]string{
		"null":    `{"amount":null}`,
		"missing": `{}`,
	}
	for name, item := range tests {
		t.Run(name, func(t *testing.T) {
			args := json.RawMessage(`{"items":[{"amount":100.10},` + item + `,{"amount":"2.50"}]}`)

			got := structured(t, call(t, cs, "amounts", args))

			assert.Equal(t, []any{"100.10", "", "2.50"}, got["raw"])
		})
	}
}

type moneyInput struct {
	To       domain.Currency `json:"to"`
	RateType domain.RateType `json:"rate_type,omitempty"`
}

// The fixed lists of a call are enums in its schema.
func TestMoneyEnums(t *testing.T) {
	cs, _ := connect(t, tools.Define(&mcp.Tool{Name: "money"}, func(context.Context, moneyInput) (failOutput, error) {
		return failOutput{Done: true}, nil
	}))

	listed, err := cs.ListTools(t.Context(), nil)
	require.NoError(t, err)
	require.Len(t, listed.Tools, 1)
	schema, err := json.Marshal(listed.Tools[0].InputSchema)
	require.NoError(t, err)
	assert.Contains(t, string(schema), `"enum":["USD","CRC"]`)
	assert.Contains(t, string(schema), `"enum":["sell","buy"]`)

	structured(t, call(t, cs, "money", map[string]any{"to": "CRC", "rate_type": "buy"}))
	assert.True(t, call(t, cs, "money", map[string]any{"to": "EUR"}).IsError)
	assert.True(t, call(t, cs, "money", map[string]any{"to": "USD", "rate_type": "mid"}).IsError)
}
