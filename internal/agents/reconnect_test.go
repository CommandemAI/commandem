package agents

import (
	"context"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestReconnectDefaultsCoverTheIncidentThatTriggeredThisFix is the audit's
// finding #4, pinned: the committed doc comment on reconnectPolicy claims the
// DEFAULT schedule's cumulative wait exceeds the 2026-10-13 ~80-minute outage
// with real margin on both the worst case and the jittered average. This
// recomputes both from the REAL reconnectBackoff function (not a restated
// constant), so a future default change that quietly shrinks the bound back
// below the incident it was sized against fails loudly here instead of only
// in a stale comment. Red against the original shipped defaults (8 attempts,
// 2s base, 90s cap -- a ~2.5-5 minute bound): this test fails at those values.
func TestReconnectDefaultsCoverTheIncidentThatTriggeredThisFix(t *testing.T) {
	const incident = 80 * time.Minute
	p := reconnectPolicy{MaxAttempts: defaultReconnectMaxAttempts, BaseDelay: defaultReconnectBaseDelay, MaxDelay: defaultReconnectMaxDelay}

	var worst, avgSum time.Duration
	for attempt := 1; attempt <= p.MaxAttempts; attempt++ {
		// Worst case: no jitter reduction (the ceiling of the window).
		worst += reconnectBackoff(attempt, p, func(span int64) int64 { return span - 1 })
		// Jittered average: reconnectBackoff's window is [delay/2, delay),
		// uniform, so its expectation is 0.75 * the un-jittered delay. Avoid
		// recomputing the un-jittered delay by hand (that duplicates the
		// function under test); instead average many real draws.
		const draws = 200
		var sum time.Duration
		for i := 0; i < draws; i++ {
			sum += reconnectBackoff(attempt, p, nil)
		}
		avgSum += sum / draws
	}
	if worst < incident {
		t.Errorf("worst-case cumulative wait %v is LESS than the %v incident this was sized against", worst, incident)
	}
	if avgSum < incident {
		t.Errorf("average cumulative wait %v is LESS than the %v incident this was sized against", avgSum, incident)
	}
	t.Logf("MaxAttempts=%d BaseDelay=%v MaxDelay=%v: worst-case=%v average=%v (incident=%v)",
		p.MaxAttempts, p.BaseDelay, p.MaxDelay, worst, avgSum, incident)
}

func TestReconnectPolicyFromEnvDefaultsAndOverrides(t *testing.T) {
	p := reconnectPolicyFromEnv()
	if p.MaxAttempts != defaultReconnectMaxAttempts || p.BaseDelay != defaultReconnectBaseDelay || p.MaxDelay != defaultReconnectMaxDelay {
		t.Fatalf("unexpected defaults: %+v", p)
	}

	t.Setenv("COMMANDEM_CHAT_RECONNECT_MAX_ATTEMPTS", "3")
	t.Setenv("COMMANDEM_CHAT_RECONNECT_BASE_MS", "10")
	t.Setenv("COMMANDEM_CHAT_RECONNECT_MAX_MS", "20")
	p = reconnectPolicyFromEnv()
	if p.MaxAttempts != 3 || p.BaseDelay != 10*time.Millisecond || p.MaxDelay != 20*time.Millisecond {
		t.Fatalf("env overrides not applied: %+v", p)
	}

	// Garbage/zero values keep the default rather than disabling the bound.
	t.Setenv("COMMANDEM_CHAT_RECONNECT_MAX_ATTEMPTS", "not-a-number")
	t.Setenv("COMMANDEM_CHAT_RECONNECT_BASE_MS", "0")
	t.Setenv("COMMANDEM_CHAT_RECONNECT_MAX_MS", "-5")
	p = reconnectPolicyFromEnv()
	if p.MaxAttempts != defaultReconnectMaxAttempts || p.BaseDelay != defaultReconnectBaseDelay || p.MaxDelay != defaultReconnectMaxDelay {
		t.Fatalf("garbage env values should keep defaults, got %+v", p)
	}
}

// Exponential growth, capped, and bounded by the policy's MaxDelay -- a
// reconnect schedule that never caps would eventually wait hours between
// attempts on a long outage, which defeats the point of bounding attempts.
func TestReconnectBackoffGrowsAndCaps(t *testing.T) {
	p := reconnectPolicy{MaxAttempts: 10, BaseDelay: time.Second, MaxDelay: 8 * time.Second}
	noJitter := func(span int64) int64 { return 0 } // deterministic: always the floor of the window
	var prev time.Duration
	for attempt := 1; attempt <= 6; attempt++ {
		d := reconnectBackoff(attempt, p, noJitter)
		if d > p.MaxDelay {
			t.Fatalf("attempt %d delay %v exceeds MaxDelay %v", attempt, d, p.MaxDelay)
		}
		if attempt > 1 && d < prev {
			t.Fatalf("attempt %d delay %v should not be less than attempt %d's %v", attempt, d, attempt-1, prev)
		}
		prev = d
	}
	// Attempt 1 at base=1s with zero jitter sits at the floor of [0.5s, 1s]: 0.5s.
	if got := reconnectBackoff(1, p, noJitter); got != 500*time.Millisecond {
		t.Errorf("attempt 1 floor = %v, want 500ms", got)
	}
	// A far-out attempt must still be capped, never overflow/go negative.
	if got := reconnectBackoff(50, p, noJitter); got <= 0 || got > p.MaxDelay {
		t.Errorf("attempt 50 delay = %v, want in (0, %v]", got, p.MaxDelay)
	}
}

// Jitter must land within [floor, delay] -- never outside the declared window
// (a full-jitter scheme that could exceed the capped delay would defeat the
// cap; one that could go negative would defeat the backoff).
func TestReconnectBackoffJitterStaysInWindow(t *testing.T) {
	p := reconnectPolicy{MaxAttempts: 10, BaseDelay: 2 * time.Second, MaxDelay: 16 * time.Second}
	maxJitter := func(span int64) int64 { return span - 1 } // the top of the window
	for attempt := 1; attempt <= 5; attempt++ {
		floor := reconnectBackoff(attempt, p, func(int64) int64 { return 0 })
		ceil := reconnectBackoff(attempt, p, maxJitter)
		if ceil < floor {
			t.Errorf("attempt %d: max-jitter delay %v < zero-jitter delay %v", attempt, ceil, floor)
		}
		if ceil > p.MaxDelay {
			t.Errorf("attempt %d: max-jitter delay %v exceeds cap %v", attempt, ceil, p.MaxDelay)
		}
	}
}

func TestReconnectWaitHonorsCtxCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if reconnectWait(ctx, time.Hour, nil) {
		t.Fatal("reconnectWait should return false on an already-cancelled ctx, not wait an hour")
	}
}

func TestReconnectWaitSkipsAheadOnRetryNowSignal(t *testing.T) {
	skip := make(chan struct{}, 1)
	skip <- struct{}{}
	start := time.Now()
	if !reconnectWait(context.Background(), time.Hour, skip) {
		t.Fatal("reconnectWait should return true when skipAhead fires")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("reconnectWait took %v, want near-instant (skip signal should short-circuit the hour wait)", elapsed)
	}
}

func TestReconnectWaitZeroDelayReturnsImmediately(t *testing.T) {
	if !reconnectWait(context.Background(), 0, nil) {
		t.Fatal("a zero delay should complete immediately")
	}
}

func TestSwappableWriterForwardsToCurrentTargetAndNoOpsWhenNil(t *testing.T) {
	var buf1, buf2 strings.Builder
	sw := &swappableWriter{}
	// No target yet: writes are a silent no-op (nothing live to write to),
	// never an error -- classifyInput ignores this write's error anyway, but
	// it must not block or panic.
	if n, err := sw.Write([]byte("x")); err != nil || n != 1 {
		t.Fatalf("nil-target write: n=%d err=%v", n, err)
	}
	sw.swap(&buf1)
	if _, err := sw.Write([]byte("hello ")); err != nil {
		t.Fatal(err)
	}
	sw.swap(&buf2)
	if _, err := sw.Write([]byte("world")); err != nil {
		t.Fatal(err)
	}
	if buf1.String() != "hello " {
		t.Errorf("buf1 = %q, want %q", buf1.String(), "hello ")
	}
	if buf2.String() != "world" {
		t.Errorf("buf2 = %q, want %q", buf2.String(), "world")
	}
}

// classifyInput's `{"retry_now":true}` control line must forward a signal on
// the retryNow channel without blocking the reader -- this is the Swift
// "Retry now" button's wire path, short-circuiting the backoff wait the
// `reconnecting` event announced.
func TestClassifyInputForwardsRetryNowSignal(t *testing.T) {
	var pending atomic.Int32
	turns := make(chan []byte, 4)
	var retryNow reconnectRetryGate
	_, signal := retryNow.begin()
	emit := func(ChatEvent) {}
	line := `{"retry_now":true}` + "\n"
	done := make(chan struct{})
	go func() {
		classifyInput(context.Background(), strings.NewReader(line), nil, emit, &pending, turns,
			nil, ChatOpts{Project: "P", WorkingDir: t.TempDir()}, make(chan struct{}), io.Discard, &sync.Mutex{}, nil, nil, nil, nil, nil, &retryNow)
		close(done)
	}()
	select {
	case <-signal:
	case <-time.After(2 * time.Second):
		t.Fatal("retry_now control line never signalled the retryNow channel")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("classifyInput did not return after EOF")
	}
}
