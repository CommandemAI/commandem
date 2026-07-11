package main

import (
	"crypto/subtle"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Shared HTTP plumbing for the loopback control surface and the LAN web
// dashboard. Both speak bearer-token auth + a per-IP token bucket; the
// two servers used to carry byte-identical copies of each (authOK and
// allow). This is the single seam. It deliberately lives in package
// main, not internal/httpauth -- both servers are cmd-local, and the
// rate-limit map bounds (rateLimitMaxBuckets) are tuned by a test in the
// same package. Promote to internal/httpauth only if a server moves out
// of cmd.

// bearerAuth constant-time compares the request's Bearer token against
// want. Missing header, malformed prefix, or wrong token all return
// false; a failed compare never reveals whether the request would have
// been authorized.
func bearerAuth(r *http.Request, want string) bool {
	h := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if !strings.HasPrefix(h, prefix) {
		return false
	}
	got := strings.TrimSpace(h[len(prefix):])
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

// rateBucket is one IP's token bucket: capacity = perMin, refilling at
// perMin tokens per 60s.
type rateBucket struct {
	tokens float64
	last   time.Time
}

// rateLimiter is a per-IP token-bucket limiter. Servers embed it, so
// the promoted allow / buckets / mu read naturally as s.allow(ip, now).
type rateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*rateBucket // keyed by remote IP
	perMin  int
}

// rateLimitMaxBuckets caps the per-IP bucket map; past it, idle buckets
// are swept on the next new-IP insert so the map can't grow unbounded
// with distinct source IPs over a long-lived server's life. A var (not
// const) only so a test can shrink it. rateLimitBucketTTL is how long a
// bucket must be idle to be evictable -- comfortably past the 60s
// full-refill window, so a swept bucket is always at full tokens and a
// returning IP gets an identical fresh bucket, losing no rate-limit state.
var rateLimitMaxBuckets = 4096

const rateLimitBucketTTL = 10 * time.Minute

func newRateLimiter(perMin int) *rateLimiter {
	return &rateLimiter{buckets: map[string]*rateBucket{}, perMin: perMin}
}

func (l *rateLimiter) allow(ip string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cap := float64(l.perMin)
	refill := cap / 60.0 // tokens per second
	b, ok := l.buckets[ip]
	if !ok {
		if len(l.buckets) >= rateLimitMaxBuckets {
			freed := 0
			for k, v := range l.buckets {
				if now.Sub(v.last) > rateLimitBucketTTL {
					delete(l.buckets, k)
					freed++
				}
			}
			// If nothing was idle enough to sweep, evict the least-recently-used
			// bucket so the cap is HARD -- otherwise a burst of >cap distinct IPs
			// within the TTL window grows the map unbounded.
			if freed == 0 {
				var lruKey string
				var lruAt time.Time
				for k, v := range l.buckets {
					if lruKey == "" || v.last.Before(lruAt) {
						lruKey, lruAt = k, v.last
					}
				}
				if lruKey != "" {
					delete(l.buckets, lruKey)
				}
			}
		}
		b = &rateBucket{tokens: cap, last: now}
		l.buckets[ip] = b
	}
	if dt := now.Sub(b.last).Seconds(); dt > 0 {
		b.tokens = minFloat(cap, b.tokens+dt*refill)
		b.last = now
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

func minFloat(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

// bearerToken extracts the raw Bearer token from a request ("" if absent);
// used by auth paths that compare against a hashed store rather than one
// static value.
func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if !strings.HasPrefix(h, prefix) {
		return ""
	}
	return strings.TrimSpace(h[len(prefix):])
}
