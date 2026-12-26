package cache

import (
	"bytes"
	"context"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

// fakeIndicators answers like the BCCR's adapter, and records what it was asked.
type fakeIndicators struct {
	err   error
	empty bool // no value in the answer
	asked []string
}

func (f *fakeIndicators) Indicator(_ context.Context, i domain.Indicator, from, to domain.Date) (domain.Series, error) {
	f.asked = append(f.asked, string(i)+" "+from.String()+" "+to.String())
	if f.err != nil {
		return domain.Series{}, f.err
	}
	series := domain.Series{Indicator: i, Source: domain.Source{Name: domain.BCCR, RetrievedAt: time.Now()}}
	if !f.empty {
		series.Observations = []domain.Observation{{Date: to}}
	}
	return series, nil
}

func march(day int) domain.Date { return domain.Date{Year: 2026, Month: time.March, Day: day} }

func TestIndicatorsAreKept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var log bytes.Buffer
		f := &fakeIndicators{}
		c := NewIndicators(f.Indicator, slog.New(slog.NewJSONHandler(&log, nil)))
		ask := func(i domain.Indicator, from, to int) domain.Series {
			got, err := c.Indicator(t.Context(), i, march(from), march(to))
			require.NoError(t, err)
			return got
		}

		first := ask(domain.TasaBasicaPasiva, 1, 8)
		time.Sleep(6*time.Hour - time.Nanosecond)
		assert.Equal(t, first, ask(domain.TasaBasicaPasiva, 1, 8), "with its retrieval time")
		assert.Len(t, f.asked, 1)
		assert.Equal(t, []string{
			domain.BCCR + " indicator miss", domain.BCCR + " indicator hit",
		}, loggedLines(t, &log))

		time.Sleep(time.Nanosecond)
		ask(domain.TasaBasicaPasiva, 1, 8)
		assert.Len(t, f.asked, 2)

		// The indicator and both ends are the key.
		ask(domain.TasaPoliticaMonetaria, 1, 8)
		ask(domain.TasaBasicaPasiva, 2, 8)
		ask(domain.TasaBasicaPasiva, 1, 9)
		assert.Len(t, f.asked, 5)
	})
}

// A range of a year is large: 2,000 of them would take 76 MB.
func TestIndicatorStoreSize(t *testing.T) {
	f := &fakeIndicators{}

	assert.Equal(t, 300, NewIndicators(f.Indicator, slog.New(slog.DiscardHandler)).store.size)
}

// A value can be published at any time, and a kept answer without one would be
// not_found for hours.
func TestAnIndicatorAnswerWithoutValuesIsNotKept(t *testing.T) {
	f := &fakeIndicators{empty: true}
	c := NewIndicators(f.Indicator, slog.New(slog.DiscardHandler))

	for range 2 {
		_, err := c.Indicator(t.Context(), domain.TasaBasicaPasiva, march(1), march(8))
		require.NoError(t, err)
	}

	assert.Len(t, f.asked, 2)
}

func TestIndicatorFailuresAreNotKept(t *testing.T) {
	for _, kind := range []domain.ErrorKind{domain.KindSourceUnavailable, domain.KindBusy} {
		t.Run(string(kind), func(t *testing.T) {
			failure := &domain.Error{Kind: kind, Message: "failed"}
			f := &fakeIndicators{err: failure}
			c := NewIndicators(f.Indicator, slog.New(slog.DiscardHandler))

			for range 2 {
				_, err := c.Indicator(t.Context(), domain.TasaBasicaPasiva, march(1), march(8))
				require.ErrorIs(t, err, failure)
			}

			assert.Len(t, f.asked, 2)
		})
	}
}
