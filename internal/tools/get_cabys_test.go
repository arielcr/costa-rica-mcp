package tools_test

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/tools"
)

func TestGetCabys(t *testing.T) {
	c := &catalog{item: domain.CabysItem{
		Code: "8314100000200", Description: "web pages", VATPercent: decimal.RequireFromString("13"),
		Categories: []string{"widest", "middle", "narrowest"},
	}}
	cs, _ := connect(t, tools.GetCabys(c))

	got := structured(t, call(t, cs, "get_cabys", map[string]any{"code": "83141 0000 0200"}))

	assert.Equal(t, []string{"8314100000200"}, c.codes)
	assert.Equal(t, map[string]any{
		"code": "8314100000200", "description": "web pages", "vat_percent": "13",
		"categories": []any{"widest", "middle", "narrowest"},
		"source":     sourceJSON("CABYS catalog"),
	}, got)
}

func TestGetCabysFailures(t *testing.T) {
	t.Run("12 digits", func(t *testing.T) {
		c := &catalog{}
		cs, _ := connect(t, tools.GetCabys(c))

		res := call(t, cs, "get_cabys", map[string]any{"code": "123456789012"})

		assert.True(t, res.IsError)
		assert.Contains(t, text(t, res), `"kind":"invalid_input"`)
		assert.NotContains(t, text(t, res), "123456789012")
		assert.Empty(t, c.codes)
	})

	t.Run("no such item", func(t *testing.T) {
		cs, _ := connect(t, tools.GetCabys(&catalog{err: &domain.Error{Kind: domain.KindNotFound, Message: "none"}}))

		res := call(t, cs, "get_cabys", map[string]any{"code": "9999999999999"})

		assert.True(t, res.IsError)
		assert.JSONEq(t, `{"kind":"not_found","message":"none"}`, text(t, res))
	})
}
