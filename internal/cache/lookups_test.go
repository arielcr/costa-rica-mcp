package cache

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

const (
	bccr = "4000004017"
	code = "8314100000200"
)

// fakeHacienda answers like the adapter, and records what it was asked.
type fakeHacienda struct {
	takes time.Duration
	err   error

	mu    sync.Mutex
	asked []string
}

func (f *fakeHacienda) ask(key string) (domain.Source, error) {
	f.mu.Lock()
	f.asked = append(f.asked, key)
	f.mu.Unlock()
	time.Sleep(f.takes)
	return domain.Source{Name: domain.Hacienda, RetrievedAt: time.Now()}, f.err
}

func (f *fakeHacienda) requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.asked
}

func (f *fakeHacienda) Taxpayer(_ context.Context, number string) (domain.Taxpayer, error) {
	source, err := f.ask(number)
	if err != nil {
		return domain.Taxpayer{}, err
	}
	return domain.Taxpayer{ID: number, Name: "BANCO CENTRAL DE COSTA RICA", Source: source}, nil
}

func (f *fakeHacienda) SearchCabys(_ context.Context, query string) (domain.CabysPage, error) {
	source, err := f.ask(query)
	if err != nil {
		return domain.CabysPage{}, err
	}
	item := domain.CabysItem{Code: code, Description: query, VATPercent: decimal.NewFromInt(13)}
	return domain.CabysPage{Total: 1, Items: []domain.CabysItem{item}, Source: source}, nil
}

func (f *fakeHacienda) CabysItem(_ context.Context, c string) (domain.CabysItem, domain.Source, error) {
	source, err := f.ask(c)
	if err != nil {
		return domain.CabysItem{}, domain.Source{}, err
	}
	return domain.CabysItem{Code: c, VATPercent: decimal.NewFromInt(13)}, source, nil
}

// lookups are the cached calls, each with the key it is tried with.
type lookups struct {
	taxpayers *Taxpayers
	cabys     *Cabys
}

func newLookups(f *fakeHacienda, log *slog.Logger) lookups {
	return lookups{NewTaxpayers(f.Taxpayer, log), NewCabys(f.SearchCabys, f.CabysItem, log)}
}

var operations = map[string]struct {
	key     string
	kept    time.Duration // for this long at least
	dropped time.Duration // and never this long
	call    func(context.Context, lookups) (any, domain.Source, error)
}{
	"taxpayer": {key: bccr, kept: 6 * time.Hour, dropped: 12 * time.Hour, call: func(ctx context.Context, l lookups) (any, domain.Source, error) {
		t, err := l.taxpayers.Taxpayer(ctx, bccr)
		return t, t.Source, err
	}},
	"cabys-search": {key: "banca central", kept: 24 * time.Hour, dropped: 24 * time.Hour, call: func(ctx context.Context, l lookups) (any, domain.Source, error) {
		p, err := l.cabys.SearchCabys(ctx, "banca central")
		return p, p.Source, err
	}},
	"cabys-code": {key: code, kept: 24 * time.Hour, dropped: 24 * time.Hour, call: func(ctx context.Context, l lookups) (any, domain.Source, error) {
		item, source, err := l.cabys.CabysItem(ctx, code)
		return item, source, err
	}},
}

func TestLookupsAreKept(t *testing.T) {
	for op, tt := range operations {
		t.Run(op, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := &fakeHacienda{}
				l := newLookups(f, slog.New(slog.DiscardHandler))

				first, retrieved, err := tt.call(t.Context(), l)
				require.NoError(t, err)

				time.Sleep(tt.kept - time.Nanosecond)
				again, source, err := tt.call(t.Context(), l)
				require.NoError(t, err)
				assert.Equal(t, first, again)
				assert.Equal(t, retrieved.RetrievedAt, source.RetrievedAt, "when it was first retrieved")
				assert.Len(t, f.requests(), 1)

				time.Sleep(tt.dropped - tt.kept + time.Nanosecond)
				_, source, err = tt.call(t.Context(), l)
				require.NoError(t, err)
				assert.Equal(t, time.Now(), source.RetrievedAt)
				assert.Len(t, f.requests(), 2)
			})
		})
	}
}

// With a fixed time, whoever keeps asking for an ID until its answer is dropped
// would know when someone else looked it up.
func TestTaxpayersStoredAtOnceAreNotDroppedAtOnce(t *testing.T) {
	tests := map[string]struct {
		err           error
		kept, dropped time.Duration
	}{
		"found":     {kept: 6 * time.Hour, dropped: 12 * time.Hour},
		"not found": {err: &domain.Error{Kind: domain.KindNotFound}, kept: 30 * time.Minute, dropped: time.Hour},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				const stored = 256 // so many that chance never leaves a sixth of the range without any
				l := newLookups(&fakeHacienda{err: tt.err}, slog.New(slog.DiscardHandler))
				for i := range stored {
					_, err := l.taxpayers.Taxpayer(t.Context(), fmt.Sprintf("19876%04d", i)) // nobody's: design 8.4
					require.Equal(t, tt.err, err)
				}
				left := func() int {
					synctest.Wait()
					return held(t, l.taxpayers.store)
				}
				sixth := (tt.dropped - tt.kept) / 6

				time.Sleep(tt.kept - time.Nanosecond)
				assert.Equal(t, stored, left(), "none is dropped before the range")
				time.Sleep(sixth)
				assert.Less(t, left(), stored, "some are dropped early in it")
				time.Sleep(4 * sixth)
				assert.Greater(t, left(), 0, "some are left late in it")
				time.Sleep(sixth)
				assert.Zero(t, left(), "none is left after it")
			})
		})
	}
}

func TestFailuresThatAreKept(t *testing.T) {
	notFound := &domain.Error{Kind: domain.KindNotFound, Message: "no such record"}
	down := &domain.Error{Kind: domain.KindSourceUnavailable, Message: "down"}
	busy := &domain.Error{Kind: domain.KindBusy, Message: "busy"}

	tests := map[string]struct {
		op      string
		err     error
		kept    time.Duration // for this long at least, or zero if not at all
		dropped time.Duration // and never this long
	}{
		"taxpayer not found":      {op: "taxpayer", err: notFound, kept: 30 * time.Minute, dropped: time.Hour},
		"code not found":          {op: "cabys-code", err: notFound, kept: time.Hour, dropped: time.Hour},
		"search not found":        {op: "cabys-search", err: notFound},
		"taxpayer unavailable":    {op: "taxpayer", err: down},
		"search unavailable":      {op: "cabys-search", err: down},
		"code unavailable":        {op: "cabys-code", err: down},
		"taxpayer while too busy": {op: "taxpayer", err: busy},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := &fakeHacienda{err: tt.err}
				l := newLookups(f, slog.New(slog.DiscardHandler))
				call := func() {
					_, _, err := operations[tt.op].call(t.Context(), l)
					require.ErrorIs(t, err, tt.err)
				}

				call()
				if tt.kept == 0 {
					call()
					assert.Len(t, f.requests(), 2)
					return
				}
				time.Sleep(tt.kept - time.Nanosecond)
				call()
				assert.Len(t, f.requests(), 1)
				time.Sleep(tt.dropped - tt.kept + time.Nanosecond)
				call()
				assert.Len(t, f.requests(), 2)
			})
		})
	}
}

func TestSearchesThatDifferInCaseAccentsOrSpacesShareAnEntry(t *testing.T) {
	f := &fakeHacienda{}
	cabys := newLookups(f, slog.New(slog.DiscardHandler)).cabys

	for _, query := range []string{"Diseño de  Páginas", " diseno de paginas ", "DISEÑO DE PÁGINAS"} {
		_, err := cabys.SearchCabys(t.Context(), query)
		require.NoError(t, err)
	}
	_, err := cabys.SearchCabys(t.Context(), "diseno de pagina")
	require.NoError(t, err)

	// What is asked is the key, so that the answer depends on nothing else.
	assert.Equal(t, []string{"diseno de paginas", "diseno de pagina"}, f.requests())
}

// loggedLines returns the source, operation and cache result of each line, and
// checks that there is nothing else in them.
func loggedLines(t *testing.T, log *bytes.Buffer) []string {
	t.Helper()
	var lines []string
	for line := range strings.Lines(log.String()) {
		var attrs map[string]string
		require.NoError(t, json.Unmarshal([]byte(line), &attrs))
		assert.ElementsMatch(t, []string{"time", "level", "msg", "source", "op", "cache"}, keys(attrs))
		assert.Equal(t, "cache lookup", attrs["msg"])
		lines = append(lines, attrs["source"]+" "+attrs["op"]+" "+attrs["cache"])
	}
	return lines
}

func keys(m map[string]string) []string {
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

func TestLookupsLogHitOrMiss(t *testing.T) {
	for op, tt := range operations {
		t.Run(op, func(t *testing.T) {
			var log bytes.Buffer
			f := &fakeHacienda{}
			l := newLookups(f, slog.New(slog.NewJSONHandler(&log, nil)))

			for range 2 {
				_, _, err := tt.call(t.Context(), l)
				require.NoError(t, err)
			}

			assert.Equal(t, []string{domain.Hacienda + " " + op + " miss", domain.Hacienda + " " + op + " hit"}, loggedLines(t, &log))
			assert.NotContains(t, log.String(), tt.key)
		})
	}
}

func TestAJoinedLookupIsAHit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var log bytes.Buffer
		f := &fakeHacienda{takes: time.Second}
		l := newLookups(f, slog.New(slog.NewJSONHandler(&log, nil)))

		var wg sync.WaitGroup
		for range 3 {
			wg.Go(func() {
				_, err := l.taxpayers.Taxpayer(t.Context(), bccr)
				assert.NoError(t, err)
			})
		}
		wg.Wait()

		assert.ElementsMatch(t,
			[]string{domain.Hacienda + " taxpayer miss", domain.Hacienda + " taxpayer hit", domain.Hacienda + " taxpayer hit"}, loggedLines(t, &log))
		assert.Len(t, f.requests(), 1)
	})
}

// The load goes on after its caller has left and logged, which -race checks.
func TestACallerThatLeavesDuringItsRequestIsAMiss(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var log bytes.Buffer
		f := &fakeHacienda{takes: time.Second}
		l := newLookups(f, slog.New(slog.NewJSONHandler(&log, nil)))
		ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
		defer cancel()

		_, err := l.taxpayers.Taxpayer(ctx, bccr)
		require.ErrorIs(t, err, context.DeadlineExceeded)
		assert.Equal(t, []string{domain.Hacienda + " taxpayer miss"}, loggedLines(t, &log))

		time.Sleep(time.Second)
		got, err := l.taxpayers.Taxpayer(t.Context(), bccr)
		require.NoError(t, err)
		assert.Equal(t, bccr, got.ID)
		assert.Len(t, f.requests(), 1)
	})
}

func TestACallerThatIsAlreadyGoneLogsNothing(t *testing.T) {
	for op, tt := range operations {
		t.Run(op, func(t *testing.T) {
			var log bytes.Buffer
			f := &fakeHacienda{}
			l := newLookups(f, slog.New(slog.NewJSONHandler(&log, nil)))
			gone, cancel := context.WithCancel(t.Context())
			cancel()

			_, _, err := tt.call(gone, l)

			require.ErrorIs(t, err, context.Canceled)
			assert.Empty(t, log.String())
			assert.Empty(t, f.requests())

			// What is in memory is still served to it, and that is a hit.
			_, _, err = tt.call(t.Context(), l)
			require.NoError(t, err)
			log.Reset()
			_, _, err = tt.call(gone, l)
			require.NoError(t, err)
			assert.Equal(t, []string{domain.Hacienda + " " + op + " hit"}, loggedLines(t, &log))
		})
	}
}

func TestStoreSizes(t *testing.T) {
	l := newLookups(&fakeHacienda{}, slog.New(slog.DiscardHandler))

	assert.Equal(t, 5000, l.taxpayers.store.size)
	assert.Equal(t, 2000, l.cabys.searches.size)
	assert.Equal(t, 2000, l.cabys.codes.size)
}
