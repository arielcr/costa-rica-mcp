package domain

import "github.com/shopspring/decimal"

// CabysItem is a good or service of the CABYS catalog.
type CabysItem struct {
	Code        string
	Description string
	VATPercent  decimal.Decimal // IVA
	Categories  []string        // from the widest to the narrowest
	State       string
}

// CabysPage is what a search of the catalog finds.
type CabysPage struct {
	Total  int // every match, also those not in Items
	Items  []CabysItem
	Source Source
}
