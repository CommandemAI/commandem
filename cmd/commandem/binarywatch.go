package main

// Shared binary-swap watchdog wiring for every long-lived commandem verb.
//
// Trigger/evidence (roadmap Mission m-95821360, 2026-10-20 23:50): the
// coordinator found BOTH `commandem daemon` (launchd com.scarcrux.commandem.daemon)
// and `commandem web --allow-dispatch` (com.scarcrux.commandem.web, the phone
// surface) still running a six-days-stale binary after repeated
// `make install-native` runs, because neither watches for its own executable
// being replaced on disk the way `commandem stream` already does
// (internal/binwatch, wired into cmdStream in status.go, commit 55de7f2d).
// Both plists have launchd KeepAlive=true, so a clean self-exit is enough --
// launchd (or the operator's own supervisor on `commandem node`) restarts the
// process onto the new binary without anyone noticing a gap.
//
// This file generalizes that wiring so daemon/web/node/notify share ONE
// implementation instead of four near-copies of the goroutine stream.go
// already had. `commandem runner` is DELIBERATELY excluded: its launchd job
// is KeepAlive=false by design (see CLAUDE.md's "How the agent runtime
// works") so that `commandem kill` is never silently undone by a respawn --
// a self-exit here would quietly stop an unattended run instead of just
// moving it onto new code, which is a materially different (and worse)
// outcome than the stale-binary problem this exists to fix.
import (
	"context"
	"fmt"
	"os"
	"sync/atomic"
	"time"

	"github.com/CommandemAI/commandem/internal/binwatch"
)

// binaryWatchDefaultTick is the cadence a binary-watch goroutine polls
// Changed() at when the resolved re-stat interval is no smaller than this.
// binwatch.Watcher self-throttles its actual stat() calls to the resolved
// interval, so polling this often costs nothing extra between real checks;
// it matches the ppid-watchdog cadence `commandem stream` already uses so
// every long-lived verb's background goroutines share one polling rhythm.
const binaryWatchDefaultTick = 2 * time.Second

// binaryWatchEnvDisabled reports whether the binary-swap watchdog should be
// skipped entirely. COMMANDEM_NO_BINARY_WATCH is the generic opt-out every
// long-lived verb now honors; legacyEnv, when non-empty, is an older
// per-verb name (COMMANDEM_STREAM_NO_BINARY_WATCH) kept working for
// back-compat so an existing deployment's env override is not silently
// dropped by this generalization.
func binaryWatchEnvDisabled(legacyEnv string) bool {
	if os.Getenv("COMMANDEM_NO_BINARY_WATCH") != "" {
		return true
	}
	return legacyEnv != "" && os.Getenv(legacyEnv) != ""
}

// binaryWatchInterval resolves the re-stat cadence passed to binwatch.New:
// an explicit legacyEnv override first (back-compat with
// COMMANDEM_STREAM_BINARY_WATCH_INTERVAL), else the generic
// COMMANDEM_BINARY_WATCH_INTERVAL every verb now shares, else
// binwatch.DefaultMinGap. Mainly exercised by hermetic e2e checks that
// cannot wait out the real-world 20s default; production has no reason to
// set either.
func binaryWatchInterval(legacyEnv string) time.Duration {
	if legacyEnv != "" {
		if v := os.Getenv(legacyEnv); v != "" {
			if d, err := time.ParseDuration(v); err == nil && d > 0 {
				return d
			}
		}
	}
	if v := os.Getenv("COMMANDEM_BINARY_WATCH_INTERVAL"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
	}
	return binwatch.DefaultMinGap
}

// binaryWatchTick derives the goroutine's poll cadence from the resolved
// re-stat interval: binaryWatchDefaultTick, unless an e2e override made the
// interval itself smaller, in which case polling at the interval keeps the
// override from being silently capped.
func binaryWatchTick(interval time.Duration) time.Duration {
	if interval < binaryWatchDefaultTick {
		return interval
	}
	return binaryWatchDefaultTick
}

// startBinaryWatch wires a binwatch.Watcher for the current executable into
// ctx/cancel for one long-lived verb. verbLabel names the running verb in
// the one stderr line this prints on detection (so a Console/log reader can
// tell which subprocess exited and why); legacyDisableEnv/legacyIntervalEnv
// are that verb's own earlier override names, if any (stream's), honored
// alongside the generic knobs. swapped, if non-nil, is set true just before
// cancel is called, so a caller with its own graceful-shutdown goroutine (an
// HTTP server that may have a streaming response in flight) can read it to
// grant a longer grace window on a binary-swap exit than on a plain
// SIGINT/SIGTERM. Does nothing when disabled or when the executable can't
// be resolved/stat'd -- ordinary signal handling is unaffected either way.
func startBinaryWatch(ctx context.Context, cancel context.CancelFunc, verbLabel, legacyDisableEnv, legacyIntervalEnv string, swapped *atomic.Bool) {
	if binaryWatchEnvDisabled(legacyDisableEnv) {
		return
	}
	interval := binaryWatchInterval(legacyIntervalEnv)
	bw, ok := binwatch.New(interval)
	if !ok {
		return
	}
	go runBinaryWatch(ctx, cancel, verbLabel, bw.Changed, binaryWatchTick(interval), swapped)
}

// runBinaryWatch is the injectable core of startBinaryWatch's goroutine:
// changed stands in for a *binwatch.Watcher's Changed method (the watcher
// itself already owns the real stat/throttle logic and is unit-tested in
// internal/binwatch; this loop just polls it and reacts), so this function
// is testable with a fake changed closure and a short tick, without a real
// executable on disk. Returns when ctx is done or once changed() reports
// true (whichever comes first); calls cancel at most once.
func runBinaryWatch(ctx context.Context, cancel context.CancelFunc, verbLabel string, changed func() bool, tick time.Duration, swapped *atomic.Bool) {
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if changed() {
				fmt.Fprintf(os.Stderr,
					"commandem: installed binary was replaced; %s exiting so the next run/connection uses the new one.\n", verbLabel)
				if swapped != nil {
					swapped.Store(true)
				}
				cancel()
				return
			}
		}
	}
}

// webSignalShutdownGrace is the graceful-shutdown timeout for an HTTP
// server stopped by an interactive SIGINT/SIGTERM (someone is waiting at a
// terminal for the Ctrl-C to take effect) -- unchanged from the value every
// web-serving verb already used before this file existed.
const webSignalShutdownGrace = 3 * time.Second

// webBinarySwapShutdownGrace is the graceful-shutdown timeout for an HTTP
// server stopped because its own binary was replaced on disk -- nobody is
// waiting at a terminal, so it can afford to be generous rather than cut off
// an in-flight /api/chat NDJSON turn. 150s matches buildWebServer's own
// documented WriteTimeout ceiling (set to exceed /api/conduct/plan's 120s
// decompose call, the slowest handler this server promises a bound for) --
// the longest duration this codebase already treats as "the slow end" for a
// single synchronous request. handleChat additionally clears its own
// per-connection write deadline (see web_chat.go,
// TestWebChatSurvivesServerWriteTimeout), so a chat turn is not actually
// bounded by WriteTimeout at all; this grace is still a REAL, honest limit,
// not a guarantee -- an exceptionally long-running turn (well past what any
// other handler here is sized for) can still be cut off when this elapses,
// the same as it would be by a reboot or a manual kill. Named separately
// from webSignalShutdownGrace because a self-initiated maintenance exit and
// a human's Ctrl-C have different costs to a response that's mid-stream.
const webBinarySwapShutdownGrace = 150 * time.Second

// webShutdownTimeout picks the graceful-shutdown grace period for a web
// server's http.Server.Shutdown call based on whether the shutdown was
// triggered by a binary swap (swapped.Load()) rather than an ordinary
// signal. Pure function of the flag so the choice is unit-testable without
// standing up a real server.
func webShutdownTimeout(swapped *atomic.Bool) time.Duration {
	if swapped != nil && swapped.Load() {
		return webBinarySwapShutdownGrace
	}
	return webSignalShutdownGrace
}
