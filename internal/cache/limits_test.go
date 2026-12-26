package cache_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/arielcr/costa-rica-mcp/internal/cache"
	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/upstream"
)

// The limit of a load and the limits of upstream only work together: a load
// must have time for the longest wait for a turn and then a whole attempt. These
// tests use both as they are, with the rate of Hacienda.

type transport func(*http.Request) (*http.Response, error)

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) { return t(r) }

func ok() (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("{}"))}, nil
}

// cachedCodes is a lookup of CABYS codes that reaches send.
func cachedCodes(send transport, log io.Writer) *cache.Cabys {
	client := upstream.New(upstream.Config{
		Source:    domain.Hacienda,
		BaseURL:   "https://api.example.test",
		PerSecond: 2,
		Burst:     4,
		Transport: send,
		Log:       slog.New(slog.NewTextHandler(log, nil)),
	})
	item := func(ctx context.Context, code string) (domain.CabysItem, domain.Source, error) {
		var out struct{}
		err := client.GetJSON(ctx, "cabys-code", "/"+code, nil, &out)
		return domain.CabysItem{Code: code}, domain.Source{}, err
	}
	return cache.NewCabys(nil, item, slog.New(slog.DiscardHandler))
}

// A source that stops answering while more is asked than the rate allows, so
// that every call has a long wait for its turn.
func TestASourceThatHangsIsPausedUnderALongQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const hangsAt = 30 * time.Second
		start := time.Now()
		var mu sync.Mutex
		var afterTheHang []time.Duration // when each request went out
		var log bytes.Buffer
		cabys := cachedCodes(func(r *http.Request) (*http.Response, error) {
			since := time.Since(start) - hangsAt
			if since < 0 {
				return ok()
			}
			mu.Lock()
			afterTheHang = append(afterTheHang, since)
			mu.Unlock()
			<-r.Context().Done()
			return nil, r.Context().Err()
		}, &log)

		var wg sync.WaitGroup
		for i := range 3 * 90 {
			wg.Go(func() { _, _, _ = cabys.CabysItem(t.Context(), strconv.Itoa(i)) })
			time.Sleep(time.Second / 3)
		}
		wg.Wait()

		assert.Equal(t, 1, strings.Count(log.String(), "pausing an endpoint"))
		// The third attempt ends after 9 seconds, at 2 requests per second.
		assert.LessOrEqual(t, len(afterTheHang), 20)
		for _, at := range afterTheHang {
			assert.Less(t, at, 10*time.Second)
		}
	})
}

// A slow source that works, asked as much at once as can get a turn.
func TestASlowSourceIsNotPausedUnderALongQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		requests := 0
		var log bytes.Buffer
		cabys := cachedCodes(func(r *http.Request) (*http.Response, error) {
			mu.Lock()
			requests++
			mu.Unlock()
			select {
			case <-r.Context().Done():
				return nil, r.Context().Err()
			case <-time.After(7900 * time.Millisecond): // nearly a whole attempt
				return ok()
			}
		}, &log)

		var wg sync.WaitGroup
		for i := range 14 { // 4 go at once, and the last waits 5 seconds
			wg.Go(func() {
				_, _, err := cabys.CabysItem(t.Context(), strconv.Itoa(i))
				assert.NoError(t, err)
			})
		}
		wg.Wait()

		assert.Equal(t, 14, requests)
		assert.NotContains(t, log.String(), "pausing")
	})
}
