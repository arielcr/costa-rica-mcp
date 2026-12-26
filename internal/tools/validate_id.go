package tools

import (
	"context"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

const existsNote = "A valid format doesn't prove that the ID exists."

type validateIDInput struct {
	ID   string        `json:"id" jsonschema:"The ID as written, with or without dashes and spaces, such as 4-000-004017. At most 40 characters"`
	Type domain.IDType `json:"type,omitempty" jsonschema:"Check this type only: fisica, juridica, dimex or nite, such as juridica. Omit it to get every type that fits"`
}

type validateIDResult struct {
	Valid      bool          `json:"valid"`
	Normalized *string       `json:"normalized"` // null if it fits no type
	Written    string        `json:"written,omitempty"`
	Types      []idTypeInfo  `json:"types"`
	Notes      []string      `json:"notes"`
	Reason     string        `json:"reason,omitempty"`
	Source     domain.Source `json:"source"`
}

type idTypeInfo struct {
	Type domain.IDType `json:"type"`
	Code string        `json:"code"` // Hacienda's
	Name string        `json:"name"`
}

// ValidateID is the validate_id tool.
func ValidateID() Tool {
	return define(&mcp.Tool{
		Name:  "validate_id",
		Title: "Validate a Costa Rican ID format",
		Description: "Checks whether a Costa Rican ID number has a valid format, and which types it fits: " +
			"cédula física (individuals), cédula jurídica (companies), DIMEX (foreign residents) or NITE " +
			"(tax number). Use it to check, normalize or classify a cédula before using it. " +
			"It works offline from Hacienda's format rules. " +
			"It doesn't tell who the ID belongs to, whether it exists or its tax status, " +
			"so don't use it to look up a person or a company.",
		Annotations: &mcp.ToolAnnotations{OpenWorldHint: new(false)},
	}, validateID)
}

func validateID(_ context.Context, in validateIDInput) (validateIDResult, error) {
	check := domain.CheckID(in.ID)
	if in.Type != "" {
		check = check.Only(in.Type)
	}
	result := validateIDResult{
		Valid:   len(check.Types) > 0,
		Written: check.Written,
		Types:   []idTypeInfo{},
		Notes:   append(check.Notes, existsNote),
		Reason:  check.Reason,
		Source:  idSource(),
	}
	if check.Normalized != "" {
		result.Normalized = &check.Normalized
	}
	for _, t := range check.Types {
		result.Types = append(result.Types, idTypeInfo{Type: t, Code: t.Code(), Name: t.Name()})
	}
	return result, nil
}

// idSource is where the formats of domain.CheckID come from.
func idSource() domain.Source {
	return domain.Source{
		Name:      "Ministerio de Hacienda",
		Reference: "Anexos y Estructuras v4.4, ID formats",
		URL:       "https://www.hacienda.go.cr/docs/ANEXOS_Y_ESTRUCTURAS_V4.4.pdf",
		AsOf:      &domain.Date{Year: 2026, Month: time.April, Day: 22},
		// The day the formats were last checked against the document.
		RetrievedAt: time.Date(2026, time.December, 25, 0, 0, 0, 0, domain.Location()),
	}
}
