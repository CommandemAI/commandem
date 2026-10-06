---
mission_id: m-bf5eb082
---

# Reviewed Comments for saved Local Markdown destinations

## Trigger, evidence and mechanism

Destination setup now saves a push-only, local-primary binding. The existing
Comment folder picker does not select that binding: `LocalCommentsThread`
generates a pending ID, `CommentDestination` derives a folder account/Profile,
and `PrepareLocalMarkdownWrite` constructs a new both-direction binding.
`ApplyLocalMarkdownWrite` then calls the binding upsert. Source inspection
proves these different identity paths; a real temporary-store control must
establish their runtime effect before reporting an incident or regression.

`ContractDigest` hashes the mapping contract, not the surrounding credential
reference, runtime flags or timestamps. That is not proof of a security bypass.
The new workflow must not mistake that narrower digest for approval of the
entire stored destination. It must not pass a saved ID into the legacy upsert.

The first unit is a separate read-only Comment plan. Later units will add
locked enqueue/claim continuity, explicit CLI approval and native review. Until
those units pass their own gates, this plan does not send anything or authorize
the existing generic writer to send it.

## First unit: exact saved-destination preview

Three new paths only: this design, `local_markdown_saved_comment.go` and its
separate test file. No existing schema, runtime, adapter, command or UI changes.

`SavedLocalMarkdownCommentRequest` contains schema version 1, exact binding ID,
captured contract digest, canonical top-level Comment Source,
privacy mode, acknowledgement and private-sync permission. It has no account,
Profile, folder, mapping, credential or direction override.

`PrepareSavedLocalMarkdownComment(binding, request)` accepts one captured
`CapabilityBinding`. The caller must not describe the input as a current store
lookup unless it actually performed one. A companion
`InspectSavedLocalMarkdownComment(store, request)` uses the existing strict,
no-write operations reader already used by configuration removal, refuses
old/future or ambiguous state, and selects the exact saved ID.
It neither calls `Load` nor quarantines, migrates on disk, acquires a write lock,
creates configuration, queues content or invokes an adapter.

Eligibility is deliberately narrow: collaboration/local_markdown, exact
matching ID and nonempty contract digest, push enabled and pull disabled,
push-only/local-primary, current Local Markdown mapping and capability evidence,
matching outer envelope and decoded binding, an endpoint-free local connection,
and an empty credential reference.
The stored Profile/account/project/container remain unchanged. Source must be a
valid local-origin, non-tombstone top-level Comment with an exact matching
project; this first unit fixes the operation to create, not reply/edit/delete.
Unknown contract members, invalid UTF-8 and substituted
or mismatching known fields refuse, rather than silently becoming a different
destination. Read-only inspection does not establish filesystem access,
provider authorization, collaborator ACLs or future file identity. The stored
container must be a clean absolute path, but preview performs no directory stat,
scan or adapter construction. Incognito refuses before persistent state is read.

The plan carries its request, an owned copy of the complete captured binding,
a digest of that complete binding, the existing `PreviewProjection` result,
the existing `ReviewOutbound` result, explicit `apply_available: false`, short
preview-only disclosures and a separate whole-plan digest. Full
binding proof includes the validated contract value, metadata, credential
reference, runtime flags and nonzero stored timestamps. Existing `rawDigest`
canonicalizes JSON despite its name; this is a complete semantic snapshot proof,
not a claim that JSON transport preserves whitespace or raw spelling. The
in-memory contract buffer is still copied. It is distinct from contract identity,
content review and future apply approval. Content-bearing plan bytes belong
on explicit stdin/preview surfaces, not routine logs or receipts.

## Acceptance criteria written before implementation

1. A real saved push-only setup plus legacy prepare control demonstrates that
   the legacy plan constructs both-direction metadata rather than preserving
   the selected configuration. Do not execute that legacy export against user
   data. A healthy new preview preserves the exact saved binding and produces
   the ordinary Comment projection/privacy review without any writes.
2. Preview is deterministic for identical captured evidence. Mutating only a
   credential reference, timestamp or enabled flag must not leave the complete
   binding proof unchanged. Invalid/ineligible metadata must refuse. These
   checks do not claim an old runtime bypass or locked apply protection.
3. Wrong ID/digest/project, case/padding/Unicode substitutions, envelope/contract
   disagreement, future/unknown contract fields, wrong direction/authority,
   stale mapping/evidence, credential references, non-Comments, replies,
   tombstones and provider-origin sources refuse. Unrelated valid bindings
   remain untouched.
4. Acknowledgement/privacy denials remain visible as blocked existing reviews,
   not empty success. Private and Incognito posture do not inherit a setup
   acknowledgement or a historical outbound approval.
5. Genuine store fixtures prove preview leaves operations bytes, lock files,
   native comments, destination contents and directory inventory unchanged.
   Missing, invalid and future state do not become an empty-ready result or get
   quarantined/migrated. An input-buffer mutation after return must not alter
   the captured plan. Invalid UTF-8 cannot be replaced by JSON encoding into a
   successful proof.
6. A private byte-identical production control with the selected-ID or digest
   check removed must make the same refusal test fail, followed by restoration
   and GREEN. Focused normal/race checks, complete Go tests/vet/build, independent
   frozen review, normal commit hooks and immediate land are required. Initial
   failures and narrower claim boundaries stay in the acceptance record.

## Subsequent units, not delivered by the preview

Apply must recompute the exact reviewed envelope, obtain human approval, compare
the complete captured binding under the same lock as review/outbox creation,
and recheck it under the delivery claim. The adapter receives the locked binding
snapshot, not a later unguarded lookup. Explicit replay must not duplicate or
retarget an operation. No `SaveBinding`, new destination, pull widening, default
change or silent credential selection is permitted.

CLI/native work must retain the local Comment on refusal or unconfirmed delivery,
derive its canonical source once, pass the captured plan through stdin, show the
exact saved destination and require a separate outbound approval. Ordinary
navigation, stale inventory, cancellation, failure and successful receipt
controls need actual tests and screenshots. This design is not completion of
those future units or of Mission 615.

## Confidence

Current evidence is source inspection and existing accepted setup semantics.
Runtime mismatch, new preview, mutation calibration and acceptance are pending.
No provider, credential, filesystem-write or synchronization incident is claimed.
