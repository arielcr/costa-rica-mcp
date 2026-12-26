package tools

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/territory"
)

type findTerritoryInput struct {
	Query  string          `json:"query,omitempty" jsonschema:"A name alone, such as Barva, or a code of 1 (province), 3 (canton) or 5 (district) digits, such as 402"`
	Level  territory.Level `json:"level,omitempty" jsonschema:"Keep one kind of place: province, canton or district, such as canton"`
	Within string          `json:"within,omitempty" jsonschema:"The province or canton that contains the places, by name or code, such as Heredia or 4"`
}

type findTerritoryResult struct {
	territory.Result
	Source domain.Source `json:"source"`
}

// FindTerritory is the find_territory tool.
func FindTerritory(d *territory.Dataset) Tool {
	return define(&mcp.Tool{
		Name:  "find_territory",
		Title: "Find a province, canton or district of Costa Rica",
		Description: "Searches the official territorial division of Costa Rica: provinces (provincia), " +
			"cantons (cantón) and districts (distrito), with their codes, parents and children. " +
			"Use it for codes, names, or which places belong to another. " +
			"A name alone goes in query, and its parent in within. " +
			"To list the districts of a canton, set query to the canton's name and level to canton: " +
			"the canton comes with its districts. " +
			"Without query it lists the provinces, or what within contains. " +
			"It has no addresses, postal codes, coordinates or population.",
		Annotations: &mcp.ToolAnnotations{OpenWorldHint: new(false)},
	}, func(_ context.Context, in findTerritoryInput) (findTerritoryResult, error) {
		found, err := d.Find(territory.Query{Text: in.Query, Level: in.Level, Within: in.Within})
		if err != nil {
			return findTerritoryResult{}, err
		}
		return findTerritoryResult{Result: found, Source: d.Source()}, nil
	})
}
