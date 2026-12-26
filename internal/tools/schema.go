package tools

import (
	"fmt"
	"reflect"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/shopspring/decimal"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/territory"
)

// typeSchemas describes the types that reflection would get wrong or leave
// open.
var typeSchemas = map[reflect.Type]*jsonschema.Schema{
	// An exact number that marshals as text, so that no reader makes it a float.
	reflect.TypeFor[decimal.Decimal](): {Type: "string"},
	// A struct that marshals as text.
	reflect.TypeFor[domain.Date](): {Type: "string", Format: "date"},
	// A struct that reads a string or a number as it is written. A null is let
	// through so that it fails its item and not the whole batch.
	reflect.TypeFor[Amount](): {Types: []string{"string", "number", "null"}},
	// Fixed lists of a whole call.
	reflect.TypeFor[domain.Currency](): {
		Type: "string",
		Enum: []any{domain.USD, domain.CRC},
	},
	reflect.TypeFor[domain.RateType](): {
		Type: "string",
		Enum: []any{domain.Sell, domain.Buy},
	},
	reflect.TypeFor[domain.Indicator](): {
		Type: "string",
		Enum: []any{
			domain.TasaBasicaPasiva, domain.TasaPoliticaMonetaria,
			domain.TasaEfectivaDolares, domain.InflacionInteranual,
		},
	},
	reflect.TypeFor[domain.IDType](): {
		Type: "string",
		Enum: []any{domain.IDFisica, domain.IDJuridica, domain.IDDIMEX, domain.IDNITE},
	},
	reflect.TypeFor[territory.Level](): {
		Type: "string",
		Enum: []any{territory.LevelProvince, territory.LevelCanton, territory.LevelDistrict},
	},
}

// schemaFor infers the schema of T. It panics if T has none, which is a mistake
// in the code of a tool.
func schemaFor[T any]() *jsonschema.Schema {
	s, err := jsonschema.For[T](&jsonschema.ForOptions{TypeSchemas: typeSchemas})
	if err != nil {
		panic(fmt.Sprintf("schema of a tool: %v", err))
	}
	return s
}
