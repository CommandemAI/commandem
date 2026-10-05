---
mission_id: m-bf5eb082
---

# Standalone reviewed Markdown destination setup

## Trigger, evidence and mechanism

Mission 615's desktop review now correctly discloses what the existing
Markdown Apply does. `ApplyLocalMarkdownWrite` saves a two-way binding,
enqueues a content-bearing operation and delivers a Markdown file. It is not
a save-only destination endpoint. Calling it from Add destination would
therefore send content and enable pull behavior by side effect.

The missing boundary is reviewed, create-only configuration. Neither
`SaveCapabilityBinding` nor the exact-import helper supplies that boundary:
the former can replace a binding, and both use an update path that can
quarantine corrupt state, migrate older schemas and rewrite exact replays.

## Bounded foundation

Add a separate package API for one existing real Markdown directory. It
derives the `local_markdown` provider, normalizes the directory to its
canonical absolute identity, and fixes direction to push-only and authority
to local-primary. Account, Profile, project and binding identities remain
explicit. Whitespace-padded identifiers and control characters are refused
rather than silently changing reviewed identity.

Prepare returns a deterministic configuration plan with the exact request,
typed binding, capability evidence, credential reference and disclosures.
It does not read note bodies, create directories, acquire a store lock or
write state. An explicit acknowledgement is required; Incognito refuses
persistent setup. There is no synthetic comment, OutboundReview, content
approval or promise of collaborator ACLs. Actual future writes still need
the existing per-operation privacy review and outbox approval.

Apply recomputes and compares the complete plan, then verifies the exact
approved digest before touching the operations store. It may create only a
binding and its empty checkpoint, with `PushEnabled=true` and
`PullEnabled=false`. It does not select a default destination, start a
watcher, pull, enqueue, send, save a local comment or create destination
files. A push binding is configuration, not evidence that a folder is healthy
or that any content has been delivered.

## Atomic store boundary

The new create-only helper validates its input before locking, then reads and
checks state again under the normal cross-process operations-store lock.
Only missing state or the current schema is accepted. Legacy schemas must
be upgraded through their existing explicit lifecycle first; this setup
action does not hide migration inside a configuration save. Future or
corrupt state is refused without quarantine or replacement.

An occupied capability/binding identity with different account, Profile,
project, container, contract, credential or operational policy is refused.
An exact replay returns without changing timestamps, bytes or checkpoint
state. Concurrent creation is serialized; existing operations, reviews,
receipts, conflicts and unrelated bindings are preserved. Apply may create
the ordinary support-state parent and lock file; a refusal after lock
acquisition is not described as zero filesystem entries. Preview and
pre-lock plan/approval refusals remain write-free.

## Acceptance written before implementation

- Prepare is deterministic and creates no store, lock or destination files.
- The plan has no source, body or content-operation payload and declares
  push-only/local-primary plus filesystem and external-replication limits.
- Missing acknowledgement, Incognito, unsupported versions, malformed or
  padded identities, missing/file/symlink directories and changed reviewed
  configuration fail closed.
- Every plan field and the approval digest are bound. Tampering, including
  direction, mapping, account, Profile and disclosures, refuses before store
  mutation. A deliberately broken exactness check must turn its test RED.
- Successful setup creates one typed/runtime-consistent binding and one
  empty checkpoint, with no outbox, inbox, review, receipt or watcher work.
- Exact replay preserves bytes and timestamps. Differing occupied IDs,
  corrupt, future and older schemas preserve the existing store. Concurrent
  attempts cannot retarget or duplicate the binding.
- Focused normal/race controls, independent review, the serialized full Go
  gate, vet/build and normal commit/land guards pass before source acceptance.

## Limits and follow-up

This is a Go package foundation, not an installed CLI or app feature. Add/Edit
desktop setup, flags/help/reference wiring, defaults, target-specific binding
selection, editing/deleting existing bindings, Obsidian-vault persisted mode,
web/mobile parity and live/device certification remain open. Existing
Markdown write behavior is unchanged. No provider request, model run,
research/scoring activity, install, restart or publication belongs to this
slice.
