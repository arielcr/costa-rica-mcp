package domain

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseDate(t *testing.T) {
	valid := []struct {
		in   string
		want Date
	}{
		{"2026-03-16", Date{2026, time.March, 16}},
		{"2028-02-29", Date{2028, time.February, 29}},
	}
	for _, tt := range valid {
		t.Run(tt.in, func(t *testing.T) {
			got, err := ParseDate(tt.in)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}

	invalid := []struct{ name, in string }{
		{"day first", "16/03/2026"},
		{"short month", "2026-3-16"},
		{"no such day", "2026-02-30"},
		{"no leap day", "2026-02-29"},
		{"no such month", "2026-13-01"},
		{"word", "hoy"},
		{"empty", ""},
		{"date and time", "2026-03-16T00:00:00Z"},
		{"trailing space", "2026-03-16 "},
		{"signed year", "+026-03-16"},
		{"non-ASCII digits", "２０２６-03-16"},
		{"long input", strings.Repeat("9", 10_000)},
	}
	for _, tt := range invalid {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseDate(tt.in)
			assert.Zero(t, got)
			var e *Error
			require.ErrorAs(t, err, &e)
			assert.Equal(t, KindInvalidInput, e.Kind)
			assert.Contains(t, e.Message, "YYYY-MM-DD")
			assert.Contains(t, e.Message, "2026-03-16")
			assert.Less(t, len(e.Message), 100, "the input isn't echoed")
		})
	}
}

// Not parallel: it changes time.Local.
func TestDateOf(t *testing.T) {
	local := time.Local
	t.Cleanup(func() { time.Local = local })
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	require.NoError(t, err)

	tests := []struct {
		in   time.Time
		want Date
	}{
		{time.Date(2026, 12, 26, 0, 59, 0, 0, time.UTC), Date{2026, time.December, 25}},
		{time.Date(2026, 12, 26, 5, 59, 59, 0, time.UTC), Date{2026, time.December, 25}},
		{time.Date(2026, 12, 26, 6, 0, 0, 0, time.UTC), Date{2026, time.December, 26}},
	}
	for _, zone := range []*time.Location{time.UTC, tokyo} {
		time.Local = zone
		for _, tt := range tests {
			assert.Equal(t, tt.want, DateOf(tt.in), "%s with Local %s", tt.in, zone)
			assert.Equal(t, tt.want, DateOf(tt.in.Local()), "%s in %s", tt.in, zone)
		}
	}
}

func TestLocation(t *testing.T) {
	assert.Equal(t, "America/Costa_Rica", Location().String())
	assert.Same(t, Location(), Location())
}

func TestDateArithmetic(t *testing.T) {
	d := func(y int, m time.Month, day int) Date { return Date{y, m, day} }

	add := []struct {
		from Date
		n    int
		want Date
	}{
		{d(2026, 12, 31), 1, d(2027, 1, 1)},
		{d(2028, 2, 28), 1, d(2028, 2, 29)},
		{d(2026, 2, 28), 1, d(2026, 3, 1)},
		{d(2027, 1, 1), -1, d(2026, 12, 31)},
		{d(2026, 3, 16), 0, d(2026, 3, 16)},
	}
	for _, tt := range add {
		assert.Equal(t, tt.want, tt.from.AddDays(tt.n), "%s plus %d", tt.from, tt.n)
	}

	between := []struct {
		from, to Date
		want     int
	}{
		{d(2026, 3, 16), d(2027, 3, 16), 365},
		{d(2028, 1, 1), d(2029, 1, 1), 366},
		{d(2027, 1, 1), d(2026, 12, 31), -1},
		{d(2026, 3, 16), d(2026, 3, 16), 0},
		// Further apart than a time.Duration can hold.
		{d(1600, 1, 1), d(2000, 1, 1), 146097},
	}
	for _, tt := range between {
		assert.Equal(t, tt.want, tt.from.DaysUntil(tt.to), "%s to %s", tt.from, tt.to)
	}

	order := []struct {
		a, b Date
		want int
	}{
		{d(2026, 3, 16), d(2026, 3, 16), 0},
		{d(2026, 12, 31), d(2027, 1, 1), -1},
		{d(2026, 4, 1), d(2026, 3, 31), 1},
		{d(2026, 3, 15), d(2026, 3, 16), -1},
	}
	for _, tt := range order {
		assert.Equal(t, tt.want, tt.a.Compare(tt.b), "%s with %s", tt.a, tt.b)
	}
}

func TestDateText(t *testing.T) {
	d := Date{2026, time.March, 6}
	assert.Equal(t, "2026-03-06", d.String())

	out, err := json.Marshal(map[Date]Date{d: d})
	require.NoError(t, err)
	assert.JSONEq(t, `{"2026-03-06":"2026-03-06"}`, string(out))

	var got map[Date]Date
	require.NoError(t, json.Unmarshal(out, &got))
	assert.Equal(t, map[Date]Date{d: d}, got)

	// A dataset is read with the same rules as an input.
	var bad Date
	err = json.Unmarshal([]byte(`"06/03/2026"`), &bad)
	assert.Equal(t, KindInvalidInput, KindOf(err))
	assert.Zero(t, bad)
}
