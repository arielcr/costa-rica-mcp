package server

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"

	"github.com/arielcr/costa-rica-mcp/internal/tools"
)

// send makes one request through h as the client at ip.
func send(h http.Handler, ip string, forwarded ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	r.RemoteAddr = netip.AddrPortFrom(netip.MustParseAddr(ip), 1234).String()
	for _, line := range forwarded {
		r.Header.Add("X-Forwarded-For", line)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func answering(proxies int) http.Handler {
	return limit(newLimits(), proxies, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
}

// pass sends n requests and requires that all get through.
func pass(t *testing.T, h http.Handler, ip string, n int) {
	t.Helper()
	for i := range n {
		require.Equal(t, http.StatusOK, send(h, ip).Code, "request %d of %s", i+1, ip)
	}
}

func TestTheLimitOfOneAddress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := answering(0)
		pass(t, h, "192.0.2.1", 40)

		got := send(h, "192.0.2.1")

		assert.Equal(t, http.StatusTooManyRequests, got.Code)
		assert.Equal(t, "1", got.Header().Get("Retry-After"))
		assert.Equal(t, "too many requests, try again later\n", got.Body.String())
		pass(t, h, "192.0.2.2", 1)

		// 10 a second after the burst.
		time.Sleep(time.Second)
		pass(t, h, "192.0.2.1", 10)
		assert.Equal(t, http.StatusTooManyRequests, send(h, "192.0.2.1").Code)
	})
}

func TestTheLimitOfAllAddresses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := answering(0)
		pass(t, h, "192.0.2.1", 40)
		pass(t, h, "192.0.2.2", 10)

		got := send(h, "192.0.2.3")

		assert.Equal(t, http.StatusTooManyRequests, got.Code)
		assert.Equal(t, "1", got.Header().Get("Retry-After"))
		time.Sleep(time.Second)
		pass(t, h, "192.0.2.3", 40)
	})
}

// Otherwise one client could spend the total and leave nothing for the rest.
func TestARefusedAddressDoesNotUseTheTotal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := answering(0)
		pass(t, h, "192.0.2.1", 40)
		for range 1000 {
			require.Equal(t, http.StatusTooManyRequests, send(h, "192.0.2.1").Code)
		}

		pass(t, h, "192.0.2.2", 10)
	})
}

// An IPv6 client owns a whole /64, and a mapped IPv4 address is that address.
func TestWhoAClientIs(t *testing.T) {
	tests := []struct {
		name    string
		proxies int
		remote  string
		lines   []string // of X-Forwarded-For
		want    string
	}{
		{"IPv4", 0, "192.0.2.1:1234", nil, "192.0.2.1/32"},
		{"IPv4 in IPv6", 0, "[::ffff:192.0.2.1]:1234", nil, "192.0.2.1/32"},
		{"IPv6", 0, "[2001:db8:1:2:3:4:5:6]:1234", nil, "2001:db8:1:2::/64"},
		{"IPv6 of the same /64", 0, "[2001:db8:1:2:ffff::1]:1234", nil, "2001:db8:1:2::/64"},
		{"a zone", 0, "[fe80::1%en0]:1234", nil, "fe80::/64"},
		{"a forged header", 0, "192.0.2.1:1234", []string{"198.51.100.7"}, "192.0.2.1/32"},
		{"one proxy", 1, "192.0.2.1:1234", []string{"203.0.113.9, 198.51.100.7"}, "198.51.100.7/32"},
		{"one proxy, two lines", 1, "192.0.2.1:1234", []string{"198.51.100.1", "198.51.100.7"}, "198.51.100.7/32"},
		{"two proxies, two lines", 2, "192.0.2.1:1234", []string{"198.51.100.1", "198.51.100.7"}, "198.51.100.1/32"},
		{"IPv6 behind a proxy", 1, "192.0.2.1:1234", []string{"2001:db8:1:2::9"}, "2001:db8:1:2::/64"},
		{"mapped, behind a proxy", 1, "192.0.2.1:1234", []string{"::ffff:198.51.100.7"}, "198.51.100.7/32"},
		{"fewer than the proxies", 2, "192.0.2.1:1234", []string{"198.51.100.7"}, "192.0.2.1/32"},
		{"no header", 1, "192.0.2.1:1234", nil, "192.0.2.1/32"},
		{"not an address", 1, "192.0.2.1:1234", []string{"198.51.100.7, unknown"}, "192.0.2.1/32"},
		{"an empty last one", 1, "192.0.2.1:1234", []string{"198.51.100.7,"}, "192.0.2.1/32"},
		{"an address with a port", 1, "192.0.2.1:1234", []string{"198.51.100.7:80"}, "192.0.2.1/32"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/mcp", nil)
			r.RemoteAddr = tt.remote
			for _, line := range tt.lines {
				r.Header.Add("X-Forwarded-For", line)
			}

			assert.Equal(t, netip.MustParsePrefix(tt.want), clientOf(r, tt.proxies))
		})
	}
}

// A forged header must not give a client a new limit with each request.
func TestForgedHeadersShareOneLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		direct, proxied := answering(0), answering(1)
		for i := range 40 {
			forged := netip.AddrFrom4([4]byte{10, 0, 0, byte(i)}).String()
			require.Equal(t, http.StatusOK, send(direct, "192.0.2.1", forged).Code)
			// The proxy appends the address it saw.
			require.Equal(t, http.StatusOK, send(proxied, "192.0.2.1", forged+", 198.51.100.7").Code)
		}

		assert.Equal(t, http.StatusTooManyRequests, send(direct, "192.0.2.1", "10.1.1.1").Code)
		assert.Equal(t, http.StatusTooManyRequests, send(proxied, "192.0.2.1", "10.1.1.1, 198.51.100.7").Code)
	})
}

// number is the i-th of many addresses.
func number(i int) netip.Prefix {
	return netip.PrefixFrom(netip.AddrFrom4([4]byte{10, byte(i >> 16 & 0xff), byte(i >> 8 & 0xff), byte(i & 0xff)}), 32)
}

func TestTheTableOfAddressesIsBounded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLimits()
		for i := range 50_000 {
			l.wait(number(i))
		}

		assert.Len(t, l.clients, maxClients)
		assert.Equal(t, maxClients, l.recent.Len())
	})
}

// The one that goes is the one seen longest ago, not the one that came first:
// an idle client has its whole burst again, so forgetting it changes nothing.
func TestTheIdlestAddressIsForgottenFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLimits()
		first, idle := number(0), number(1)
		l.wait(first)
		l.wait(idle)
		for i := 2; i < maxClients; i++ {
			time.Sleep(time.Millisecond * 20) // within the total
			l.wait(number(i))
		}
		time.Sleep(time.Second)
		l.wait(first)

		l.wait(number(maxClients))

		assert.Contains(t, l.clients, first)
		assert.NotContains(t, l.clients, idle)
		assert.Contains(t, l.clients, number(maxClients))
	})
}

// Every client of the SDK numbers its requests from 1, so calls made at the
// same time often have the same ID. Each one gets its own answer.
func TestManyCallsAtOnce(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	l := newLimits()
	l.total.SetLimit(rate.Inf)
	h := handler(New("v0", log, tools.ValidateID()), HTTPConfig{Log: log}, l)

	var wg sync.WaitGroup
	for i := range 100 {
		wg.Go(func() {
			id := "3101" + strconv.Itoa(100000+i)
			r := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(
				`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"validate_id","arguments":{"id":"`+id+`"}}}`))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Accept", "application/json, text/event-stream")
			r.RemoteAddr = "192.0.2." + strconv.Itoa(i) + ":1234"
			w := httptest.NewRecorder()

			h.ServeHTTP(w, r)

			assert.Equal(t, http.StatusOK, w.Code)
			assert.Contains(t, w.Body.String(), id)
		})
	}
	wg.Wait()
}

// A request ends in time for its call to answer, and a stop never cuts one,
// only while these three add up.
func TestTheTimesAddUp(t *testing.T) {
	assert.LessOrEqual(t, readTimeout+callTimeout, requestTimeout)
}
