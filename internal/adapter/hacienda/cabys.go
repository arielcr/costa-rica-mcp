package hacienda

import (
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

// searchSize is how many matches a search asks for, whatever the caller shows,
// so that one cached answer serves every limit.
const searchSize = 25

// maxRateText is more than any rate needs. Parsing a number of millions of
// digits takes seconds.
const maxRateText = 16

const cabysReference = "CABYS catalog of goods and services, with the IVA rate of each"

type searchRecord struct {
	Total *int         `json:"total"`
	Items []itemRecord `json:"cabys"`
}

type itemRecord struct {
	Code        string          `json:"codigo"`
	Description string          `json:"descripcion"`
	Categories  []string        `json:"categorias"`
	Tax         json.RawMessage `json:"impuesto"` // as sent: a rate is never a float
}

func (r *searchRecord) UnmarshalJSON(b []byte) error {
	type plain searchRecord // without this method
	return decodeRecord(b, (*plain)(r))
}

// SearchCabys returns the first matches of query in Hacienda's order.
func (c *Client) SearchCabys(ctx context.Context, query string) (domain.CabysPage, error) {
	var r searchRecord
	q := url.Values{"q": {query}, "top": {strconv.Itoa(searchSize)}}
	if err := c.get(ctx, "cabys-search", "/fe/cabys", q, &r); err != nil {
		return domain.CabysPage{}, err
	}
	// A missing total or list would read as "nothing matches".
	// More items than were asked for isn't an answer to this request.
	if r.Total == nil || r.Items == nil || len(r.Items) > searchSize ||
		*r.Total < len(r.Items) || *r.Total > 0 && len(r.Items) == 0 {
		return domain.CabysPage{}, c.incomplete(ctx, "cabys-search")
	}

	items := make([]domain.CabysItem, len(r.Items))
	for i, record := range r.Items {
		item, ok := record.item()
		if !ok {
			return domain.CabysPage{}, c.incomplete(ctx, "cabys-search")
		}
		items[i] = item
	}
	return domain.CabysPage{Total: *r.Total, Items: items, Source: source(cabysReference)}, nil
}

// CabysItem returns the item with the code, which has 13 digits.
func (c *Client) CabysItem(ctx context.Context, code string) (domain.CabysItem, domain.Source, error) {
	var records []itemRecord
	if err := c.get(ctx, "cabys-code", "/fe/cabys", url.Values{"codigo": {code}}, &records); err != nil {
		return domain.CabysItem{}, domain.Source{}, err
	}
	switch {
	// An unknown code is an empty list. A null is not one.
	case records != nil && len(records) == 0:
		return domain.CabysItem{}, domain.Source{},
			notFound("Hacienda has no CABYS item with that code. Check the code, or search the catalog by description")
	case len(records) != 1 || records[0].Code != code:
		return domain.CabysItem{}, domain.Source{}, c.incomplete(ctx, "cabys-code")
	}
	item, ok := records[0].item()
	if !ok {
		return domain.CabysItem{}, domain.Source{}, c.incomplete(ctx, "cabys-code")
	}
	return item, source(cabysReference), nil
}

func (r itemRecord) item() (domain.CabysItem, bool) {
	vat, ok := vatPercent(r.Tax)
	if !ok || r.Code == "" || r.Description == "" || len(r.Categories) == 0 || slices.Contains(r.Categories, "") {
		return domain.CabysItem{}, false
	}
	return domain.CabysItem{
		Code:        r.Code,
		Description: r.Description,
		VATPercent:  vat,
		// Hacienda repeats a level to fill the depth of the tree. This has to
		// happen before the item is cached and shared.
		Categories: slices.Compact(r.Categories),
	}, true
}

// vatPercent reads a rate that can be one: a plain JSON number from 0 to 100.
// A long text is refused before it is parsed, and the exponent form before
// anything is compared, because a huge exponent makes a comparison huge too.
func vatPercent(raw json.RawMessage) (decimal.Decimal, bool) {
	text := string(raw)
	if len(text) > maxRateText || strings.ContainsAny(text, "eE") {
		return decimal.Decimal{}, false
	}
	// A string, a null or a missing field doesn't parse.
	vat, err := decimal.NewFromString(text)
	if err != nil || vat.IsNegative() || vat.GreaterThan(decimal.NewFromInt(100)) {
		return decimal.Decimal{}, false
	}
	return vat, true
}
