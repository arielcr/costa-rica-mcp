package domain

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSourceJSON(t *testing.T) {
	asOf := Date{2026, time.March, 16}
	tests := []struct {
		name string
		in   Source
		want string
	}{
		{
			"with a date, fetched in another zone",
			Source{
				Name:        "Ministerio de Hacienda",
				Reference:   "Reference exchange rate",
				URL:         "https://api.hacienda.go.cr",
				AsOf:        &asOf,
				RetrievedAt: time.Date(2026, 3, 17, 1, 2, 3, 456789, time.UTC),
			},
			`{
				"name": "Ministerio de Hacienda",
				"reference": "Reference exchange rate",
				"url": "https://api.hacienda.go.cr",
				"as_of": "2026-03-16",
				"retrieved_at": "2026-03-16T19:02:03-06:00"
			}`,
		},
		{
			"without a date",
			Source{
				Name:        "Ministerio de Hacienda",
				Reference:   "Taxpayer registry",
				URL:         "https://api.hacienda.go.cr",
				AsOfNote:    "The source doesn't publish a date",
				RetrievedAt: time.Date(2026, 3, 16, 8, 0, 0, 0, Location()),
			},
			`{
				"name": "Ministerio de Hacienda",
				"reference": "Taxpayer registry",
				"url": "https://api.hacienda.go.cr",
				"as_of": null,
				"as_of_note": "The source doesn't publish a date",
				"retrieved_at": "2026-03-16T08:00:00-06:00"
			}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// A tool result holds it by value.
			got, err := json.Marshal(struct {
				Source Source `json:"source"`
			}{tt.in})
			require.NoError(t, err)
			assert.JSONEq(t, `{"source":`+tt.want+`}`, string(got))
		})
	}
}
