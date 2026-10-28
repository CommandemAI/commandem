// Package buildtimeout sizes the context deadline for a test that shells a
// real `go build` to produce a fixture binary, so machine load (many
// parallel agent lanes, a soak run, a loaded CI runner, ...) cannot turn a
// healthy but slow compile into a false "killed" failure, while a cap still
// bounds a genuinely hung build.
//
// Trigger: cmd/commandem's TestActivityNewsEnvelopeRealCLI builds the real
// commandem binary with a FIXED 90s context deadline before running its
// subtests against it. Under a measured load/core of ~2.8-4.7 on a 16-core
// machine (a multi-lane coordinator session with several concurrent
// workbenches compiling), the identical `go build -o binary .` that
// completes in ~13s on an otherwise-idle machine was still progressing past
// the 90s mark and the context killed it mid-compile, surfacing as
// "INVALID fixture build: signal: killed" -- a transient load condition
// misreported as a broken fixture or a real product bug. The same shape
// (a `go build` fixture guarded by a fixed context deadline) recurs in
// internal/contract/gen's generator CLI test.
//
// Mechanism: the deadline was sized for an idle machine and never adjusted
// for contention, so it degrades from "generous" to "too tight" exactly when
// many lanes are busiest -- the worst time for a false failure to fire.
//
// Fix: scale the caller's floor by the machine's current load-per-core
// (internal/llm.LoadPerCore, the same read `commandem model`/`route`'s
// saturation advisory already uses -- route, never reimplement), so
// contention stretches the deadline instead of tripping it. The scale is
// capped at capMultiple x floor so a build that is actually WEDGED (not
// just slow) still fails the test in bounded time rather than hanging the
// whole suite. An idle or unreadable machine (LoadPerCore <= 1, which
// includes every platform syscap has no load reader for, e.g. Windows)
// returns floor unchanged -- this never loosens an otherwise-healthy run.
package buildtimeout

import (
	"time"

	"github.com/CommandemAI/commandem/internal/llm"
)

// capMultiple bounds how far load can stretch floor. 10x a sane floor (90s
// -> 15m, 2m -> 20m) is well past any build this repo produces even under
// severe contention, while still failing a build that is truly stuck (a
// network fetch hang, a corrupted module cache lock) rather than letting it
// block the test binary forever.
const capMultiple = 10

// Timeout returns floor, stretched by the machine's current load-per-core
// when the machine is oversubscribed (load/core > 1), capped at
// capMultiple*floor.
func Timeout(floor time.Duration) time.Duration {
	return Scale(floor, llm.LoadPerCore())
}

// Scale is the pure math Timeout wraps: floor stretched by loadPerCore
// (load/core > 1 means runnable work exceeds cores), capped at
// capMultiple*floor, floor unchanged at loadPerCore <= 1 (idle, or
// unreadable -- llm.LoadPerCore returns 0 on a platform syscap has no
// reader for). Split out so the scaling arithmetic is unit-testable without
// depending on the real machine's load at test time.
func Scale(floor time.Duration, loadPerCore float64) time.Duration {
	if loadPerCore <= 1 {
		return floor
	}
	if scaled := time.Duration(float64(floor) * loadPerCore); scaled < floor*capMultiple {
		return scaled
	}
	return floor * capMultiple
}
