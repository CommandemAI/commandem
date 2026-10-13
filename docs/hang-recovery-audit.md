# Main-thread recovery audit (2026-10-12)

The trigger was an operator report of a Roadmap HANG followed by an
auto-restart at 23:34-23:36 UTC (19:34-19:36 EDT). The initial operator
report described load during the episode as 10-27 on 16 cores, with much
higher surrounding peaks; the bounded record check below corrects the
claim that saturation persisted throughout. The earlier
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

## Parallel follow-up: runtime evidence and recovery isolation

Three read-only audits checked recovery policy, capture diagnostics,
and runtime provenance. A bounded check of `render_storms.log`, also
independently repeated by the primary agent, found:

| UTC on 2026-10-12 | Event | Load / 16 cores | SATURATED marker |
| --- | --- | --- | --- |
| 23:34:48 | STALL detected | 12.17 | Present |
| 23:34:52 | HANG | 12.31 | Present |
| 23:35:50 | WATCH alive, inside the outstanding episode | 8.97 | Absent |
| 23:36:47 | Auto-restart after 120 seconds | 6.78 | Absent |

Onset pressure above the app's 0.6/core cutoff is established; continuous
app-defined saturation is contradicted by the intermediate WATCH read.
The elevated restart bar survives the dip because episode saturation is
sticky. These records still do not identify the sole cause of the hang.
The restart and subsequent launch independently corroborate a 19:36 EDT
app recovery, but the reported lost Claude session remains
operator-attributed: no session content or termination receipt was used
to establish that loss or the victim's ownership.

A later bounded metadata check found `KEPT-ACROSS-RESTART msgs=75` at
23:38:08Z and `KEPT-ON-CONTINUE replay=72 sameSession=false` at
23:38:09Z. Both name `CommandemChat.swift:2917` as their caller. In the
observed running build `ad62198e`, that line belongs to
`finishTierDecision`, which calls `stop()` before restarting for tier
routing. These records establish a subsequent chat restart/replay,
not a particular victim of the 23:36:47Z recovery cleanup or its
ownership. No chat contents were read.

There is no matching stack capture for this episode. The samples
directory contains a newer Roadmap sample at 20:07 EDT, correcting the
earlier claim that it had been stale since 08:32. That later sample has
1617 of 1618 main observations in `mach_msg2_trap`; it cannot explain
the earlier 19:34 episode.

At the 23:53 EDT installation check, the installed bundle identified
`ad62198e`, with its executable last modified at 17:28 EDT. It lacked
the new telemetry. The hook's last-installed receipt identified
`74e7322f` and therefore did not establish installed-bundle provenance.
The launchd worker was alive, compiling `0c2556a1` after the ten-minute
load deferral; no build failure marker was observed. Release installation
and live emission remained pending at that check. Confirm the actual
bundle and running-build identity before using the new fields as field
evidence.

A subsequent direct installation check found `CommandemGitCommit`
`0c2556a1732051aa01d59ebded5f63fb3d130dee` in the bundle, matching the
hook receipt. All three telemetry labels were present in the installed
Mach-O; ARM64 support and deep strict code-signature verification passed.
The previously observed app process remained alive. This establishes
the installed artifact for a future launch, not live emission by the
already-running process. Relaunch remains under owner control.

### Cleanup scope and the owner-selected chat survival

At the audited source snapshot, `recoverFromFreeze` invokes `/usr/bin/pkill` with only
`["-f", "commandem chat"]`. There is no app-owner selector: unrelated
signalable processes matching that command line can be reached, across
app instances and standalone CLI sessions. This scope is proven from
source; attributing a particular session loss to it requires more than
the matching restart time. No cleanup policy was changed by this audit.
On 2026-10-13, the operator relayed the owner's decision: keep chats alive
across a forced restart and adopt them on relaunch. Implementation is
owned by `claude-chatsurvive`, tracked in the existing Mission 768
(`m-60289f3a`). An intermediate scoped-cleanup patch and a design document
do not complete that survival goal.

The existing `ChatProcessLedger.Entry` already records proxy PID/start
time and owner PID/start time, plus an optional exact pane/tab namespace.
An intermediate isolation proposal is a separate current-owner cleanup plan: select the
restarting app's exact owner identity, revalidate each proxy's birth,
skip unknown or mismatched ownership, and record each attempted signal
and result with a bounded wait. The launch orphan selector cannot be
reused unchanged because it intentionally excludes live owners.

That proposal protects unrelated sessions while still ending the
restarting app's own proxies. Removing only the broad `pkill` would not
preserve those chats across restart: startup reconciliation terminates
dead-owner ledger proxies. Preserving them requires a separate
transport/lifecycle design. Cleanup controls must include two app
owners with identical proxy command lines, standalone CLI proxies,
reused PIDs, missing ownership, and failed signaling, using isolated
fixtures rather than owner sessions.

Source review independently confirms that the app currently owns anonymous
stdin/stdout pipes, and its restored chat path spawns a new proxy with a
saved session ID. The ledger has no reconnect endpoint. Claude's proxy
closes its turn channel on app-input EOF, then closes provider stdin;
interactive Codex/Gemini proxies cancel an active turn on input EOF.
Both output paths still target the original writer. Actual adoption
therefore needs transport ownership that survives the UI, a reconnect
endpoint, retained output, and a distinction between disconnect and Stop.
Matching a session ID or replaying history cannot establish continuity
of the same active turn. Exact Claude exit timing after EOF remains
unverified by this source review.

Pre-land source review of the intermediate cleanup candidate identified
unconditional ledger pruning after failed signaling or an unresolved
wait, PID-only removal after reloading the ledger, and proxy identity
checks separated from signaling by other lookups. Unresolved exact entries
must remain available for launch reconciliation; replacement identities
must survive pruning. Empty `realLstart` results conflate lookup failure
with absence, and synchronous `ps` calls are not bounded by the surrounding
wait deadline. Outcome wording must preserve that uncertainty. A ledger
entry also does not prove that a response was active.

The proposed subprocess control uses the production cleanup helper, but
the reviewed test lacked failed/ignored-TERM controls proving unresolved
record retention. Its alleged live foreign owner was a fabricated PID.
Fixture teardown needs to wait for both children and remove both records
on failure. These are source-review findings shared with the implementing
lane, not claims that a revised patch passed tests. No signals were sent
for this review.

Three subsequent source reviews used frozen copies while the implementing
lane continued editing. The later reviewed fingerprint was
`fa2ad717df6146990ebd276173e7be35c78aa6033c242f4b9e27f7d101fa0c8b`;
its ledger SHA256 began `5e60334e193e`, tests `857f226c48ca`, and design
document `f57c5ec6f80a`. This intermediate revision received no source
clearance. It added exact-entry pruning, per-signal birth revalidation,
and retention of explicit alive/lookup-failed outcomes. However, initial
owner/selection reads still called unbounded `realLstart`, and
`lookupStatus` classified every nonzero `ps` exit as death. A failed lookup
could therefore still authorize deletion of a live proxy's record.

The newer tests removed the victim claim, introduced a real foreign owner,
and checked ignored-TERM retention through the production cleanup helper.
Failed-signal and real lookup-failure/timeout controls remained absent;
the exact-pruning test copied a local array filter rather than exercising
production pruning. Fixtures still needed explicit readiness and complete
child teardown. The unchanged banner asserted an interruption mid-response
from proxy liveness alone. The design document also asserted Claude would
finish an active response after stdin closed, although local source proves
the closure without establishing provider timing. These findings were
shared as requirements for the next revision. No tests, builds, signals,
or candidate edits were performed by these reviewers; the verdict applies
to the recorded snapshot, not later workbench edits.

### Remaining diagnostic gaps

The intermediate deferral disclosure uses the starvation-aware
predicate even though actual recovery does not. A low-CPU episode can
therefore reach its elevated restart without that intermediate line.
The new detection/restart snapshots disclose the actual policy.

The parallel sampling-budget patch remains owned by its capture lane.
The operator released the Mission 663 hold after its sample landed as
`dcd823ee`; any further heavy Swift test/build runs use the project's
board claims and a process check to serialize execution. At that source-review
checkpoint, `captureSelfSample` logged success on every process
termination without checking exit status or output-file existence.
This is a confirmed reporting gap, not evidence that a particular
capture failed. HANG capture is also inside its one-shot report branch:
preserving the budget after a skip only permits later retries through
the STALL tier, which may be disabled or in cooldown. Follow-up controls
must exercise the production skip-to-resume sequence with those STALL
conditions, not just a flag helper. STARVED messages that assert
"main descheduled, not wedged" remain stronger than the heuristic proves.

At these review checkpoints, no production code was changed and no signals,
relaunches, or live-freeze experiments were issued by the reviewers.

### Corrective implementation follow-up (2026-10-13)

After the original implementing lanes became unavailable, `codex-hang-audit`
took ownership of the interim cleanup corrections in its own workbench.
The original Claude workbenches remain untouched. The corrected helper uses
three-way lookups with bounded child-exit waits for selection, signal
revalidation, and polling. Foundation's synchronous process startup is not
bounded by that exit deadline. Output reads no longer wait for pipe EOF;
failed or timed-out lookups remain uncertain, and only an independent
existence probe returning ESRCH confirms absence after an unsuccessful birth
read. Exact-entry pruning is shared with the controls. Failed signaling,
post-signal uncertainty, and ignored termination retain records for retry.
Fixture readiness and teardown now cover owned children; the banner qualifies
the interruption claim. Three independent source reviews found no remaining
blocker. Compilation, subprocess controls, and mounted UI validation are
pending; this is not a claim that the unit has passed or landed.

The separate `codex-hang-sampling` prerequisite preserves both budgets after
a heuristic skip. Its production locked transition validates the outstanding
heartbeat before spending the one-request budget, so a stale tick cannot
consume a later episode's allowance. Only STALL requests stamp the existing
180-second cooldown; HANG behavior and recovery thresholds remain unchanged.
Five controls cover skip-to-resume, both tier orders, cooldown preservation,
completed/rearmed heartbeat snapshots, and disabled tiers. Notifications
describe requests or skips without asserting file completion or a proven
starvation cause. Two independent source reviews cleared the implementation;
local validation and landing are pending the serialized native slot.

Sampling lands first. The cleanup unit is explicitly interim and still ends
this app's own proxies. Mission 768 stays open for reconnectable transport,
ownership handoff, and verified continuity of the same active turn. The async
capture completion-reporting defect remains a separate follow-up.

### Local validation of the interim cleanup (2026-10-13)

The sampling prerequisite landed as `c6b9e7ae` after 31 focused controls
and the normal full Swift commit gate passed. Its first full gate failed
an existing sentinel-path contract because the isolated support root lacked
the final `commandem` directory; source stayed unchanged. Corrected routing,
the exact sentinel case, and the focused group passed before the gate retry.
A separate receipt verified that exact commit in the installed bundle and
hook stamp with strict deep codesign. This does not establish a relaunch or
new live watchdog emission.

The corrective cleanup passed 47 focused tests with zero failures or skips:
39 ledger controls and eight notice controls. Real, ready subprocess
stand-ins exercised owner/foreign selection, ignored termination, lookup
failure/timeout, retained identities and joined teardown. A deliberate
classifier mutation that treated nonzero `ps` exit as death failed exactly
the intended dead-versus-lookupFailed assertion while the raw exit-7 receipt
passed. Byte-exact source restoration then passed that same test. The
production ledger remained at SHA256 `99bf0d2a689b` afterward.

Mounted UI validation exposed a concrete accessibility defect: both action
buttons inherited the parent notice sentence as their name. A traversal-only
fixture correction stayed red. Labeling the text and containing the actions
restored distinct Continue/Dismiss names and both delivered presses. The
fixture also needed static-text value extraction; one overloaded getter
attempt failed compilation before selector-based extraction passed. These
failed runs were retained. The final owned snapshot was legible and the
mounted controls passed qualified text, exact action targets and callbacks.
The bare chat fixture confirms these callback/state transitions, without a
provider subprocess or an actual provider request-count witness.

This record stages the locally validated interim unit for its normal full
commit gate, landing and separate install verification. Those outcomes are
not inferred from focused success. Its child-exit waits are bounded;
Foundation process startup itself is not. This still ends owned proxies,
and Mission 768 stays open for true reconnect and same-active-turn adoption.
No historical victim or field hang mechanism is established by these tests.

### Capture outcome validation and cleanup delivery (2026-10-13)

The interim cleanup subsequently passed its normal full Swift commit gate
and landed as `37ca0e6d1e37fec342934398f45e5b7a6fe9d329`. Exact committed
source and the clarified message were checked. Its primary release worker
finished; a separate receipt verified that exact commit in the installed
bundle and hook stamp with strict deep codesign and no remaining worker,
pending or failure marker. The running application was left alive. The
original root cleanup workbench was privately backed up and returned clean
to main; the original Claude candidates were not edited. Mission 768 still
requires true adoption, because this interim helper ends owned proxies.

The separate capture helper addresses the previously confirmed unconditional
success report. A normal zero exit must produce a fresh nonempty regular
file before the optional trailer. Disabled/unavailable sampling and setup,
launch, exit and artifact failures have distinct outcomes. Failed captures
may retain partial bytes; an append that partially writes and then throws
reports trailer=not-confirmed. The verified line gives the request filename
and observed pre-trailer byte count. Fresh UUID paths distinguish requests,
and the default Process is retained through its terminal callback.

All 17 focused controls passed, with zero failures or skips. The production
classifier distinguished explicit absence from unknown or contradictory
permission/I/O causes. A real file behind a traversal-denied parent first
witnessed the denied metadata read, then exercised unreadable reporting and
permission restoration; this treatment was delivered and did not skip.
Two private executable fixtures exercised the production default launcher:
actual child PID, controlled target PID 4242, duration 2, file argument and
output path, normal exit 0 and partial-output exit 7, weak observer lifetime
and joined teardown. Other file controls discriminated missing, empty,
symlink and directory output, stale preexisting artifacts, distinct request
paths, exact bytes before the trailer, and partial append uncertainty.

The three reviewed source files were preserved byte-for-byte when adopting
main `b31e830a`; its incoming changes contained no Swift. The RenderWatch
change is confined to its private sampler wrapper. Capture budgets,
recovery predicates/thresholds, existing decision telemetry, AX attribution,
scoped cleanup and relaunch wiring are unchanged. The normal full commit
gate, landing and install are separate pending steps for this staged unit.
These controls validate local lifecycle and artifact reporting, not live
sampler stack contents, symbolication completeness, historical causation,
a particular cleanup victim, or same-active-turn continuity across restart.

### Verified delivery (2026-10-13)

All three coherent units passed their normal full Swift commit gates and
landed in order. Their focused runs had zero failures and zero skips:

| Unit | Landed commit | Focused tests | Normal full Swift gate | Installed artifact |
| --- | --- | ---: | --- | --- |
| Sampling budgets | `c6b9e7ae` | 31 | Passed | Verified |
| Interim owned-proxy cleanup | `37ca0e6d` | 47 | Passed | Verified |
| Capture outcome reporting | `acdd6bd7` | 17 | Passed | Verified |

The final capture installation was independently verified at `2026-10-13T12:46:05.320195+00:00`:
the actual bundle and shared hook stamp both identify
`acdd6bd705dfc2c82c03b7c839403b846fd0ec0e`, strict deep codesign exited zero,
and worker, pending and failure markers were absent. Its private validation
receipt SHA256 is `6f902bf1ffe045f084883fad9c7927a8d76831a3646d876d7d16809649130e33`. The running application was left alive;
installed-artifact checks do not establish a relaunch or live new emissions.
The original root cleanup and capture workbenches were privately backed up
and returned clean to main; the original Claude workbenches stayed untouched.

Earlier failed runs remain recorded above. Sampling's first full gate had
3,188 tests, 42 skips and one sentinel-routing failure before the harness
correction and successful retry. Cleanup's AX label and getter failures
were followed by actual passing mounted actions and the complete focused
group. The classifier mutation went red, then byte-exact restoration went
green. Successful full-gate logs expose Passed without a numeric total;
none is inferred from the focused counts or the earlier failed run.

These results establish the local budget, identity/uncertainty retention,
mounted action and artifact-reporting mechanisms. They do not establish
live stack contents, complete symbolication, the historical hang's cause,
a particular cleanup victim, or same-active-turn continuity. Recovery
policy, thresholds, existing decision telemetry fields, AX attribution and
relaunch wiring are preserved. Interim cleanup still ends owned proxies. Mission 768
remains now, with reconnectable transport and verified live-turn adoption
pending; provider resume/replay is not that continuity proof.
