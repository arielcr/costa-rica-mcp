package upstream_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/upstream"
)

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

func TestCallerDeadlineCountsAsAFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &source{reply: func(_ int, r *http.Request) (*http.Response, error) { return hang(r) }}
		c := upstream.New(config(s))
		for range 3 {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			_ = requireError(t, get(ctx, c, "taxpayer"), domain.KindSourceUnavailable)
			cancel()
		}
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
				assert.Equal(t, "Hacienda refused this request, and would probably refuse it again", e.Message)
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

func TestOtherStatusesNeitherCountNorReset(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := answers(500, 500, 400, 409, 500)
		c := upstream.New(config(s))
		for range 5 {
			_ = get(t.Context(), c, "taxpayer")
		}
		requirePaused(t, c, s, "taxpayer", time.Minute)
	})
}

// A token that expired gets a 401 every time, so without a pause it would be
// sent for as long as anyone asks. Odd input can cause the other 4xx, and nobody
// may switch an endpoint off on demand.
func TestOnlyA401AmongThe4xxPausesAnEndpoint(t *testing.T) {
	for status, pauses := range map[int]bool{400: false, 401: true, 404: false, 409: false, 422: false} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := answers(status)
				c := upstream.New(config(s))
				for range 3 {
					// The adapter still gives each one its meaning.
					var se *upstream.StatusError
					require.ErrorAs(t, get(t.Context(), c, "taxpayer"), &se)
					assert.Equal(t, status, se.Code)
				}

				if pauses {
					requirePaused(t, c, s, "taxpayer", time.Minute)
					requireOpen(t, c, s, "rate-today")
				} else {
					requireOpen(t, c, s, "taxpayer")
				}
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

// hintOf500 is a hint for the pauses that a status 500 started.
func hintOf500(_ string, status int) string {
	if status == http.StatusInternalServerError {
		return "Check the token"
	}
	return ""
}

// noAnswer stands for a request that times out, among the statuses of a test.
const noAnswer = 0

// A pause hides the answer that started it, and with it what the user can do.
func TestAPauseSaysWhatStartedIt(t *testing.T) {
	const paused = "this server has paused these requests to Hacienda after errors from it. Try again in about 60 seconds"
	tests := map[string]struct {
		statuses []int
		want     string
	}{
		"the status of the hint":    {[]int{500, 500, 500}, paused + ". Check the token"},
		"another status":            {[]int{503, 503, 503, 503, 503, 503}, paused},
		"the hint's was not last":   {[]int{500, 500, 503, 503}, paused},
		"the hint's came last":      {[]int{503, 503, 503, 503, 500}, paused + ". Check the token"},
		"refusals, after a failure": {[]int{500, 403, 403, 403, 403, 403}, paused},
		"timeouts":                  {[]int{noAnswer, noAnswer, noAnswer}, paused},
		"unusable bodies":           {[]int{200, 200, 200}, paused},
		// Nothing of an earlier pause stays.
		"refusals, after the hint's pause":      {[]int{500, 500, 500, 403, 403, 403, 403, 403}, paused},
		"the hint's, after a pause of the host": {[]int{429, 500, 500, 500}, paused + ". Check the token"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := &source{reply: func(n int, r *http.Request) (*http.Response, error) {
					switch status := tt.statuses[n]; status {
					case noAnswer:
						return hang(r)
					case http.StatusOK:
						return response(status, "<html>maintenance</html>"), nil
					default:
						return response(status, ""), nil
					}
				}}
				cfg := config(s)
				cfg.Hint = hintOf500
				c := upstream.New(cfg)
				for s.count() < len(tt.statuses) {
					err := get(t.Context(), c, "taxpayer")
					require.Error(t, err)
					// A pause that isn't the last one is waited out.
					var e *domain.Error
					if errors.As(err, &e) && s.count() < len(tt.statuses) {
						time.Sleep(e.RetryAfter)
					}
				}

				e := requireError(t, get(t.Context(), c, "taxpayer"), domain.KindSourceUnavailable)

				assert.Equal(t, tt.want, e.Message)
				assert.Equal(t, len(tt.statuses), s.count())
			})
		})
	}
}

// A call that was already waiting for its turn finds the pause when it wakes.
func TestAPauseThatStartsDuringAWaitSaysWhatStartedIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := answers(500)
		cfg := config(s)
		cfg.PerSecond, cfg.Burst = 1, 1
		cfg.Hint = hintOf500
		c := upstream.New(cfg)

		// The first goes at once, the others after 1, 2 and 3 seconds.
		errs := together(t.Context(), c, 4)

		var messages []string
		for _, err := range errs {
			var e *domain.Error
			if errors.As(err, &e) {
				messages = append(messages, e.Message)
			}
		}
		assert.Equal(t, []string{"this server has paused these requests to Hacienda after errors from it. " +
			"Try again in about 59 seconds. Check the token"}, messages)
		assert.Equal(t, 3, s.count())
	})
}

// The hint hears of the operation, and of a 403 only for the request that got
// it: the pause that follows says nothing of one request.
func TestTheHintOfARefusalAndOfItsPause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := config(answers(403))
		cfg.Hint = func(op string, status int) string { return op + " " + strconv.Itoa(status) }
		c := upstream.New(cfg)
		for range 5 {
			e := requireError(t, get(t.Context(), c, "search"), domain.KindSourceUnavailable)
			assert.Equal(t, "Hacienda refused this request, and would probably refuse it again. search 403", e.Message)
		}

		e := requireError(t, get(t.Context(), c, "search"), domain.KindSourceUnavailable)

		assert.Equal(t, "this server has paused these requests to Hacienda after errors from it. "+
			"Try again in about 60 seconds. search 0", e.Message)
	})
}

// After a 429 the whole host waits, and nothing that the user can fix ends it.
func TestAPauseOfTheHostHasNoHint(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := answers(500, 500, 500, 429)
		cfg := config(s)
		cfg.Hint = hintOf500
		c := upstream.New(cfg)
		for range 3 {
			require.Error(t, get(t.Context(), c, "taxpayer"))
		}
		require.Error(t, get(t.Context(), c, "rate-today"))

		e := requireError(t, get(t.Context(), c, "taxpayer"), domain.KindSourceUnavailable)

		assert.NotContains(t, e.Message, "token")
	})
}
