package tools_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/tools"
)

const cabysQueryError = `{"kind":"invalid_input","message":"query needs 3 to 100 characters: ` +
	`letters, digits, spaces and . , - / % ( ). Name the product or service, such as desarrollo de paginas web"}`

// catalog answers every search with page and every code with item.
type catalog struct {
	queries, codes []string
	page           domain.CabysPage
	item           domain.CabysItem
	err            error
}

func (c *catalog) SearchCabys(_ context.Context, query string) (domain.CabysPage, error) {
	c.queries = append(c.queries, query)
	return c.page, c.err
}

func (c *catalog) CabysItem(_ context.Context, code string) (domain.CabysItem, domain.Source, error) {
	c.codes = append(c.codes, code)
	return c.item, lookupSource("CABYS catalog"), c.err
}

// cabysPage has 25 of 36 matches, each with its position in the description.
func cabysPage() domain.CabysPage {
	page := domain.CabysPage{Total: 36, Source: lookupSource("CABYS catalog")}
	for i := range 25 {
		page.Items = append(page.Items, domain.CabysItem{
			Code: fmt.Sprintf("%013d", i), Description: fmt.Sprintf("item %d", i),
			VATPercent: decimal.RequireFromString("0.5"), Categories: []string{"widest", "middle", "narrowest"},
		})
	}
	return page
}

func TestSearchCabys(t *testing.T) {
	c := &catalog{page: cabysPage()}
	cs, _ := connect(t, tools.SearchCabys(c))

	got := structured(t, call(t, cs, "search_cabys", map[string]any{"query": "desarrollo web"}))

	assert.Equal(t, []string{"desarrollo web"}, c.queries)
	assert.Equal(t, json.Number("36"), got["total"])
	assert.Equal(t, sourceJSON("CABYS catalog"), got["source"])
	items := got["items"].([]any)
	require.Len(t, items, 10)
	for i, item := range items {
		assert.Equal(t, map[string]any{
			"code": fmt.Sprintf("%013d", i), "description": fmt.Sprintf("item %d", i),
			"vat_percent": "0.5", "top_category": "widest",
		}, item, "in the source's order")
	}
}

func TestSearchCabysLimit(t *testing.T) {
	tests := map[string]struct {
		limit any
		page  domain.CabysPage
		shown int
	}{
		"one":                 {1, cabysPage(), 1},
		"the most":            {25, cabysPage(), 25},
		"null is the default": {nil, cabysPage(), 10},
		"fewer matches":       {25, domain.CabysPage{Total: 2, Items: cabysPage().Items[:2]}, 2},
		"no matches":          {10, domain.CabysPage{Items: []domain.CabysItem{}}, 0},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			cs, _ := connect(t, tools.SearchCabys(&catalog{page: tt.page}))

			got := structured(t, call(t, cs, "search_cabys", map[string]any{"query": "web", "limit": tt.limit}))

			assert.Len(t, got["items"], tt.shown)
			assert.NotNil(t, got["items"])
			assert.Equal(t, json.Number(fmt.Sprint(tt.page.Total)), got["total"])
		})
	}

	for _, limit := range []int{-1, 0, 26} {
		t.Run(fmt.Sprint(limit), func(t *testing.T) {
			c := &catalog{page: cabysPage()}
			cs, _ := connect(t, tools.SearchCabys(c))

			res := call(t, cs, "search_cabys", map[string]any{"query": "web", "limit": limit})

			assert.True(t, res.IsError)
			assert.JSONEq(t, `{"kind":"invalid_input","message":"limit is a number from 1 to 25, such as 5. Omit it to get 10"}`,
				text(t, res))
			assert.Empty(t, c.queries)
		})
	}
}

func TestSearchCabysQuery(t *testing.T) {
	// What the source is asked is what was checked.
	accepted := map[string]struct{ query, asked string }{
		"accents and signs":    {"diseño (web), 50%", "diseno (web), 50%"},
		"combining characters": {"disen\u0303o", "diseno"},
		"3 characters":         {"  TE\u0301  s ", "te s"},
		"100 characters":       {"  " + strings.Repeat("ñ", 100) + "  ", strings.Repeat("n", 100)},
		"the other signs":      {"a.b-c/d", "a.b-c/d"},
	}
	for name, tt := range accepted {
		t.Run(name, func(t *testing.T) {
			c := &catalog{page: cabysPage()}
			cs, _ := connect(t, tools.SearchCabys(c))

			structured(t, call(t, cs, "search_cabys", map[string]any{"query": tt.query}))

			assert.Equal(t, []string{tt.asked}, c.queries)
		})
	}

	rejected := map[string]string{
		"empty":                    "",
		"2 characters":             "te",
		"1 once folded":            "  a",
		"2 once the accent goes":   "te\u0301",
		"101 characters":           strings.Repeat("a", 101),
		"a script":                 "' OR 1=1; <script>",
		"an ampersand":             "a&top=999",
		"a letter of another kind": "straße",
		"a digit that isn't ASCII": "\uff11\uff12\uff13",
		"a control character":      "web\x00",
	}
	for name, query := range rejected {
		t.Run(name, func(t *testing.T) {
			c := &catalog{page: cabysPage()}
			cs, _ := connect(t, tools.SearchCabys(c))

			res := call(t, cs, "search_cabys", map[string]any{"query": query})

			assert.True(t, res.IsError)
			assert.JSONEq(t, cabysQueryError, text(t, res))
			assert.Empty(t, c.queries)
		})
	}
}

func TestSearchCabysFailure(t *testing.T) {
	cs, _ := connect(t, tools.SearchCabys(&catalog{err: &domain.Error{Kind: domain.KindBusy, Message: "wait"}}))

	res := call(t, cs, "search_cabys", map[string]any{"query": "web"})

	assert.True(t, res.IsError)
	assert.JSONEq(t, `{"kind":"busy","message":"wait"}`, text(t, res))
}
