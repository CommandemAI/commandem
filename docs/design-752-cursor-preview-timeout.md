---
status: instrumentation
mission_id: m-23b76060
---

# Cursor boundary fixture: child CPU and elapsed-time observation

## Trigger, evidence and mechanism

The coordinated batch retains a failure of the existing real-binary
`TestImportCursorPreviewExactSourceBoundsAndUnselectedPoison` at
`portableApplyRun`'s unchanged ten-second invocation deadline. That test selects
an exact 64 KiB rule plus 2 MiB Markdown and preserves unselected poison,
protected trees and calibrated fake-child evidence. A timeout alone does not
identify parser work, I/O, scheduling, a child lifecycle issue or another cause.
The original failed run remains retained; it has no child CPU observation.

This unit adds a test-only observation of the exact waited direct child's
ProcessState user/system CPU, elapsed Run interval, reported exit and captured
stdout/stderr byte counts. It changes no runtime/parser/preview code, deadline,
command, environment, cwd, stdin, return/error semantics or existing assertion.
It adds no watchdog, resource classifier or descendant observer. CPU values are
what Go reports for that exited process and its children; they do not measure
the whole machine or separately attribute descendants. Missing ProcessState
stays unknown.

Fresh workbench `codex-752-cursor-preview-diagnostic` begins at whole
`3622244d`. Exact scope: this causal design, minimal instrumentation in
`test/e2e/import_portable_apply_test.go`, and new
`test/e2e/portable_apply_resources_test.go`. No roadmap/gallery/index/land or
other workbench change. These criteria are written before code or executions.

## Preregistered criteria and stop conditions

| ID | Required result and falsifier |
| --- | --- |
| D1 | The observer reports available ProcessState's actual UserTime/SystemTime/ExitCode and elapsed/output lengths. A missing state emits unknown CPU/exit, never invented zeros. The fixed field-only message contains no argv, environment, cwd/path or raw captured body. |
| D2 | Real opposite direct children use hash/identity-pinned absolute `/bin/sleep` and `/usr/bin/python3`, isolated HOME/env/cwd and a five-second context each. Idle sleep exits 0 with zero output bytes; the fixed finite CPU loop exits 7 with exactly three stdout and three stderr bytes. Both states are available, without timeout. Measured CPU child total must exceed idle by at least 20 ms; idle must remain below 50 ms. If not, calibration is INVALID/STOP, not proof of fixture cause. Binary identity/hash must remain unchanged. |
| D3 | The original ten-second timeout and both original helper fatal messages remain present. Original command/args/env/cwd/stdin/output buffers and exit handling are unchanged; every existing protected-tree/calibration/preview assertion remains byte-identical. No deadline relaxation or guessed fix is permitted. |
| D4 | After independent source review, valid observer controls and root's explicit serialized release, run at most ONE invocation of the existing Cursor boundary test. The existing exact-input and protected-tree assertions grade its result. Log child numeric resources on success or before the unchanged timeout failure. A setup/compile failure is INVALID; a passed sample means timeout was not reproduced. No automatic retry. |
| D5 | Report each criterion with actual natural receipts, source pins and own process closure. A timeout with measured CPU permits reporting its measured CPU usage, not naming starvation or parser ownership from a ratio. Nonreproduction or unavailable CPU leaves the original timeout mechanism UNKNOWN. Full integration/gates/commit/land stay pending. |

The control CPU loop is synthetic local work, not a provider/benchmark study.
A nonzero exit 7 is its deliberate opposite control and must be observed as
such. Raw control output is checked privately for byte-count calibration and
is not printed. The finite subprocess contexts can terminate only those owned
control children on timeout; that run is then invalid. The actual Cursor
invocation retains its existing ten-second owner and behavior.

## Actual results and limits

Source preparation only; controls, compilation and actual Cursor sample have
not run. No cause is convicted. No provider call, owner data scan, native app,
capture, install, restart, push or quota spend is authorized by this instrument.
The observer does not qualify broad Cursor export/live workflows or change
Mission 752's broader acceptance. Root owns execution release and integration.

## Actual bounded qualification, 2026-10-13

The source-preparation-only result above records the preregistration stage.
Independent exact-source review was CLEAR before execution. Removing exactly
the four added timing/log lines reconstructs the entire original helper file
byte-for-byte, SHA-256
`95b03cf360e928d29a890a7c8d6ae388cc20a7600e59b284c20a825527beb94e`.
The ten-second deadline, command/args/env/cwd/stdin, exit handling, original
fatal assertions and every protected-tree/preview assertion remained unchanged.

The root explicitly released one short chain after current resource checks.
It used exact Go 1.27.2 on both direct/nested-build paths, pinned GOROOT,
private native HOME/support without a support override, curated environment,
offline cached modules, two Go jobs and nice 15. No inherited provider
credentials or real provider call was involved. The controls did not replace
the Cursor child or change its invocation.

Two new observer tests naturally passed, zero failures/skips, outer exit 0 in
14.983 seconds. Their actual gate interval was
11:34:05.060357Z–11:34:20.043680Z. The following fields were decoded and checked
against the actual waited ProcessState, elapsed interval and captured lengths:

| Controlled direct child | Elapsed ns | User CPU ns | System CPU ns | Reported exit | Stdout/stderr bytes | Timeout |
| --- | ---: | ---: | ---: | ---: | --- | --- |
| Pinned idle sleep | 205315417 | 506000 | 865000 | 0 | 0 / 0 | false |
| Pinned finite Python CPU loop | 585287875 | 459167000 | 8354000 | 7 | 3 / 3 | false |

The reported CPU totals differed: idle 1.371 ms, CPU-loop 467.521 ms. Both
binary identity/hash checks passed before and after; the deliberately distinct
exit and output-count witnesses were delivered. Their binary SHA-256 values
were `38d6b9431656a92cfa223d1325cbea4dc3f56ef29833eb2a3ff7f6ab21f95b5b`
and `34129c71a01a74f7f3b2443521519b2e5447553fa187f5fcafaaf8c42cc192e2`.
No raw control or product output was emitted by the resource observer.

Exactly ONE invocation of
`TestImportCursorPreviewExactSourceBoundsAndUnselectedPoison` then naturally
passed, zero failures/skips, outer exit 0 in 5.086 seconds. Its actual interval
was 11:35:39.887626Z–11:35:44.973524Z. Existing calibration explicitly logged
detected/restored owned writes and exactly one pinned fake-child event/exit 99;
the original exact 64 KiB/2 MiB, unselected poison and protected-tree assertions
passed. The real selected CLI child's observation was:

| Elapsed ns | User CPU ns | System CPU ns | Reported exit | Stdout/stderr bytes | Timeout |
| ---: | ---: | ---: | ---: | --- | --- |
| 1490650500 | 1491351000 | 22896000 | 0 | 2202 / 0 | false |

The original timeout was **not reproduced**. Observing 1.514247 seconds of
aggregate process/children CPU during a 1.4906505-second elapsed interval
does not explain the retained earlier timeout, establish machine contention,
or attribute work to a parser stage. Its mechanism remains **UNKNOWN**.
No runtime repair, deadline increase, guessed cause or automatic retry occurred.

| Criterion | Actual verdict |
| --- | --- |
| D1 | PASS: missing state stayed explicitly unknown; decoded emitted numeric fields matched actual child state/elapsed/exit/counts, without caller text. |
| D2 | PASS: real pinned opposite children delivered distinct CPU totals, exact exits/output counts and no timeout, with unchanged binary observations. |
| D3 | PASS: the four additive lines leave all original helper bytes/deadline/error and assertion behavior intact. |
| D4 | PASS within the sample scope: one unchanged original Cursor case passed its existing input/privacy assertions and recorded actual child resources; the old failure was not reproduced. |
| D5 | Source instrument qualified; full integration PENDING. Natural receipts and own closure are recorded; mechanism UNKNOWN and broad Mission 752 remains open. |

### Source, receipt and resource closure

The source/helper assertions remained frozen through both runs:

| Source | SHA-256 |
| --- | --- |
| `test/e2e/import_portable_apply_test.go` | `093194ffb8c8e8a30ea95c1d285899a8e7614f530ac769cbc79f7e8620478622` |
| `test/e2e/portable_apply_resources_test.go` | `786cecc44e6b78311f8927915e2df1e107b2f25ade4f8582c5960563a15d47b4` |

| Private evidence | SHA-256 |
| --- | --- |
| New observer-control natural receipt | `49b990225ad1340379110d156de0b3c7277ad4e9e15e94e23a11108e888da128` |
| New observer-control event log | `17ea986c39f1df2934d35eb123ac97f9714ae45906b6bfe7c8a81cb16bd655e3` |
| Once-only actual Cursor natural receipt | `c65c6db8ea5a43f204c1a60e1e7c1b0b77fcc60ad4336767774fb6d43af928ea` |
| Once-only actual Cursor event log | `03d20ac9f582575eb9e00d5521ffc04d6ead3b5b70f13e4d27f715afdbf86e55` |

Both owned Go children were naturally waited/reaped, without outer timeout
or signals. Fresh exact owned process-group observations found no remaining
members. That is owned-resource closure, not whole-machine quiet. No further
compiled/sample phase was acquired. Original failed evidence stays retained.
No roadmap task, commit, normal shipping gates or land has been completed by
this diagnostic lane; root owns those separate integration steps.

## Prospective final integration boundary

The one controlled diagnostic phase above is CLOSED, with exactly one original
Cursor invocation. No diagnostic retry or scale-up follows. The source unit now
adopts whole accepted 864ab1ea, including all three prior batch units; the two
instrument source pins remain unchanged. Before its final integration gates,
root distinguishes the mandatory complete CLI/e2e regression run from that
closed diagnostic sample. The regression suite also contains the existing
Cursor test; its result will be recorded separately as regression evidence,
not a second mechanism sample, independent causal replication or timeout fix.
This boundary is written before the integration run. Earlier criteria, exact
sample count and unknown-mechanism verdict remain intact. Any unexpected
regression failure stops integration; no automatic retry is authorized here.

No runtime/parser/deadline or existing assertion changes occur. Final vet,
build, complete CLI/e2e, normal hooks and immediate DRYRUN land remain pending.
Only a new bounded instrumentation task may close after these gates; broader
Mission 752 and the original timeout diagnosis remain open.

## Final integration verdict

The prospectively declared complete regression run returned 0 in 114.806s:
4,742 passing test/subtest nodes, six existing browser/live skips, zero
failures and both CLI/e2e packages passed. Both resource controls and the
existing Cursor boundary passed in this routine regression, with the new fixed
resource observation delivered. This is separate from the retained once-only
diagnostic phase; no additional mechanism sample, causal generalization or
timeout fix is inferred. Original four-line helper delta and every original
assertion/deadline remain unchanged on the whole accepted 864ab1ea base.

Repository vet returned 0 in 5.365s; command build returned 0 in 2.919s. These
used pinned Go 1.27.2, jobs/GOMAXPROCS 2, nice 15, ordinary child umask and an
absolute private native HOME with no support overrides/provider credentials.
All direct Go children naturally terminated and were reaped; each associated
owned group was empty after closure. Counts are terminal test/subtest nodes,
not uniformly unique leaves; existing skips remain skips.

| Final receipt | SHA256 |
| --- | --- |
| final-cli-e2e | `573397c2ea7aa023748552cb5e6413cc0730b903f1684b1c91c6614eba674738` |
| final-vet | `9445c50f8c6396265ec88e5e634dd9be1554d15017742a97b753b9e0c415a658` |
| final-build | `b8cd69beb4086393250c8766931c85d45564ac67e21e87ec8bad0b28c65cdf12` |

D1-D4 remain PASS within the fixed observer/control scope; D5 is PASS for the
bounded source instrument and final integration gates. The cause of the earlier
Cursor timeout stays UNKNOWN; broad Mission 752 is open. Only instrumentation
task t-dc44a283 closes. Normal mandatory hooks, coherent commit and immediate
DRYRUN workbench land follow; the actual terminal/main identity are recorded
on the scoped board. Inherited whole-repository failures pending separate
owners' fixes still preclude global-green/push/release claims. No runtime,
provider, native app, capture, install or restart action occurred in this unit.
