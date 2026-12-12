package api

import (
	"net"
	"net/http"
	"net/netip"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/developer-friendly/serversnag/internal/httperr"
)

const sweepEvery = 10 * time.Minute

// limiter is a per-key token bucket: n requests per period, refilled evenly.
type limiter struct {
	mu        sync.Mutex
	every     rate.Limit
	burst     int
	idle      time.Duration // a bucket unused this long is forgotten (back to full)
	buckets   map[string]*bucket
	lastSweep time.Time
}

type bucket struct {
	lim  *rate.Limiter
	seen time.Time
}

func newLimiter(perHour int) *limiter { return newLimiterPer(perHour, time.Hour) }

func newLimiterPer(n int, period time.Duration) *limiter {
	return &limiter{every: rate.Every(period / time.Duration(n)), burst: n, idle: period, buckets: map[string]*bucket{}}
}

// NewRateLimit is a per-client-IP limiter of n requests per period.
func NewRateLimit(n int, per time.Duration) func(http.Handler) http.Handler {
	return newLimiterPer(n, per).middleware
}

func (l *limiter) allowAt(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.lastSweep) >= sweepEvery {
		for k, b := range l.buckets {
			if now.Sub(b.seen) > l.idle {
				delete(l.buckets, k)
			}
		}
		l.lastSweep = now
	}
	b, ok := l.buckets[key]
	if !ok {
		b = &bucket{lim: rate.NewLimiter(l.every, l.burst)}
		l.buckets[key] = b
	}
	b.seen = now
	return b.lim.AllowN(now, 1)
}

func (l *limiter) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !l.allowAt(RateKey(ClientIP(r)), time.Now()) {
			httperr.TooManyRequests(w)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ClientIP is Cloudflare's CF-Connecting-IP when the request carries one, and
// the socket address otherwise. The header is only still there when
// TRUST_CF_CONNECTING_IP is on: without it, DropClientIPHeader removes the
// header before any handler runs.
func ClientIP(r *http.Request) string {
	if v := r.Header.Get("CF-Connecting-IP"); v != "" {
		if a, err := netip.ParseAddr(v); err == nil {
			return a.String()
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// RateKey groups IPv6 clients by /64, the smallest block one user controls.
func RateKey(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	a = a.Unmap()
	if a.Is4() {
		return a.String()
	}
	p, err := a.Prefix(64)
	if err != nil {
		return a.String()
	}
	return p.String()
}

// DropClientIPHeader removes CF-Connecting-IP from every request, so that a
// server not behind Cloudflare counts clients by socket address and a client
// cannot choose the address it is counted under.
func DropClientIPHeader(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Del("CF-Connecting-IP")
		next.ServeHTTP(w, r)
	})
}
