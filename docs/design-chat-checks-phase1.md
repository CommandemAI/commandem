# Chat Mission checks: phase 1 scope and evidence

Status: agent-authored design notes; no chat-check implementation or real chat
verdict is claimed. Scope decision remains with the owner.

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

## Scope choice needed before implementation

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
notification delivery, push or full-suite run. This is a proposed sample; it
has not run and has no PASS verdict.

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
