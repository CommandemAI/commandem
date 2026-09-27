---
mission_id: m-3049b987
status: draft
---
# Mission 603: quota context relay and reversible handback

## Trigger and observed mechanism

The owner wants work to move from Claude or an exhausted Codex Profile to a
declared alternate identity, then return after the original limit resets.
Commandem already has two honest but disconnected behaviors:

- Missions 546, 597, and 598 classify quota exhaustion, wait through bounded
  reset windows, and execute an ordered account/model/provider fallback chain.
  The chain is explicit, privacy-gated, and receipted.
- Mission 600 produces an exact, reviewed, bounded Matrix bridge for a fresh
  provider session.

The gap is confirmed in `withOrderedFailover`: a mid-run fallback cannot resume
the exhausted provider's native session, so it starts a fresh session with the
original task text. `noteMidRunFailover` discloses that loss only in the live
log. The run and receipt record the identity transition but not which context
crossed, what was unavailable, or whether returning later is safe. There is no
handback state.

This is not solved by choosing the Profile with the most quota. Provider-native
session ids are not portable, and a silent context transfer would change both
data-use posture and the evidence available to the next model.

## Product contract

A quota relay is an explicit continuation transition, not a hidden retry.
Every relay names:

- the exact source and destination project, workspace, provider, Profile,
  model, native session, and Matrix node identities;
- the typed quota window and provider-reported reset time;
- the declared limit-rule revision and fallback link that authorized it;
- one context policy: `task_only`, `reviewed_matrix`, or `start_clean`;
- the Matrix plan/preview/payload revisions and context manifest when a bridge
  is used;
- the durable context result: `not_needed`, `not_transferred`,
  `awaiting_review`, `delivered`, `stale`, or `privacy_blocked`;
- whether handback is ineligible, available after a reset, offered, accepted,
  declined, or completed.

The current `task_only` behavior remains supported, but becomes durable and
visible: it says that provider-session context was not transferred. It must
never be rendered as seamless continuation.

## Review and automation boundary

Declaring a fallback identity authorizes that identity and its privacy posture;
it does not authorize arbitrary transcript bytes. The default relay therefore
uses `task_only` and records the loss.

A Matrix relay may proceed automatically only when the exact bridge was
reviewed before dispatch and its source, Matrix, privacy, plan, preview, and
payload revisions still match at the quota boundary. A source turn that changed
after review makes the relay stale and pauses for review. Commandem never
manufactures consent in an unattended run.

When review is required, the run enters `awaiting_context_review`, releases the
provider child and project lock, remains killable/relaunch-safe, and exposes
three actions:

1. send the bounded reviewed bridge;
2. continue with task text only, with the loss disclosed;
3. stop and wait for the original provider reset.

This reuses Mission 600's `BridgePreview`, `BridgeReview`, and prospective
manifest. It does not introduce another transcript summarizer or a second
privacy gate.

## Delivery boundary

The fallback always starts a fresh native session. The exact reviewed payload
is appended at the existing provider request boundary. Only after that request
is accepted may the prospective manifest become delivered and the run record
store the destination session. A failed spawn leaves the manifest prospective
and the relay retryable.

A2A carries content-free coordination and durable references. Matrix carries
the reviewed context payload. Neither channel may claim the other delivered
content.

## Reversible handback

Reset does not silently move an active fallback session. After the original
identity's reset, Commandem may offer **Return work to …** at a stable turn
boundary. Returning to the old native session would hide everything the
fallback did, so handback targets a fresh session owned by the original
provider/Profile and uses a new reviewed Matrix bridge whose exact source is
the fallback session. If the fallback completed the task, handback is not
needed and no session is opened.

The forward and return transitions form two directed Matrix handoff edges with
separate manifests and outcomes. They are not collapsed into a bidirectional
relationship.

## Durable schema

Extend the existing `FailoverTransition` additively rather than add a parallel
ledger. Initial fields are content-free:

- `relay_id`, `source_session_id`, `destination_session_id`;
- `context_policy`, `context_state`, and categorical `context_reason`;
- `transition_id`, `plan_revision`, `preview_revision`, `payload_revision`,
  and `manifest_id` when known;
- `handback_after`, `handback_state`, and an optional `handback_relay_id`.

Runs, receipts, Replay, Monitor, and queue JSON project the same values. Legacy
records explicitly read as context unknown; they are not backfilled as
task-only.

## Relationship to Matrix training

Quota relay outcomes do not train session relatedness. Mission 592's
Related/Unrelated labels remain human judgments about links. Relay feedback is
separate: useful, distracting, stale, or unnecessary. Those outcomes can
evaluate retrieval policy after enough observations, but dismissal alone is
not a negative link label and no message-passing GNN is justified by relay
telemetry.

## Verification

Hermetic tests cover:

- same-provider Profile, Codex-to-Codex Profile, Claude-to-Codex, and reverse
  provider routes;
- task-only loss recorded in the run, receipt, Replay, and Monitor;
- exact reviewed bridge delivery and no delivery before request acceptance;
- stale source/Matrix/privacy revisions pausing rather than silently falling
  back;
- privacy-refused chain links and explicit Start clean;
- crash/relaunch while awaiting review and after delivery;
- handback offered only after reset and only for unfinished work;
- fresh handback session with a second reviewed manifest;
- legacy records reporting context unknown;
- no native session id crossing a provider or Profile boundary.

The end-to-end gate uses fake providers whose source and destination know
different sentinel facts. The destination may use a source-only fact only in
the reviewed-bridge arm; the task-only arm must report it unavailable. The
return arm similarly proves the original provider sees fallback-only evidence
only after the handback bridge. No paid provider call is required.

## Claim boundary

Passing this Mission supports: Commandem can route a declared quota
continuation with visible, versioned context evidence and offer a reversible
return after reset. It does not support claims that provider histories are
merged, that switching is lossless, or that Matrix/GNN retrieval improves task
quality until the corresponding controlled evaluation passes.
