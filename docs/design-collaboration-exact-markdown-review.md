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
