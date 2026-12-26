package tools

import (
	"context"
	"slices"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

// TaxpayerFinder looks a taxpayer up by the digits of an ID. What it returns is
// read only, because it can be shared.
type TaxpayerFinder interface {
	Taxpayer(ctx context.Context, number string) (domain.Taxpayer, error)
}

type lookupTaxpayerInput struct {
	ID string `json:"id" jsonschema:"The ID number as written, with or without dashes and spaces, such as 4-000-004017. At most 40 characters"`
}

type lookupTaxpayerResult struct {
	ID         string           `json:"id" jsonschema:"The number that was looked up"`
	Name       string           `json:"name"`
	IDType     *idTypeInfo      `json:"id_type"`
	Regime     *string          `json:"regime"`
	Status     string           `json:"status" jsonschema:"The registration status, as Hacienda writes it"`
	Delinquent *bool            `json:"delinquent" jsonschema:"moroso: has overdue tax debts"`
	NonFiler   *bool            `json:"non_filer" jsonschema:"omiso: has tax returns that were not filed"`
	TaxOffice  *string          `json:"tax_office"`
	Activities []activityResult `json:"activities"`
	Notes      []string         `json:"notes" jsonschema:"Why a field is null"`
	Source     taxpayerSource   `json:"source"`
}

// taxpayerSource is a domain.Source without the time it was retrieved. Answers
// are cached for everyone, so that time would tell whoever asks for an ID that
// someone else had asked for it, and when.
type taxpayerSource struct {
	Name      string       `json:"name"`
	Reference string       `json:"reference"`
	URL       string       `json:"url"`
	AsOf      *domain.Date `json:"as_of"`
	AsOfNote  string       `json:"as_of_note"`
}

// taxpayerAge says how old an answer can be, the same for a cached one and for
// one that just arrived.
const taxpayerAge = "The source doesn't publish a date. This answer can be up to 12 hours old"

type activityResult struct {
	Code        string  `json:"code"`
	Description *string `json:"description"`
	Active      *bool   `json:"active"`
	Primary     *bool   `json:"primary" jsonschema:"Whether it is the main activity"`
}

// LookupTaxpayer is the lookup_taxpayer tool.
func LookupTaxpayer(f TaxpayerFinder) Tool {
	return define(&mcp.Tool{
		Name:  "lookup_taxpayer",
		Title: "Look up a Costa Rican taxpayer by ID",
		Description: "Looks up a taxpayer (contribuyente) in the registry of Costa Rica's Ministerio de Hacienda " +
			"by ID number: cédula física, cédula jurídica, DIMEX or NITE. " +
			"It returns the name (nombre or razón social), ID type, tax regime, registration status, " +
			"whether it is delinquent (moroso) or a non-filer (omiso), tax office and economic activities " +
			"(actividades económicas) with their codes. " +
			"Use it to learn who an ID belongs to or to check the tax status of a supplier or customer. " +
			"It looks up by ID only, not by name. IDs with letters can't be looked up yet. " +
			"not_found means that Hacienda has no taxpayer with that ID, " +
			"not that the ID or the person doesn't exist.",
	}, func(ctx context.Context, in lookupTaxpayerInput) (lookupTaxpayerResult, error) {
		number, err := domain.LookupNumber(in.ID)
		if err != nil {
			return lookupTaxpayerResult{}, err
		}
		found, err := f.Taxpayer(ctx, number)
		if err != nil {
			return lookupTaxpayerResult{}, err
		}
		return taxpayerResult(found), nil
	})
}

// taxpayerResult gives every missing field a null and its reason. It only reads
// t, which can be shared.
func taxpayerResult(t domain.Taxpayer) lookupTaxpayerResult {
	const (
		noValue = "Hacienda gave none."
		noFlag  = "Hacienda didn't say SI or NO. It is unknown, which isn't no."
		noCode  = "Hacienda's code for it isn't one that this server knows. It is unknown, which isn't no."
	)
	notes := []string{}
	// Several activities can lack the same field, and one note says it.
	missing := func(what, why string) {
		if note := what + " is null: " + why; !slices.Contains(notes, note) {
			notes = append(notes, note)
		}
	}
	text := func(s, what string) *string {
		if s == "" {
			missing(what, noValue)
			return nil
		}
		return &s
	}
	flag := func(b *bool, what, why string) *bool {
		if b == nil {
			missing(what, why)
		}
		return b
	}

	result := lookupTaxpayerResult{ID: t.ID, Name: t.Name, Status: t.Status, Source: taxpayerSource{
		Name: t.Source.Name, Reference: t.Source.Reference, URL: t.Source.URL, AsOfNote: taxpayerAge,
	}}
	if t.IDType == "" {
		missing("id_type", "Hacienda gave an ID type code that this server doesn't know.")
	} else {
		result.IDType = &idTypeInfo{Type: t.IDType, Code: t.IDType.Code(), Name: t.IDType.Name()}
	}
	result.Regime = text(t.Regime, "regime")
	result.TaxOffice = text(t.TaxOffice, "tax_office")
	result.Delinquent = flag(t.Delinquent, "delinquent (moroso)", noFlag)
	result.NonFiler = flag(t.NonFiler, "non_filer (omiso)", noFlag)

	result.Activities = make([]activityResult, len(t.Activities))
	for i, a := range t.Activities {
		result.Activities[i] = activityResult{
			Code:        a.Code,
			Description: text(a.Description, "An activity's description"),
			Active:      flag(a.Active, "An activity's active", noCode),
			Primary:     flag(a.Primary, "An activity's primary", noCode),
		}
	}
	result.Notes = notes
	return result
}
