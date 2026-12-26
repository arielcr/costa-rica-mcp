package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFold(t *testing.T) {
	tests := map[string]struct{ in, want string }{
		"case":              {in: "San JOSÉ", want: "san jose"},
		"accents":           {in: "diseño de páginas", want: "diseno de paginas"},
		"decomposed accent": {in: "Jose\u0301", want: "jose"},
		"spaces":            {in: "  San \t\u00a0 José \n", want: "san jose"},
		"other characters":  {in: "Café 50% (web)/a.b,c-d", want: "cafe 50% (web)/a.b,c-d"},
		"empty":             {in: "   ", want: ""},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tt.want, Fold(tt.in))
		})
	}
}
