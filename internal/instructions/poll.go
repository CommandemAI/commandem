package instructions

import (
	"sync"
	"time"
)

// DefaultPollGap is the minimum gap between passes (spec: 60 s, a binwatch
// style stat tick; no file events).
const DefaultPollGap = 60 * time.Second

// Poller throttles a pass to at most once per Gap and never overlaps itself.
// One process-wide Poller is shared by every stream connection.
type Poller struct {
	Gap time.Duration
	Run func()

	mu      sync.Mutex
	last    time.Time
	running bool
}

// Tick runs the pass when the gap has elapsed and no pass is running, and
// reports whether it ran. The pass runs synchronously in the caller, so a
// stream tick calls it from its own goroutine.
func (p *Poller) Tick(now time.Time) bool {
	p.mu.Lock()
	if p.running || (!p.last.IsZero() && now.Sub(p.last) < p.Gap) {
		p.mu.Unlock()
		return false
	}
	p.running, p.last = true, now
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		p.running = false
		p.mu.Unlock()
	}()
	p.Run()
	return true
}
