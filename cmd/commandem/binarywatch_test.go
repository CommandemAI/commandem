package main

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/binwatch"
)

// --- pure env/interval resolution -----------------------------------

func TestBinaryWatchEnvDisabled(t *testing.T) {
	cases := []struct {
		name      string
		generic   string
		legacy    string
		legacyEnv string
		want      bool
	}{
		{"neither set", "", "", "COMMANDEM_STREAM_NO_BINARY_WATCH", false},
		{"generic set", "1", "", "COMMANDEM_STREAM_NO_BINARY_WATCH", true},
		{"legacy set, legacy name given", "", "1", "COMMANDEM_STREAM_NO_BINARY_WATCH", true},
		{"legacy set, but no legacy name given (daemon/web/node/notify)", "", "1", "", false},
		{"both set", "1", "1", "COMMANDEM_STREAM_NO_BINARY_WATCH", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("COMMANDEM_NO_BINARY_WATCH", c.generic)
			if c.legacyEnv != "" {
				t.Setenv(c.legacyEnv, c.legacy)
			}
			got := binaryWatchEnvDisabled(c.legacyEnv)
			if got != c.want {
				t.Errorf("binaryWatchEnvDisabled(%q) = %v, want %v", c.legacyEnv, got, c.want)
			}
		})
	}
}

func TestBinaryWatchInterval(t *testing.T) {
	t.Run("defaults to binwatch.DefaultMinGap", func(t *testing.T) {
		got := binaryWatchInterval("")
		if got != binwatch.DefaultMinGap {
			t.Errorf("got %v, want DefaultMinGap", got)
		}
	})
	t.Run("generic override", func(t *testing.T) {
		t.Setenv("COMMANDEM_BINARY_WATCH_INTERVAL", "500ms")
		if got := binaryWatchInterval(""); got != 500*time.Millisecond {
			t.Errorf("got %v, want 500ms", got)
		}
	})
	t.Run("legacy override wins over generic when both set (back-compat: an existing deployment's older env name must not be silently superseded)", func(t *testing.T) {
		t.Setenv("COMMANDEM_BINARY_WATCH_INTERVAL", "500ms")
		t.Setenv("COMMANDEM_STREAM_BINARY_WATCH_INTERVAL", "250ms")
		if got := binaryWatchInterval("COMMANDEM_STREAM_BINARY_WATCH_INTERVAL"); got != 250*time.Millisecond {
			t.Errorf("got %v, want 250ms (legacy should win)", got)
		}
	})
	t.Run("invalid override falls back to default", func(t *testing.T) {
		t.Setenv("COMMANDEM_BINARY_WATCH_INTERVAL", "not-a-duration")
		if got := binaryWatchInterval(""); got != binwatch.DefaultMinGap {
			t.Errorf("got %v, want DefaultMinGap for an unparsable override", got)
		}
	})
	t.Run("zero/negative override falls back to default", func(t *testing.T) {
		t.Setenv("COMMANDEM_BINARY_WATCH_INTERVAL", "0s")
		if got := binaryWatchInterval(""); got != binwatch.DefaultMinGap {
			t.Errorf("got %v, want DefaultMinGap for a zero override", got)
		}
	})
}

// Mission 1310: a dedicated timer must not wake before the binary check is
// eligible. The old 2s clamp fails the 20s and 60s cases; the 200ms case
// protects the short override used by replacement-detection fixtures.
func TestBinaryWatchTick(t *testing.T) {
	for _, interval := range []time.Duration{20 * time.Second, 60 * time.Second, 200 * time.Millisecond} {
		t.Run(interval.String(), func(t *testing.T) {
			if got := binaryWatchTick(interval); got != interval {
				t.Errorf("watchdog tick = %v, want resolved check interval %v", got, interval)
			}
		})
	}
}

// --- webShutdownTimeout -----------------------------------------------

func TestWebShutdownTimeout(t *testing.T) {
	var swapped atomic.Bool
	if got := webShutdownTimeout(&swapped); got != webSignalShutdownGrace {
		t.Errorf("got %v, want the short signal grace when no swap was recorded", got)
	}
	swapped.Store(true)
	if got := webShutdownTimeout(&swapped); got != webBinarySwapShutdownGrace {
		t.Errorf("got %v, want the long binary-swap grace once swapped is set", got)
	}
	if got := webShutdownTimeout(nil); got != webSignalShutdownGrace {
		t.Errorf("got %v, want the short signal grace for a nil flag (callers with nothing to grant extra grace to)", got)
	}
	if webBinarySwapShutdownGrace <= webSignalShutdownGrace {
		t.Fatalf("a binary-swap exit must get MORE grace than a plain signal, not less or equal "+
			"(%v vs %v) -- otherwise an in-flight /api/chat stream gets LESS protection on a maintenance exit than on Ctrl-C",
			webBinarySwapShutdownGrace, webSignalShutdownGrace)
	}
}

// --- runBinaryWatch: the injectable goroutine core ---------------------

// TestRunBinaryWatch_CancelsOnChange is the red-first case: a changed()
// that flips from false to true after a couple of ticks must cause
// runBinaryWatch to call cancel exactly once and set swapped, well before
// the test's own timeout -- the behavior the real binwatch.Watcher-backed
// goroutine depends on in every wired verb (daemon/web/node/notify/stream).
func TestRunBinaryWatch_CancelsOnChange(t *testing.T) {
	ctx, cancelRoot := context.WithCancel(context.Background())
	defer cancelRoot()

	var calls int32
	changed := func() bool {
		n := atomic.AddInt32(&calls, 1)
		return n >= 3 // false, false, true
	}

	cancelled := make(chan struct{})
	var cancelCount atomic.Int32
	cancel := func() {
		cancelCount.Add(1)
		select {
		case <-cancelled:
		default:
			close(cancelled)
		}
	}

	var swapped atomic.Bool
	done := make(chan struct{})
	go func() {
		runBinaryWatch(ctx, cancel, "test-verb", changed, 2*time.Millisecond, &swapped)
		close(done)
	}()

	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("runBinaryWatch never called cancel after changed() turned true")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("runBinaryWatch did not return after calling cancel")
	}
	if !swapped.Load() {
		t.Error("expected swapped to be set true once a swap was detected")
	}
	if n := cancelCount.Load(); n != 1 {
		t.Errorf("expected cancel to be called exactly once, got %d", n)
	}
}

// TestRunBinaryWatch_StopsOnContextDoneWithoutChange proves the negative:
// when changed() never reports true, runBinaryWatch must exit cleanly on
// ctx cancellation WITHOUT ever calling cancel itself or setting swapped --
// the discriminating control for the test above (a watch loop that always
// "detects" a swap regardless of input would pass the positive case for
// the wrong reason).
func TestRunBinaryWatch_StopsOnContextDoneWithoutChange(t *testing.T) {
	ctx, cancelRoot := context.WithCancel(context.Background())

	changed := func() bool { return false }

	var ownCancelCalls atomic.Int32
	ownCancel := func() { ownCancelCalls.Add(1) }

	var swapped atomic.Bool
	done := make(chan struct{})
	go func() {
		runBinaryWatch(ctx, ownCancel, "test-verb", changed, 2*time.Millisecond, &swapped)
		close(done)
	}()

	time.Sleep(20 * time.Millisecond) // let several ticks elapse with changed()==false
	cancelRoot()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("runBinaryWatch did not return after its ctx was cancelled")
	}
	if swapped.Load() {
		t.Error("swapped must stay false when no swap was ever detected")
	}
	if n := ownCancelCalls.Load(); n != 0 {
		t.Errorf("runBinaryWatch's own cancel must not fire when changed() never returned true, got %d calls", n)
	}
}

// TestRunBinaryWatch_NilSwappedIsSafe exercises the stream call site's real
// usage, which passes swapped=nil since it has no HTTP server to grant
// extra shutdown grace to.
func TestRunBinaryWatch_NilSwappedIsSafe(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	changed := func() bool { return true }
	done := make(chan struct{})
	called := make(chan struct{})
	wrappedCancel := func() {
		cancel()
		close(called)
	}
	go func() {
		runBinaryWatch(ctx, wrappedCancel, "stream", changed, time.Millisecond, nil)
		close(done)
	}()
	select {
	case <-called:
	case <-time.After(2 * time.Second):
		t.Fatal("runBinaryWatch never called cancel with a nil swapped pointer")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("runBinaryWatch did not return")
	}
}

// --- startBinaryWatch: the env-gated, real-watcher entry point --------

func TestStartBinaryWatch_DisabledDoesNothing(t *testing.T) {
	t.Setenv("COMMANDEM_NO_BINARY_WATCH", "1")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var cancelled atomic.Bool
	wrapped := func() { cancelled.Store(true) }
	var swapped atomic.Bool
	startBinaryWatch(ctx, wrapped, "test-verb", "", "", &swapped)

	// No goroutine should have been started at all; give any accidental one
	// a chance to misbehave, then assert nothing happened.
	time.Sleep(50 * time.Millisecond)
	if cancelled.Load() || swapped.Load() {
		t.Error("startBinaryWatch must do nothing when COMMANDEM_NO_BINARY_WATCH is set")
	}
}
