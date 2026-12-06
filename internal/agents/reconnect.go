package agents

import (
	"context"
	cryptorand "crypto/rand"
	"io"
	"math/rand"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// reconnectPolicy bounds the chat proxy's response to a Transient failure:
// how many respawn attempts it will make and how long it waits between them.
// ALWAYS bounded: an outage that never clears must end in an honest terminal
// error, never a silent infinite retry loop that could spin claude
// subprocesses forever.
//
// The defaults are sized against the incident that triggered this fix
// (2026-10-13, ~80 minutes of DNS failure), with the arithmetic checked
// rather than asserted -- an earlier version of this comment claimed the
// un-computed original defaults (8 attempts, 2s base, 90s cap -- a ~2.5-5
// minute bound) "should be survivable" against an 80-minute outage, which an
// audit correctly called out as false. With the CURRENT defaults (90
// attempts, 2s base, 90s cap) and this package's full-jitter schedule
// (reconnectBackoff: each wait is uniform in [delay/2, delay)), the
// cumulative wait is a worst case of ~128 minutes (no jitter reduction on any
// attempt) and an average of ~96 minutes (jitter's expected 0.75x per
// attempt) -- both exceed 80 minutes with real margin. TestReconnectDefaults
// recomputes this from the real reconnectBackoff function (not a restated
// constant) so a future default change can't silently drift this claim back
// out of truth.
type reconnectPolicy struct {
	MaxAttempts int
	BaseDelay   time.Duration
	MaxDelay    time.Duration
}

const (
	defaultReconnectMaxAttempts = 90
	defaultReconnectBaseDelay   = 2 * time.Second
	defaultReconnectMaxDelay    = 90 * time.Second
)

// reconnectPolicyFromEnv honors the same named, opt-in escape-hatch doctrine
// as the other chat tunables: a power user with a flaky link (or a CI
// harness that wants a fast bounded test) can tune it; a bad/garbage value
// keeps the default rather than disabling the bound.
func reconnectPolicyFromEnv() reconnectPolicy {
	p := reconnectPolicy{MaxAttempts: defaultReconnectMaxAttempts, BaseDelay: defaultReconnectBaseDelay, MaxDelay: defaultReconnectMaxDelay}
	if v := strings.TrimSpace(os.Getenv("COMMANDEM_CHAT_RECONNECT_MAX_ATTEMPTS")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 {
			p.MaxAttempts = n
		}
	}
	if v := strings.TrimSpace(os.Getenv("COMMANDEM_CHAT_RECONNECT_BASE_MS")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 {
			p.BaseDelay = time.Duration(n) * time.Millisecond
		}
	}
	if v := strings.TrimSpace(os.Getenv("COMMANDEM_CHAT_RECONNECT_MAX_MS")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 {
			p.MaxDelay = time.Duration(n) * time.Millisecond
		}
	}
	return p
}

// reconnectBackoff computes the wait before attempt (1-based), exponential
// with full jitter in [delay/2, delay], capped at MaxDelay. jitter is
// injected (nil uses math/rand) so the schedule is deterministically
// testable -- a bounded-retry test must be able to assert the exact attempt
// count without actually sleeping minutes.
func reconnectBackoff(attempt int, p reconnectPolicy, jitter func(span int64) int64) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	base := p.BaseDelay
	if base <= 0 {
		base = defaultReconnectBaseDelay
	}
	capDelay := p.MaxDelay
	if capDelay <= 0 {
		capDelay = defaultReconnectMaxDelay
	}
	shift := attempt - 1
	if shift > 20 {
		shift = 20 // guard against overflow; the cap bites long before this matters
	}
	d := base * time.Duration(int64(1)<<uint(shift))
	if d <= 0 || d > capDelay {
		d = capDelay
	}
	half := int64(d) / 2
	span := int64(d) - half
	if span <= 0 {
		return time.Duration(half)
	}
	if jitter == nil {
		jitter = func(n int64) int64 { return rand.Int63n(n) }
	}
	return time.Duration(half + jitter(span))
}

type reconnectRetryControl struct {
	RetryNow   bool   `json:"retry_now"`
	Generation string `json:"reconnect_generation"`
}

// reconnectRetryGate admits clicks before they can occupy the buffered slot.
// Each wait has its own channel, so accepted clicks cannot cross waits.
type reconnectRetryGate struct {
	mu         sync.Mutex
	generation string
	signal     chan struct{}
}

func (g *reconnectRetryGate) begin() (string, <-chan struct{}) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.generation = cryptorand.Text()
	g.signal = make(chan struct{}, 1)
	return g.generation, g.signal
}

func (g *reconnectRetryGate) end() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.generation = ""
	g.signal = nil
}

func (g *reconnectRetryGate) offer(generation string) {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.signal == nil || (generation != "" && generation != g.generation) {
		return
	}
	// Legacy clients cannot identify which wait rendered their button.
	// Preserve their retry affordance while a wait is active.
	select {
	case g.signal <- struct{}{}:
	default:
	}
}

// reconnectWait blocks for d, or returns false early on ctx cancellation or a
// signal on skipAhead (the "Retry now" control message short-circuits the
// remaining backoff). true means the wait completed (or was skipped ahead);
// false means ctx ended the whole chat.
func reconnectWait(ctx context.Context, d time.Duration, skipAhead <-chan struct{}) bool {
	if d <= 0 {
		return true
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-skipAhead:
		return true
	case <-ctx.Done():
		return false
	}
}

// reconnectProbe is a best-effort reachability check of the provider's API
// endpoint, run before a respawn attempt so a known-dead network doesn't pay
// for a doomed claude spawn. It is injected (tests must never touch the
// network) and failure is NOT fatal to the attempt -- a false negative (DNS
// resolves locally but the real path is still broken, or vice versa) just
// means the respawn itself will reveal the truth, exactly as it would
// without a probe. COMMANDEM_CHAT_RECONNECT_PROBE=0 disables it outright
// (always "reachable"), matching the "named, opt-out" doctrine.
var reconnectProbe = func(ctx context.Context) bool {
	if os.Getenv("COMMANDEM_CHAT_RECONNECT_PROBE") == "0" {
		return true
	}
	host := strings.TrimSpace(os.Getenv("COMMANDEM_CHAT_RECONNECT_PROBE_HOST"))
	if host == "" {
		host = "api.anthropic.com:443"
	}
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	d := net.Dialer{}
	conn, err := d.DialContext(cctx, "tcp", host)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// swappableWriter lets a long-lived writer target (classifyInput's
// out-of-band interrupt write to "claude's stdin") survive a reconnect that
// replaces the underlying claude subprocess. classifyInput is started ONCE
// for the whole Chat() call -- restarting it per attempt would mean two
// goroutines racing to read the single external `in`, which is unsafe -- so
// its write target is this indirection instead of a raw pipe. A write while
// disconnected (w == nil, between a dead process and its respawn) is a
// silent no-op: classifyInput already ignores this write's error return (an
// interrupt sent while there is nothing live to interrupt is not an error).
type swappableWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (s *swappableWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	w := s.w
	s.mu.Unlock()
	if w == nil {
		return len(p), nil
	}
	return w.Write(p)
}

func (s *swappableWriter) swap(w io.Writer) {
	s.mu.Lock()
	s.w = w
	s.mu.Unlock()
}

// reconnectContinuationPrompt is written as claude's first turn after a
// transient-failure respawn. It is deliberately NOT the user's original
// message (that would silently resend it -- the exact duplicate-send this
// fix must avoid): the resumed session's own history already has it, so this
// just asks claude to pick back up, identically in spirit to
// CommandemChat.autoContinuePrompt (the Swift quota-hold resume) and
// quotaResumePrompt (the CLI autopilot quota-wait resume).
const reconnectContinuationPrompt = "Connection was interrupted and has recovered. Please continue from where you left off."
