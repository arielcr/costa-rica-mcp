package hacienda_test

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

// The tool's own line says source_unavailable, and only this one says why.
func TestADiscardedAnswerLeavesAWarning(t *testing.T) {
	const (
		incomplete = "incomplete answer"
		html       = "<html>no route to 4000004017</html>"
	)
	calls := map[string]func(*fake) error{
		"taxpayer": func(f *fake) error {
			_, err := f.Taxpayer(context.Background(), bccr)
			return err
		},
		"rate-today": func(f *fake) error {
			_, err := f.Today(context.Background())
			return err
		},
		"rate-history": func(f *fake) error {
			_, err := f.History(context.Background(), domain.Date{Year: 2026, Month: 3, Day: 14}, domain.Date{Year: 2026, Month: 3, Day: 18})
			return err
		},
		"cabys-search": func(f *fake) error {
			_, err := f.SearchCabys(context.Background(), "secret words")
			return err
		},
		"cabys-code": func(f *fake) error {
			_, _, err := f.CabysItem(context.Background(), "8314100000200")
			return err
		},
	}
	tests := map[string]struct {
		op, cause string
		reply     reply
	}{
		"a taxpayer without a name":   {"taxpayer", incomplete, ok(`{"nombre":""}`)},
		"an activity without a code":  {"taxpayer", incomplete, ok(record("02", "NO", "NO", `{"estado":"A"},{"estado":"A"}`))},
		"a rate without a side":       {"rate-today", incomplete, ok(`{}`)},
		"a null history":              {"rate-history", incomplete, ok(`null`)},
		"bad days of history":         {"rate-history", incomplete, ok(`[{},{}]`)},
		"a day not asked for":         {"rate-history", incomplete, ok(`[{"fecha":"2026-03-19","compra":501,"venta":511}]`)},
		"a search without a total":    {"cabys-search", incomplete, ok(`{"cabys":[]}`)},
		"bad items of a search":       {"cabys-search", incomplete, ok(`{"total":2,"cabys":[{},{}]}`)},
		"another item than asked for": {"cabys-code", incomplete, ok(`[{"codigo":"1"}]`)},
		"a bad item":                  {"cabys-code", incomplete, ok(`[{"codigo":"8314100000200"}]`)},

		"a gateway's 404, taxpayer": {"taxpayer", "404 that isn't JSON", reply{http.StatusNotFound, html}},
		"another 404, taxpayer":     {"taxpayer", "unexpected 404", reply{http.StatusNotFound, `{"message":"no route to 4000004017"}`}},
		"a gateway's 404, rate":     {"rate-today", "404 that isn't JSON", reply{http.StatusNotFound, html}},
		"an empty 404, history":     {"rate-history", "404 that isn't JSON", reply{status: http.StatusNotFound}},
		"a gateway's 404, search":   {"cabys-search", "404 that isn't JSON", reply{http.StatusNotFound, html}},
		"a JSON 404, code":          {"cabys-code", "unexpected 404", reply{http.StatusNotFound, `{"error":"Not found"}`}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			f := always(t, tt.reply)

			require.Error(t, calls[tt.op](f))

			// The whole line but its time: so nothing of the answer, the URL or
			// the input can be in it.
			log := f.log.String()
			require.Equal(t, 1, strings.Count(log, "\n"), log)
			_, line, _ := strings.Cut(log, " ")
			assert.Equal(t, `level=WARN msg="upstream answer discarded" source="Ministerio de Hacienda" op=`+
				tt.op+` cause="`+tt.cause+"\"\n", line)
		})
	}
}

// upstream logs these, so a second warning would count one failure twice.
func TestAStatusThatUpstreamLoggedLeavesNoOtherWarning(t *testing.T) {
	calls := map[string]func(*fake) error{
		"rate-today": func(f *fake) error { // through get
			_, err := f.Today(context.Background())
			return err
		},
		"taxpayer": func(f *fake) error {
			_, err := f.Taxpayer(context.Background(), bccr)
			return err
		},
	}
	for op, call := range calls {
		for _, status := range []int{http.StatusBadRequest, http.StatusInternalServerError} {
			t.Run(op+" "+strconv.Itoa(status), func(t *testing.T) {
				f := always(t, reply{status: status})

				require.Error(t, call(f))

				log := f.log.String()
				require.Equal(t, 1, strings.Count(log, "\n"), log)
				assert.Contains(t, log, `msg="upstream call failed"`)
			})
		}
	}
}

// The source answered right: it has no such record.
func TestARecordThatIsNotFoundLeavesNoWarning(t *testing.T) {
	f := replay(t)

	_, err := f.Taxpayer(context.Background(), unknown)
	require.Error(t, err)
	_, _, err = f.CabysItem(context.Background(), "9999999999999")
	require.Error(t, err)

	assert.Empty(t, f.log.String())
}
