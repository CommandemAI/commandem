---
mission_id: m-9a41596e
---
# Mission 852: measure privacy scanner physical read budgets

## Trigger and hypothesis, before execution

After the content-read containment fix, source inspection found an independent
resource-accounting boundary. `ScanProject` currently limits subsequent reads
using public `FilesScanned` and `BytesScanned`, but increments those fields only
after a NUL/binary rejection. A binary candidate has already consumed an
`io.ReadAll(io.LimitReader(...))` by that point. Repeated binary inputs might
therefore consume many full-sized reads without charging the next read's budget.
This is a source hypothesis until a counter instrument observes actual reads.

The host is under variable heavy load. Elapsed time and scheduler latency are
not acceptance criteria. Only exact read-attempt/returned-byte observations,
public scan results and healthy opposites can qualify this mechanism.

## Frozen scope and terms

Only `internal/privacy/scan.go` read accounting, the new
`internal/privacy/scan_read_budget_test.go`, and this design are in scope.
Enumeration, predicates, acknowledgements, provider posture, preview behavior,
symlink containment and their existing qualifications are not redesigned.

The public fields retain their existing meaning: files/text bytes that reach
content scanning, excluding rejected binary files. A physical read attempt means
one invocation of the existing bounded `io.ReadAll` after a regular candidate
has been opened; it does not mean every underlying system call, failed open or
directory enumeration. Returned bytes are the actual length returned by that
same `io.ReadAll`, including a partial result when accompanied by an error.

The existing `remaining+1` read probes for truncation. The physical byte bound
being qualified is therefore **MaxBytes plus one global probe byte**, rather
than an extra uncharged probe for every skipped binary. The physical content-read
attempt bound is MaxFiles. No performance-rate, all-metadata-work or syscall-count
claim follows from these bounds.

## Criteria and instrument proposal, before source treatment

1. Use only newly created owned temporary files: two short NUL-containing binary
   files and a later fixed operator-pattern text marker. No owner data, accounts,
   provider binary, native API, filesystem watcher or real secret is involved.
2. In the file-limit case (MaxFiles=1, generous bytes), the binary consumes the
   one admitted content-read attempt. Later binary/text candidates must not be
   read. Public text-scan counters remain zero and the omitted later selection
   makes truncation visible.
3. In the byte-limit case (MaxBytes=8), an oversized binary may return at most
   nine bytes including the one truncation probe. The later text candidate must
   not be read. Public text counters remain zero and truncation stays visible.
4. Ordinary regular text and a short binary followed by text within both budgets
   are healthy opposites. They must preserve exact text findings and public
   counters; a blanket stop-after-any-binary behavior is not acceptable.
5. Observe the exact production pipeline through a private source overlay,
   explicitly labelled **instrumented**. Its only behavioral additions are
   passive fixed-category counters immediately before the existing `io.ReadAll`
   and immediately after it returns: one read attempt and `len(data)` bytes.
   Append these integers to a test-owned 0600 receipt. No substitute reader,
   rewritten read result, detector bypass, timing oracle or source content enters
   that receipt. Freeze original source, observer source and overlay diff/hashes.
6. Missing/corrupt observations, unexpected setup failure or compilation refusal
   are INVALID, never semantic RED. A RED must be a count bound or exact public
   scan-result assertion after the real input bytes reach the original pipeline.
   Static source inspection alone does not certify uninstrumented physical counts.
7. After actual RED and root review, a minimal treatment may maintain local
   physical-read counters independently of the public text counters. The same
   compiled assertions and passive instrumentation must pass on matching source.
   The uninstrumented new tests and complete privacy normal/race suite must also
   preserve existing containment, traversal and synthetic corpus observations.
8. Root grants the bounded Go slot and owns roadmap/integration. No Go execution,
   production accounting change, commit, rebase, install, push, restart, provider
   call or owner-data scan occurs during this criteria/instrument preparation.

## Limits and pending state

The private observer is an instrument, not shipped telemetry or a public API.
Its overhead is not a benchmark. Filesystem mutation races, device/nonblocking
behavior, enumeration caps and failed-open rates need independent criteria and
are outside this unit. Partial-read error accounting is named as a source
mechanism but is not empirically qualified unless its own delivered control is
added and approved first. The new treatment must not claim that measurement.

No runtime outcome, precise baseline byte count or fixed product behavior is
claimed in this initial record. Preserve every later invalid/control result and
report it separately from detector quality and normal integration.

## Actual baseline conviction and observer validation

Bounded task `t-2cf31cc0` was recorded by the root coordinator. Criteria preceded
source/test execution. Frozen original scanner SHA256:
`ba72534f65b571fc342bad5e270ceeca0943d054e91b15361ed6ff4155d7be16`.
The same eight-case test source in every baseline/matching arm has SHA256
`df0c9350eb1e6acb8fc80abd1d4d4905fe6ae5d19e02aabaded314f7cdd4521d`.
Its sole pre-execution readiness refinement logs each already-read fixed
observer event so evidence survives temporary fixture cleanup; labels and
assertions were unchanged and no run preceded that final test pin.

The private original-source overlay has SHA256
`d35bca7f5e254a85032a46a133257cca76a24103cf203763468a6268e266ecdc`.
Its exact diff adds only `attempt 1` immediately before the real `io.ReadAll`,
`bytes len(data)` immediately after, and a private append helper. It does not
replace the file, reader, returned data/error or any scanner predicate.

Both **instrumented original and uninstrumented original exit 1 with exactly
3 negative leaf failures and 5 healthy passes**, zero setup errors/skips. Their
public outputs are exactly equal for all eight cases, so the observer did not
create the public-result failures. Counts below are empirical observations of
the instrumented pipeline; uninstrumented syscall/byte counts are not asserted.

| Frozen case | Original observed read attempts / returned bytes | Qualified bound | Original public result |
|---|---:|---|---|
| Binary consumes file attempt | 3 / 37 | MaxFiles 1 | 1 text file, 21 text bytes, 1 finding, truncated=false |
| Binary consumes byte budget | 2 / 18 | MaxBytes 8 + 1 probe | 1 text file, 8 text bytes, 0 findings, truncated=true |
| Binary prefixes share one global probe | 3 / 35 | MaxBytes 16 + 1 probe | 1 text file, 16 text bytes, 0 findings, truncated=true |

The marker length is 21 bytes; initial planning arithmetic was an estimate,
not an observed count. Raw fixed-category events and exact public observations
are retained, rather than presenting the proposed estimate as runtime evidence.
The baseline confirms the mechanism: discarded binary bytes never entered the
public text counters, which were also being reused as the next read's budget.

## Minimal accounting treatment

Maintain private `filesRead` and `bytesRead` counters. A successful regular-file
open charges one content-read attempt; immediately after `io.ReadAll`, charge
`len(data)` before any error or NUL exclusion. Compute the next remaining budget
from the physical byte counter. Keep public text counters, original error/NUL/
probe-trim ordering, symlink containment, detector predicates and enumeration
unchanged. The existing one-byte truncation probe is shared by the total budget,
not renewed for each discarded binary.

Treatment scanner SHA256:
`d43122c4b91026cf56d24834253beb885be1ede9ceb8a32dfc33f2be08ba8896`.
The matching private observer source has SHA256
`d0d3c25062de710dcc3b7783e1e182a46d4aace47cd0d50d911d8bd6eb80d971`;
it makes the same passive additions around the same read. No observer function,
public counter API or telemetry is included in shipped source.

## Matching results and preserved opposites

Both matching arms pass the identical **8 cases / 9 nodes including parent**.
Overlay and uninstrumented public outputs remain exactly equal for all cases.

| Former negative case | Matching observed attempts / bytes | Matching public result |
|---|---:|---|
| File-attempt limit | 1 / 8 | 0 text files/bytes/findings; truncated=true |
| Byte limit | 1 / 9 | 0 text files/bytes/findings; truncated=true |
| Shared probe | 2 / 17 | 0 text files/bytes/findings; truncated=true |

All five healthy cases preserve **exactly** their baseline public outputs and
instrumented observations: two ordinary text files 2 attempts/42 bytes; exact
text boundary 1/21; one text truncation probe 1/22; short binary then text within
budget 2/23; binary-only exact boundary 1/8. In particular, the treatment does
not stop unconditionally after a binary or change how the public text fields
count the mixed case.

Complete uninstrumented `internal/privacy` passes **64 normal and 64 race test
nodes**, zero failures/skips. Those include all 11 containment cases and the
previous corpus. Its full 37-row normal/race reports are exactly equal to the
prior corpus report, retaining every one of the 3 scored false positives and
9 unscored challenges. Instrument validity does not imply perfect detector
quality, and no detector redesign is included.

## Runtime recipe, retained evidence and limits

Pinned cached Go 1.27.2, nice 15, two Go workers, explicit child umask 022,
offline modules, private HOME/support/TMP and the disclosed shared build cache
were used. Baseline instrumented/uninstrumented commands took 3.991/2.168s;
matching arms 1.420/1.135s; complete package normal/race 1.335/3.322s. These are
command receipts, not speed claims or causal evidence about host load. Every
owned direct child was naturally reaped; no timeout or signal occurred, and
named-group census found no remaining member of the baseline/matching groups.

Private evidence is `/private/var/tmp/cm-privacy-read-budget-l95k4zpt`: original
and treatment source copies, both passive observer diffs and overlays, source/
test pins, all JSONL logs including individual fixed events, baseline/matching
plans/results/observations, and named-group closure. The physical-byte claims
are explicitly instrumented; matching public outcomes also pass without it.

The new resource bound does not cap candidate enumeration, failed opens,
directory metadata, syscall count, filesystem-retarget timing or special-file
behavior. Partial-read-error accounting follows the same source placement but
has no separate delivered error control in this unit. No new interpretation of
those unqualified cases, live-data accuracy, provider behavior or OS capability
is made. Normal hooks and integration are separate pending steps; no full Go
suite, CLI replay, native work, installation, push, restart or paid call occurred.
