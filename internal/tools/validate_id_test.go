package tools_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/arielcr/costa-rica-mcp/internal/tools"
)

func TestValidateID(t *testing.T) {
	const exists = "A valid format doesn't prove that the ID exists."
	fisica := map[string]any{"type": "fisica", "code": "01", "name": "Cédula física"}
	juridica := map[string]any{"type": "juridica", "code": "02", "name": "Cédula jurídica"}
	nite := map[string]any{"type": "nite", "code": "04", "name": "NITE"}

	tests := map[string]struct {
		args       map[string]any
		valid      bool
		normalized any
		written    any // nil: not there
		types      []any
		reason     string // part of it, or "" for none
		notes      int    // besides the one about existence
	}{
		"cédula física": {
			args: map[string]any{"id": "1-1234-0567"}, valid: true,
			normalized: "112340567", types: []any{fisica},
		},
		"fits no type": {
			args:  map[string]any{"id": "123"},
			types: []any{}, reason: "It fits no ID type",
		},
		"asked type fits": {
			args: map[string]any{"id": "4000004017", "type": "juridica"}, valid: true,
			normalized: "4000004017", types: []any{juridica},
		},
		"asked type does not fit": {
			args:       map[string]any{"id": "4000004017", "type": "fisica"},
			normalized: "4000004017", types: []any{},
			reason: "It isn't a valid Cédula física. It fits: Cédula jurídica, NITE.",
		},
		"leading zero": {
			args: map[string]any{"id": "0102340567"}, valid: true,
			normalized: "102340567", written: "0102340567", types: []any{fisica, juridica, nite}, notes: 3,
		},
		"leading zero as física": {
			args: map[string]any{"id": "0102340567", "type": "fisica"}, valid: true,
			normalized: "102340567", written: "0102340567", types: []any{fisica}, notes: 1,
		},
		"leading zero as NITE": {
			args: map[string]any{"id": "0102340567", "type": "nite"}, valid: true,
			normalized: "0102340567", types: []any{nite},
		},
		"leading zero, asked type does not fit": {
			args:       map[string]any{"id": "0102340567", "type": "dimex"},
			normalized: "102340567", written: "0102340567", types: []any{},
			reason: "It isn't a valid DIMEX.", notes: 1,
		},
		"asked type of an ID that fits none": {
			args:  map[string]any{"id": "123", "type": "nite"},
			types: []any{}, reason: "It fits no ID type",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			cs, _ := connect(t, tools.ValidateID())

			got := structured(t, call(t, cs, "validate_id", tt.args))

			assert.Equal(t, tt.valid, got["valid"])
			assert.Contains(t, got, "normalized")
			assert.Equal(t, tt.normalized, got["normalized"])
			assert.Equal(t, tt.written, got["written"])
			assert.Equal(t, tt.types, got["types"])
			assert.Contains(t, got["notes"], exists)
			assert.Len(t, got["notes"], tt.notes+1)
			if tt.reason == "" {
				assert.NotContains(t, got, "reason")
			} else {
				assert.Contains(t, got["reason"], tt.reason)
			}
			assert.Equal(t, map[string]any{
				"name":         "Ministerio de Hacienda",
				"reference":    "Anexos y Estructuras v4.4, ID formats",
				"url":          "https://www.hacienda.go.cr/docs/ANEXOS_Y_ESTRUCTURAS_V4.4.pdf",
				"as_of":        "2026-04-22",
				"retrieved_at": "2026-12-25T00:00:00-06:00",
			}, got["source"])
		})
	}
}
