# Main-thread recovery audit (2026-10-12)

The trigger was an operator report of a Roadmap HANG followed by an
auto-restart at 23:34-23:36. The reported load during the episode was
10-27 on 16 cores, with much higher surrounding peaks. The earlier
0.4/core interpretation used a post-recovery reading. This audit checked
the source and exact pure predicates; it did not reproduce the field
hang or independently validate those log windows.

## What the production code actually does

`checkMainThread` calls the four-argument `shouldRecover` overload. That
overload passes `starved: false` to the five-argument implementation.
Consequently, actual recovery applies a default 30-second threshold,
raised to 120 seconds when any tick in the episode was marked saturated.
`COMMANDEM_HANG_RECOVER_SECONDS` can override the default. The
computed `starved` value only gates capture and the separate deferral
disclosure; it does not suppress the restart. Recovery can also be
disabled by configuration or the recent-restart loop guard.

The omission exists in the introducing commit `5b955524c`, rather than
being a later regression. `StarvationTests` exercises explicit
five-argument suppression and therefore does not establish that the
production caller suppresses recovery. The original Mission
`m-376a612a` and comments claimed more than the wiring delivered.

## Limits of the attribution

`processCPUSeconds` reads user plus system CPU for the whole process.
`checkMainThread` subtracts the baseline at heartbeat enqueue and divides
by the whole outstanding heartbeat duration. It is not main-thread CPU
and is not a sample of the last tick. Background work can hide a main
thread consuming little CPU. Conversely, low process CPU can occur with
a blocked main thread on a loaded host as well as with contention.
Those causes have identical inputs to `isStarved`.

The existing CPU reader returns zero if `getrusage` fails. This patch
preserves that behavior: the formatter rejects missing, negative, and
nonfinite readings, but cannot distinguish every read failure from a
real zero. Its unavailable-input tests cover formatting, not an injected
system-call failure.

The saturation argument is sticky for the episode. Once a loaded tick
sets `episodeSaturated`, a later quiet tick does not clear it. This is
appropriate for the existing elevated recovery bar, but the same flag
does not prove that the host currently has no CPU to give.

The claim that suppression would end immediately when CPU resumes is
also false for a cumulative average: after 600 seconds with no CPU,
60 seconds of continuous one-core work yields 60/660 = 0.091, below the
0.20 cutoff. The heuristic continues returning true.

`ourTotal` is elapsed time in completed accessibility callbacks
intercepted by `CountingHostingView`, accumulated over the process
lifetime. It excludes calls still in flight, work outside those
overrides, and the rest of the process. Each method total is truncated
to milliseconds before summing. Thus zero is neither zero process CPU
nor proof that no app or framework work occurred. The additive
`axTimingScope=host-completed-lifetime` field labels the existing value.

`views=none` and stale layout counters mean the instrumented evaluation
and layout callbacks did not advance. They do not exclude an operation
already inside one callback, framework work outside those hooks, or a
blocked main. The roadmap already records alignment work as one blind
spot of size-proposal beacons. High load and quiet counters are
consistent with host pressure; they do not establish the sole cause.

## Deterministic checks

The actual `shouldRecover` and `isStarved` methods were extracted from
`RenderWatch.swift` and executed with the Xcode Swift interpreter. All
six checks passed:

| Inputs | Observed result |
| --- | --- |
| 121 seconds, 30-second threshold, saturated, production overload | Restart eligible |
| Same, explicit `starved: true` | Restart suppressed |
| 0 CPU seconds / 300 wall seconds, saturated | Heuristic true |
| Same CPU/wall, quiet host (negative control) | Heuristic false |
| 300 CPU seconds / 300 wall seconds, saturated (negative control) | Heuristic false |
| 60 CPU seconds / 660 wall seconds, saturated | Heuristic still true |

These prove predicate behavior and input ambiguity. They do not prove
that tonight's main thread was blocked, descheduled, or spinning.

## Change and next evidence

Recovery behavior and capture decisions remain unchanged. The
detection-side STALL and HANG lines, any deferral line, and the final
auto-restart line now include the decision snapshot from that tick:
raw process CPU and wall duration, their ratio and episode scope, live
and sticky saturation, heuristic output, configured and effective
thresholds, enabled/in-progress guards, and actual restart eligibility.
`starvationSuppression=0` makes the current omission explicit in the
durable record. No new process or main-thread work is introduced.

This instrument can establish which inputs caused the next decision.
It cannot alone distinguish blocking from lack of scheduling. A change
to indefinite suppression requires a discriminating signal and a
control for a genuinely blocked main under load. Until that exists,
preserving bounded recovery avoids turning an ambiguous skip heuristic
into a permanent lockout. The separate capture-budget/cooldown fix is
owned by the parallel capture lane and is not part of this change.

The new unit tests check decision context and formatting; source review
checks the four durable emission sites. They do not reproduce a frozen
app or exercise a live auto-restart. Field validation remains pending.

## Local validation record

The debug build and 26 focused recovery/observation/starvation tests
passed. The initial full run executed 3,172 tests, skipped 42, and failed
one cancellation fixture: `XCTUnwrap(Int32(rawPID))` in
`ImportedArchiveBrowserTransportTests`. Its shell created the receipt
before writing the PID, while its reader treated file existence as
delivery. A deterministic shell control demonstrated the empty-file
window. Both owned PID fixtures now write to a same-directory pending
file and rename it only after the write completes. All eight transport
tests then passed; production transport behavior is unchanged.

During that full run, buffered output appeared to stop at the signals
layout probe. The sampler found that the test process had already
exited; the completed log records that probe passing in 0.093 seconds.
That observation did not establish another main-thread hang, and no
signals fixture or product change was justified by it.

After the PID fixture repair, the full Swift pre-commit gate passed.
The secret scan, roadmap guard, and workbench guard passed as well.
The telemetry and fixture change landed on main as `0c2556a1`.
No Go code changed; Go tests were not run for this Swift-only change.
