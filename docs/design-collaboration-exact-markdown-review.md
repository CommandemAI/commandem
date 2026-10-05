---
mission_id: m-bf5eb082
---

# Exact Local Markdown write review

## Trigger, evidence and mechanism

The existing desktop comments flow already prepares and applies reviewed
Markdown writes. `PrepareLocalMarkdownWrite` returns a local-primary, two-way
binding, but the native sheet derives authority from generic destination intent.
For Linked tracker only, that intent says external-primary. The native parser
also accepts any returned source, body or account when the binding and digest
strings are present. These are review correctness gaps, not missing adapters.

## Bounded change

Keep the existing CLI writer and persistence path. Correlate its preview with
the exact captured request before exposing Apply: source/body/target/revision,
binding, provider, logical account, Profile, normalized folder, action,
visibility, direction, authority and retained audience evidence. The supported
desktop path is Local + linked tracker, with an already-saved local-primary
comment. Refuse Linked tracker only before saving or previewing; do not silently
convert an external-primary draft to a local-primary binding.

The sheet distinguishes requested intent from the actual reviewed action. Show
the returned provider/account/Profile/folder, project visibility label,
local-primary authority and two-way direction, retention disclosures, and the
fact that Apply saves a binding as well as delivering a Markdown file. A
two-way binding can be polled/imported by enabled collaboration daemon work;
this is not a read-only folder setup action or a promise of active watcher
health. Local files do not establish collaborator ACLs or Obsidian app/Sync
integration. Escape metadata controls and keep long fields selectable/readable.

Capture one review generation through async preparation/apply. Cancellation,
later intent changes, malformed/mismatched previews and unconfirmed receipts
must not adopt stale plans or clear newer drafts. Exact retries reuse the same
plan bytes/digests and do not duplicate a saved local comment. The backend
remains responsible for recomputing the full plan and verifying approval; a
native equality check is not a cryptographic authorization mechanism.

A changed composer body is a separate newer draft: it does not change the
captured reviewed comment. Successful Apply clears only the original, exactly
unchanged raw draft, including its whitespace. Completed local saves are
reconciled even after cancellation, without reopening the sheet or starting a
preview; a later review of that same revision can reuse it. A changed selected
or resolved destination plan invalidates the review generation.
Closing the sheet cannot roll back a local save or an approved Apply already
dispatched to the CLI. Late results do not reopen a closed generation; durable
operation state remains available in Sync Activity.

## Acceptance and controls

- A complete actual-wire plan is accepted and its operation evidence shown.
- Changed request source/body/target/revision, binding/account/Profile/folder,
  provider/audience/authority/direction/action and malformed required evidence
  are refused before Apply; drafts and already-saved local comments survive.
- Unsupported external-primary mode sends neither local save nor preview.
- Cancellation during preview, edited draft after review, single-flight and
  exact replay/unconfirmed receipt controls preserve the captured generation.
- Existing local-only edits, destination defaults and unrelated comments stay
  compatible. Upgrade old sparse test fixtures to real wire shape rather than
  weaken the parser to make them pass.
- Focused native tests, an intentionally RED mismatch control, independent
  review, actual review/unsupported/failure pixel inspection, and the mandatory
  full native/snapshot commit gate pass before source completion is recorded.

## Scope and confidence

This advances Mission 615's existing operation approval/setup safety. It does
not complete standalone Add/Edit destination setup, live/private-provider,
device, website/mobile parity or the full Mission. No Go API change, provider
request, install, restart, study mutation or publication is included. Tests
use injected runners and isolated temporary state; previews remain in memory.

## Verification record

The read-only source CLI generated the retained synthetic request/preview
fixtures successfully, with actual local-primary/two-way evidence and backend
digests. No Apply was issued; the fixture destination remained nonexistent.
The first focused native run passed 112 tests with no failures. Independent
review then found an uncovered exactness edge: Swift String equality considers
NFC/NFD spellings equal. An actual supported-toolchain control returned `true`
for String equality and `false` for UTF-8 equality. This passing first gate is
not evidence for preserving canonically equivalent newer draft bytes; dedicated
regression controls and byte comparisons are required before completion.

The two new NFC/NFD controls failed with eight assertions against the earlier
model, proving both newer-draft deletion and reuse of different saved body
bytes. Body, identity, revision and raw-draft comparisons now use exact UTF-8
bytes. Final GREEN verification remains required. A grouped image preview
suggested a clipped unprepared header, but separate original-resolution review
refuted that concern; no speculative layout fix is justified. The actual
unsupported capture did show a duplicated refusal, which is removed once.

Both Unicode controls passed after the byte correction. Temporarily removing
captured-request equality made the dedicated request-provenance selector fail
as intended (one RED assertion); the same run passed both Unicode controls.
The exact parser hash was restored to
`800efbfc53f2176781acffc14fbb3c5917530669f76c02e10ec429139dbb9865`.
The final focused run then passed all 115 tests with zero failures or skips,
including actual-Go wire compatibility, mismatches, lifecycle controls and
legacy collaboration behavior. Independent review found no remaining blockers.
The first full offscreen native catalog render completed successfully and its
four review states were inspected. A final restored-source render and the
mandatory full native/snapshot commit gate still precede source acceptance.

The final restored-source catalog render also completed successfully. Actual
600-point ready, retry, unsupported and unprepared captures were inspected;
the action, disclaimers and full ordinary-fixture evidence fit, and the
unsupported state shows the refusal once with no send action. These are
offscreen native captures, not live-provider delivery or installed interaction
certification. The normal commit hook still must pass its full native/snapshot
gate before this source is accepted.

## Source acceptance

Landed as `05f60f8f` after the normal full Swift/snapshot commit gate passed.
Landing rebased over the independent Go-only planning relink fix; both reviewed
native production hashes were unchanged and the workbench returned to zero
divergence. Mission 615 Task 17 (`t-db80ffc3`) is complete at source acceptance.
The earlier 112-test blind spot, eight Unicode RED assertions, deliberate
provenance RED control, exact restoration, final 115-test GREEN and actual
native captures remain part of the evidence, not replaced by the final pass.

Post-commit installation was explicitly suppressed. Installed CLI SHA256 stayed
`ae2098f18804d9a6915c6d3c686d786960223dc791cc2c0388e98c439efe7b2e`.
No app/session restart, provider request, study/scorer mutation or source
publication occurred. Standalone destination setup, broad provider/live/private
and device acceptance remain pending; the whole Mission is not complete.
