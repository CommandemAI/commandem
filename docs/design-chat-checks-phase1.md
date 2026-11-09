# Chat Mission checks: phase 1 scope and evidence

Status: owner selected isolated chat workspaces on 2026-11-07. Implementation is private and focused validation passed; no delivered or
live-provider verdict is claimed.

## Trigger and evidence

The owner requested linking a chat to a Mission and running its gate on that
chat's changes for a real verdict. The coordinator's `QUEUE_AFTER_DEMO.md`
prioritizes this loop before chat Debrief and checked-chat charts.
`DESIGN_CHAT_DEBRIEF.md` requires session identity, honest attribution, no
fabricated run and no automatic summary/model turn.

Current source facts:

- `internal/agents/agentproxy.go`'s `sessionRoadmapRecorder` queues accepted
  Mission metadata and records an anchor only after its matching turn succeeds.
- `internal/sessiongraph/sessiongraph.go`'s `Anchor` identifies project, provider,
  account, session, Mission and creation time. It has no source baseline,
  candidate revision or ownership/exclusivity evidence.
- `internal/gatecontract` can preflight a frozen contract and run actual checks.
  It evaluates a supplied root; a successful result alone does not establish
  whose changes are in that root. Its result currently uses run terminology.
- Shared workspaces can contain owner edits and concurrent sessions. A time
  window or a Mission anchor does not distinguish their edits. Existing chats
  cannot acquire a historical baseline retroactively.

These facts were established by source inspection, not a live chat/provider
experiment. No paid turn or live OS-post qualification was performed.

## Scope options recorded before implementation

1. **Isolated check scope (recommended).** An explicit Mission-linked chat owns
   an isolated Git worktree created from a recorded clean base before its first
   eligible turn. Checks evaluate a frozen candidate from that scope. Ordinary
   chat remains available; older/shared work remains Unverified. This changes
   where Mission-linked edits appear and how the owner reviews/integrates them.
2. **Shared workspace check.** Keep the existing chat directory and run the
   gate on a captured working revision, explicitly labelled a shared-workspace
   verdict. The chat link is known but edit authorship remains unknown; it must
   not be counted as verification of this chat's changes.
3. **Explicit owner-selected baseline.** Permit checking an owner-selected
   revision range, labelled owner-attributed rather than automatically proven.
   It cannot silently upgrade older/shared chat work to checked-chat evidence.

Do not implement option 2 and label it option 1. Do not silently move an
existing conversation's working directory. Do not infer ownership from the
provider's prose, a successful turn, timestamps or a `Mission:` trailer.

## Proposed contract for the isolated option

The subject is a provider/account/session plus a Mission-linked check epoch,
not a fabricated AgentRun. Agent changes create distinct segments. A new epoch
captures the canonical project/worktree identity, exact base, clean-state
verification and frozen gate ID/revision before changes. On successful turn
completion, associate its real session identity using the existing anchor
semantics; failed turns do not manufacture successful anchors.

A separate explicit owner action captures the candidate revision and runs its
frozen gate. Capture tracked and eligible untracked changes without altering
the owner's index. Evaluate an isolated candidate so an active chat cannot
change inputs while checks execute. Preserve protected inputs, controls,
mutation policy, preflight freshness and policy pinning. Unreadable Git state,
ambiguous root/session/epoch, changed gate, failed controls or moving inputs
produce unavailable/inconclusive evidence, never success.

Persist an additive, bounded/redacted session-check record containing subject,
Mission, base/candidate identity, gate revision, preflight, actual check results,
timestamps and limitations. Preserve receipt/run accounting semantics: no fake
run ID, no invented cost, no receipt that makes a chat look like a queued job.
Do not count a link alone, a dry run, a diff-only check or a missing verdict as a
checked chat. A rejected check is an actual recorded verdict, not an execution
success. No Mission is marked done automatically.

Keep Debrief read-only and on request. A future action invokes a local core
command, never sends a slash prompt to the provider. Incognito is refused
before reading/writing check/anchor artifacts. Privacy retention and Profile
identity must be resolved before persistent state. Old evidence stays
Unverified; linking an old session does not certify its past edits.

## Acceptance criteria written before the sample

Use owned temporary Git repositories, HOME/state, provider stand-ins and actual
local checker subprocesses. No paid turns, live credentials, app installation,
notification delivery, push or full-suite run. The following criteria were recorded before the sample; the later verdicts
are recorded below.

- A known-bad candidate must be rejected and a repaired candidate must pass
  through the same real gate/checker. Retain literal exit/result evidence.
- The checker must receive the captured candidate, not a fixture-only control
  or another root. Log identity hashes and actual working directory privately.
- A chat that made no candidate changes while a different actor changed the
  shared directory must not acquire checked-chat attribution. A pass there
  breaks the design, even if the script itself correctly exits zero.
- Changing gate revision, protected checker/input, Profile, Mission, base or
  scope identity must refuse or yield inconclusive evidence before certification.
- Failed/cancelled turns, unknown cost, unreadable metadata and missing anchors
  must remain distinct from successful chat work. Repeat/resume cannot duplicate
  evidence across provider/account/session identities.
- A candidate changing during capture/check must not get a bound pass. Preserve
  the prior evidence and explain which identity could not be established.
- Incognito must leave no persistent scope, anchor or check artifacts.
- Existing owner chat, manual gates, global policy lifts and ordinary run gates
  remain available. Agent/plugin contexts cannot self-authorize verification.

A verdict is required for every criterion, including negative controls, before
calling phase 1 verified. An isolated example proves that mechanism only; it
is not live-provider, release, attribution-for-old-chats or full-app proof.

## Delivery order after the scope decision

1. Local scope/identity and persistence core with focused failure-first tests.
2. Owner-only Mission link/check entry point and real checker discrimination.
3. Minimal app action and scripted UI verification using the same core result.
4. Session Debrief and charts consume recorded outcomes; shared/unknown work
   stays Unverified. Summarization and provider-specific tool parsing are later.

No public material, rollout, install or integration action is part of this
source-only design unit.

## Owner-selected implementation, 2026-11-07

The post-talk queue explicitly chooses the isolated option. Create one durable
Git worktree per check epoch from a clean recorded base before starting that
chat. Freeze the uniquely attached, reviewed/preflighted Mission gate. Existing
or shared conversations are not moved retroactively. A successful provider
turn binds its actual session; failures and incognito never mint a binding.

The local `gate chat-create`, `gate chat-check` and `gate chat-debrief` entries create the scope, checks it on explicit request,
and reads a session Debrief. Capture tracked and nonignored untracked changes
into a separate checkout without staging the chat's index. Compare the scope
before and after capture/evaluation; moving inputs or modified checker bytes
make the attempt inconclusive. A known-bad base must reject behaviorally, and
the changed candidate must pass; already-green/no-op work stays Unverified.
The evidence records a chat scope, not an invented AgentRun or paid receipt.

App integration is an explicit Mission-checks action on a fresh empty chat.
It never auto-sends, auto-runs a gate or closes a Mission. The provider uses
the scope's directory, with agent/account/session continuity guards. Check is
disabled during a turn; Debrief is on request. Unknown historical chat work
stays outside verified-job totals. This is attribution to an isolated workspace,
not proof of which same-user process authored every byte and not an OS sandbox.

Acceptance uses only temporary Git repositories/state and fake provider events:
real shell GREEN/RED, moving inputs, gate edits, unrelated shared edits, failed
turns, cross-account reuse, no-op work and incognito opposites. Every failed
attempt is retained separately. Full app/provider and release behavior remains
unverified until separately qualified.

## Focused validation, 2026-11-09

The actual command-handler sample rejects the bad candidate, accepts its
repair, and preserves the chat index. Its checker receives a separate captured
candidate and a clean behavioral baseline. Unrelated shared-root changes do not
enter the epoch. Moving inputs, changed gate/control bytes, wrong Profile,
changed registered root, no successful session, incognito and agent/plugin
self-authorization all refuse certification. Already-green/no-change work stays
Unverified. Successful fake-provider results bind the actual session; failed
turns do not. Missing/reordered attempts cannot revive an older pass, and
additive metadata survives later binding. These criteria pass in focused Go
controls; no real provider was contacted.

The native presentation and adjacent chat/dashboard controls pass all 86
selected methods. The enlarged parent modifier chain initially failed Swift
type checking before tests ran; extracting its presentation resolved that
compiler failure. The Mission-check panel fixture was rendered and inspected.
Focused Go controls, CLI help goldens, vet and the exact CLI reference contract
are checked separately in the private evidence directory. A regenerated
Monitor help golden also includes the existing audit's previously omitted
`--observe` flag; no assertion was removed.

Limits remain explicit: this is same-user workspace attribution, not proof of
which process wrote a byte. Local JSON records are not cryptographically
signed. A bound verdict describes the recorded candidate; later edits require a
new check. Oversized/incomplete histories refuse instead of evicting evidence.
No paid cost/run is invented. Live provider behavior, app relaunch restoration,
Unicode Foundation argument transport and full release qualification were not
verified. Ordinary shared or historical chats remain Unverified.
