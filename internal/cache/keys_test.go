package cache

import (
	"log/slog"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
)

// Lookups that are in flight together must not merge unless they ask the same,
// or one taxpayer's data would be returned for another.
func TestLookupsOfDifferentKeysAtOnceGetTheirOwnAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeHacienda{takes: time.Second}
		l := newLookups(f, slog.New(slog.DiscardHandler))
		var wg sync.WaitGroup
		for _, number := range []string{bccr, "2100042005"} {
			wg.Go(func() {
				got, err := l.taxpayers.Taxpayer(t.Context(), number)
				assert.NoError(t, err)
				assert.Equal(t, number, got.ID)
			})
		}
		for _, c := range []string{code, "8314100000100"} {
			wg.Go(func() {
				got, _, err := l.cabys.CabysItem(t.Context(), c)
				assert.NoError(t, err)
				assert.Equal(t, c, got.Code)
			})
		}
		for _, query := range []string{"banca", "seguros"} {
			wg.Go(func() {
				got, err := l.cabys.SearchCabys(t.Context(), query)
				assert.NoError(t, err)
				assert.Equal(t, query, got.Items[0].Description)
			})
		}
		wg.Wait()
	})
}
