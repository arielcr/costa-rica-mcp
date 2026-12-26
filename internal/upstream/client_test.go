package upstream_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/upstream"
)

const okBody = `{"name":"ok"}`

type payload struct {
	Name string `json:"name"`
}

// source is a fake public service behind the client.
type source struct {
	// reply answers the request number n, from 0.
	reply func(n int, r *http.Request) (*http.Response, error)

	mu       sync.Mutex
	requests []*http.Request
	times    []time.Time
}

func (s *source) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	n := len(s.requests)
	s.requests = append(s.requests, r)
	s.times = append(s.times, time.Now())
	s.mu.Unlock()
	return s.reply(n, r)
}

func (s *source) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.requests)
}

func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}

// answers replies with the statuses in order, and with the last one from then on.
func answers(statuses ...int) *source {
	return &source{reply: func(n int, _ *http.Request) (*http.Response, error) {
		return response(statuses[min(n, len(statuses)-1)], okBody), nil
	}}
}

// hang is a request that gets no answer.
func hang(r *http.Request) (*http.Response, error) {
	<-r.Context().Done()
	return nil, r.Context().Err()
}

// config has a limit that no test notices. The tests of the limit lower it.
func config(s *source) upstream.Config {
	return upstream.Config{
		Source:    "Hacienda",
		BaseURL:   "https://api.example.test",
		PerSecond: 1000,
		Burst:     1000,
		UserAgent: "costa-rica-mcp/test (+https://github.com/arielcr/costa-rica-mcp)",
		Transport: s,
		Log:       slog.New(slog.DiscardHandler),
	}
}

func get(ctx context.Context, c *upstream.Client, op string) error {
	var out payload
	return c.GetJSON(ctx, op, "/x", nil, &out)
}

// requireError checks the kind of a failed call and returns its error.
func requireError(t *testing.T, err error, kind domain.ErrorKind) *domain.Error {
	t.Helper()
	var e *domain.Error
	require.ErrorAs(t, err, &e)
	require.Equal(t, kind, e.Kind, e.Message)
	assert.Equal(t, "Hacienda", e.Source)
	return e
}

// requirePaused checks that a call of op is refused at once, without a request.
func requirePaused(t *testing.T, c *upstream.Client, s *source, op string, retryAfter time.Duration) {
	t.Helper()
	before, start := s.count(), time.Now()
	e := requireError(t, get(t.Context(), c, op), domain.KindSourceUnavailable)
	assert.Equal(t, retryAfter, e.RetryAfter)
	assert.Equal(t, before, s.count(), "requests")
	assert.Zero(t, time.Since(start))
}

// requireOpen checks that a call of op reaches the source.
func requireOpen(t *testing.T, c *upstream.Client, s *source, op string) {
	t.Helper()
	before := s.count()
	_ = get(t.Context(), c, op)
	assert.Greater(t, s.count(), before, "%s is paused", op)
}

// together makes n calls at once and returns their errors.
func together(ctx context.Context, c *upstream.Client, n int) []error {
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() { errs[i] = get(ctx, c, "taxpayer") })
	}
	wg.Wait()
	return errs
}

// since lists when the requests went out, counted from start.
func since(s *source, start time.Time) []time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	var got []time.Duration
	for _, at := range s.times {
		got = append(got, at.Sub(start).Round(time.Millisecond))
	}
	slices.Sort(got)
	return got
}

func TestRequest(t *testing.T) {
	s := answers(200)
	cfg := config(s)
	cfg.Header = http.Header{"Authorization": {"Bearer token"}}
	c := upstream.New(cfg)

	var out payload
	err := c.GetJSON(t.Context(), "cabys-search", "/fe/cabys", url.Values{"q": {"a&b=c/%"}, "top": {"25"}}, &out)

	require.NoError(t, err)
	assert.Equal(t, "ok", out.Name)
	require.Equal(t, 1, s.count())
	r := s.requests[0]
	assert.Equal(t, http.MethodGet, r.Method)
	assert.Equal(t, "https://api.example.test/fe/cabys?q=a%26b%3Dc%2F%25&top=25", r.URL.String())
	assert.Equal(t, cfg.UserAgent, r.Header.Get("User-Agent"))
	assert.Equal(t, "Bearer token", r.Header.Get("Authorization"))
}

func TestLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := answers(200)
		cfg := config(s)
		cfg.PerSecond, cfg.Burst = 2, 4
		c := upstream.New(cfg)
		start := time.Now()

		for _, err := range together(t.Context(), c, 10) {
			require.NoError(t, err)
		}

		ms := time.Millisecond
		assert.Equal(t, []time.Duration{
			0, 0, 0, 0, 500 * ms, 1000 * ms, 1500 * ms, 2000 * ms, 2500 * ms, 3000 * ms,
		}, since(s, start))
	})
}

func TestBusy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := answers(200)
		cfg := config(s)
		cfg.PerSecond, cfg.Burst = 2, 4
		c := upstream.New(cfg)

		// 4 go at once and 10 more wait up to 5 seconds.
		var wg sync.WaitGroup
		wg.Go(func() {
			for _, err := range together(t.Context(), c, 14) {
				assert.NoError(t, err)
			}
		})
		synctest.Wait()

		start := time.Now()
		for range 20 {
			e := requireError(t, get(t.Context(), c, "taxpayer"), domain.KindBusy)
			assert.Equal(t, 5500*time.Millisecond, e.RetryAfter.Round(time.Millisecond))
			assert.Equal(t, "too many requests to Hacienda are already waiting. Try again in about 6 seconds", e.Message)
		}
		assert.Zero(t, time.Since(start))
		assert.Equal(t, 4, s.count())

		// The refused calls gave their turns back.
		time.Sleep(500 * time.Millisecond)
		assert.NoError(t, get(t.Context(), c, "taxpayer"))
		wg.Wait()
		assert.Equal(t, 15, s.count())
	})
}

func TestCanceledWhileWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := answers(200)
		cfg := config(s)
		cfg.PerSecond, cfg.Burst = 1, 1
		c := upstream.New(cfg)
		start := time.Now()
		require.NoError(t, get(t.Context(), c, "taxpayer"))

		ctx, cancel := context.WithCancel(t.Context())
		var err error
		var wg sync.WaitGroup
		wg.Go(func() { err = get(ctx, c, "taxpayer") })
		synctest.Wait()
		cancel()
		wg.Wait()
		require.ErrorIs(t, err, context.Canceled)

		// The next call takes the turn that was given back.
		require.NoError(t, get(t.Context(), c, "taxpayer"))
		assert.Equal(t, []time.Duration{0, time.Second}, since(s, start))
	})
}

func TestTurnAfterTheDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := answers(200)
		cfg := config(s)
		cfg.PerSecond, cfg.Burst = 1, 1
		c := upstream.New(cfg)
		require.NoError(t, get(t.Context(), c, "taxpayer"))

		ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
		defer cancel()
		start := time.Now()
		e := requireError(t, get(ctx, c, "taxpayer"), domain.KindBusy)

		assert.Equal(t, time.Second, e.RetryAfter)
		assert.Zero(t, time.Since(start))
		assert.Equal(t, 1, s.count())
	})
}

func TestRetry(t *testing.T) {
	refused := errors.New("connection refused")
	for _, tc := range []struct {
		name     string
		first    func(r *http.Request) (*http.Response, error)
		requests int
		ok       bool
	}{
		{"502", func(*http.Request) (*http.Response, error) { return response(502, ""), nil }, 2, true},
		{"503", func(*http.Request) (*http.Response, error) { return response(503, ""), nil }, 2, true},
		{"504", func(*http.Request) (*http.Response, error) { return response(504, ""), nil }, 2, true},
		{"connection error", func(*http.Request) (*http.Response, error) { return nil, refused }, 2, true},
		{"connection lost in the body", func(*http.Request) (*http.Response, error) {
			res := response(200, "")
			res.Body = io.NopCloser(&failingReader{io.ErrUnexpectedEOF})
			return res, nil
		}, 2, true},
		{"timeout", hang, 1, false},
		{"400", func(*http.Request) (*http.Response, error) { return response(400, ""), nil }, 1, false},
		{"403", func(*http.Request) (*http.Response, error) { return response(403, ""), nil }, 1, false},
		{"404", func(*http.Request) (*http.Response, error) { return response(404, ""), nil }, 1, false},
		{"429", func(*http.Request) (*http.Response, error) { return response(429, ""), nil }, 1, false},
		{"500", func(*http.Request) (*http.Response, error) { return response(500, ""), nil }, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := &source{reply: func(n int, r *http.Request) (*http.Response, error) {
					if n == 0 {
						return tc.first(r)
					}
					return response(200, okBody), nil
				}}
				cfg := config(s)
				cfg.PerSecond, cfg.Burst = 1, 1
				c := upstream.New(cfg)
				start := time.Now()

				err := get(t.Context(), c, "taxpayer")

				assert.Equal(t, tc.requests, s.count())
				assert.Equal(t, tc.ok, err == nil, "error: %v", err)
				if tc.requests == 2 {
					// The retry waits for its turn like any call.
					assert.Equal(t, []time.Duration{0, time.Second}, since(s, start))
				}
			})
		})
	}
}

type failingReader struct{ err error }

func (r *failingReader) Read([]byte) (int, error) { return 0, r.err }

func TestRetryWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := answers(503, 200)
		c := upstream.New(config(s))
		start := time.Now()

		require.NoError(t, get(t.Context(), c, "taxpayer"))

		assert.GreaterOrEqual(t, time.Since(start), 200*time.Millisecond)
		assert.Less(t, time.Since(start), 500*time.Millisecond)
	})
}

func TestAttemptTakesUpToEightSeconds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &source{reply: func(_ int, r *http.Request) (*http.Response, error) { return hang(r) }}
		c := upstream.New(config(s))
		start := time.Now()

		e := requireError(t, get(t.Context(), c, "taxpayer"), domain.KindSourceUnavailable)

		assert.Equal(t, 8*time.Second, time.Since(start))
		assert.Equal(t, "Hacienda didn't answer in time. Try again later", e.Message)
	})
}

func TestPauseAfterThreeFailures(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := answers(500)
		c := upstream.New(config(s))
		for range 3 {
			assert.Error(t, get(t.Context(), c, "taxpayer"))
		}

		requirePaused(t, c, s, "taxpayer", time.Minute)
		requireOpen(t, c, s, "cabys-code")

		time.Sleep(59 * time.Second)
		requirePaused(t, c, s, "taxpayer", time.Second)

		time.Sleep(time.Second)
		for range 3 {
			requireOpen(t, c, s, "taxpayer")
		}
		requirePaused(t, c, s, "taxpayer", time.Minute)
	})
}

func TestTheFailureThatPausesSaysForHowLong(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := upstream.New(config(answers(302)))
		for range 2 {
			e := requireError(t, get(t.Context(), c, "taxpayer"), domain.KindSourceUnavailable)
			assert.Zero(t, e.RetryAfter)
			assert.Equal(t, "Hacienda didn't give a usable answer. Try again later", e.Message)
		}

		e := requireError(t, get(t.Context(), c, "taxpayer"), domain.KindSourceUnavailable)

		assert.Equal(t, time.Minute, e.RetryAfter)
		assert.Equal(t, "Hacienda didn't give a usable answer. Try again in about 60 seconds", e.Message)
	})
}

func TestSuccessResetsTheFailures(t *testing.T) {
	for _, status := range []int{200, 404} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := answers(500, 500, status, 500, 500, 200)
				c := upstream.New(config(s))
				for range 5 {
					_ = get(t.Context(), c, "taxpayer")
				}
				requireOpen(t, c, s, "taxpayer")
			})
		})
	}
}

func TestCallerThatGivesUpDoesNotCount(t *testing.T) {
	for _, tc := range []struct {
		name  string
		reply func(r *http.Request) (*http.Response, error)
	}{
		{"during the request", hang},
		{"before the retry", func(*http.Request) (*http.Response, error) { return response(503, ""), nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := &source{reply: func(_ int, r *http.Request) (*http.Response, error) { return tc.reply(r) }}
				c := upstream.New(config(s))
				for range 5 {
					ctx, cancel := context.WithCancel(t.Context())
					var err error
					var wg sync.WaitGroup
					wg.Go(func() { err = get(ctx, c, "taxpayer") })
					synctest.Wait()
					cancel()
					wg.Wait()
					require.ErrorIs(t, err, context.Canceled)
				}
				assert.Equal(t, 5, s.count())
				requireOpen(t, c, s, "taxpayer")
			})
		})
	}
}

func TestCanceledBeforeTheCall(t *testing.T) {
	s := answers(200)
	c := upstream.New(config(s))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	require.ErrorIs(t, get(ctx, c, "taxpayer"), context.Canceled)
	assert.Zero(t, s.count())
}

// A call can wait for its turn and then have less than an attempt's time left.
// The source did nothing wrong then.
func TestAttemptCutByTheCallerDoesNotCount(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &source{reply: func(_ int, r *http.Request) (*http.Response, error) { return hang(r) }}
		var logs bytes.Buffer
		cfg := config(s)
		cfg.Log = slog.New(slog.NewTextHandler(&logs, nil))
		c := upstream.New(cfg)

		for range 5 {
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second-time.Millisecond)
			e := requireError(t, get(ctx, c, "taxpayer"), domain.KindSourceUnavailable)
			cancel()
			assert.Equal(t, "Hacienda didn't answer in time. Try again later", e.Message)
			assert.Zero(t, e.RetryAfter)
		}

		assert.NotContains(t, logs.String(), "pausing")
		requireOpen(t, c, s, "taxpayer")
	})
}

func TestAttemptThatUsedItsTimeCounts(t *testing.T) {
	for name, deadline := range map[string]time.Duration{
		"caller with more time":      10 * time.Second,
		"caller out of time as well": 8 * time.Second,
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := &source{reply: func(_ int, r *http.Request) (*http.Response, error) { return hang(r) }}
				c := upstream.New(config(s))
				for range 3 {
					ctx, cancel := context.WithTimeout(t.Context(), deadline)
					_ = requireError(t, get(ctx, c, "taxpayer"), domain.KindSourceUnavailable)
					cancel()
				}
				requirePaused(t, c, s, "taxpayer", time.Minute)
			})
		})
	}
}

// The first answer was a failure, whatever happens to the retry.
func TestRetryCutByTheCallerLeavesTheFirstAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &source{reply: func(n int, r *http.Request) (*http.Response, error) {
			if n%2 == 0 {
				return response(503, ""), nil
			}
			return hang(r)
		}}
		c := upstream.New(config(s))
		for range 3 {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			e := requireError(t, get(ctx, c, "taxpayer"), domain.KindSourceUnavailable)
			cancel()
			assert.Contains(t, e.Message, "didn't give a usable answer")
		}
		assert.Equal(t, 6, s.count())
		requirePaused(t, c, s, "taxpayer", time.Minute)
	})
}

func TestTooManyRequestsPausesTheHost(t *testing.T) {
	// The bubble starts at this time.
	start := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	date := func(d time.Duration) string { return start.Add(d).Format(http.TimeFormat) }

	for _, tc := range []struct {
		name, retryAfter string
		want             time.Duration
	}{
		{"no header", "", 10 * time.Minute},
		{"longer", "1200", 20 * time.Minute},
		{"shorter", "5", 10 * time.Minute},
		{"negative", "-1200", 10 * time.Minute},
		{"not a number", "soon", 10 * time.Minute},
		{"over a day", "90000", 24 * time.Hour},
		{"overflows a duration", "9223372036854775807", 24 * time.Hour},
		{"overflows an integer", "99999999999999999999", 24 * time.Hour},
		{"a later date", date(20 * time.Minute), 20 * time.Minute},
		{"a past date", date(-time.Hour), 10 * time.Minute},
		{"a far date", "Fri, 31 Dec 9999 23:59:59 GMT", 24 * time.Hour},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				require.Equal(t, start, time.Now().UTC())
				s := &source{reply: func(n int, _ *http.Request) (*http.Response, error) {
					if n > 0 {
						return response(200, okBody), nil
					}
					res := response(429, "")
					res.Header.Set("Retry-After", tc.retryAfter)
					return res, nil
				}}
				c := upstream.New(config(s))

				e := requireError(t, get(t.Context(), c, "taxpayer"), domain.KindSourceUnavailable)
				assert.Equal(t, tc.want, e.RetryAfter)
				assert.Equal(t, 1, s.count(), "a 429 isn't retried")

				for _, op := range []string{"taxpayer", "cabys-search", "rate-today"} {
					requirePaused(t, c, s, op, tc.want)
				}
				time.Sleep(tc.want)
				require.NoError(t, get(t.Context(), c, "taxpayer"))
			})
		})
	}
}

func TestWaitingCallsRespectThePause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := answers(429, 200)
		cfg := config(s)
		cfg.PerSecond, cfg.Burst = 1, 1
		var logs bytes.Buffer
		cfg.Log = slog.New(slog.NewTextHandler(&logs, nil))
		c := upstream.New(cfg)

		errs := together(t.Context(), c, 5)

		for _, err := range errs {
			_ = requireError(t, err, domain.KindSourceUnavailable)
		}
		assert.Equal(t, 1, s.count())
		assert.Equal(t, 1, strings.Count(logs.String(), "pausing"))
	})
}

func TestAttackerCannotSwitchTheServerOff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &source{reply: func(_ int, r *http.Request) (*http.Response, error) {
			if r.URL.Path == "/odd" {
				return response(403, "<html>Forbidden</html>"), nil
			}
			return response(200, okBody), nil
		}}
		cfg := config(s)
		var logs bytes.Buffer
		cfg.Log = slog.New(slog.NewTextHandler(&logs, nil))
		c := upstream.New(cfg)
		attack := func() error {
			var out payload
			return c.GetJSON(t.Context(), "cabys-search", "/odd", nil, &out)
		}

		for round := 1; round <= 2; round++ {
			for i := range 5 {
				e := requireError(t, attack(), domain.KindSourceUnavailable)
				if i < 4 {
					assert.Zero(t, e.RetryAfter)
				} else {
					assert.Equal(t, time.Minute, e.RetryAfter)
				}
			}
			requirePaused(t, c, s, "cabys-search", time.Minute)
			for _, op := range []string{"taxpayer", "rate-today", "cabys-code"} {
				assert.NoError(t, get(t.Context(), c, op), op)
			}
			assert.Equal(t, round, strings.Count(logs.String(), "pausing"))
			assert.NotContains(t, logs.String(), "pausing every")
			time.Sleep(time.Minute)
		}
	})
}

func TestSuccessResetsTheRefusals(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := answers(403, 403, 403, 403, 200, 403, 403, 403, 403, 200)
		c := upstream.New(config(s))
		for range 9 {
			_ = get(t.Context(), c, "cabys-search")
		}
		requireOpen(t, c, s, "cabys-search")
	})
}

func TestRefusalsAndFailuresAreCountedApart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Two failures and four refusals, mixed, then the third failure.
		s := answers(500, 403, 403, 500, 403, 403, 500)
		c := upstream.New(config(s))
		for range 6 {
			_ = get(t.Context(), c, "taxpayer")
		}
		requireOpen(t, c, s, "taxpayer")
		requirePaused(t, c, s, "taxpayer", time.Minute)
	})
}

func TestCallsInFlightStartOnePause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &source{reply: func(int, *http.Request) (*http.Response, error) {
			time.Sleep(time.Second)
			return response(500, ""), nil
		}}
		cfg := config(s)
		var logs bytes.Buffer
		cfg.Log = slog.New(slog.NewTextHandler(&logs, nil))
		c := upstream.New(cfg)

		together(t.Context(), c, 10)

		assert.Equal(t, 10, strings.Count(logs.String(), "call failed"))
		assert.Equal(t, 1, strings.Count(logs.String(), "pausing"))
		// What was in flight doesn't count towards the next pause.
		time.Sleep(time.Minute)
		requireOpen(t, c, s, "taxpayer")
		requireOpen(t, c, s, "taxpayer")
	})
}

func TestUnusableAnswers(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"HTML", "<html>maintenance</html>"},
		{"JSON cut short", `{"name":"o`},
		{"empty", ""},
		{"over 2 MB", `{"name":"` + strings.Repeat("a", 2<<20) + `"}`},
		{"another shape", `[1]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := &source{reply: func(int, *http.Request) (*http.Response, error) {
					return response(200, tc.body), nil
				}}
				c := upstream.New(config(s))
				for i := range 3 {
					_ = requireError(t, get(t.Context(), c, "taxpayer"), domain.KindSourceUnavailable)
					assert.Equal(t, i+1, s.count(), "no retry")
				}
				requirePaused(t, c, s, "taxpayer", time.Minute)
			})
		})
	}
}

func TestStatusError(t *testing.T) {
	for _, status := range []int{204, 400, 401, 404, 500, 501} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			s := &source{reply: func(int, *http.Request) (*http.Response, error) {
				return response(status, "secret body"), nil
			}}
			err := get(t.Context(), upstream.New(config(s)), "taxpayer")

			var se *upstream.StatusError
			require.ErrorAs(t, err, &se)
			assert.Equal(t, status, se.Code)
			assert.Equal(t, "secret body", string(se.Body))
			assert.NotContains(t, err.Error(), "secret")
		})
	}
}

func TestOtherStatusesNeitherCountNorReset(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := answers(500, 500, 400, 401, 500)
		c := upstream.New(config(s))
		for range 5 {
			_ = get(t.Context(), c, "taxpayer")
		}
		requirePaused(t, c, s, "taxpayer", time.Minute)
	})
}

func TestRedirectIsNotFollowed(t *testing.T) {
	s := &source{reply: func(int, *http.Request) (*http.Response, error) {
		res := response(302, "")
		res.Header.Set("Location", "https://elsewhere.example.test/x")
		return res, nil
	}}
	cfg := config(s)
	cfg.Header = http.Header{"Authorization": {"Bearer token"}}

	_ = requireError(t, get(t.Context(), upstream.New(cfg), "taxpayer"), domain.KindSourceUnavailable)

	require.Equal(t, 1, s.count())
	assert.Equal(t, "api.example.test", s.requests[0].URL.Host)
}

func TestErrorsLeakNothing(t *testing.T) {
	const token, query, body = "s3cr3t-token", "4000004017", "s3cr3t-body"
	replies := map[string]func(r *http.Request) (*http.Response, error){
		"network error": func(r *http.Request) (*http.Response, error) {
			return nil, &url.Error{Op: "Get", URL: r.URL.String(), Err: errors.New(token)}
		},
		"timeout": hang,
	}
	for _, status := range []int{200, 302, 400, 401, 403, 404, 429, 500, 503} {
		replies[strconv.Itoa(status)] = func(*http.Request) (*http.Response, error) {
			return response(status, body), nil
		}
	}

	for name, reply := range replies {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := &source{reply: func(_ int, r *http.Request) (*http.Response, error) { return reply(r) }}
				cfg := config(s)
				cfg.Header = http.Header{"Authorization": {"Bearer " + token}}
				var logs bytes.Buffer
				cfg.Log = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
				c := upstream.New(cfg)

				// Enough calls to see the pauses too.
				for range 6 {
					var out payload
					err := c.GetJSON(t.Context(), "taxpayer", "/ae", url.Values{"identificacion": {query}}, &out) //nolint:misspell // Spanish
					require.Error(t, err)
					for _, secret := range []string{token, query, body, "api.example.test"} {
						assert.NotContains(t, err.Error(), secret)
						assert.NotContains(t, logs.String(), secret)
					}
				}
			})
		})
	}
}

// stalledBody is a body that sends nothing until the request is given up.
type stalledBody struct{ done <-chan struct{} }

func (b stalledBody) Read([]byte) (int, error) {
	<-b.done
	return 0, context.DeadlineExceeded
}

func (stalledBody) Close() error { return nil }

func TestStatusIsEnoughWithoutItsBody(t *testing.T) {
	for _, status := range []int{302, 403, 429, 502, 503, 504} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := &source{reply: func(_ int, r *http.Request) (*http.Response, error) {
					res := response(status, "")
					res.Body = stalledBody{r.Context().Done()}
					return res, nil
				}}
				c := upstream.New(config(s))
				start := time.Now()

				e := requireError(t, get(t.Context(), c, "taxpayer"), domain.KindSourceUnavailable)

				assert.NotContains(t, e.Message, "in time")
				assert.Less(t, time.Since(start), time.Second)
			})
		})
	}
}

func TestTooManyRequestsWithAStalledBody(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &source{reply: func(_ int, r *http.Request) (*http.Response, error) {
			res := response(429, "")
			res.Body = stalledBody{r.Context().Done()}
			return res, nil
		}}
		cfg := config(s)
		cfg.PerSecond, cfg.Burst = 1, 1
		c := upstream.New(cfg)

		together(t.Context(), c, 5)

		assert.Equal(t, 1, s.count())
	})
}

func TestLateSuccessDoesNotLiftAPause(t *testing.T) {
	for _, tc := range []struct {
		name  string
		rest  int // the status of the calls after the slow one
		calls int // how many it takes to pause
		left  time.Duration
	}{
		{"of the endpoint", 500, 3, time.Minute - time.Second},
		{"of the host", 429, 1, 10*time.Minute - time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := &source{reply: func(n int, _ *http.Request) (*http.Response, error) {
					if n > 0 {
						return response(tc.rest, ""), nil
					}
					time.Sleep(time.Second)
					return response(200, okBody), nil
				}}
				c := upstream.New(config(s))
				var slow error
				var wg sync.WaitGroup
				wg.Go(func() { slow = get(t.Context(), c, "taxpayer") })
				synctest.Wait()
				for range tc.calls {
					_ = get(t.Context(), c, "taxpayer")
				}
				wg.Wait()
				require.NoError(t, slow)

				requirePaused(t, c, s, "taxpayer", tc.left)
			})
		})
	}
}

// Two calls in flight get a 429, the second one a second later.
func TestLaterTooManyRequests(t *testing.T) {
	for _, tc := range []struct {
		name, first, second string
		left                time.Duration // after the second
		logged              []string
	}{
		{"shorter", "1200", "", 20*time.Minute - time.Second, []string{"for=20m0s"}},
		{"longer", "", "86400", 24 * time.Hour, []string{"for=10m0s", "for=24h0m0s"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := &source{reply: func(n int, _ *http.Request) (*http.Response, error) {
					res := response(429, "")
					res.Header.Set("Retry-After", []string{tc.first, tc.second}[n])
					// Both are in flight before either answers. Without that, the
					// first 429 could pause the host before the second is made.
					time.Sleep(time.Duration(n+1) * time.Second)
					return res, nil
				}}
				cfg := config(s)
				var logs bytes.Buffer
				cfg.Log = slog.New(slog.NewTextHandler(&logs, nil))
				c := upstream.New(cfg)

				together(t.Context(), c, 2)

				requirePaused(t, c, s, "taxpayer", tc.left)
				assert.Equal(t, len(tc.logged), strings.Count(logs.String(), "pausing every endpoint"), logs.String())
				for _, want := range tc.logged {
					assert.Contains(t, logs.String(), want)
				}
			})
		})
	}
}

// Calls in flight get their 429s one after another. A line each would say
// nothing new, unless the pause really grows.
func TestTooManyRequestsLogsAPauseThatGrows(t *testing.T) {
	ms := time.Millisecond
	for _, tc := range []struct {
		name   string
		after  []time.Duration // when each answer arrives, after a second
		logged int
	}{
		{"a few milliseconds apart", []time.Duration{0, 3 * ms, 6 * ms, 9 * ms}, 1},
		{"just under a second apart", []time.Duration{0, 999 * ms}, 1},
		{"a second apart", []time.Duration{0, time.Second}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := &source{reply: func(n int, _ *http.Request) (*http.Response, error) {
					time.Sleep(time.Second + tc.after[n])
					return response(429, ""), nil
				}}
				cfg := config(s)
				var logs bytes.Buffer
				cfg.Log = slog.New(slog.NewTextHandler(&logs, nil))
				c := upstream.New(cfg)

				together(t.Context(), c, len(tc.after))

				assert.Equal(t, tc.logged, strings.Count(logs.String(), "pausing every endpoint"), logs.String())
				// The last one still counts for the pause itself.
				requirePaused(t, c, s, "taxpayer", 10*time.Minute)
			})
		})
	}
}

func TestTooManyRequestsCountsWithoutItsCaller(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		s := &source{reply: func(int, *http.Request) (*http.Response, error) {
			cancel()
			return response(429, ""), nil
		}}
		c := upstream.New(config(s))

		_ = get(ctx, c, "taxpayer")

		requirePaused(t, c, s, "cabys-code", 10*time.Minute)
	})
}

// A refused call gives its turn back, which only works while it is the last one.
func TestRefusedCallsDoNotUseTurns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := answers(200)
		cfg := config(s)
		cfg.PerSecond, cfg.Burst = 1, 1
		c := upstream.New(cfg)

		var wg sync.WaitGroup
		var served atomic.Int32
		call := func() {
			if get(t.Context(), c, "taxpayer") == nil {
				served.Add(1)
			}
		}
		// 1 goes at once and 5 wait. Then every second frees one place in the
		// queue, however many calls were refused before.
		const rounds, atOnce = 20, 200
		for range rounds {
			for range atOnce {
				wg.Go(call)
			}
			time.Sleep(time.Second)
		}
		wg.Wait()

		assert.EqualValues(t, 6+rounds-1, served.Load())
	})
}

type closingBody struct {
	io.Reader
	closed *atomic.Bool
}

func (b closingBody) Close() error {
	b.closed.Store(true)
	return nil
}

func TestBodyIsClosed(t *testing.T) {
	bodies := map[string]func() io.Reader{
		"read error": func() io.Reader { return &failingReader{io.ErrUnexpectedEOF} },
	}
	statuses := map[string]int{"read error": 200}
	for _, status := range []int{200, 302, 403, 404, 429, 500, 503} {
		name := strconv.Itoa(status)
		bodies[name] = func() io.Reader { return strings.NewReader(okBody) }
		statuses[name] = status
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var closed []*atomic.Bool
				s := &source{reply: func(int, *http.Request) (*http.Response, error) {
					res := response(statuses[name], "")
					closed = append(closed, new(atomic.Bool))
					res.Body = closingBody{body(), closed[len(closed)-1]}
					return res, nil
				}}

				_ = get(t.Context(), upstream.New(config(s)), "taxpayer")

				require.NotEmpty(t, closed)
				for i, c := range closed {
					assert.True(t, c.Load(), "body %d", i)
				}
			})
		})
	}
}
