---
mission_id: m-db5d3c91
status: draft
---

# Mission 609: bounded native-source capture

Status: implementation draft; criteria were written before code and prototype
tests. Only the four additive capture/design/test paths change. Existing
store/runtime/schema/binding/CLI/UI paths and installed runtime are unchanged.
There are no provider calls, deployment, or install actions.
Task 8 and Mission 609 remain open. A bounded API does not complete native UI
integration or the complete selective synchronization workflow.

## Trigger, evidence, and mechanism

The owner requested progress on original Mission 609 Task 8. The documented
saved-destination Note/Comment workflows still consume supplied source records.
`docs/notes-and-comments.md` explicitly says inspection does not authenticate
native existence/current revision and apply does not verify current native
revision. `SourceFromNote` checks only its supplied document/revision pair;
`SourceFromComment` checks only its supplied thread/entry pair. An internally
consistent supplied record can therefore be absent, foreign, or stale compared
with the authoritative native file.

`NativeStore.Load` is the wrong read seam for this operation: syntax or native
validation failure calls `quarantine`, renaming the original file before
returning empty schema-2 state. Its future-schema read also tolerates unknown
fields. That recovery behavior remains appropriate to its existing callers
and is unchanged here. A capture that claims strict, write-free inspection
requires a separate bounded, strict reader.

`ValidateNativeState` validates the full file and checks duplicate identities,
foreign references, native revision chains, and Note body hashes. It accepts
schema 1, so capture must independently require the exact current schema 2.
Comment revision history is optional in existing current-schema files;
`ValidateNativeState` checks histories when present. Capture therefore proves
only the current CommentEntry snapshot and cannot imply complete immutable
Comment history.

## Bounded change and ownership

The proposed additive API is `InspectNativeSource(store, request)`. A schema-1
request identifies an artifact kind (Note or Comment), an exact artifact ID,
an exact target tuple (kind, project ID, object ID), an expected current
revision, and one `privacy.Mode`. Matching uses exact stored identity, never
titles, display paths, prefixes, case folding, or heuristic target resolution.
A display label is not a synchronization key. The source target retains its
stored display path after matching the durable tuple.

The returned schema-1 capture contains native schema 2, a caller-mutable owned
`Source` with only Source-represented metadata, `SourceDigest` over direct typed JSON serialization of that Source, and
`StateDigest` over the exact read file bytes. Both use SHA-256 with an explicit
`sha256:` prefix. The state proof changes for whitespace or unrelated changes;
the source proof changes only when the projected Source changes. StateDigest
binds the remaining native file metadata, which is not returned as Source. The
API makes no complete Note/Comment native-record or Comment-history claim.
Neither proof
is provider authorization, a signature, cryptographic provenance, or future
currency. A later apply must separately recheck authoritative source currentness
and its saved destination/approval/privacy contract.

The reader refuses empty/missing state, nonregular objects, and final-path
symlinks; it uses an 8 MiB regular-file byte budget and the existing exact-member
`decodeBindingRemovalJSON` decoder with its 64-level recursion ceiling. It
refuses corrupt/trailing/duplicate/case-alias/unknown-member JSON, invalid UTF-8,
unpaired Unicode escapes, old/future schemas, globally invalid native state,
missing or ambiguous artifacts/revisions, stale expected revisions, and foreign
exact target tuples. Errors are fixed and content-free: no store path, body,
artifact/revision/project/object ID, unsupported privacy value, parser details,
or underlying filesystem error is interpolated.

Empty privacy mode means Standard. Unknown modes refuse with a fixed error.
Incognito refuses before store validation, stat, open, or read. Standard and
Strict may capture local content only; that permission authorizes no egress.
Content-bearing captures must be kept private by any eventual caller. This
unwired API introduces no network/provider/subprocess or external side effects.

Capture never calls `Load`, lock, migration, recovery, quarantine, atomic write,
enqueue, delivery, UI, or provider paths. Existing .lck/.tmp/backup artifacts
are not modified. The tests use only owned temporary NativeStore fixtures.
An owned inventory records each directory, mode, regular-file bytes, and
symlink target before and after calls; it never opens special files.

Final-path nonregular/symlink refusal is a bounded snapshot guarantee. It does
not certify a hostile filesystem namespace, a concurrently swapped ancestor,
or continuing path identity after capture. The implementation uses plain
`os.Open` with pre/post identity, size, and modification-time checks; these are
best-effort swap detection, not hostile-namespace atomicity or an I/O-time bound. No future-currentness or complete
history claim follows from successful inspection. The API remains unwired.

## Criteria registered before prototype code or execution

1. Healthy current Note and Comment controls return the exact native-owned
   Source in Standard, empty-default Standard, and Strict modes. Independent
   test SHA-256 computation matches exact-byte StateDigest and direct typed
   Source JSON SourceDigest. A source mutation after one return does not mutate
   a later return. Pass requires the temporary-file inventory to remain equal. An actual migrated
   Activity Comment with its existing stored ThreadID must also pass even when
   that ID differs from the canonical target-only `StableThreadID`; absent
   optional immutable Comment history must not cause a false refusal.
2. A valid changed stored revision rejects the previous expected revision for
   both kinds; each healthy updated-current opposite succeeds. Foreign kind,
   project, or object tuples refuse. Missing IDs, duplicate records/revisions,
   broken references/chains, and Note body-hash mismatch refuse. Every refusal
   returns a zero capture and preserves the owned inventory byte for byte.
3. Syntax, trailing JSON, duplicate exact members, member case aliases, unknown
   members (including nested metadata), invalid UTF-8, unpaired Unicode escapes,
   zero/legacy/future schema, oversized input, and nonregular/symlink state
   refuse. Inventory equality includes original corrupt bytes, so quarantine,
   lock creation, migration, or overwrite makes the criterion fail.
4. A missing parent path remains missing after refusal. Existing lock, temporary,
   migration-backup, and unrelated sentinel bytes survive healthy and failing
   inspections unchanged. A read-write fallback creating directories fails.
5. Fixed canaries in path, content, IDs, targets, and unsupported mode never
   appear in any emitted error. Errors from existing validators and filesystem
   operations are not exposed. A returned error plus partial content fails.
6. Incognito takes the early privacy refusal on an owned broken path whose
   normal filesystem access demonstrably fails (parent is a regular file,
   so lookup yields ENOTDIR), while Standard takes the state-path refusal.
   Nil-store and malformed-request Incognito controls must produce the same
   early privacy refusal. These discriminating results plus direct source
   ordering establish the bounded before-access claim; the error comparison
   alone is not syscall tracing and must not be reported as such. A timing-only
   assertion is unacceptable. No inaccessible real user state is involved.
7. The preservation oracle must discriminate against the legacy recovery read:
   invoke existing `NativeStore.Load` on owned corrupt bytes and require the
   same inventory oracle to report CHANGED, the original path to disappear,
   and the quarantined file to contain the original bytes. Capture on a
   separately owned identical corrupt fixture must instead refuse with an
   UNCHANGED inventory. A gate never observed detecting this known mutation
   does not validate the preservation instrument.
8. Run only the bounded local sample first, report a verdict per criterion,
   record any failed instrument or refuted hypothesis, and stop on a failed
   design criterion. No research batch, quota spend, network, or provider run
   is included. Private draft writing does not authorize test/build execution
   before the parent releases the repository scope gate.

## Local verification and confidence

The first bounded normal sample produced 118 passing named checks and one
fixture failure before capture was invoked. The actual migration test assumed
no `CommentRevisions`; `applyLegacyPlan` already creates a revision for each
migrated Comment (`store.go:618-625`). That assumption was removed, preserving
actual migration delivery, exact current schema, validated stored identities,
noncanonical ThreadID, exact Source, and filesystem inventory assertions. The
separate current-only Comment fixture proves compatibility without optional
history. This was an invalid fixture constraint, not evidence of a capture
implementation failure. Two additional draft API mistakes (an undefined test
interface and Create used for a reply) were corrected during static review
before any compiler or test execution.

After that fixture correction, focused normal and race runs each passed 119
named checks (18 top-level tests), with zero failures or skips. The normal
package run took 0.747 seconds and the owned runner 2.054 seconds; the race
runner took 7.015 seconds. Both preserved all source/module pins and exited
with no remaining process-group members. The race run emitted no data-race
diagnostic; this is bounded run evidence, not proof of race absence.

The preregistered criteria have these local verdicts:

| Criterion | Verdict | Discriminating evidence |
| --- | --- | --- |
| 1. Exact owned Note/Comment values and digests | PASS | Current native CRUD fixtures preserve every Source field in Standard/default/Strict; direct independent hashes, returned-slice mutation controls, formatting and unmapped watcher pairs, and distinct int64 attachment sizes above 2^53. |
| 2. Exact selectors and current revisions | PASS | Actual native updates refuse earlier revisions and accept new current revisions; foreign tuple, missing ID, ambiguity, chain/hash controls refuse with zero capture. Actual migrated Comment selects its stored ThreadID. |
| 3. Strict state and byte budget | PASS | Unknown/duplicate/case-alias/malformed JSON and old/future/invalid native snapshots refuse; exact 8 MiB valid file succeeds while 8 MiB plus one refuses. |
| 4. Filesystem preservation | PASS | Healthy/failing captures preserve bytes, modes, parent mtimes and sentinel inventory; missing parents stay missing and nonregular/final-symlink paths refuse. |
| 5. Content-free refusals | PASS | Synthetic path/body/identity/member/enum/mode canaries remain absent from capture errors; every refusal returns a zero capture. |
| 6. Early Incognito refusal | PASS, bounded | Owned ENOTDIR ordinary stat/read controls fail; Incognito uses its same early privacy error for valid/malformed requests and nil/broken stores. Full source ordering confirms no read path precedes refusal; this is not syscall tracing. |
| 7. Preservation oracle calibration | PASS | Existing recovery Load quarantines identical owned corrupt bytes and changes the inventory; capture refuses another identical fixture with unchanged inventory. |
| 8. Bounded sample before wider gates | PASS | The first failed fixture stopped progression; its correction and both focused results are retained before requesting serialized full Go/vet/build. No provider, network, quota or research run is part of these checks. |

Raw normal sample SHA-256 is
`f65250a062f8112b61ac313cca1ebb06c31c8b7e4e519d67cab2dec66a735475`;
corrected normal is
`9b7e74253e2645c223d9da24f9e8bab157a471bab7aa893b35dc83b036844bae`;
race is
`27c5a91862b1771c3eb778a1675c3973836fd868b48b4296616e8deae3fa2014`.
The measured host toolchain is Go 1.27.1 on Darwin arm64; module Go 1.26.0 and
toolchain 1.26.6 declarations are unchanged. Independent review, serialized
full-suite/vet/build, normal commit hooks, and landing remain acceptance gates.

This API is unwired. It does not complete native UI/CLI source selection,
authoritative currentness at apply time, delivery, automatic synchronization,
complete Comment history, provider authenticity or device verification. The
original Task 8 and Mission 609 remain open. Existing supplied-Source
constructors and all adapter evidence/provider capability contracts remain
unchanged. Full Go gates and final source SHA belong in the retained completion
note and bounded roadmap task after acceptance.
