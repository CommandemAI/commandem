# Bounded Claude archive reader (library-only unit)

Mission m-73663058. Trigger: owner needs to keep scrolling into complete chat
archives rather than bounded preview slices. Preserved handler probes observed
false oldest-reached/rolling-tail drift and no archive continuation; see the
existing design-full-session-history-paging.md. Those intentional HTTP REDs are
preserved unchanged and are not this library's GREEN criterion.

## Preregistered package criteria (before the first compiler/test run)

This unit adds only internal/chatarchive and this document. No HTTP/CLI/UI,
contracts, provider request, owner journal, new dependency or authority adapter.
The first selected sample must pass a real short walk, privacy-before-state,
actual ReadAt accounting, and a tiny-byte-budget opposite. Compile failures are
INVALID setup evidence, not semantic RED. After that sample, expanded synthetic
normal/race tests and temporary source mutants must discriminate missing cursor
scope checks, physical accounting and initial EOF ceiling. Each mutant must be
seen fail its semantic assertion, then the exact baseline restored and pass.

Acceptance covers fresh trusted authorization every page; explicit privacy;
opaque authenticated scope/codec/expiry cursors; fixed complete-record ceiling;
true byte-zero oldest and bounded scan progress; replacement/shrink/witnessed
rewrite and in-call same-size metadata change; duplicate/deep JSON ambiguity;
stable distinct IDs; bounded raw/read/consumed/row/text/detail/encoded work;
redaction and cross-page activity correlation; fresh-reader/missing-key behavior;
cancel and admission release; atomic no-overwrite private key lifecycle; and a
delivered FIFO swap before the actual protected open in a bounded owned child.
All fixtures live under private test roots. No ignored case becomes a claim.

## Mechanism and authority boundary

ReadPage accepts a trusted Scope plus a mandatory per-call authorizer. Scope
strings and cursor possession are NOT authorization. The future adapter must
resolve registry/project/Profile/session ownership despite Claude's lossy
EncodePath and canonicalization before enabling network access. This library
has no built-in resolver and grants no HTTP capability.

A cursor seals original complete-record EOF, codec, source identity, bounded
header/ceiling/tail/anchor witnesses and decreasing boundary. It promises
append-only-anchors-v1, NOT an immutable snapshot: an unsampled in-place rewrite
plus append is outside detection and is tested as a documented limitation.
Exact source descriptor/ancestor identity is checked before and after parsing.
Same-size changed metadata is conservatively refused. Private purpose keys use
existing filelock.TryLock on a confined descriptor; store.TryLock opens a path
and folds errors into busy, so that wrapper is deliberately not reused.

BytesRead is actual physical ReadAt delivery including witness/reverse probes;
ConsumedRecordBytes counts only complete retired raw records, not speculative
reads or output-withheld candidates. Output is oldest-first record previews,
never rewind ordinals or full-body hydration. Errors may retain qualified prior
rows but always block EOF/cursor claims. Unknown formats block explicitly.

## Validation results

Actual isolated package gates pass on Darwin/ARM64:26 top-level tests,
63 leaf cases (71 test nodes), identical IDs under normal/race/post-omission
runs, zero failures/skips. Focused package vet/build pass. Seven external Go
source overlays each fail their expected semantic assertion: cursor scope,
physical-byte charging, fixed initial ceiling, FIFO nonblocking open, schema
fold aliases, same-size final metadata and final-read cancellation. The actual
unchanged candidate passes again afterward. No full suite, HTTP handler or
provider run was performed. All owned test process groups were absent at close.

The first candidate sample compiled but two healthy reads failed key_unavailable:
EvalSymlinks's inner errno shadow left first-use Lstat ENOENT alive after private
state-directory creation. Renaming that local errno repaired the same sample.
A later review found cancellation delivered on the final source read could
return success and case/Unicode JSON aliases could override known schema fields.
Actual candidate controls showed both failures before narrow treatment; matching
controls and omission tests discriminate the fixes. Unique opaque tool-input X/x
keys remain distinct and healthy. This is candidate RED/GREEN, not evidence these
new APIs existed and failed on main before the unit.

ReadPage allocation observation for a two-row first page over approximately
2MiB versus32MiB of untouched archived metadata stayed about3.6MiB in both
normal runs. This measures total reader allocation for that class, not arbitrary
adversarial peak RSS or a universal filesystem latency bound. Syscalls on a
stalled filesystem are not forcibly interrupted by context cancellation.

Durable evidence: orchestration/evidence/codex-theme-picker-20261018/
chatarchive-implementation. FINAL_CHAIN.json records actual exits; individual
stdout/receipts retain source pins; RESOURCE_AND_SOURCE_CLOSEOUT.json records
exact test identities and process-group closure. Original failures and one
receipt-writer INVALID run remain preserved. No omitted case is hidden.

## Pre-execution review amendment

Independent source review identified final-witness cancellation and Go JSON
case-fold alias ambiguity (including Unicode SimpleFold) as missing criteria.
Add actual ReadPage controls before treatment; require blocked cancellation and
conflicting_schema respectively. A unique opaque tool-input X/x pair is healthy
and must remain accepted. No O(number-of-object-keys squared) alias matching.


## Remaining limits and integration disposition

Library-only ready for review, not a complete Mission or public capability.
The exact registry/Profile resolver and lossy-directory collision authority
adapter remain unimplemented. Linux identity code is present but was not run;
unsupported platforms fail closed. No HTTP/CLI/contracts/UI wiring was added.
Existing WIP archive-mode HTTP tests remain intentionally RED and byte-exact.
A commit/land must preserve that WIP and integrate this new unit separately;
package GREEN alone is never clearance to ship the incomplete HTTP contract.
