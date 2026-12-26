package cache

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

// loader is a load that takes a while and counts how often it runs.
type loader struct {
	calls atomic.Int64
	takes time.Duration
	ttl   time.Duration
	value string
	err   error
}

func (l *loader) load(context.Context) (string, time.Duration, error) {
	l.calls.Add(1)
	time.Sleep(l.takes)
	return l.value, l.ttl, l.err
}

type result struct {
	value string
	err   error
}

// together makes n calls of Do for one key at the same time.
func together(s *Store[string], n int, load func(context.Context) (string, time.Duration, error)) []result {
	results := make([]result, n)
	var wg sync.WaitGroup
	for i := range results {
		wg.Go(func() {
			results[i].value, _, results[i].err = s.Do(context.Background(), "key", load)
		})
	}
	wg.Wait()
	return results
}

func TestDoLoadsOnceForConcurrentCallers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewStore[string](10)
		l := &loader{takes: time.Second, ttl: time.Hour, value: "v"}

		for _, r := range together(s, 50, l.load) {
			require.NoError(t, r.err)
			assert.Equal(t, "v", r.value)
		}
		v, _, err := s.Do(t.Context(), "key", l.load)

		require.NoError(t, err)
		assert.Equal(t, "v", v)
		assert.EqualValues(t, 1, l.calls.Load())
	})
}

// cancelsNothing lets a test act between the lookup of Do and its joining of a
// load, which is when Do asks for the context's error.
type cancelsNothing struct {
	context.Context
	between func()
}

func (c cancelsNothing) Err() error {
	c.between()
	return nil
}

func TestDoDoesNotRepeatALoadThatEndedMeanwhile(t *testing.T) {
	s := NewStore[string](10)
	l := &loader{ttl: time.Hour, value: "second"}
	ctx := cancelsNothing{Context: context.Background(), between: func() { s.Put("key", "first", time.Hour) }}

	v, _, err := s.Do(ctx, "key", l.load)

	require.NoError(t, err)
	assert.Equal(t, "first", v)
	assert.Zero(t, l.calls.Load())
}

func TestDoOutlivesACallerThatCancels(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewStore[string](10)
		var calls atomic.Int64
		load := func(ctx context.Context) (string, time.Duration, error) {
			calls.Add(1)
			select {
			case <-ctx.Done():
				return "", 0, ctx.Err()
			case <-time.After(time.Second):
				return "v", time.Hour, nil
			}
		}

		ctx, cancel := context.WithCancel(t.Context())
		start := time.Now()
		var first error
		var waited time.Duration
		var wg sync.WaitGroup
		wg.Go(func() {
			_, _, first = s.Do(ctx, "key", load)
			waited = time.Since(start)
		})
		synctest.Wait() // the first caller has started the load
		var others []result
		wg.Go(func() { others = together(s, 49, load) })
		synctest.Wait()
		cancel()
		wg.Wait()

		assert.ErrorIs(t, first, context.Canceled)
		assert.Zero(t, waited, "a canceled caller doesn't wait for the load")
		require.Len(t, others, 49)
		for _, r := range others {
			require.NoError(t, r.err)
			assert.Equal(t, "v", r.value)
		}
		assert.EqualValues(t, 1, calls.Load())
	})
}

func TestDoKeepsTheValueOfAnAbandonedLoad(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewStore[string](10)
		l := &loader{takes: time.Second, ttl: time.Hour, value: "v"}
		ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
		defer cancel()

		_, _, err := s.Do(ctx, "key", l.load)
		require.ErrorIs(t, err, context.DeadlineExceeded)
		time.Sleep(time.Second)

		v, ok := s.Get("key")
		assert.True(t, ok)
		assert.Equal(t, "v", v)
	})
}

func TestDoLoadsNothingForACallerThatIsGone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewStore[string](10)
		l := &loader{ttl: time.Hour}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		_, _, err := s.Do(ctx, "key", l.load)
		synctest.Wait()

		assert.ErrorIs(t, err, context.Canceled)
		assert.Zero(t, l.calls.Load())
	})
}

func TestDoLimitsTheLoad(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		type key struct{}
		s := NewStore[string](10)
		start := time.Now()
		// The caller's own limit is longer, and must not be the one of the load.
		ctx, cancel := context.WithTimeout(context.WithValue(t.Context(), key{}, "kept"), time.Hour)
		defer cancel()

		var value any
		_, _, err := s.Do(ctx, "key", func(ctx context.Context) (string, time.Duration, error) {
			value = ctx.Value(key{})
			<-ctx.Done()
			return "", 0, ctx.Err()
		})

		assert.ErrorIs(t, err, context.DeadlineExceeded)
		assert.Equal(t, 14*time.Second, time.Since(start))
		assert.Equal(t, "kept", value)
	})
}

func TestDoKeepsNeitherErrorsNorWhatHasNoTTL(t *testing.T) {
	down := errors.New("down")
	tests := map[string]*loader{
		"error":          {ttl: time.Hour, value: "v", err: down},
		"ttl of zero":    {value: "v"},
		"ttl below zero": {ttl: -time.Second, value: "v"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			s := NewStore[string](10)

			for range 2 {
				_, _, err := s.Do(t.Context(), "key", tt.load)
				assert.ErrorIs(t, err, tt.err)
			}

			assert.EqualValues(t, 2, tt.calls.Load())
			_, ok := s.Get("key")
			assert.False(t, ok)
		})
	}
}

func TestDoTurnsAPanicIntoAnError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewStore[string](10)

		results := together(s, 50, func(context.Context) (string, time.Duration, error) {
			time.Sleep(time.Second)
			panic("secret 198760543")
		})

		for _, r := range results {
			require.Error(t, r.err)
			assert.Empty(t, r.value)
			assert.Equal(t, domain.KindInternal, domain.KindOf(r.err))
			var typed *domain.Error
			assert.NotErrorAs(t, r.err, &typed, "a tool has to log it")
			assert.ErrorContains(t, r.err, "store_test.go", "the stack says where")
			assert.NotContains(t, r.err.Error(), "198760543", "the value can hold an ID")
		}

		v, _, err := s.Do(t.Context(), "key", (&loader{ttl: time.Hour, value: "v"}).load)
		require.NoError(t, err)
		assert.Equal(t, "v", v)
	})
}

func TestEntryExpiresAtItsTTL(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewStore[string](10)
		s.Put("key", "old", time.Minute)

		time.Sleep(time.Minute - time.Nanosecond)
		v, ok := s.Get("key")
		require.True(t, ok)
		assert.Equal(t, "old", v)

		time.Sleep(time.Nanosecond)
		v, ok = s.Get("key")
		assert.False(t, ok)
		assert.Empty(t, v)
	})
}

func TestDoDoesNotServeAnExpiredValue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewStore[string](10)
		s.Put("key", "old", time.Minute)
		time.Sleep(time.Minute)
		down := errors.New("down")

		v, _, err := s.Do(t.Context(), "key", (&loader{err: down}).load)

		assert.ErrorIs(t, err, down)
		assert.Empty(t, v)
	})
}

func TestForeverDoesNotExpire(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewStore[string](10)
		s.Put("key", "v", Forever)

		time.Sleep(100 * 365 * 24 * time.Hour)

		_, ok := s.Get("key")
		assert.True(t, ok)
	})
}

func TestLeastRecentlyUsedLeavesFirst(t *testing.T) {
	tests := map[string]struct {
		use  func(*Store[string])
		gone string
	}{
		"the oldest":           {use: func(*Store[string]) {}, gone: "a"},
		"a read is a use":      {use: func(s *Store[string]) { s.Get("a") }, gone: "b"},
		"a new value is a use": {use: func(s *Store[string]) { s.Put("a", "a", time.Hour) }, gone: "b"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			s := NewStore[string](2)
			s.Put("a", "a", time.Hour)
			s.Put("b", "b", time.Hour)
			tt.use(s)

			s.Put("c", "c", time.Hour)

			for _, key := range []string{"a", "b", "c"} {
				v, ok := s.Get(key)
				assert.Equal(t, key != tt.gone, ok, key)
				if ok {
					assert.Equal(t, key, v)
				}
			}
		})
	}
}

func TestWhatIsNotKeptEvictsNothing(t *testing.T) {
	for _, ttl := range []time.Duration{0, -time.Second} {
		s := NewStore[string](1)
		s.Put("a", "a", time.Hour)

		s.Put("b", "b", ttl)

		_, ok := s.Get("a")
		assert.True(t, ok, ttl)
	}
}

func TestPutReplaces(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewStore[string](2)
		s.Put("key", "old", time.Minute)
		s.Put("key", "new", time.Hour)
		time.Sleep(time.Minute)

		v, ok := s.Get("key")

		assert.True(t, ok)
		assert.Equal(t, "new", v)
	})
}

// held returns how many values s has in memory.
func held[V any](t *testing.T, s *Store[V]) int {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	require.Equal(t, len(s.entries), s.recent.Len())
	return len(s.entries)
}

// timerOf returns the timer that removes key, or nil if nothing will.
func timerOf(s *Store[string], key string) *time.Timer {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.entries[key].Value.(*entry[string]).timer
}

func TestExpiredValuesLeaveWithoutARead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewStore[string](10)
		s.Put("a", "a", time.Minute)
		s.Put("b", "b", time.Hour)

		time.Sleep(time.Minute)
		synctest.Wait()
		assert.Equal(t, 1, held(t, s))

		time.Sleep(time.Hour - time.Minute)
		synctest.Wait()
		assert.Zero(t, held(t, s))
	})
}

func TestAnExpiredValuePushesNoLiveOneOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewStore[string](2)
		s.Put("live", "v", time.Hour)
		s.Put("short", "v", time.Minute)
		time.Sleep(time.Minute)
		synctest.Wait()

		s.Put("new", "v", time.Hour)

		_, ok := s.Get("live")
		assert.True(t, ok)
	})
}

func TestATimerThatFiresLateLeavesTheNewerValue(t *testing.T) {
	s := NewStore[string](10)
	s.Put("key", "old", time.Minute)
	old := s.entries["key"]
	s.Put("key", "new", time.Hour)

	// What the old timer does if it had already fired when it was stopped.
	s.expire(old)

	v, ok := s.Get("key")
	assert.True(t, ok)
	assert.Equal(t, "new", v)
}

func TestTheTimerStopsWhenItsValueLeaves(t *testing.T) {
	tests := map[string]func(*Store[string]){
		"replaced": func(s *Store[string]) { s.Put("key", "new", time.Hour) },
		"evicted":  func(s *Store[string]) { s.Put("other", "v", time.Hour) },
	}
	for name, leave := range tests {
		t.Run(name, func(t *testing.T) {
			s := NewStore[string](1)
			s.Put("key", "v", time.Hour)
			timer := timerOf(s, "key")

			leave(s)

			assert.False(t, timer.Stop(), "it was still running")
		})
	}
}

func TestForeverHasNoTimer(t *testing.T) {
	s := NewStore[string](1)
	s.Put("key", "v", Forever)

	assert.Nil(t, timerOf(s, "key"))
}

// A timer stops while a computer sleeps, so it can be late.
func TestAnExpiredValueIsNotReturnedBeforeItsTimerFires(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewStore[string](10)
		s.Put("key", "v", time.Minute)
		timerOf(s, "key").Stop()
		time.Sleep(time.Minute)

		_, ok := s.Get("key")

		assert.False(t, ok)
	})
}

// The monotonic clock stops during a sleep too, and Round(0) is how a time
// leaves it behind.
func TestAgeIsOfTheWallClock(t *testing.T) {
	s := NewStore[string](1)
	s.Put("key", "v", time.Hour)

	stored := s.entries["key"].Value.(*entry[string]).stored

	assert.Equal(t, stored.Round(0), stored)
}
