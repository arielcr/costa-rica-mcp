package tools_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/tools"
)

// taxpayers is a finder that answers the same to every number.
type taxpayers struct {
	calls  []string
	answer domain.Taxpayer
	err    error
}

func (f *taxpayers) Taxpayer(_ context.Context, number string) (domain.Taxpayer, error) {
	f.calls = append(f.calls, number)
	answer := f.answer
	answer.ID = number
	return answer, f.err
}

// lookupSource is the source of a recorded answer of Hacienda.
func lookupSource(reference string) domain.Source {
	return domain.Source{
		Name: domain.Hacienda, Reference: reference, URL: "https://api.hacienda.go.cr/docs/",
		AsOfNote:    "The source doesn't publish a date",
		RetrievedAt: time.Date(2026, time.December, 25, 12, 0, 0, 0, time.UTC),
	}
}

func sourceJSON(reference string) map[string]any {
	return map[string]any{
		"name": "Ministerio de Hacienda", "reference": reference, "url": "https://api.hacienda.go.cr/docs/",
		"as_of": nil, "as_of_note": "The source doesn't publish a date",
		"retrieved_at": "2026-12-25T06:00:00-06:00",
	}
}

func bccr() domain.Taxpayer {
	return domain.Taxpayer{
		Name: "BANCO CENTRAL DE COSTA RICA", IDType: domain.IDJuridica,
		Regime: "Régimen general", Status: "Inscrito",
		TaxOffice:  "Dirección de Grandes Contribuyentes Nacionales",
		Delinquent: new(false), NonFiler: new(true),
		Activities: []domain.Activity{{Code: "6411.0", Description: "Banca central", Active: new(true), Primary: new(false)}},
		Source:     lookupSource("Taxpayer registration"),
	}
}

func TestLookupTaxpayer(t *testing.T) {
	f := &taxpayers{answer: bccr()}
	cs, _ := connect(t, tools.LookupTaxpayer(f))

	got := structured(t, call(t, cs, "lookup_taxpayer", map[string]any{"id": "4-000-004017"}))

	assert.Equal(t, []string{"4000004017"}, f.calls)
	assert.Equal(t, map[string]any{
		"id":         "4000004017",
		"name":       "BANCO CENTRAL DE COSTA RICA",
		"id_type":    map[string]any{"type": "juridica", "code": "02", "name": "Cédula jurídica"},
		"regime":     "Régimen general",
		"status":     "Inscrito",
		"delinquent": false,
		"non_filer":  true,
		"tax_office": "Dirección de Grandes Contribuyentes Nacionales",
		"activities": []any{map[string]any{
			"code": "6411.0", "description": "Banca central", "active": true, "primary": false,
		}},
		"notes": []any{},
		// Without retrieved_at, which would tell that someone asked before.
		"source": map[string]any{
			"name": "Ministerio de Hacienda", "reference": "Taxpayer registration", "url": "https://api.hacienda.go.cr/docs/",
			"as_of": nil, "as_of_note": "The source doesn't publish a date. This answer can be up to 12 hours old",
		},
	}, got)
}

// The number looked up can lack the zero that was written, and the reader has to
// see it.
func TestLookupTaxpayerShowsTheNumberLookedUp(t *testing.T) {
	f := &taxpayers{answer: bccr()}
	cs, _ := connect(t, tools.LookupTaxpayer(f))

	got := structured(t, call(t, cs, "lookup_taxpayer", map[string]any{"id": "0400004017"}))

	assert.Equal(t, []string{"400004017"}, f.calls)
	assert.Equal(t, "400004017", got["id"])
}

func TestLookupTaxpayerMissingData(t *testing.T) {
	f := &taxpayers{answer: domain.Taxpayer{
		Name: "EXAMPLE", Status: "Inscrito",
		Activities: []domain.Activity{{Code: "1.0"}, {Code: "2.0"}},
	}}
	cs, _ := connect(t, tools.LookupTaxpayer(f))

	got := structured(t, call(t, cs, "lookup_taxpayer", map[string]any{"id": "4000004017"}))

	for _, key := range []string{"id_type", "regime", "tax_office", "delinquent", "non_filer"} {
		assert.Contains(t, got, key)
		assert.Nil(t, got[key], key)
	}
	activity := map[string]any{"code": "1.0", "description": nil, "active": nil, "primary": nil}
	assert.Equal(t, activity, got["activities"].([]any)[0])

	// One reason for each missing field, however many activities lack it.
	assert.Equal(t, []any{
		"id_type is null: Hacienda gave an ID type code that this server doesn't know.",
		"regime is null: Hacienda gave none.",
		"tax_office is null: Hacienda gave none.",
		"delinquent (moroso) is null: Hacienda didn't say SI or NO. It is unknown, which isn't no.",
		"non_filer (omiso) is null: Hacienda didn't say SI or NO. It is unknown, which isn't no.",
		"An activity's description is null: Hacienda gave none.",
		"An activity's active is null: Hacienda's code for it isn't one that this server knows. It is unknown, which isn't no.",
		"An activity's primary is null: Hacienda's code for it isn't one that this server knows. It is unknown, which isn't no.",
	}, got["notes"])
}

func TestLookupTaxpayerWithoutActivities(t *testing.T) {
	answer := bccr()
	answer.Activities = []domain.Activity{}
	cs, _ := connect(t, tools.LookupTaxpayer(&taxpayers{answer: answer}))

	got := structured(t, call(t, cs, "lookup_taxpayer", map[string]any{"id": "4000004017"}))

	assert.Equal(t, []any{}, got["activities"])
}

func TestLookupTaxpayerFailures(t *testing.T) {
	tests := map[string]struct {
		id    string
		kind  string
		calls int
		err   error
	}{
		"letters":        {id: "3-101-A00001", kind: "not_supported"},
		"digits missing": {id: "3-101-0000", kind: "invalid_input"},
		"empty":          {id: "", kind: "invalid_input"},
		"no such record": {
			id: "4000004017", kind: "not_found", calls: 1,
			err: &domain.Error{Kind: domain.KindNotFound, Message: "no such record"},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			f := &taxpayers{err: tt.err}
			cs, _ := connect(t, tools.LookupTaxpayer(f))

			res := call(t, cs, "lookup_taxpayer", map[string]any{"id": tt.id})

			assert.True(t, res.IsError)
			var got struct{ Kind string }
			require.NoError(t, json.Unmarshal([]byte(text(t, res)), &got))
			assert.Equal(t, tt.kind, got.Kind)
			assert.Len(t, f.calls, tt.calls)
			if tt.id != "" {
				assert.NotContains(t, text(t, res), tt.id)
			}
		})
	}
}
