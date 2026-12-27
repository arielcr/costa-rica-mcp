package bccr_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

// The tool's own line says source_unavailable, and only this one says why.
func TestADiscardedAnswerLeavesAWarning(t *testing.T) {
	const incomplete = "incomplete answer"
	day := domain.Date{Year: 2026, Month: 10, Day: 2}
	calls := map[string]func(*fake) error{
		"rate-today": func(f *fake) error {
			_, err := f.Today(context.Background())
			return err
		},
		"rate-history": func(f *fake) error {
			_, err := f.History(context.Background(), day, day)
			return err
		},
		"indicator": func(f *fake) error {
			_, err := f.Indicator(context.Background(), domain.TasaBasicaPasiva, day, day)
			return err
		},
	}
	notJSON := reply{http.StatusNotFound, "<html>no route</html>"}
	tests := map[string]struct {
		op, cause string
		reply     reply
	}{
		"no data":                    {"rate-history", incomplete, ok(`{"estado":true}`)},
		"indicators without days":    {"rate-history", incomplete, ok(`{"estado":true,"datos":[{"indicadores":[{},{}]}]}`)},
		"one side only":              {"rate-history", incomplete, ok(`{"estado":true,"datos":[{"indicadores":[{"codigoIndicador":"317","series":[]}]}]}`)},
		"no rates of the last days":  {"rate-today", "no recent rate", ok(`{"estado":true,"datos":[]}`)},
		"no data of an indicator":    {"indicator", incomplete, ok(`{"estado":true}`)},
		"another indicator":          {"indicator", incomplete, ok(`{"estado":true,"datos":[{"codigoIndicador":"1","series":[]}]}`)},
		"a gateway's 404, rate":      {"rate-today", "404 that isn't JSON", notJSON},
		"a gateway's 404, indicator": {"indicator", "404 that isn't JSON", notJSON},
		"a 404 in JSON, history":     {"rate-history", "unexpected 404", reply{http.StatusNotFound, `{}`}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			f := always(t, tt.reply)

			require.Error(t, calls[tt.op](f))

			// The whole line but its time: so nothing of the answer, the URL or
			// the token can be in it.
			log := f.log.String()
			require.Equal(t, 1, strings.Count(log, "\n"), log)
			_, line, _ := strings.Cut(log, " ")
			assert.Equal(t, `level=WARN msg="upstream answer discarded" source="Banco Central de Costa Rica" op=`+
				tt.op+` cause="`+tt.cause+"\"\n", line)
		})
	}
}

// upstream logs these, so a second warning would count one failure twice.
func TestAStatusThatUpstreamLoggedLeavesNoOtherWarning(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusInternalServerError} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			f := always(t, reply{status: status})

			_, err := f.Today(context.Background())

			require.Error(t, err)
			log := f.log.String()
			require.Equal(t, 1, strings.Count(log, "\n"), log)
			assert.Contains(t, log, `msg="upstream call failed"`)
		})
	}
}
