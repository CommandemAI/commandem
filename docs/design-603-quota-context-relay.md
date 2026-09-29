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
3. cancel the paused run without another provider request; the original route
   can be started again after reset as a separate operator action.

This reuses Mission 600's `BridgePreview`, `BridgeReview`, and prospective
manifest. It does not introduce another transcript summarizer or a second
privacy gate.

## Near-limit routing

Exhaustion and approaching a limit are different triggers. Exhaustion is a
typed provider refusal and can apply the existing `wait | failover | queue |
stop` rule. A warning may prepare a route, but it must never interrupt an
in-flight turn or guess that a different Profile has capacity.

Only provider/Profile-bound evidence is eligible for routing:

- Codex's account `rateLimits/read` result, read under the selected
  `CODEX_HOME` without a model turn;
- Claude's `unifiedWindows` or categorical provider warning, captured from a
  turn launched under the exact selected `CLAUDE_CONFIG_DIR`;
- a future adapter with the same exact identity, observation time, window,
  utilization/reset, and provenance contract.

The generic Claude rate-limit log, transcript/token estimates, presentation
proxies, stale observations, passed reset times, and telemetry without a
Profile identity are never routing evidence. Gemini and other providers with
no trustworthy account-level signal remain `unknown`.

The planned near-limit rule is separate from exhaustion policy:

```toml
[limits.near]
action = "prepare"                  # ignore | notify | prepare | failover
max_signal_age = "2m"
destination_max_used_pct = 80

[limits.near.thresholds]
five_hour = 90
seven_day = 95

[limits.handback]
mode = "offer"                      # off | offer | auto
max_signal_age = "2m"
```

`prepare` is the safe default: it freezes the declared destination, quota
signal revision, and prospective context review while the current turn
finishes. `failover` may start only at the next stable turn boundary. The
declared `[limits].failover` chain remains the authorization boundary; Matrix,
GNN scoring, or A2A may not discover or authorize a credential. A destination
is eligible for proactive routing only when fresh Profile-bound evidence says
its applicable windows are below `destination_max_used_pct`. Unknown links are
not tried proactively and remain available to the confirmed-exhaustion path.

Reset time makes a handback eligible; it does not prove availability. `auto`
may act only between turns when the work is unfinished, the original Profile
has a fresh available signal, and a new reviewed reverse bridge still matches
privacy and source revisions. Otherwise the handback remains offered. The
return always starts a fresh session and never jumps into the old native
session.

### Implemented near-limit staging (2026-09-28)

The scoped rule and preparation boundary are now executable. Global and
project `limits` tables resolve `near` and `handback` field by field with the
same frozen revision as exhaustion policy. Built-ins are `prepare`, a two-minute
signal age, destination use at or below 80%, five-hour preparation at 90%,
seven-day preparation at 95%, and handback `offer`.

`autopilot`, `orchestrate`, `conduct`, and the runner plan-to-execution boundary
evaluate the rule only after a successful unfinished turn and before another
provider request. Claude evidence comes from the exact Profile's captured
`unifiedWindows`; Codex evidence comes from `account/rateLimits/read` under the
exact `CODEX_HOME`. Aggregate/unregistered identities, stale observations,
elapsed or missing reset times, missing applicable destination windows, and
model-only links fail closed. An explicit `default` is re-bound to a registered
Profile when the inherited provider root selects one; an unmanaged inherited
root remains unbound. Claude's routing-grade cache records its exact Profile;
legacy, mismatched, and unmanaged status-line caches remain display-only or are
refused rather than being relabeled `default`. The first eligible identity is
selected in the already-declared failover order; Matrix/GNN never supplies a
credential.

Each observation pass has one six-second deadline rather than one timeout per
chain link. Fresh exact-Profile signals are reused within the configured signal
age, concurrent misses for the same Profile are coalesced, delayed successful
reads compare against their bounded completion time, and destination reads stop
at the first eligible declared link. `notify`
still runs without a failover chain because it needs only source evidence;
`prepare` and `failover` require a declared destination.

The durable run and receipt store normalized content-free source and destination
snapshots: identity, bound state, provenance, observation time, every applicable
window's utilization and reset time, exact signal revisions, rule revision,
state, and preparation time. This is enough to replay why a route was staged
without consulting mutable provider caches. `prepare` and `failover` both stop
at staging here: no identity switch and no context delivery is claimed. Tasks
3-5 remain the execution boundary that must obtain/revalidate a reviewed bridge,
deliver it with the fresh provider request, and offer a separately reviewed
return relay.

## Delivery boundary

The fallback always starts a fresh native session. The exact reviewed payload
is appended at the existing provider request boundary. Only after that request
is accepted may the prospective manifest become delivered and the run record
store the destination session. A failed spawn leaves the manifest prospective
and the relay retryable.

### Implemented delivery seal (2026-09-29)

`continuationrelay.SealDelivery` now owns the pure promotion boundary between a
reviewed bridge and delivered evidence. It requires an explicit provider
acceptance bound to the exact relay, transition, payload revision, run, turn,
and fresh destination session. It independently hashes the payload, verifies
the prospective manifest's destination Profile and all plan/preview/payload
revisions, rejects reuse of the source native session, and then promotes only
the selected entries to `delivered`. The stamped manifest receives runtime
identity and time only at that point and gets a deterministic content-addressed
manifest id. The existing additive `FailoverTransition` persistence schema now
also carries the transition, plan, preview, payload, and manifest revisions;
receipts preserve them and Replay projects the same join keys. Rejected
requests, failed spawns, changed payloads, and changed manifest identity return
the original reviewed route with no delivered manifest, so they remain
retryable.

This is the provider-neutral domain seam for Task 4. Lifecycle callers still
need to invoke it at their existing accepted-request boundary, persist its
route and manifest together, and prove crash/relaunch behavior before Task 4
can be marked complete.

### Implemented fallback boundary and recovery (2026-09-29)

The unattended failover wrappers now accept an optional reviewed-relay hook at
the same `TurnFunc` call that starts the declared fallback. With no hook, every
existing caller retains the task-only request and evidence byte for byte. When
Task 3 supplies a reviewed relay, the wrapper verifies that its source native
session and source/destination provider, Profile, and model match the declared
switch; persists the reviewed transition before spawn; appends the exact
reviewed payload once to the fallback request; and seals it only when that call
returns a fresh destination session.

The sealed route and content-free manifest are written together to one
fsync-plus-rename, mode-0600 record under a mode-0700 support directory. The
filename is derived from a hash of the relay id, and an existing record is
idempotent only when every byte of evidence matches. Changed or corrupt
evidence is never overwritten. The bridge payload is not stored in this
delivery record. If the process exits after the atomic record lands but before
`AgentRun` is rewritten, runner startup joins the pre-spawn relay id to the
record, revalidates both identities, and repairs the run projection before
making another provider request.

This closes the persistence/relaunch seam after a destination session is
observed. The initially shipped boundary did not yet distinguish a process
that failed before receiving the request from one that failed after receiving
it but before returning a session id. The request-write boundary below closes
that gap.

### Implemented reviewed-relay authorization (2026-09-29)

`commandem transition review --arm-run <run-id>` is now the explicit producer
for that optional path. Arming is refused unless the named durable run already
has a prepared near-limit route and the review binds its exact project,
workspace, provider, Profile, model, current native source session, fresh
destination, limit-rule revision, and source/destination signal revisions.
Start clean remains a valid transition review but cannot arm a Matrix relay.

The selected payload and its complete review evidence live only in a private
mode-0600 record under a mode-0700 support directory. Runs, receipts, and logs
receive only revisions and categorical state. A second explicit review may
replace an armed record, while a delivered record is immutable. Delivery marks
the exact review revision used at preparation time, so replacing a review
while a provider request is in flight cannot attribute acceptance to the new
payload.

The unattended runner's execution failover now reads this record at the
existing request boundary. No record preserves the existing `task_only`
request exactly. An exact record is revalidated against the current Matrix
files and current privacy proofs before any destination process starts; a
changed run, route, source session, signal, Matrix revision, privacy proof, or
payload fails with `context review required` rather than silently downgrading
to task-only. A matching record supplies the existing delivery hook and is
marked single-use only after `SealDelivery` has persisted provider acceptance.

This slice proved explicit durable authorization and production activation for
runner execution. Other unattended entry points remain task-only until they
adopt the same exact-run review surface; no silent automatic resume or
transcript transfer is claimed.

### Implemented durable review pause and continuation (2026-09-29)

An exact reviewed relay that is unreadable or no longer matches its route,
source, Matrix, privacy, plan, preview, or payload now moves the run into the
durable `awaiting_context_review` phase. The record contains only categorical
reason, exact source/destination dispatch identities, native source session,
review revision, and timestamps. The private reviewed payload stays in the
mode-0600 relay store. A parked run owns no worker PID, blocks later runs for
the same project from overtaking it, survives reconciliation unchanged, and is
killable.

The run-management boundary exposes exactly three decisions through
`commandem approve --run <id> --context <decision>` and the corresponding
Monitor and Agent Runs actions:

- `task_only` records the explicit loss and continues without reading or
  transferring the private artifact;
- `reviewed_matrix` atomically binds the currently armed review revision and
  revalidates it again before destination dispatch;
- `cancel` terminates the run without starting a provider.

Resolution is atomic, so two panes or CLI calls cannot choose different
outcomes. The default remains task-only when no reviewed artifact exists, and
a stale artifact never silently downgrades. A changed source or destination
route parks again rather than following a new identity.

The pause exposed a prerequisite in the prior disposable-worktree lifecycle:
the source provider may have edited files before its quota refusal, but the
old error path deleted that checkout. Commandem now commits partial work to
the run's isolated branch before parking, removes only the temporary checkout,
and resumes the same branch after relaunch. If checkpointing fails, the run
fails visibly and retains the live checkout path instead of discarding work.

Continuation also does not retry the already-exhausted source provider. A
provider-native session can be scoped to the old worktree path and may be
unresumable after relaunch. The approved action reconstructs the persisted,
typed quota refusal and feeds it through the existing failover wrapper. That
single path still owns transition persistence, optional reviewed payload
injection, destination request, `SealDelivery`, and single-use marking; only
the declared destination provider is started. This is a replay of observed
domain evidence, not a fabricated second refusal.

### Implemented provider request-write boundary (2026-09-29)

Task 4 now distinguishes three outcomes at the existing fallback request:

1. Before starting the destination CLI, the exact reviewed transition is
   persisted as `delivery_uncertain` with reason
   `provider_request_dispatching`. A crash can therefore never erase the fact
   that a write may have begun.
2. Immediately after the provider-owned child accepts the exact argv/stdin
   request, the adapter fires one idempotent context-scoped hook. The run
   records `request_written_at`, the exact review revision, and
   `provider_request_written_acceptance_unknown`. A known process-start failure
   before this hook restores `reviewed`, preserving safe retryability.
3. `SealDelivery` now requires that write timestamp as well as a fresh native
   destination session. Only then does it promote selected manifest entries to
   `delivered`, persist the route and manifest together, and spend the exact
   review. A write followed by EOF, cancellation, missing session, or evidence
   persistence failure stays `delivery_uncertain`, enters the explicit context
   review pause, and never retries silently.

The hook is additive to the provider-neutral unattended path: Claude's
stream-json turn and every resume-per-turn CLI adapter call it after successful
process start; callers without a relay hook retain their previous behavior.
The CLI-start signal proves the exact request crossed Commandem's process
boundary, not that a remote API acknowledged it. The fresh provider session is
the acceptance evidence. That distinction is why post-write/pre-session
failures remain unknown rather than being labeled delivered or retryable.

Runs, receipts, Replay, and Monitor retain only content-free join evidence:
relay/transition/plan/preview/payload/review revisions, request-write time,
provider/Profile identities, context state, and eventual manifest/session ids.
The reviewed payload remains only in the private 0600 authorization record.
Task 4 is complete for the unattended runner and approved-run fallback paths;
Task 5 remains the separately reviewed reverse handback after reset.

Focused tests prove atomic decisions, exact-revision replacement refusal,
source/destination route refusal, source-provider skip, task-only disclosure,
private reviewed delivery reuse, project blocking, partial-branch survival,
and app action command shape. Task 3 is complete for runner execution. Task 4
keeps post-write/pre-session ambiguity as an explicit state rather than a
delivered or retryable claim. Task 5 still owns reversible handback.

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

### Implemented reviewed handback offer (2026-09-29)

`commandem transition handback --run <id>` now derives the reverse offer only
from a sealed forward delivery and its exact delivered review. Elapsed wall
time is insufficient: the original provider/Profile must also produce a fresh,
identity-bound quota observation after the recorded reset, for the same quota
window, with headroom under the frozen rule. `off` suppresses the offer, while
both `offer` and the configured `auto` mode still stop for explicit review;
there is no silent reverse request.

The delivered fresh fallback session is the only reverse source. Its initial
user request is excluded because it contains the original task and forward
Matrix bridge the original provider already saw. The candidate set contains no
neighbors and exposes only later visible fallback turns, bounded to the newest
24 turns. Tool protocol, thinking, attachments, and the initial request never
enter the preview. The full transcript revision and a separate unseen-work
revision make later transcript edits stale at review time.

The content-free offer is atomically persisted mode 0600 and binds the forward
relay/manifest, post-reset signal revision, exact fallback session, original
fresh destination, unseen-work boundary, and reverse transition/plan/preview
revisions. Reopening the command after relaunch is idempotent for identical
evidence; changed work gets a new binding, while a cancelled offer cannot be
resurrected. The ordinary `transition review` path re-hashes the exact fallback
transcript and reruns source/destination privacy before rendering the payload
and prospective second manifest. A forward `delivery_uncertain` record is
never eligible.

This completes Task 5's offer contract. It proves that the owner can review a
fresh reverse bridge containing only post-request fallback work; it does not
claim that the reverse provider request was sent or accepted. That later
explicit dispatch must reuse Task 4's write/uncertainty/seal boundary and
produce its own delivery record before Commandem can claim completed handback.

## Durable schema

Extend the existing `FailoverTransition` additively rather than add a parallel
ledger. Initial fields are content-free:

- `relay_id`, `source_session_id`, `destination_session_id`;
- `context_policy`, `context_state`, and categorical `context_reason`;
- `transition_id`, `plan_revision`, `preview_revision`, `payload_revision`,
  `review_revision`, `request_written_at`, and `manifest_id` when known;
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
reverse-route arm proves a fresh original-provider session and a distinct
second manifest, while the Task 5 slice tests prove that its source excludes
the initial forward request and contains only later fallback work. No paid
provider call is required.

### Deterministic verification matrix (2026-09-29)

Task 6 is now one named hermetic gate instead of an inference from scattered
unit tests. `TestMission603DeterministicVerificationMatrix` drives the same
review, seal, store, and handback contracts with synthetic identities;
`TestMission603ProviderSentinelMatrix` and
`TestMission603DeliveryUncertaintyMatrix` drive the production failover
boundary with fake `TurnFunc` providers.

| Required case | Deterministic evidence | Proven result |
| --- | --- | --- |
| same-provider Profile | Claude `work` -> fresh Claude `spare` reviewed route and seal | different Profiles are explicit identities and never reuse the source native session |
| Claude-to-Codex | Claude `work` -> fresh Codex `backup` reviewed route and seal | the exact reviewed payload can be attributed to a fresh cross-provider session |
| Codex-to-Codex | Codex `primary` -> fresh Codex `backup` reviewed route and seal | account handoff retains the Profile boundary even within one provider |
| privacy refusal | current source privacy proof changes to `block` after review | the route returns to `awaiting_review`, emits no payload or manifest, and starts no provider |
| stale source | the selected source revision changes after review | the route returns to `awaiting_review`, emits no payload or manifest, and starts no provider |
| relaunch | sealed route+manifest is atomically re-read; an uncertain resolution is refused by the delivery store | only sealed evidence can repair a run after relaunch |
| delivery uncertainty | the fake destination reports request-written then EOF with no native session | exactly one destination call occurs; state remains `delivery_uncertain` with no manifest/session, and relaunch does not upgrade or retry it |
| no silent transfer | a source-only sentinel is withheld from task-only fallback and delivered only in the reviewed arm | task-only stays byte-for-byte task-only; reviewed context is opt-in and receipted |
| reverse handback | a sealed forward route produces a fresh original-identity reverse route and a second reviewed seal | reverse delivery uses the fallback native session as source, creates a fresh destination session, and has a distinct manifest |

This matrix uses no live provider or quota. It proves Commandem's deterministic
request and evidence boundaries, including the provider adapter's explicit
request-written hook and returned fresh-session acceptance signal. It does not
prove vendor service availability, remote API acknowledgement before a native
session exists, or empirical task quality. Those remain external runtime facts;
the ambiguous transport case deliberately remains `delivery_uncertain`.

## Claim boundary

Passing this Mission supports: Commandem can route a declared quota
continuation with visible, versioned context evidence and offer a reversible
return after reset. It does not support claims that provider histories are
merged, that switching is lossless, or that Matrix/GNN retrieval improves task
quality until the corresponding controlled evaluation passes.
