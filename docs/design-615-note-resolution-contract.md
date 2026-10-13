---
mission_id: m-bf5eb082
---

# Note-resolution review and receipt admission

## Trigger and source evidence

The existing desktop conflict consumer accepts a successful `keep_local`
receipt whenever `result_revision` is nonempty. The core contract instead keeps
the reviewed local revision: `internal/collabsync/note_resolution.go` creates the
receipt with `c.LocalRevision`, and only `use_remote` replaces that identity.
The preview consumer also omits the request schema, binding identity and
evidence digest from admission, and Foundation member lookup can collapse
duplicate JSON keys or coerce a boolean into an integer schema.

These are source observations, not runtime conviction. The production baseline
is preserved before control authoring. No treatment is authorized until the
compiled baseline controls deliver the relevant reply and fail for the named
omission. The healthy opposite must pass in that same baseline.

## Scope and limits

Only `CollaborationNoteResolution.swift`, its existing test file, this design,
the existing Note-conflict proof fixture in `Snapshot.swift`, and the selected
Mission 615 record belong to this unit. Core resolution, the shared
`DestinationSetupJSON` policy, sheet layout, other consumer models, CLI dispatch,
catalog badges and provider adapters are unchanged.

The shared reader is compatible with both Note envelopes: it checks the root
schema and action, rejects duplicate members, captures the exact payload byte
range, and caps responses at 2 MiB and nesting at 64. It does not require a
payload schema; Note preview payload/request versions remain local typed
checks. The existing 64,000 UTF-8 byte limit per displayed branch remains.

Admission confirms a complete CLI proof and exact reviewed receipt correlation.
It does not authenticate a caller's declaration, certify a live adapter, inspect
owner data, recompute the opaque evidence digest, or invent a remote revision
algorithm. The core revalidates the approved plan against durable evidence.

## Preregistered criteria, before compiled controls

1. **Delivery and healthy opposite.** The fake runner records actual arguments
   and stdin. A complete schema-1 preview receives exactly the existing preview
   command and request. A healthy `keep_local` receipt naming `local-2` confirms;
   a healthy `use_remote` receipt remains accepted. Apply receives exactly the
   reviewed payload bytes, digest and existing apply arguments. Each path has
   one preview and one apply invocation and clears the confirmed review.
2. **Typed complete preview.** Envelope, plan and request schema versions are
   integer 1. The plan includes nonempty binding/document/local/remote identities
   and a lowercase 64-hex evidence digest and review digest. Missing, empty or
   malformed proof fields, boolean/future request schemas and duplicate JSON
   members refuse admission. No apply invocation follows a rejected preview.
3. **Original review bytes.** The selected plan's original JSON bytes survive
   review and are sent to apply verbatim, including harmless whitespace and
   member ordering. The fixture records the actual apply stdin rather than
   comparing a reserialized plan to itself.
4. **Exact local result.** A successful `keep_local` receipt with the correct
   review digest and choice but `result_revision` other than the reviewed
   `local_revision` is not confirmation. It retains the review, reports the
   fixed refusal, ends working state, and sends no extra call. The matching
   local revision is the positive control. No equality requirement is imposed
   between `use_remote`'s result revision and either source revision.
5. **Receipt admission and privacy.** Boolean envelope schemas and duplicate
   receipt members refuse confirmation, even with otherwise matching fields.
   Existing mismatched/failed replies remain fail closed. Synthetic body and
   stderr canaries never enter model error text; diagnostics name only fixed
   control labels and assertion facts.

The baseline selector is `CollaborationNoteResolutionTests`. The original
production file must match its saved SHA before launch. The healthy opposite
is required GREEN. Invalid-proof, raw-byte and wrong-local-revision controls
are expected to be RED on the original consumer; an unexpected refusal or
missing delivery is a broken calibration, not evidence for treatment.

After a qualified baseline, the smallest local treatment may use the existing
strict envelope reader unchanged, typed local payloads and exact receipt
correlation. The same controls must then pass. Complete affected Swift tests
and normal repository gates remain coordinator-owned and cannot be inferred
from source review or a partial run.

## Initial evidence ledger, before controls

- Base: `5839654d51267fbe043bebff4af881fbe93396f1`.
- Production before SHA-256:
  `fba66d545bcb8a72b1e5e0e86cea62a4ae442c0ae1b7f7b5a3ea7cc7cf95bdb9`.
- Criteria: written before baseline fixture changes or compiled controls.
- Delivery/healthy opposite: **NOT RUN**.
- Typed complete preview: **NOT RUN**.
- Original review bytes: **NOT RUN**.
- Exact local result: **NOT RUN**.
- Receipt admission/privacy: **NOT RUN**.
- Treatment: **NOT AUTHORED**; baseline source remains unchanged.
- Complete tests/build/normal integration: **PENDING**.

## Compiled original baseline

The single authorized baseline ran the saved original production bytes from
13:14:19.435253Z to 13:17:15.044138Z on 2026-10-13. It used
`nice -n 15 ./swiftpm.sh test --jobs 2 --filter CollaborationNoteResolutionTests`
with private absolute HOME/support directories and private logs. It exited 1
naturally after 175.663 seconds. The child was reaped and its process group was
empty; the production before/after SHA matched the saved baseline.

All 12 methods ran: six passed and exactly six preregistered negative methods
failed, with 53 assertion failures and zero unexpected failures. No fixture
mutation, argv/stdin delivery, healthy-opposite, content-free error or working
state calibration assertion failed.

| Criterion | Original baseline verdict |
| --- | --- |
| Delivery and healthy opposite | PASS: healthy local and existing remote confirmation; exact preview/apply argv and stdin checks delivered. |
| Typed complete preview | Qualified RED: boolean/future/missing request versions, incomplete binding/evidence proof and duplicate members were admitted. |
| Original review bytes | Qualified RED: both the reviewed payload and actual apply stdin differed from the original payload bytes. |
| Exact local result | Qualified RED: the wrong local revision falsely confirmed and cleared review. |
| Receipt admission/privacy | Qualified RED for boolean/duplicate receipt admission; PASS for fixed, content-free runner failure messages. |

The baseline receipt SHA-256 is
`c03e1ed391f1206fa671eb01191cb805117a3cdc265f0eb26a8d62c37ed73480`;
stdout is `f87c5570ecc3ec5ad67d83afb32f48c24a1127f378b488cf9c744e8f4e93b870`,
stderr is `b6f7385c44ccf4daa2aa6b7bfa091c40a76469ae1c43132aff00e903029fba43`.
These receipts remain private. This is conviction of the named consumer
omissions, not successful treatment acceptance.

## Narrow treatment, source only

The consumer now uses the existing strict envelope reader unchanged, locally
decodes typed preview/request and receipt fields, requires the captured binding
identity and evidence digest, forwards the original payload, and compares the
`keep_local` result to the reviewed local revision byte for byte. It retains
the existing remote result rule and fixed error messages. The core, shared
parser and UI layout are unchanged.

Treatment controls and complete gates: **NOT RUN / PENDING**. No commit or
integration acceptance is inferred from the qualified original baseline.

## Existing snapshot integration, before treatment execution

Root's actual producer scan found that `Snapshot.swift` constructs its existing
`00k-note-conflict-review` plan under `if let try?` without `binding_id` or
`evidence_digest`. The strict consumer would therefore silently omit that
existing case. The coordinated repair adds only those two synthetic proof
fields to that fixture; it changes no rendering or runtime behavior. The
original 12-method baseline test bytes and receipts remain privately retained.

The additional admission criterion is written before compilation: a scripted
test extracts the exact existing raw JSON literal from `Snapshot.swift` and
passes it through `CollaborationNoteResolutionPlan`, requiring its existing
remote choice and document/local/remote identities. Failure to locate or admit
that actual fixture is a regression, not an optional skipped snapshot. This is
an executable fixture-admission check, not a screenshot or native UI claim.
The additional criterion and visual render remain **NOT RUN / PENDING**.

## Compiled treatment and current acceptance state

The single authorized treatment ran the current 13-method selector from
13:51:53.539342Z to 13:52:24.626092Z on 2026-10-13, using the same canonical
`nice -n 15 ./swiftpm.sh test --jobs 2 --filter CollaborationNoteResolutionTests`
with fresh private absolute HOME/support directories. It exited 0 naturally
after 31.139 seconds: **13 PASS, 0 failures, 0 skips**. The child was reaped,
its group was empty, and all source/protected before/after hashes matched.
The original baseline remains **6 PASS / 6 qualified RED**, with its 53
assertion failures retained. The earlier NOT RUN entries record their original
phase, not the current treatment verdict.

| Criterion | Treatment verdict and evidence |
| --- | --- |
| Delivery and healthy opposite | PASS: actual fake-runner argv/stdin checks, healthy local receipt and existing remote confirmation. |
| Typed complete preview | PASS: incomplete binding/evidence proof, malformed schemas and duplicate members refuse; no apply follows rejected preview. |
| Original review bytes | PASS: both captured review and actual apply stdin equal the original payload byte for byte. |
| Exact local result | PASS: matching local revision confirms; the wrong revision retains review and gives the fixed refusal. |
| Receipt admission/privacy | PASS: boolean/duplicate receipts refuse; failed replies do not expose body/stderr canaries. |
| Existing snapshot literal | PASS: the test extracts and admits the actual `Snapshot.swift` literal and preserves its existing four choice/document/revision identities. |

The treatment receipt SHA-256 is
`573e7560c4c109bbb18e859b6d00d572078d780ecc933060ed0a6cf9cf601112`;
stdout is `2a36923f988e9641b951dcfefef2f2138ce61dd307b2f8ef58faf3b74b633ab5`,
stderr is `7c8142c8cf19b0ced62d0888aebd6b2d2a96578b93a81098821e040ba9678556`.
The private per-criterion verdict SHA-256 is
`ffc90406acbbb29f99bea548c35785537fb973b8d90425c7e722f4b1effbc16d`.

| Source | Treatment SHA-256 |
| --- | --- |
| `CollaborationNoteResolution.swift` | `18d3c7e7ae763a03344c0d46b6fb595643bd0400a1d66b030222fd496c17a5da` |
| `CollaborationNoteResolutionTests.swift` | `b2530577f1acf8b9c532c122a20817bdb377ce240842e607e501a8b5103a1414` |
| `Snapshot.swift` | `85cbccde4ce0400e87047201b1e30c9d78931f9c2c676ea67480687474d32572` |

The snapshot's before hash is
`13825144fc2be0a08cd1d7dc4bbf394a262e4d6d596305a795911b834a9711b6`.
Its only change supplies synthetic `binding_id` and `evidence_digest` fields;
layout and rendering are unchanged. Visual rendering is **NOT RUN**; literal
admission is the claim supported by this gate.

Independent source review is CLEAR within the declared consumer/core boundaries.
Selected task `t-756273e6` remains **PENDING** until the complete normal Swift
hook and normal workbench integration close. Full unfiltered Swift acceptance,
normal hooks, source commit and immediate land remain **PENDING**. Broad Mission
615 tasks remain open; no live/private adapter authentication or catalog badge
certification follows from these local consumer controls.

## Normal source acceptance and bounded task completion

The workbench adopted the whole accepted Mission 753 base `f4912899` before
the source gate, preserving all other Mission records and the exact reviewed
production, test, snapshot and design bytes. The normal source wrapper started at
14:26:21.972049Z on 2026-10-13 and exited 0 after 596.468 seconds; its nested
normal commit exited 0 after 596.268 seconds. The mandatory
full unfiltered menubar Swift hook passed, together with the secret scan,
roadmap and workbench guards. The observed Swift invocation had no `--filter`
or `--skip-build`; this is complete hook acceptance, not a repetition of the
13-method selector. Go and gesture hooks correctly reported no source to check.

Source commit `d5158774bf60fb3229810e62dbb06b75b412cadd` immediately landed
through normal `commandem workbench land` with `COMMANDEM_HOOK_DRYRUN=1`:
exit 0 after 1.088 seconds. Primary and workbench were clean and equal, all
reviewed source pins matched, and semantic records outside Mission 615 were
unchanged. The observed engine, commit, XCTest and land process groups were
empty at closure; the owned direct children were reaped. No installation,
restart, provider call or push occurred.

The private source-wrapper receipt is
`ce608d52` (SHA-256 prefix), the normal hook log is `6bd31d6f`, and the complete
normal land receipt SHA-256 is
`1db1fe71e88131ffc935d5c3da2ad8ea972281a092b16ecb0a8c6e47524887bc`.
The canonical roadmap now marks only bounded task `t-756273e6` complete, with
the original negative controls and acceptance limits in its causal comment.
The completion record contains only this ledger and selected roadmap evidence;
it uses normal doc/TOML hooks and immediate DRYRUN landing. Exact integration
terminals are retained on the scoped Commandem board.

All six treatment/admission criteria above are PASS. Visual rendering remains
**NOT RUN** because layout is unchanged; the actual existing snapshot literal
admission is the scripted evidence. Broad Mission 615 objectives remain open.
