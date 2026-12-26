package tools

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/territory"
)

type findTerritoryInput struct {
	Query  string          `json:"query,omitempty" jsonschema:"A name alone, such as Barva, or a code of 1 (province), 3 (canton) or 5 (district) digits, such as 402. At most 100 characters"`
	Level  territory.Level `json:"level,omitempty" jsonschema:"The kind of place returned, not what it contains: query Barva with level district gives only the district named Barva, not the districts of the canton. province, canton or district, such as canton"`
	Within string          `json:"within,omitempty" jsonschema:"The province or canton that contains the places, by name or code, such as Heredia or 4. At most 100 characters"`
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
		Description: "Searches Costa Rica's official territorial division: provinces (provincia), " +
			"cantons (cantón) and districts (distrito), with their codes, parents and children. " +
			"Use it for codes, names, or which places contain which. " +
			"A name alone goes in query, and its parent in within. " +
			"To list the districts of a canton, set query to the canton's name and level to canton: " +
			"the canton comes with its districts. " +
			"Without query, level alone lists the places of that level, inside within if given. " +
			"With neither query nor level it lists the provinces, or what is just below within. " +
			"total counts every match, and at most 25 are returned. " +
			"It has no addresses, coordinates or population.",
		Annotations: &mcp.ToolAnnotations{OpenWorldHint: new(false)},
	}, func(_ context.Context, in findTerritoryInput) (findTerritoryResult, error) {
		found, err := d.Find(territory.Query{Text: in.Query, Level: in.Level, Within: in.Within})
		if err != nil {
			return findTerritoryResult{}, err
		}
		return findTerritoryResult{Result: found, Source: d.Source()}, nil
	})
}
