---
mission_id: m-bf5eb082
---

# Query-free current Comment selector inventory

Bounded child `t-38f46e50`, within the still-open indexing task `t-999d4829`.
This is an explicit local inspection surface, not Matrix or context admission.
The selector implementation is qualified by focused checks below. Normal
commit/integration remains pending until its actual receipt is recorded.

## Trigger and mechanism

The existing literal-query catalog requires known, nonblank body text. Existing
Source capture requires an exact selector. Ordinary comments/ReadThread returns
content/history through a recovering read and derives a canonical thread ID.
None provides strict, query-free current Comment selectors. That optional
entrypoint gap does not make those existing contracts defective.

The frozen private preregistration preceded implementation (SHA256
`d2b5e1861d7e2dc8dfdafc9bf5fa11bb0ddf5b3bb7352d6ab34cd2c641909d46`).
Its independent fixture deliberately gives an eligible shared Comment a valid
noncanonical stored ThreadID, alongside an empty PRIVATE canonical decoy. A
private Comment has a misleading public-looking ID/provenance. Eligibility must
use the referenced stored thread, exact project and current entry tombstone;
Source capture success proves selector validity, not privacy eligibility.

## User contract

```
commandem sync collaboration --inspect-native-comment-inventory request.json --json
```

Schema1 request: exact `project_id`, optional `privacy_mode` and `include_private`
(default false). It has no query or registry-name resolver. Standard/Strict permit
this explicit local read; Incognito refuses before a default persistent-store
locator. Required identities are not trimmed, case-folded or normalized.

The existing collaboration envelope adds only `native_comment_inventory` with
schema/native-schema, exact project, explicit include-private, state digest,
current comments and four limits. Rows contain kind, exact ID, durable target
(kind/project/object only), current revision and actual thread visibility.
No bodies, snippets, history, authors, provenance, display paths or Note rows.
Replies, resolved threads and valid no-history entries remain eligible. Sort by
exact UTF-8 ID bytes. Empty valid results contain `[]`, not unavailable state.
Metadata and whole-file digests remain sensitive local data.

Use the unchanged strict reader/decoder and COMPLETE current-state validator
before filtering; no recovering Load, quarantine, lock, migration or body Source
projection. Return fresh metadata and refuse the WHOLE result above 256 eligible
rows or 1 MiB compact payload. Those are format budgets, not performance claims.
Explicit include-private permits this local metadata read only, never outbound,
Matrix, later content use or context permission.

The source reader retains its 8 MiB bound and best-effort pre/post observations.
It decodes full stored bodies in memory; this is not zero content reading, an
atomic snapshot, hostile-ancestor/ABA confinement or an elapsed I/O guarantee.
The full validator's existing coverage is reused, not enlarged. Exact-byte state
SHA256 is correlation, not authentication, complete history or future currency.

The new CLI enforces strict object/member/type admission, including explicit
optional nulls, locally without changing the shared decoder's older consumers.
False/empty changed flags cannot select a legacy effect. Existing request-stream
I/O-time limits remain. Ordinary CLI startup can recover abandoned sessions or
migrate support before this handler: no global no-write claim. Handler validation
precedes the default native-store locator; bounded fixture preservation tests
observe only their selected synthetic trees.

## Criteria and actual baseline

| Criterion | Required discriminator | Current verdict |
|---|---|---|
| C0 | Real current Source captures canonical/noncanonical/private/no-history selectors; old literal catalog default/include-private; stale Source refuses. | v2 PASS: two healthy leaves plus parents, 4 PASS nodes, natural Go0/18.317s. |
| C1 | Actual new flag required by real Cobra and binary, after C0. | v2 expected missing-entrypoint RED: two unknown-flag leaves plus parents, 4 FAIL nodes, natural Go1/7.440s. Not a regression. |
| C2 | Candidate API/Cobra/binary return independently frozen default/private sets, exact shape/order/digest; current replies/no-history preserved. | PASS: focused normal and restored race checks, with the independently frozen fixture and strict refusal opposites. |
| C3 | Construct Source requests from every actual returned row; recapture current body/revision/target and reject stale/wrong-target. | PASS: actual returned API/Cobra/binary rows were separately consumed as current Source selectors; stale/wrong-target opposites refuse. |
| C4 | Omit ONLY the new private-thread guard: default real consumers fail specifically for private-row leak; explicit include remains healthy. Exact restoration then matching/race. | PASS: guard-only omission yields 3 API and 2 CLI default private-leak failures; 5 explicit-private controls remain healthy. Exact restoration independently verified. |
| C5 | Unavailable/invalid unrelated state refuses categorically without recovery; valid empty succeeds. | PASS: missing/nonregular/invalid whole-state refusals and valid-empty opposites; selected synthetic artifact inventories preserved. |
| C6 | Exact 256/257 eligible rows and compact 1 MiB/one-over, source 8 MiB edges; no truncation. | PASS: exact/over entry, payload and source-byte cases; format bounds only. |
| C7 | Strict null/duplicate/case/UTF-8/member types, Changed matrix, wrong-target and operand ownership; unchanged old modes. | PASS: actual strict-input/Changed/target/startup matrices; established earlier planning refusals preserved. |
| Final | Focused normal/race, scoped vet/build, documented help/reference generation and normal integration; no full-suite claim. | Focused normal/race and scoped vet/build PASS; generated docs/goldens checked. Final surface guards PASS; normal integration pending. |

All baseline data and processes are synthetic/private. V2 C0/C1 preserved exact
5,145 source hashes and clean assigned HEAD `234f269a`, waited their direct child,
sent no signals and observed an empty original group. No whole-machine or
all-descendant claim. Raw evidence is in private
`cm-m615-comment-inventory-overlay-baseline-v2-20261018/runtime/{c0-r1,c1-r1}`.

Earlier v1 C0 passed naturally (4 nodes/55.624s), but v1 C1 is INVALID overall:
the binary gave the expected unknown flag, while the legacy Cobra test helper
discarded Execute's returned parser error. SilenceErrors left stderr empty, so
only generic code1 remained; it was not accepted as the intended RED. V2 changes
ONLY the private test capture to preserve that actual returned error distinctly
from stderr. Both v1 attempts remain retained, natural closure/source exact;
no production parser change or retroactive passing verdict is inferred.

A separate source review caught a prospective duplicate-member negative fixture
searching compact JSON in indented persisted bytes. Before candidate runtime,
the PRIVATE draft was repaired to compact-encode typed state independently,
assert one exact needle and duplicate that member. Its original draft and
amendment hashes remain preserved; that no-op would be invalid fixture evidence,
not a product result.

## Scope and remaining work

Only the new inventory API/CLI and narrow dispatch, result, flag, wrong-target and
startup-operand declarations change. Existing store, Source, Note inventory,
catalog query, privacy policy, main/execute and Matrix/session contracts stay out
of scope. New child only; broad indexing/replay/context/provider/mobile work
remains open. No live owner data, provider/API, native UI, installation, push or
publication is part of this qualification.

## Actual candidate evidence

The first candidate run is retained as NONACCEPTING: natural Go1/66.919s,
1,786 PASS and 14 FAIL nodes, all 140 selected top-level tests present. Both new
CLI tests expected inventory-specific refusals for five planning-only flags;
unchanged earlier routing correctly returned its established planning causes.
The old-mode loop stopped on its first mismatch, so later arms were unproved
in that run. Independent review convicted these test expectations. Only the
two new test files were amended; no production routing was reordered.

Corrected matching passed naturally (Go0/53.872s): 1,800 PASS nodes, 140 selected
top-level tests across the library, Cobra command and real binary; no skips.
The privacy calibration removed ONLY the new three-line private-thread guard:
natural Go1/51.421s, exactly six FAIL and five PASS nodes. Three API defaults
and two actual CLI defaults failed for the named private-row leak; all five
explicit-private controls passed. Tests, fixture and every other 5,150 frozen
file pin were unchanged. Exact source and manifest restoration was independently
verified before any post-restoration run.

Restored normal passed Go0/48.782s; restored race passed Go0/199.055s, each with
1,800 PASS nodes and the same 140 declared top-level tests, zero skips. Six
existing Git-workspace subtest names embed randomized temporary paths; their
literal IDs differ between runs. The other 1,794 IDs/statuses are identical;
source-backed normalization of only those paths gives identical logical maps.
The E2E test process is race-instrumented; its ordinary nested CLI build is not.
No repository-wide test-suite or all-CLI-branches verdict is claimed.

Every accepted runtime observed exact source hashes and HEAD/status before and
after, directly waited its owned child, sent no signals, and observed its
original process group empty at final census. These are observation-time and
original-group checks, not continuous source or all-descendant proof.

Scoped vet passed naturally (25.094s), and the private CLI build passed (4.564s).
Golden regeneration passed with no changed golden bytes. Documented
`make cli-docs` passed (9.138s), adding exactly one generated sync-flag row;
`gallery/reference-cli.json` is byte-unchanged. Its actual typed renderer parity
is checked separately by the final site-reference guard.

Private receipts: `cm-m615-native-comment-inventory-20261018/runtime/` contains
the original failed run, corrected matching, omission and restoration, focused
normal/race, scoped vet/build and generated-surface observations. The existing
Source/store/decoder/catalog implementation and shared privacy policy remain
byte-identical to the accepted base.

Final surface guards passed naturally (Go0/12.696s): 48 PASS nodes, all 17
selected top-level guards, no skips. This includes actual real-binary typed
`man --json` equality with the existing gallery reference and the stable
design-Mission binding. The CLI-doc generation retained HEAD and changed Git
status only for its one generated reference file; final source scope is audited
separately. Normal commit and land still require their actual terminal receipts.
