package domain

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestKindOf(t *testing.T) {
	busy := &Error{Kind: KindBusy, Message: "try later"}
	tests := []struct {
		name string
		err  error
		want ErrorKind
	}{
		{"an Error", busy, KindBusy},
		{"a wrapped Error", fmt.Errorf("lookup: %w", busy), KindBusy},
		{"any other error", errors.New("x"), KindInternal},
		{"no error", nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, KindOf(tt.err))
		})
	}
}

// The kinds are part of what a client sees.
func TestErrorKinds(t *testing.T) {
	kinds := []ErrorKind{
		KindInvalidInput, KindNotFound, KindNotSupported,
		KindSourceUnavailable, KindBusy, KindInternal,
	}
	assert.Equal(t, []ErrorKind{
		"invalid_input", "not_found", "not_supported",
		"source_unavailable", "busy", "internal",
	}, kinds)
}

func TestErrorMessage(t *testing.T) {
	err := &Error{Kind: KindNotFound, Message: "no such code", Source: "Ministerio de Hacienda"}
	assert.EqualError(t, err, "no such code")
}
