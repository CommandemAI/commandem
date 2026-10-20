---
mission_id: m-9a41596e
---

# Remaining native privacy and reader recovery: ancestry-first triage

## Evidence boundary

This is a source review and scope proposal, not implementation clearance or a
new runtime result. The inspected main is
720b3bf063deba159fbcb51a33b78dbbd94390fa. The immutable file copies,
SHA-256 inventory and ancestry exit statuses are in
orchestration/evidence/codex-archive-recovery-20261020/next-two/remaining-three/INVENTORY.json.
Original archives and dirty foreign workbenches are unchanged. Product code,
tests, launch policy and existing test tolerances are unchanged by this record.
All three tasks remain open.

| Task | Verdict | Reason |
| --- | --- | --- |
| t-ab45a914, exact native one-turn privacy review | KEEP / REDESIGN before recovery | Archived ae51fe158 is not main ancestry, and its wire fields and native review state are absent. The shipped carried-context repair is a prerequisite, not this feature. An unconditional per-turn acknowledgement and latest-bubble fallback are insufficient for exact request, route and lifetime binding. |
| t-18aecf32, honest preview failure UI | KEEP / narrow adaptation | Main still returns nil after a failed CLI result or undecodable preview; the header substitutes the mode label. The archived failure projection is absent. Retain authoritative checks and separate unavailable preview from allow/block. |
| t-37a01800, initial-bottom/readiness variability | KEEP / diagnostic only | Original full/class failures remain unexplained; healthy reruns and the three-arm diagnostic did not reproduce them. Existing scrolled-reader policy is already shipped. No source repair is justified yet. |

## One-turn review: shipped prerequisites versus the remaining protocol

Main contains d3486ac0c, the shared preview/launch decision, and 786664965,
the qualification record for gating carried context. Current privacy.go calls
privacygate.Check with ChatOpts.PrivacyAcknowledged. userTurn still has only
ID, text, images and roadmap_ref; it has no privacy_ack or refusal correlation
ref. The native ChatEvent and CommandemChat have no typed acknowledgement
challenge or privacyReview state. ChatGateLeaf renders tool approvals only.
REST's per-request PrivacyAck and the CLI's startup --privacy-ack are real,
but neither supplies native per-turn consent.

The archived four Go files are agentproxy.go, chat.go, privacy.go and the new
privacy_turnack_test.go. Its dirty native layer changes ChatGateLeaf.swift,
CommandemChat.swift, CommandemChatPane.swift and PrivacyPreflight.swift, with
ChatPrivacyReviewTests.swift untracked. Preserve those exact bytes as inputs;
do not replay the broad detector patch or the old roadmap.

The receiving evidence already retained in codex-one-turn-privacy-20261017
establishes two separate facts. The carried-context prerequisite was qualified
and shipped. The later actual startup sample observed four healthy leaves and
two missing-feature failures with natural child closure: a classified fresh
chat refuses before provider startup and before reading its first request.
These are historical results on the recorded source, not fresh acceptance on
720b3bf0. Main still performs the initial empty-prompt Check before provider
spawn, while its ordinary native disconnected-send path queues a request and
waits for a real ready. A naive resend-after-refusal patch therefore cannot
supply the first-request path. Fake hello/ready would falsely assert provider
startup and trigger unrelated drains.

The archive's native review handler can select the latest user bubble when a
ref is absent and reconstruct a missing payload from display text with no
images. Its recent-send list is not generation/account-bound, and its single
review slot is not proof that queued and active refusals remain independent.
Its tests bypass ordinary pane navigation/tier routing and use a fixed delay
for writes. They do not establish the task's stronger identity and delivery
contract. These are source limitations, not newly executed failure results.

### Proposed first coherent slice, approval required before code

Start with a fresh, explicitly non-resumed interactive Claude conversation and
an explicitly negotiated native capability. Preserve normal allowed startup,
legacy client refusal, hard-block and unattended behavior. Add a distinct
awaiting-first-request state, never a fake provider hello/ready. Retain one
immutable final envelope after ordinary routing and wire transformation. A
Go-owned, process-local, single-use opaque challenge binds that envelope and
its trusted resolved route. The native decision sends only the challenge and
request ID, never reconstructs text from the transcript. Re-evaluate the
current gate before admission; spend the permit before attempted dispatch.
Never mutate the process-wide acknowledgement setting.

The previously authored FIRST_REQUEST_ADMISSION_PLAN_a13.md and
NORMAL_PANE_IDENTITY_AUDIT_a19.md remain proposals, not accepted code. Reuse
their exact-request/cancellation criteria, with a fresh main-source audit.
Trusted profile/runtime identity requires Go's resolved root and actual
prepared namespace, not merely the native account name or generation. A
registry/root change requires fresh review. Do not claim protection against
in-place external credential changes or changes after the validation boundary.

Proposed source scope after design approval: a NEW first-request admission
helper and receiving tests; narrow early-gate/classifier and ChatOpts hunks in
internal/agents/chat.go; trusted identity resolution/capability wiring in
cmd/commandem/chat.go; the canonical ChatEvent contract and generated outputs
only if the agreed DTO requires them; narrow native final-envelope/admission
state in CommandemChat.swift and a separate review card in ChatGateLeaf.swift;
NEW focused Go and mounted native tests. No privacy detector/posture-policy,
REST, global settings, generic permission grants or unrelated runtime changes.
Exact generated paths and any shared agentproxy.go hunks must be declared
before editing; no unconditional replay of its archived changes.

The sample must first reproduce missing admission on current source, with a
clean receiving opposite. Positive calibration requires one actual provider
process start and one exact synthetic envelope receipt; refusal arms require
zero of each. Cover omitted action, wrong/duplicate/spent ref, unrelated latest
bubble/draft, display different from wire, ordered image and roadmap metadata,
account/project/privacy/generation changes, cancellation winning before action,
EOF, hard block and unattended. A second restricted request must receive no
benefit from the first permit. Acknowledgement during a new policy/root change
must refuse or create a new challenge. Correlated raw requests during review
need an explicit non-delivery outcome, never silent replacement.

This slice cannot close the whole parent: resumed/effective-context admission,
ready-session repeated reviews, queued/active steering, Matrix handoff receipts
and post-commit cancellation ambiguity require later explicit slices. No
provider calls are needed for qualification.

## Preview unavailable: smallest independent UI slice

Current PrivacyPreflight.fetch returns nil for both unexpected exit and JSON
failure. CommandemChatPane's header then uses privacyMode.label and the normal
mode explanation. That hides a failed preview; it does not mean the Go gate
was bypassed. Source audit finds no preview-derived veto in ordinary launch or
send. The header controls mode-menu availability, which must not become a
consent surface.

Proposed scope: PrivacyPreflight.swift, its narrow task/header projection in
CommandemChatPane.swift, NEW focused state/fake-CLI tests and a synthetic header
fixture. Explicit states distinguish not-yet-available/checking, available
allow or block, and failed/unavailable. Use a content-free fixed failure reason
and an accessible label such as Privacy: Check failed. Preserve the selected
mode and existing supported-mode behavior. Bind asynchronous completion to the
captured project/provider/account/mode/request identity so an old completion
cannot label another route. Cancellation is not a successful check.

Qualify the real fetch path with a controlled executable: healthy allow,
healthy refusal exit3, nonzero failure, malformed/missing JSON and an old held
completion after a route change. The unchanged functional UI must fail on
missing check-failed disclosure, not a missing-symbol compilation error.
Verify healthy/block/failure mounted labels and synthetic screenshots on the
host, and separately retain authoritative Go allow/require_ack/hard-block
opposites. No raw stderr, prompts or findings enter UI state. The archived
isUnavailable projection is a design input, not a launch permission or a
reason to weaken the mandatory Check.

## Reader readiness: preserve the negative, instrument the mechanism

Archived decd820a6 is not main ancestry, but main ba29e6bbf already contains the
qualified scrolled-reader repair and 74fbdc486 the pending-option follow policy.
Main's AppKitTranscript.swift and AppKitTranscriptScrollAnchorTests.swift are
the reviewed current files; replaying the old reader patch is inappropriate.
The accepted shortcut/tab integration record 3fb7d0880230 is main ancestry and
explicitly retains the later unexplained failures.

The retained full failed pending-option marker offset636 to401. The unchanged
isolated class then failed initial-bottom distance848 and postactivity339.
The clean-base class10PASS, unchanged full rerun3730PASS/54SKIP and private
three-arm diagnostic are not evidence of inheritance or a load cause. The
private diagnostic ran on accepted1585 source, not the combined union tree;
its sampling also changed scheduling. It observed partial initial layout
(document2498, first-unlaid2495) later becoming fully laid, but did not
reproduce the failure. Its actual nominal0.35 samples were0.405–0.445s, with
readiness first seen0.216–0.267s. Those observations support a readiness
hypothesis only. The original mechanism remains UNKNOWN.

Proposed next scope: NEW private logging diagnostic and causal evidence only,
with a fresh current-source freeze and reviewed finite host sample. Preserve
the original fixed0.35 deadline and its verdict, original marker tolerances,
animation/pending settings and original representable identity. Observe actual
elapsed time, viewport/document dimensions, origin, painted state, follow
scheduling/generation and already-laid marker geometry before and after that
boundary. Do not force TextKit layout from sampling or replace a failed initial
admission with a later successful wait. Keep any later observation separately
graded. If a callback witness needs a product seam, propose it separately.

Use healthy follow, intentionally scrolled-up and true-pending opposites; an
omitted-follow or deliberately unready instrument control must discriminate
without being called a product regression. Pin source and record actual update
delivery, completion and owned-resource closure. Only a reproduced timeline
identifying the transition can justify a product or fixture correction. No
scroll-policy change, timeout widening, test exclusion or inherited-flake label
is proposed. Host native ownership and sample timing remain the coordinator's.

## Disposition and next gate

All three task IDs remain pending; Mission stays now. This record proposes
scopes only. Coordinator review selects and approves a slice before product
code or new native runs. Archive bytes, original failures, invalid setup runs
and healthy opposites remain available for reconstruction. No new provider,
VM, native, installation, restart or push action occurred in this triage.
