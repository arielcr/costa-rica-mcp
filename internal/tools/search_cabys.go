package tools

import (
	"context"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shopspring/decimal"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

const (
	defaultResults = 10
	maxResults     = 25 // what a CabysCatalog's search returns at most
	minQuery       = 3
	maxQuery       = 100
)

// CabysCatalog searches the CABYS catalog and gets its items. What it returns
// is read only, because it can be shared.
type CabysCatalog interface {
	SearchCabys(ctx context.Context, query string) (domain.CabysPage, error)
	CabysItem(ctx context.Context, code string) (domain.CabysItem, domain.Source, error)
}

type searchCabysInput struct {
	Query string `json:"query" jsonschema:"Words in Spanish that describe the good or service, such as desarrollo de páginas web. 3 to 100 characters: letters, digits, spaces and . , - / % ( )"`
	Limit *int   `json:"limit,omitempty" jsonschema:"How many matches to show, from 1 to 25. 10 if omitted"`
}

type searchCabysResult struct {
	Total  int           `json:"total" jsonschema:"Every match, also those not shown"`
	Items  []cabysMatch  `json:"items" jsonschema:"In Hacienda's order"`
	Source domain.Source `json:"source"`
}

type cabysMatch struct {
	Code        string          `json:"code"`
	Description string          `json:"description"`
	VATPercent  decimal.Decimal `json:"vat_percent" jsonschema:"IVA rate in percent"`
	TopCategory string          `json:"top_category"`
}

// SearchCabys is the search_cabys tool.
func SearchCabys(c CabysCatalog) Tool {
	return define(&mcp.Tool{
		Name:  "search_cabys",
		Title: "Search the CABYS catalog by description",
		Description: "Searches CABYS (Catálogo de Bienes y Servicios), Costa Rica's catalog of goods and services, " +
			"by description. Each match has its 13-digit code (código CABYS), IVA rate and top category. " +
			"Use it to find the code or the IVA of a product or service, for example for an electronic invoice " +
			"(factura electrónica). " +
			"Use specific words in Spanish and compare several matches: " +
			"the order is Hacienda's and the first may not be the right one. " +
			"total counts every match, but at most 25 can be seen, " +
			"so use more specific words to reach the rest.",
	}, func(ctx context.Context, in searchCabysInput) (searchCabysResult, error) {
		// What is checked is what is sent.
		query := domain.Fold(in.Query)
		if len(query) < minQuery || len(query) > maxQuery || strings.ContainsFunc(query, notInQuery) {
			return searchCabysResult{}, &domain.Error{
				Kind: domain.KindInvalidInput,
				Message: "query needs 3 to 100 characters: letters, digits, spaces and . , - / % ( ). " +
					"Name the product or service, such as desarrollo de paginas web",
			}
		}
		limit := defaultResults
		if in.Limit != nil {
			limit = *in.Limit
		}
		if limit < 1 || limit > maxResults {
			return searchCabysResult{}, &domain.Error{
				Kind:    domain.KindInvalidInput,
				Message: "limit is a number from 1 to 25, such as 5. Omit it to get 10",
			}
		}

		page, err := c.SearchCabys(ctx, query)
		if err != nil {
			return searchCabysResult{}, err
		}
		matches := make([]cabysMatch, min(limit, len(page.Items)))
		for i := range matches {
			item := page.Items[i]
			matches[i] = cabysMatch{
				Code:        item.Code,
				Description: item.Description,
				VATPercent:  item.VATPercent,
				TopCategory: item.Categories[0], // an item without one isn't accepted
			}
		}
		return searchCabysResult{Total: page.Total, Items: matches, Source: page.Source}, nil
	})
}

// notInQuery reports whether r, of a folded query, is outside the narrow set
// that keeps odd input away from Hacienda's firewall.
func notInQuery(r rune) bool {
	return (r < 'a' || r > 'z') && (r < '0' || r > '9') && !strings.ContainsRune(" .,-/%()", r)
}
