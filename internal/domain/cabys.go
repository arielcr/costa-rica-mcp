package domain

import (
	"strings"

	"github.com/shopspring/decimal"
)

// CabysItem is a good or service of the CABYS catalog.
type CabysItem struct {
	Code        string
	Description string
	VATPercent  decimal.Decimal // IVA
	Categories  []string        // from the widest to the narrowest
}

// CabysPage is what a search of the catalog finds.
type CabysPage struct {
	Total  int // every match, also those not in Items
	Items  []CabysItem
	Source Source
}

// CabysCode returns the 13 digits of a code as people write it.
func CabysCode(raw string) (string, error) {
	code := strings.Map(func(r rune) rune {
		if isIDSeparator(r) || r == '.' {
			return -1
		}
		return r
	}, raw)
	if len(code) != 13 || !isDigits(code) {
		return "", &Error{
			Kind: KindInvalidInput,
			Message: "A CABYS code has 13 digits, such as 8314100000200. Spaces, dots and dashes may separate them. " +
				"To find a code, search the catalog by description",
		}
	}
	return code, nil
}
