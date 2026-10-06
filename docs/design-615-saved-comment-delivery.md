---
mission_ids:
  - m-bf5eb082
---

# Reviewed Comment delivery through a saved destination

Status: bounded source accepted in `32069a5c`. Advances Mission
615 Tasks 2 and 4; neither
broad task nor the full adapter catalog is complete.

## Trigger, evidence and mechanism

The saved-destination Comment inspector now exposes the exact saved binding,
content preview and privacy review, but explicitly declares apply unavailable.
Users still cannot complete that reviewed workflow without the older writer.
That writer reconstructs a bidirectional binding and calls SaveBinding, so it
is not a safe implementation of delivery through an existing push-only
destination. The shared generic review binds the mapping contract, not all
saved metadata; its delivery path also reloads the binding after claiming.

The existing outbound privacy scan covers projected writes, while the proposed
durable envelope also retains captured source metadata. A new envelope must
not persist credential-like values hidden in those unmapped fields. Scan its
exported strings locally and refuse credential findings with a fixed error;
do not sanitize the approved bytes into a different-looking plan.

These are observed feature and contract boundaries, not evidence of a live
misdelivery. This unit supplies a distinct delivery approval and proves its
full-snapshot checks with deterministic controls.

## Contract and ownership

Keep the existing preview API and its apply-unavailable promise unchanged.
Add a separate version-1 SavedLocalMarkdownCommentDeliveryPlan containing
`schema_version`, a fixed `kind` (`saved_local_markdown_comment_delivery`),
`inspection` (the existing complete read-only plan), `digest`, and fixed
`disclosures`. Its digest covers that entire canonical plan with the digest
field initially empty. Approval requires this delivery digest, not the
existing inspection digest or privacy-review digest.

Public APIs:

- PrepareSavedLocalMarkdownCommentDelivery(binding, request) constructs the
  distinct plan from captured evidence without state or destination access.
- InspectSavedLocalMarkdownCommentDelivery(store, request) reads the current
  binding through the strict, non-migrating inspector.
- ApplySavedLocalMarkdownCommentDelivery(ctx, store, plan, approvedDigest)
  returns the existing content-free LocalMarkdownWriteResult.

Only credential-free, local-primary, push-only Local Markdown destinations
and local top-level Comment creates are supported. Incognito refuses before
state access. This API does not create the native Comment or certify that the
caller-supplied captured source is the current native revision.

Persist the complete delivery plan as the capability-owned opaque payload in
the existing review and outbox. Do not add typed top-level store fields or
erase unknown envelope fields on a retry. Older adapters cannot interpret
this distinct envelope as a valid Preview and must fail closed. Current
compatibility views unwrap its preview; ordinary payloads remain unchanged.

Create and consume the review/outbox atomically under the existing store lock,
after strict current-schema state and artifact checks. Compare the complete
saved binding snapshot, not merely its mapping digest. Never call SaveBinding,
SaveCapabilityBinding or create/upsert destination configuration. Preserve
existing native content and unrelated operations. An exact completed replay
returns its historical operation without touching the destination; pending
replay retains its original proof and idempotency identity.

Every ordinary or explicitly selected claim of a saved-delivery envelope must
validate that envelope and compare its complete binding snapshot under the
same claim lock. Pass a deep owned copy of the checked binding to delivery;
do not replace it with a post-claim state reload. Send only the unwrapped
Preview to the existing Local Markdown adapter. No filesystem or network I/O
occurs while the operations lock is held. This proves authorization at claim,
not immediate revocation after claim, hostile path identity or filesystem
crash durability. The adapter's existing filesystem guards still apply.

## CLI and product effect

Add standalone `--preview-saved-local-markdown-comment-delivery FILE` and
`--apply-saved-local-markdown-comment-delivery FILE --approve-digest DIGEST`
under `sync collaboration`; `-` accepts stdin. Use the existing strict bounded
JSON input decoder, refuse conflicting or irrelevant flags before reading
input, and refuse missing approval before persistent access. Preview remains
read-only. Apply is an explicit approved write, not an implicit consequence
of selecting a destination. JSON carries the distinct delivery plan or the
content-free result. Plain preview and all failures omit Comment content;
unexpected imported, provider or filesystem diagnostics use fixed messages.

Desktop controls, other adapter families, native Comment creation and broad
mobile/web parity are not included. Source completion does not claim an
installed CLI or application refresh.

## Acceptance criteria written before implementation

1. A real reviewed push-only destination receives exactly one managed Comment
   through the existing adapter. Complete binding metadata, native Comment,
   unrelated content and unrelated outbox entries remain unchanged.
2. Wrong/missing approval, modified plans, denied privacy and Incognito refuse
   before queue/destination mutations. Invalid/future/corrupt state is neither
   migrated nor quarantined by the new apply entry point.
3. Changing only runtime flags, credential metadata or timestamps while leaving
   the contract digest unchanged is detected before enqueue and before claim.
   A same-snapshot positive control succeeds. Failed checks execute no adapter.
4. A controlled binding change after claim cannot substitute the binding passed
   to the adapter. This is a captured-claim boundary, not a global revocation
   guarantee. Generic and targeted retries preserve the complete plan proof.
5. Completed replay yields the same operation and managed file without another
   adapter execution. A transient failure retains one durable operation and
   idempotency key; later due replay delivers once, without widening direction.
6. Compile a private omission of the full-snapshot check: the unchanged stale
   metadata control must fail its intended refusal assertion. Exact restoration
   must pass. Keep negative evidence; a compile failure is not that control.
7. Actual Cobra and real CLI controls prove file/stdin strict input, early flag
   refusal, output privacy, legacy preview compatibility and exact delivery.
   Run focused/race checks and the serialized full Go/e2e, vet/build and normal
   commit gates. Do not start another lane's reserved full or native gate.
8. A synthetic credential in unmapped source metadata is accepted by the old
   mapped-write review but refused by this delivery envelope before persistence.
   A healthy metadata counterpart succeeds. No credential value enters failure
   messages, receipts or a saved delivery envelope through the new entry point.
9. The final canonical delivery plan, including its filled digest and one
   newline byte, fits the existing 2 MiB JSON input budget. Oversize plans refuse
   with a fixed error rather than truncating approved content. Pure boundary
   controls distinguish the largest accepted canonical plan from the next byte;
   extracted compact plan JSON remains usable as apply input. This is a format
   budget, not a guarantee for arbitrary pretty-printing or wrapper responses.

## Confidence and handoff

The unavailable feature and narrower existing proof are source-proven. The
initial focused run passed Cobra
and real CLI controls but failed core fixtures comparing compact JSON with the
existing store's indented RawMessage representation. Those failures occurred
before most claim/retry treatments, so they are not claim-guard evidence. The
correction compares complete compacted JSON while retaining persisted-to-
persisted retry byte checks; the initial negative log is retained. No production
change was inferred from this formatting mismatch.

Final focused normal and race runs each delivered 440 matching case starts and
PASS terminals, including all 23 new top-level methods (13 core, six Cobra,
four real CLI). The private compiled full-snapshot omission passed the healthy
claim but failed exactly the stale-timestamp assertion after invoking the
adapter. Unchanged production restoration passed both controls. The e2e race
run instruments its harness, not its ordinarily built child executable.

The complete uncached Go suite passed: 133 packages, 6,066 passing cases and
19 named skipped cases, with all 6,085 starts matched to terminals. Six packages
had no tests. Live/provider/browser skips are not certification. Vet and build
passed separately. Mandatory normal commit gates passed and source landed with
zero divergence. Explicit post-commit dry-run prevented installation; the
installed CLI identity remained unchanged.

A private paired attachment-size witness delivered the existing number-digest
precision edge at 2^53, but the exact mapped attachment JSON strings and whole
delivery digests remained different for the two allowed plans. This pair does
not establish an approval collision or certify the shared rawDigest helper as
generally precision-safe. No production change followed that hypothesis.

The next desktop caller must fresh-read a complete native thread and preserve
SourceFromComment's target, visibility, revision, provenance, parent, mentions,
attachments, reactions, resolved and tombstone fields. Existing Swift summary
models and the legacy request builder omit or hardcode some of these fields;
they must not relabel imported content as local or silently strip metadata.
This source-observed caller gap remains outside the accepted CLI unit.

Root owns this design/core review; scoped agents own separate core,
test and CLI paths. Mission 610's watcher files and Claude's Mission 667 files
and native verification are excluded. No provider, study, installed tool,
publication, restart or deployment is authorized by this unit.
