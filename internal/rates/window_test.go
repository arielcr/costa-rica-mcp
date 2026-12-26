package rates

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

func date(t *testing.T, s string) domain.Date {
	t.Helper()
	d, err := domain.ParseDate(s)
	require.NoError(t, err)
	return d
}

func TestWindows(t *testing.T) {
	tests := map[string]struct {
		dates []string
		want  [][2]string
	}{
		"nothing": {},
		"one date, 7 days each side": {
			dates: []string{"2026-06-15"},
			want:  [][2]string{{"2026-06-08", "2026-06-22"}},
		},
		"cut at yesterday": {
			dates: []string{"2026-10-03"},
			want:  [][2]string{{"2026-09-26", "2026-10-05"}},
		},
		"yesterday": {
			dates: []string{"2026-10-05"},
			want:  [][2]string{{"2026-09-28", "2026-10-05"}},
		},
		"any order, with repeats": {
			dates: []string{"2026-03-01", "2026-01-10", "2026-03-01", "2026-02-01"},
			want:  [][2]string{{"2026-01-03", "2026-03-08"}},
		},
		"366 days in one window": {
			// From 2025-01-03 to 2026-01-03, both counted.
			dates: []string{"2025-01-10", "2025-12-27"},
			want:  [][2]string{{"2025-01-03", "2026-01-03"}},
		},
		"367 days need two": {
			dates: []string{"2025-01-10", "2025-12-28"},
			want:  [][2]string{{"2025-01-03", "2025-01-17"}, {"2025-12-21", "2026-01-04"}},
		},
		"the next window shares the dates after it": {
			dates: []string{"2023-03-01", "2025-01-10", "2025-12-28", "2025-12-29"},
			want:  [][2]string{{"2023-02-22", "2023-03-08"}, {"2025-01-03", "2025-01-17"}, {"2025-12-21", "2026-01-05"}},
		},
		"the margin that yesterday cuts doesn't count": {
			// 2025-10-06 to 2026-10-05 is 365 days.
			dates: []string{"2025-10-13", "2026-10-05"},
			want:  [][2]string{{"2025-10-06", "2026-10-05"}},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			var dates []domain.Date
			for _, s := range tt.dates {
				dates = append(dates, date(t, s))
			}
			var want []window
			for _, w := range tt.want {
				want = append(want, window{From: date(t, w[0]), To: date(t, w[1])})
			}
			given := append([]domain.Date(nil), dates...)

			assert.Equal(t, want, windows(dates, date(t, "2026-10-05")))
			assert.Equal(t, given, dates, "the input isn't reordered")
		})
	}
}
