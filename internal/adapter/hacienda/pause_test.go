package hacienda_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

var lookups = map[string]func(*fake) error{
	"taxpayer": func(f *fake) error {
		_, err := f.Taxpayer(context.Background(), bccr)
		return err
	},
	"cabys search": func(f *fake) error {
		_, err := f.SearchCabys(context.Background(), "x y z")
		return err
	},
	"cabys code": func(f *fake) error {
		_, _, err := f.CabysItem(context.Background(), webCode)
		return err
	},
}

// An error envelope in a 200 is a failure of the source, and counts as one. A
// record that lacks a field doesn't: anyone could ask for it again and again.
func TestWhatPausesAnEndpoint(t *testing.T) {
	tests := []struct {
		name  string
		body  string
		sent  int // of four calls
		fails string
	}{
		{"an envelope", `{"code":503,"status":"Service unavailable"}`, 3, "paused"},
		{"an incomplete record", `{"nombre":""}`, 4, "incomplete"},
	}
	for _, tt := range tests {
		for op, lookup := range lookups {
			body := tt.body
			// A code is answered with a list, so its incomplete record is one.
			if op == "cabys code" && tt.sent == 4 {
				body = `[{}]`
			}
			t.Run(tt.name+"/"+op, func(t *testing.T) {
				f := always(t, ok(body))
				var err error
				for range 4 {
					err = lookup(f)
				}

				assert.Len(t, f.seen(), tt.sent)
				assertFailure(t, err, domain.KindSourceUnavailable, tt.fails)
			})
		}
	}
}
