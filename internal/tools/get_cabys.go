package tools

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shopspring/decimal"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

type getCabysInput struct {
	Code string `json:"code" jsonschema:"The 13-digit CABYS code, such as 8314100000200. Spaces, dots and dashes are ignored"`
}

type getCabysResult struct {
	Code        string          `json:"code"`
	Description string          `json:"description"`
	VATPercent  decimal.Decimal `json:"vat_percent" jsonschema:"IVA rate in percent"`
	Categories  []string        `json:"categories" jsonschema:"From the widest to the narrowest"`
	Source      domain.Source   `json:"source"`
}

// GetCabys is the get_cabys tool.
func GetCabys(c CabysCatalog) Tool {
	return define(&mcp.Tool{
		Name:  "get_cabys",
		Title: "Get a CABYS code",
		Description: "Gets one good or service of CABYS (Catálogo de Bienes y Servicios), Costa Rica's catalog, " +
			"by its 13-digit code (código CABYS): description, IVA rate and whole category path. " +
			"Use it to check a code that is already known, or its IVA. " +
			"It doesn't search by words: to find a code, search the catalog by description.",
	}, func(ctx context.Context, in getCabysInput) (getCabysResult, error) {
		code, err := domain.CabysCode(in.Code)
		if err != nil {
			return getCabysResult{}, err
		}
		item, source, err := c.CabysItem(ctx, code)
		if err != nil {
			return getCabysResult{}, err
		}
		return getCabysResult{
			Code:        item.Code,
			Description: item.Description,
			VATPercent:  item.VATPercent,
			Categories:  item.Categories,
			Source:      source,
		}, nil
	})
}
