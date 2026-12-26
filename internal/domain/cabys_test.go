package domain_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

func TestCabysCode(t *testing.T) {
	const code = "8314100000200"
	accepted := map[string]string{
		"digits":       code,
		"spaces":       "83141 0000 0200",
		"dashes":       "83141-0000-0200",
		"other dashes": "83141\u20130000\u22120200",
		"dots":         "83141.0000.0200",
		"around":       "  8314100000200\n",
	}
	for name, raw := range accepted {
		t.Run(name, func(t *testing.T) {
			got, err := domain.CabysCode(raw)

			require.NoError(t, err)
			assert.Equal(t, code, got)
		})
	}

	rejected := map[string]string{
		"empty":              "",
		"12 digits":          "831410000020",
		"14 digits":          "83141000002000",
		"a letter":           "831410000020A",
		"a slash":            "83141/0000/0200",
		"digits not ASCII":   "\uff18314100000200",
		"only separators":    " - . ",
		"digits and letters": "code 8314100000200",
	}
	for name, raw := range rejected {
		t.Run(name, func(t *testing.T) {
			got, err := domain.CabysCode(raw)

			assert.Empty(t, got)
			var e *domain.Error
			require.ErrorAs(t, err, &e)
			assert.Equal(t, domain.KindInvalidInput, e.Kind)
			assert.Equal(t, "A CABYS code has 13 digits, such as 8314100000200. "+
				"Spaces, dots and dashes may separate them. To find a code, search the catalog by description", e.Message)
		})
	}
}
