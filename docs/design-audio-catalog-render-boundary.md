---
mission_id: m-1bb2bf99
---

# Audio catalog render boundary

Status: criteria recorded before implementation or execution. No new compile,
test or native sample has run.

This is a proposal, not an execution or production acceptance. No repository
file, test, compiler, native window, playback or provider was changed/launched.
Observed main during this read: `3c63326dc20b6cb83a9807bf7ac19d3ba30dd43c`.
Preserved bench: `commandem-codex-615-saved-delivery`, HEAD `17659cfb`, zero
unique commits, 16 staged/dirty/untracked paths. No private voice identifiers,
voice inventory or account information was inspected or copied.

## Current accepted boundary to preserve

Main still enumerates synchronously in
`SpeechPlaybackSettingsSection.settingsVoices(snapshotting:load:)`; its body
reads computed `voices` for saved-ID membership and picker rows. The helper
has a newer accepted `snapshotting` guard absent from the old Audio candidate.
`SpeechPlaybackSnapshotTests` pins both actual supplier behaviors:
`testSnapshotVoiceChoicesDoNotQuerySystemService` expects calls0 and empty,
`testNormalVoiceChoicesStillQuerySupplier` expects calls1 and empty. Preserve
both assertions/guard; do not remove the helper merely to make the old draft
compile. These tests establish supplier invocation, not a live OS certificate.

Preserve accepted Note reader source `90f4d254` and its eight canonical
snapshot cases/guards. The old bench has staged reader files that already
landed; replaying the whole index would regress main. Main SettingsWindow
currently has no SpeechVoiceCatalog injection or catalog type. Main's
canonical Audio snapshot still uses the production section and relies on the
accepted snapshot guard. Preserve the existing playback controller,
identifier lookup, preview, rate/volume, auto-read and spoken-loop semantics.
Existing `SpeechPlaybackTests` (seven named methods) and snapshot guard tests
remain required focused compatibility controls; do not invoke actual speech.

The old Audio mission `m-6759c2db` appears only in the preserved dirty bench
manifest in this inventory, not in observed main. Current ordinal676 is the
unrelated completed redteam `m-967de8b1`, not Audio. M615 `m-bf5eb082` has a
historical HOLD comment. Root must create a NEW bounded Audio mission/task
through the workbench roadmap verb when implementation is assigned; do not
reuse a stale ordinal or mark a broad Mission complete. This proposal makes
no roadmap edits or completion claim.

## What the saved record does and does not prove

The historical design reports two bounded native gate timeouts with main
stacks in Settings.body -> voices -> speechVoices -> synchronous TTS/AX wait.
That is relevant observed render-boundary evidence; it does not prove the
underlying platform cause, repeatability today or background API safety.
A reported background enumeration returned before the first post-entry tick;
therefore it does NOT establish an in-call main-loop heartbeat.

Historical public adapter controls reportedly distinguished present, absent
and invalid trees and passed. Subsequent hosted remounts encountered actual
unsupported Row/Cell/Column representations; bounded typed adapters improved
observability. Later valid scans exposed no expected Refresh/status metadata.
A static grouped Form's pixels reportedly showed both controls, while valid
scans remained metadata-empty. This is a pixels/metadata gap, not missing UI.
The visibility treatment intersected screen geometry but occlusion-visible was
false: treatment INVALID, not a refuted position hypothesis or product RED.
Actual Audio capture was NOT RUN. Publication/picker/lifecycle acceptance was
not reached. The proposed VStack/Form contrast remains prospective.

Important evidence availability: the design/dirty roadmap cite
a prior private evidence directory; that directory is absent
at this read. Historical hashes/test counts above are reported saved-ledger
facts, not independently reopened raw receipts or current acceptance. Preserve
those qualified statements; do not manufacture a fresh GREEN from them.

## Minimal residual

A genuine current-source boundary remains: ordinary Audio body evaluation can
synchronously invoke the voice provider. The existing snapshot guard already
prevents its default snapshot path from enumerating. New work should make
ordinary body reads consume immutable catalog values, while preserving zero
real voice loads in snapshot mode and truthful pending/loaded-empty/saved-ID
states. It need not repair underlying AVFoundation internals or certify live
voice synthesis. The old candidate's app-lifetime owner/physical lease and
weak ticketed sessions are a useful source proposal, not accepted behavior.

## Criteria before any new controls

A0 preservation: pin whole current main, the 16-path dirty patch and index,
accepted Note reader bytes, current snapshot guard/tests, and untouched
playback code before migration. Import ONLY owned Audio hunks into the same
assigned durable lane. Do not combine stale staged reader/TOML content.

A1 actual render-boundary discrimination: use a setup-only injected supplier
on the current production SpeechPlaybackSettingsSection, preserving its
existing synchronous helper/body behavior and default producer. Return an
empty controlled list and record actual invocation/thread with no real OS
voice enumeration. Mount the production section in an owned offscreen host
and deliver a render; require an observed supplier call, then assert it ran
off main. Existing synchronous body should fail that assertion ordinarily.
An unsupported host, no supplier call, compiler failure or missing-type test
is INVALID, not RED. A direct `settingsVoices(load:)` call can calibrate the
supplier but alone cannot claim production body delivery. No framework API
safety or user responsiveness claim follows from this fake.

A2 conditional owner treatment: only after A1 RED, body reads immutable
catalog/session state; explicit background dispatch owns one physical call.
Controlled held producer across detach/reopen/Refresh remains exactly1 call
until actual return; detach does not cancel, clear lease or permit another
worker. A dispatch-omission contrast must make the named thread assertion
RED. A lease-clear-on-detach omission must create an observed second call
and fail the existing singleflight oracle. No production timeout is invented.

A3 publication: retired presentation gets no late update; an active ticket
receives exactly the completed result and owner cache remains usable on later
reopen. Same-session stop/start, duplicate starts, multiple sessions and
released sessions must be distinguished. Remove only the ticket fence in a
private omission control and require actual stale-publication assertion RED.
Fake release/cleanup must join actual held worker return before fixture exit.

A4 snapshot/no-load and identity: preserve the two shipped helper controls
and canonical snapshot guard. Synthetic read-only owner must invoke0 injected
spy calls through construct/start/stop/Refresh, including pending nil and
loaded-empty. Unknown saved identifiers retain exact bytes; nil is unverified,
empty is a completed empty catalog. Refresh retains labelled previous values.
No private system voice names/IDs, playback or live enumerate call is needed.
A read-only scheduling-guard omission must fail the zero-call oracle.

A5 separate hosted UI instrument: before claiming Settings lifecycle/button
behavior, calibrate exact present/absent/unsupported controls through the same
bounded public adapter and rendered host. Preserve full-scan fail-closed
bounds; do not skip unreadable nodes. Use the prospective VStack/Form ×
declared/omitted-ID contrast only as an instrument qualification, with pixels
and actual metadata; do not call metadata absence invisible UI. Physical
visibility is not established by frame intersection. Do not orderFront,
activate another app, change global AX state or repeat the invalid visibility
arm without a separate explicit scope/criteria decision.

If A5 cannot locate and deliver a calibrated owned control, stop its arm as
INCONCLUSIVE; model ownership tests can still be graded separately. A model
GREEN must not stand in for mounted Settings Refresh, picker or remount proof.
Any UI treatment needs deterministic Audio truth-state snapshots, preserved
Note reader snapshots, personally reviewed pixels, focused native gates and
coordinator integration's full native acceptance. All native acquisitions
require current board/process coordination; this file grants none.

## Minimum future execution sequence

1. Preserve/reconcile source and add the setup-only supplier seam plus named
   tests. Run one actual body-delivery RED and shipped snapshot positives.
2. Apply only convicted async owner/session treatment, run exact same body
   control GREEN and private dispatch/lease/publication/read-only omissions.
3. Run owned model controls and existing playback/snapshot compatibility with
   private preferences/support; retain all failed or invalid phases.
4. Qualify the hosted instrument separately before real Settings action claims;
   then snapshots/focused native gate and coordinator full integration.

No full provider/voice inventory scan, installed app launch, speech playback,
new capture, OS permission repair, automatic retry, install/restart or paid
experiment is authorized by this read-only proposal.
