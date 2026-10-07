---
mission_ids:
  - m-bf5eb082
---

# Inspect native Note identities before selecting a Source

Status: bounded implementation locally verified. Criteria below preceded source
code and execution. Original Mission 615 reading-parity Task 4 remains open;
normal source-hook and roadmap acceptance are recorded separately.

## Trigger, evidence, and mechanism

The accepted native Source inspector requires an exact Note ID, target, and
current revision. The CLI `notes` command lists a separate scratchpad format,
not native Note documents. No strict project-scoped native Note inventory is
available to discover those selectors. The native store's recovering `Load`
can quarantine invalid files and treats a missing file as empty, so it cannot
be the no-native-write inspector. This is a source-backed missing entry point,
not a claim of a reproduced delivery defect.

## Bounded contract

`InspectNativeNoteInventory` accepts schema 1, an exact stored ProjectID, and
privacy mode. Privacy/request validation happens before store access. Standard
and Strict permit this local read; Incognito refuses. Existing bounded regular
file inspection, strict decoding, exact current schema 2, and whole-state
validation are reused unchanged. Missing, malformed, old/future, or invalid
state refuses rather than reporting an empty or partial inventory.

The result contains schema/native-schema, the exact project, an exact original
byte StateDigest, and an owned `notes` slice sorted by exact ID bytes. Each row
contains ID, identity-only target (kind/project/object), current revision,
stored title, visibility, and the current revision's tombstone marker. Stored
DisplayPath, bodies, authors, provenance, mentions, and attachments are omitted.
Tombstones are included explicitly. Title is current document presentation,
not immutable revision metadata; titles remain sensitive local metadata.

More than 256 matching rows or more than 1 MiB of compact encoded inventory
refuses completely. These are explicit format budgets, not ergonomics or
performance certification. The inherited whole-file read bound is 8 MiB.
The encoded budget covers the inventory object, not outer CLI indentation and
envelope overhead. No silent truncation or completeness claim on refusal.

ProjectID is an exact stored identity (currently commonly a registered name),
not an authenticated registry lookup. Existing validated legacy targets remain
eligible. The digest correlates one observed file read, not authentication,
future currentness, complete history, outbound eligibility, or permission to
send. A consumer selects a row, then captures its exact current Source again.
Existing pre/post file observations are not a hostile-namespace, ABA,
in-place-mutation, or I/O-deadline guarantee.

The standalone `sync collaboration --inspect-native-note-inventory FILE|-`
validates Changed flags before reading input and validates request/privacy
before locating the native store. JSON adds only an optional named inventory
to the schema-1 preview envelope. Plain output reports count, exact selectors,
and proof, omitting titles and display paths. JSON is for private local review.
No operations/catalog/provider/destination read or native state write occurs
in this handler. The shared default support locator retains its existing
possible legacy-directory migration; this is not a universal whole-process
zero-filesystem-write promise. Tests use explicit isolated support roots.

## Criteria written before code and execution

1. Valid empty current state returns `notes:[]`; missing state refuses. Actual
   NativeStore.Update creates immutable revisions and current tombstones.
   Exact Unicode/case/project boundaries and all three target kinds hold;
   rows sort deterministically and returned mutations cannot alter later reads.
2. A returned row drives unchanged InspectNativeSource successfully, including
   rich typed Source metadata. A later revision makes the old selector refuse
   as stale and the new row succeed. Stored presentation never selects identity.
3. Strict malformed/duplicate/alias/Unicode/trailing JSON, invalid unrelated
   records, old/future schemas, nonregular/symlink/oversized files, and budget
   overflows refuse wholly with fixed content-free errors. Boundary positives
   discriminate 256 versus 257 and compact encoded size limits.
4. Native bytes, owned file inventory, modes, and observed parent mtimes remain
   unchanged on success/refusal. Existing Load quarantining a separate identical
   corrupt fixture is the preservation opposite; inventory must not recover it.
   Incognito refuses nil/broken stores before persistent inspection. These are
   fixture/source-order checks, not syscall tracing or general race immunity.
5. Actual Cobra routes accept strict file/stdin requests and the named envelope;
   plain output omits title/display-path content. Wrong target, extra arguments,
   empty flags, and unrelated Changed flags (including false/empty) refuse before
   input/native/provider operations. Success and malformed-state opposites both
   preserve native bytes; handler errors cannot echo imported values or paths.
6. Focused normal/race controls, independent source/test reviews, full uncached
   Go tests, vet/build, mandatory normal hooks, and immediate dry-run land pass
   before acceptance. Skips/failed runs remain disclosed. No native gate,
   installation, provider interaction, or broad Task/Mission completion follows.

## Evidence and confidence

The 2026-10-07 focused normal and race selections each delivered all 23
top-level methods and 148 named cases across the native API and actual Cobra
route: 148 PASS, zero FAIL/SKIP, and exactly matched named starts/ends. These
include healthy empty/missing, current/historical tombstone, stale/current
capture, exact Unicode project boundaries, strict/global-state refusal,
256/257 entries, exact compact 1 MiB/+1, and inherited 8 MiB/+1 opposites.
Returned-row mutations preserve later reads; actual store updates append
immutable revision history. The separate recovering Load really quarantines
an identical corrupt fixture, calibrating the bytes/modes/inventory/observed
parent-mtime preservation checks. The provider tripwire deliberately records
exit 97, then the standalone CLI leaves its removed witness absent while
unrelated operations/catalog/provider fixtures are corrupt. All 40 unrelated
Changed flags, including the newly inherited whole-Mission planning flag,
actually refuse before the missing-input opposite reaches its input boundary.
These are delivered fixture controls, not syscall or network tracing.

Full uncached Go tests at parent `a6edba744` delivered 6,736 named PASS,
20 explicit named SKIP, zero FAIL, and 6,756 matched starts/ends; 133 packages
passed and six had no tests. Every new inventory case passed again. Full vet,
build, and the private source-equivalent CLI build passed. Focused normal/race
took 6.767/11.314 seconds; full tests took 148.181 seconds, including 56.605
seconds for e2e. All test/build groups ended naturally, with no timeout or
cleanup and unchanged 1,333 Go/module/owned-file pins. Three independent full
source/test cross-reviews and a separate focused raw/receipt audit were clear.
Raw JSON, configs, receipts, criteria, and parent baseline are retained under
the private `commandem-615-native-note-inventory` evidence root. The final
documentation append does not change any tested Go source.

Measured toolchain: Go 1.27.1 on darwin/arm64. The unchanged module declarations
remain Go 1.26.0/toolchain 1.26.6; this run does not certify the minimum version
or Linux runtime. Skipped live-provider/browser/specialized controls are not
represented as PASS. No installation, provider interaction, native/mobile UI,
authenticated project identity, future-currentness, delivery authorization,
or broad Task/Mission completion follows from this bounded inventory.
