// Package cache keeps in memory what the sources answered, so that the same
// question isn't asked twice.
//
// The LRU is written here because each value needs a ttl of its own and an age
// by the wall clock, which goes on while a computer sleeps.
package cache

import (
	"container/list"
	"context"
	"fmt"
	"math"
	"runtime/debug"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// Forever is the ttl of a value that doesn't change.
const Forever = time.Duration(math.MaxInt64)

// loadTimeout bounds a load, which no caller can cancel. It depends on the
// limits of internal/upstream: it has to cover the longest wait for a turn (5
// seconds), one whole attempt (8) and a margin. With less, a slow source that
// works would be cut off and paused after a wait.
const loadTimeout = 14 * time.Second

// Store keeps up to a number of values, each for its own time, and forgets the
// least recently used one first. A value leaves memory when its time ends,
// whether or not anyone asks for it. A value is shared with everyone who reads it,
// so nothing may write to it, nor to what its slices and pointers hold.
type Store[V any] struct {
	size  int
	loads singleflight.Group

	mu      sync.Mutex // guards the two below, and is never held during a load
	entries map[string]*list.Element
	recent  *list.List // of *entry[V], the most recently used first
}

type entry[V any] struct {
	key    string
	value  V
	stored time.Time
	ttl    time.Duration
	timer  *time.Timer // removes the entry when it expires; nil for Forever
}

// NewStore makes a Store of up to size values.
func NewStore[V any](size int) *Store[V] {
	return &Store[V]{size: size, entries: map[string]*list.Element{}, recent: list.New()}
}

// Get returns the value of key, unless it has expired.
func (s *Store[V]) Get(key string) (V, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var zero V
	el, ok := s.entries[key]
	if !ok {
		return zero, false
	}
	e := el.Value.(*entry[V])
	// The age is compared, so that nothing is ever added to Forever.
	if time.Since(e.stored) >= e.ttl {
		s.remove(el)
		return zero, false
	}
	s.recent.MoveToFront(el)
	return e.value, true
}

// Put keeps v for ttl. A ttl of zero or less keeps nothing.
func (s *Store[V]) Put(key string, v V, ttl time.Duration) {
	if ttl <= 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if el, ok := s.entries[key]; ok {
		s.remove(el)
	}
	// Round(0) leaves the monotonic clock behind, so that the age is of the wall
	// clock. The other one stops while a computer sleeps.
	e := &entry[V]{key: key, value: v, stored: time.Now().Round(0), ttl: ttl}
	el := s.recent.PushFront(e)
	s.entries[key] = el
	if ttl != Forever {
		e.timer = time.AfterFunc(ttl, func() { s.expire(el) })
	}
	if s.recent.Len() > s.size {
		s.remove(s.recent.Back())
	}
}

// expire removes el when its timer fires.
func (s *Store[V]) expire(el *list.Element) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// The timer may have fired just as el left, and its key may hold a newer
	// value by now.
	if s.entries[el.Value.(*entry[V]).key] == el {
		s.remove(el)
	}
}

// remove needs s.mu.
func (s *Store[V]) remove(el *list.Element) {
	e := s.recent.Remove(el).(*entry[V])
	delete(s.entries, e.key)
	if e.timer != nil {
		e.timer.Stop()
	}
}

// Do returns the cached value or loads it once for all concurrent callers. The
// ttl that load returns is how long the value is kept, and zero means not at
// all. Errors are never kept.
//
// The load belongs to no caller. A caller whose context ends gets that error at
// once, and the load goes on for the others, with the values of the context of
// the caller that started it and a time limit of its own.
func (s *Store[V]) Do(ctx context.Context, key string, load func(context.Context) (V, time.Duration, error)) (V, error) {
	v, _, err := s.do(ctx, key, load)
	return v, err
}

// do is Do, and also reports whether the call got anywhere: it read a value, or
// it started or joined a load.
func (s *Store[V]) do(ctx context.Context, key string, load func(context.Context) (V, time.Duration, error)) (V, bool, error) {
	var zero V
	if v, ok := s.Get(key); ok {
		return v, true, nil
	}
	// Nothing is asked of a source for a caller that is already gone.
	if err := ctx.Err(); err != nil {
		return zero, false, err
	}
	done := s.loads.DoChan(key, func() (any, error) {
		// A load may have ended since the lookup above.
		if v, ok := s.Get(key); ok {
			return v, nil
		}
		v, ttl, err := s.load(context.WithoutCancel(ctx), load)
		if err != nil {
			return nil, err
		}
		s.Put(key, v, ttl)
		return v, nil
	})
	select {
	case <-ctx.Done():
		return zero, true, ctx.Err()
	case r := <-done:
		if r.Err != nil {
			return zero, true, r.Err
		}
		v, _ := r.Val.(V) // fails only for a nil interface, which is zero
		return v, true, nil
	}
}

// load runs one load. It recovers a panic itself, because singleflight would
// raise it again in a new goroutine, where nothing can recover it and the
// process would end.
func (s *Store[V]) load(ctx context.Context, load func(context.Context) (V, time.Duration, error)) (v V, ttl time.Duration, err error) {
	ctx, cancel := context.WithTimeout(ctx, loadTimeout)
	defer cancel()
	defer func() {
		// The value of the panic is left out: it can hold anything.
		if recover() != nil {
			err = fmt.Errorf("load panicked\n%s", debug.Stack())
		}
	}()
	return load(ctx)
}
