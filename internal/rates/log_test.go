package rates

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

// The tool's own line says source_unavailable, or ok when another source has
// the rate, and only this one says that a source is wrong.
func TestARefusedRateLeavesAWarning(t *testing.T) {
	const (
		future = "a future rate, and none for today"
		tooOld = "a rate that is too old"
	)
	history := []domain.Quote{quote(t, hacienda, "2026-10-06", "462")}
	tests := map[string]struct {
		first *fake // today is 2026-10-06
		cause string
	}{
		"a future rate and no history":   {&fake{today: quote(t, hacienda, "2026-10-07", "470")}, future},
		"a future buy rate":              {&fake{today: mixed(t, "2026-10-07", "2026-10-06")}, future},
		"a rate of eight days ago":       {&fake{today: quote(t, hacienda, "2026-09-28", "470")}, tooOld},
		"one side of eight days ago":     {&fake{today: mixed(t, "2026-09-28", "2026-10-06")}, tooOld},
		"a late rate, seven days old":    {&fake{today: quote(t, hacienda, "2026-09-29", "470")}, ""},
		"yesterday's rate":               {&fake{today: quote(t, hacienda, "2026-10-05", "470")}, ""},
		"a future rate, today's is kept": {&fake{today: quote(t, hacienda, "2026-10-07", "470"), days: history}, ""},
		// The source's own client has logged why.
		"a future rate, the history fails": {&fake{today: quote(t, hacienda, "2026-10-07", "470"), historyErr: down(hacienda, 0)}, ""},
	}
	for name, tt := range tests {
		// The warning is the same whether or not another source has the rate.
		for _, others := range []int{0, 1} {
			t.Run(name+", "+[]string{"alone", "with another"}[others], func(t *testing.T) {
				var log bytes.Buffer
				tt.first.name = hacienda
				sources := []Source{tt.first}
				if others == 1 {
					sources = append(sources, &fake{name: bccr, today: quote(t, bccr, "2026-10-06", "462")})
				}
				s := NewService(now, slog.New(slog.NewTextHandler(&log, nil)), sources...)

				_, _ = s.On(t.Context(), date(t, "2026-10-06"))

				if tt.cause == "" {
					assert.Empty(t, log.String())
					return
				}
				// The whole line but its time: so no date can be in it.
				require.Equal(t, 1, strings.Count(log.String(), "\n"), log.String())
				_, line, _ := strings.Cut(log.String(), " ")
				assert.Equal(t, `level=WARN msg="rate refused" source="Ministerio de Hacienda" cause="`+tt.cause+"\"\n", line)
			})
		}
	}
}
