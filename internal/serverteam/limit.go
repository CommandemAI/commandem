package serverteam

import (
	"net/netip"
	"sync"
	"time"
)

type bucket struct {
	tokens float64
	last   time.Time
}

// limiter is a token bucket per key with a bounded table. When the table is
// full of active keys a new key is refused rather than admitted unlimited.
type limiter struct {
	mu        sync.Mutex
	buckets   map[string]*bucket
	capacity  float64
	perSecond float64
	maxKeys   int
}

func newLimiter(perMinute, maxKeys int) *limiter {
	return &limiter{buckets: map[string]*bucket{}, capacity: float64(perMinute),
		perSecond: float64(perMinute) / 60, maxKeys: maxKeys}
}

// allow takes one token for key. When none is left it returns the seconds
// until one is available.
func (l *limiter) allow(key string, now time.Time) (bool, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.buckets[key]
	if b == nil {
		if len(l.buckets) >= l.maxKeys {
			for k, old := range l.buckets {
				if old.tokens+now.Sub(old.last).Seconds()*l.perSecond >= l.capacity {
					delete(l.buckets, k)
				}
			}
			if len(l.buckets) >= l.maxKeys {
				return false, 1
			}
		}
		b = &bucket{tokens: l.capacity, last: now}
		l.buckets[key] = b
	}
	b.tokens = min(l.capacity, b.tokens+now.Sub(b.last).Seconds()*l.perSecond)
	b.last = now
	if b.tokens >= 1 {
		b.tokens--
		return true, 0
	}
	return false, max(1, int((1-b.tokens)/l.perSecond)+1)
}

// ipKey groups an IPv6 address by its /64, since one host usually controls
// the whole prefix.
func ipKey(addr netip.Addr) string {
	addr = addr.Unmap()
	if addr.Is6() {
		prefix, _ := addr.Prefix(64)
		return prefix.String()
	}
	return addr.String()
}
