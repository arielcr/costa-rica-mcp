package server

import (
	"container/list"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// The limits protect this server only: the sources have their own, whatever
// happens here. They are generous for one address, because many users of a
// connector can arrive from the same one.
const (
	clientPerSecond = 10
	clientBurst     = 40
	totalPerSecond  = 50
	totalBurst      = 50
	maxClients      = 10_000
)

// limits counts the requests of each client and of all of them.
type limits struct {
	mu      sync.Mutex // guards everything below
	total   *rate.Limiter
	clients map[netip.Prefix]*list.Element
	recent  *list.List // of *client, the last one seen first
}

type client struct {
	address netip.Prefix
	limiter *rate.Limiter
}

func newLimits() *limits {
	return &limits{
		total:   rate.NewLimiter(totalPerSecond, totalBurst),
		clients: map[netip.Prefix]*list.Element{},
		recent:  list.New(),
	}
}

// wait counts a request of address. It returns zero if it may pass, and else
// how long until one could.
func (l *limits) wait(address netip.Prefix) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := time.Now()
	// The client's own limit comes first, so that a request it refuses doesn't
	// use up the total of everyone.
	if d := take(l.client(address), now); d > 0 {
		return d
	}
	return take(l.total, now)
}

// take takes a turn of lim if there is one now, and else returns how long until
// there is.
func take(lim *rate.Limiter, now time.Time) time.Duration {
	r := lim.ReserveN(now, 1)
	d := r.DelayFrom(now)
	if d > 0 {
		r.CancelAt(now)
	}
	return d
}

// client returns the limiter of address. It needs l.mu.
func (l *limits) client(address netip.Prefix) *rate.Limiter {
	if el, ok := l.clients[address]; ok {
		l.recent.MoveToFront(el)
		return el.Value.(*client).limiter
	}
	// The one seen longest ago makes room. If it has been idle long enough to
	// have its whole burst again, forgetting it changes nothing.
	if l.recent.Len() == maxClients {
		oldest := l.recent.Remove(l.recent.Back()).(*client)
		delete(l.clients, oldest.address)
	}
	c := &client{address: address, limiter: rate.NewLimiter(clientPerSecond, clientBurst)}
	l.clients[address] = l.recent.PushFront(c)
	return c.limiter
}

// limit refuses a request that is over the limits. A refusal isn't logged, or
// an attacker would fill the log.
//
// With the right number of proxies, and nothing else reaching the server, a
// client can't send a header that leaves its address unread. So one that does
// is warned of, once: it says that the setup is wrong, and more lines would add
// nothing. The text is fixed, as nothing of the request may be logged.
func limit(l *limits, trustedProxies int, log *slog.Logger, next http.Handler) http.Handler {
	var misread sync.Once
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		address, unread := clientOf(r, trustedProxies)
		if unread {
			misread.Do(func() {
				log.Warn("a client's address couldn't be read from X-Forwarded-For: " +
					"check the number of trusted proxies, and that nothing but them reaches the port")
			})
		}
		if d := l.wait(address); d > 0 {
			// Whole seconds, rounded up.
			w.Header().Set("Retry-After", strconv.FormatInt(int64((d+time.Second-1)/time.Second), 10))
			http.Error(w, "too many requests, try again later", http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// clientOf is who a request counts against: an IPv4 address, or the /64 of an
// IPv6 one, because a client owns all of it. unread says that there are trusted
// proxies and their header didn't give the address.
func clientOf(r *http.Request, trustedProxies int) (client netip.Prefix, unread bool) {
	address, ok := forwardedFor(r.Header, trustedProxies)
	if !ok {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		// An address that can't be read is the zero one, which all such share.
		address, _ = netip.ParseAddr(host)
	}
	address = address.Unmap()
	bits := 32
	if address.Is6() {
		bits = 64
	}
	// Fails for the zero address only, and then returns the zero prefix.
	prefix, _ := address.Prefix(bits)
	return prefix, !ok && trustedProxies > 0
}

// forwardedFor is the client's address as the proxies saw it. Each proxy adds
// the address it got the request from at the end, so with n of them the n-th
// from the right is the client's, and everything before it is whatever the
// client sent. Without proxies the header can't be trusted at all.
func forwardedFor(h http.Header, trustedProxies int) (netip.Addr, bool) {
	if trustedProxies == 0 {
		return netip.Addr{}, false
	}
	all := strings.Split(strings.Join(h.Values("X-Forwarded-For"), ","), ",")
	if len(all) < trustedProxies {
		return netip.Addr{}, false
	}
	address, err := netip.ParseAddr(strings.TrimSpace(all[len(all)-trustedProxies]))
	return address, err == nil
}
