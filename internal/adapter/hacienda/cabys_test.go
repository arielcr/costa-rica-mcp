package hacienda_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

const (
	webCode     = "8314100000200"
	missingCode = "9999999999999"
	reference   = "CABYS catalog of goods and services, with the IVA rate of each"
)

var webCategories = []string{
	"Servicios prestados a las empresas y servicios de producción",
	"Servicios profesionales, científicos y técnicos (excepto servicios de investigación, desarrollo, legales y contables)",
	"Servicios de consultoría en administración y servicios de gestión; servicios de tecnología de la información",
	"Servicios de diseño y desarrollo de tecnología de la información (TI)",
	"Servicios de diseño y desarrollo de aplicaciones informáticas",
	"Servicios de diseño y desarrollo de tecnologías de información para páginas web",
}

// assertWeb checks the item for web pages, which both endpoints return.
func assertWeb(t *testing.T, got domain.CabysItem) {
	t.Helper()
	assert.Equal(t, webCode, got.Code)
	assert.Equal(t, "Servicios de diseño y desarrollo de tecnologías de información para páginas web", got.Description)
	assert.Equal(t, "13", got.VATPercent.String())
	assert.Equal(t, webCategories, got.Categories)
}

func TestSearchCabys(t *testing.T) {
	f := replay(t)
	before := time.Now()

	got, err := f.SearchCabys(context.Background(), "desarrollo web")

	require.NoError(t, err)
	assert.Equal(t, 36, got.Total)
	require.Len(t, got.Items, 25)
	assertWeb(t, got.Items[0])
	for _, item := range got.Items {
		assert.Equal(t, slices.Compact(slices.Clone(item.Categories)), item.Categories)
	}
	assertSource(t, got.Source, reference, before)
}

func TestSearchCabysWithoutMatches(t *testing.T) {
	got, err := replay(t).SearchCabys(context.Background(), "zzzqqq")

	require.NoError(t, err)
	assert.Zero(t, got.Total)
	assert.Empty(t, got.Items)
	assert.Equal(t, domain.Hacienda, got.Source.Name)
}

func TestSearchCabysEncodesTheQuery(t *testing.T) {
	f := always(t, ok(`{"total":0,"cabys":[]}`))

	_, err := f.SearchCabys(context.Background(), "a&b=c/%")

	require.NoError(t, err)
	require.Len(t, f.seen(), 1)
	u, err := url.Parse(f.seen()[0])
	require.NoError(t, err)
	assert.Equal(t, "/fe/cabys", u.Path)
	assert.Equal(t, url.Values{"q": {"a&b=c/%"}, "top": {"25"}}, u.Query())
}

func TestCabysItem(t *testing.T) {
	before := time.Now()

	got, source, err := replay(t).CabysItem(context.Background(), webCode)

	require.NoError(t, err)
	assertWeb(t, got)
	assertSource(t, source, reference, before)
}

func TestCabysItemUnknown(t *testing.T) {
	_, _, err := replay(t).CabysItem(context.Background(), missingCode)

	assertFailure(t, err, domain.KindNotFound, "Hacienda has no CABYS item with that code")
}

// item is a catalog entry with the fields given, as JSON.
func item(code, tax string) string {
	return fmt.Sprintf(`{"codigo":%q,"descripcion":"x","categorias":["a","b","b","a"],"impuesto":%s,"estado":"Activo"}`,
		code, tax)
}

func TestCabysItemKeepsTheRateAndTheTexts(t *testing.T) {
	for _, tax := range []string{"0", "0.5", "1", "13", "4", "100"} {
		t.Run(tax, func(t *testing.T) {
			got, _, err := always(t, ok("["+item(webCode, tax)+"]")).CabysItem(context.Background(), webCode)

			require.NoError(t, err)
			assert.Equal(t, tax, got.VATPercent.String())
			assert.Equal(t, []string{"a", "b", "a"}, got.Categories, "only consecutive repeats go")
		})
	}
}

// Items that must never be shown.
var brokenItems = map[string]string{
	"no rate":           `{"codigo":"8314100000200","descripcion":"x","categorias":["a"]}`,
	"a null rate":       item(webCode, "null"),
	"no code":           `{"descripcion":"x","categorias":["a"],"impuesto":13}`,
	"no description":    `{"codigo":"8314100000200","categorias":["a"],"impuesto":13}`,
	"no categories":     `{"codigo":"8314100000200","descripcion":"x","impuesto":13}`,
	"a null category":   `{"codigo":"8314100000200","descripcion":"x","categorias":[null],"impuesto":13}`,
	"an empty category": `{"codigo":"8314100000200","descripcion":"x","categorias":["a",""],"impuesto":13}`,
	"a negative rate":   item(webCode, "-13"),
	"a rate over 100":   item(webCode, "100.01"),
	"a rate of 1300":    item(webCode, "1300"),
	"a quoted rate":     item(webCode, `"13"`),
	"an exponent":       item(webCode, "1e1"),
	"a huge exponent":   item(webCode, "1e999999999"),
	"a tiny exponent":   item(webCode, "1E-999999999"),
	// Refused for its length, before the time it takes to parse.
	"a rate too long": item(webCode, "13."+strings.Repeat("0", 30)),
}

func TestCabysFailures(t *testing.T) {
	const incomplete = "incomplete or unexpected data"
	search := map[string]reply{
		"no total":             ok(`{"cabys":[]}`),
		"no list":              ok(`{"total":0}`),
		"an empty object":      ok(`{}`),
		"null":                 ok(`null`),
		"a total too small":    ok(`{"total":0,"cabys":[` + item(webCode, "13") + `]}`),
		"matches but no items": ok(`{"total":3,"cabys":[]}`),
		"more than 25 items":   ok(`{"total":26,"cabys":[` + strings.Repeat(item(webCode, "13")+",", 25) + item(webCode, "13") + `]}`),
	}
	code := map[string]reply{
		"null":         ok(`null`),
		"another code": ok("[" + item(missingCode, "13") + "]"),
		"two items":    ok("[" + item(webCode, "13") + "," + item(webCode, "4") + "]"),
	}
	for name, body := range brokenItems {
		search[name] = ok(`{"total":1,"cabys":[` + body + `]}`)
		code[name] = ok("[" + body + "]")
	}
	for _, both := range []map[string]reply{search, code} {
		both["an envelope in a 200"] = ok(`{"code":503,"status":"Service unavailable"}`)
		both["a JSON 404"] = reply{404, `{"error":"Not found"}`}
		both["a server error"] = reply{status: 500}
	}

	message := func(r reply, name string) string {
		switch {
		case r.status != 200:
			return fmt.Sprintf("unexpected status (%d)", r.status)
		case name == "an envelope in a 200":
			return "didn't give a usable answer"
		}
		return incomplete
	}
	for name, r := range search {
		t.Run("search/"+name, func(t *testing.T) {
			got, err := always(t, r).SearchCabys(context.Background(), "x y z")

			assert.Zero(t, got)
			assertFailure(t, err, domain.KindSourceUnavailable, message(r, name))
		})
	}
	for name, r := range code {
		t.Run("code/"+name, func(t *testing.T) {
			got, source, err := always(t, r).CabysItem(context.Background(), webCode)

			assert.Zero(t, got)
			assert.Zero(t, source)
			assertFailure(t, err, domain.KindSourceUnavailable, message(r, name))
		})
	}
}

// Only a search has words that the firewall can dislike.
func TestOnlyARefusedSearchSaysThatSimplerWordsMayWork(t *testing.T) {
	const refused = "Ministerio de Hacienda refused this request, and would probably refuse it again"
	f := always(t, reply{http.StatusForbidden, ""})
	ctx := context.Background()

	_, search := f.SearchCabys(ctx, "words")
	assert.EqualError(t, search, refused+". In a search, simpler words may work")

	_, _, code := f.CabysItem(ctx, "8314100000200")
	_, taxpayer := f.Taxpayer(ctx, bccr)
	_, today := f.Today(ctx)
	_, history := f.History(ctx, domain.Date{Year: 2026, Month: 3, Day: 14}, domain.Date{Year: 2026, Month: 3, Day: 18})
	for _, err := range []error{code, taxpayer, today, history} {
		assert.EqualError(t, err, refused)
	}
}
