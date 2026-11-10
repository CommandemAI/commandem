# Privacy and tool-approval recovery

Design proposal, 2026-11-09. No authorization or runtime behavior changes.

## Trigger and evidence

Owner: “the privacy design is poor” and “and confusing”. The Ambulettes
screenshot shows “Privacy review is required”, the context “When updating the
current reply”, and a disabled “Start with project privacy override” action.
The owner also reported a Drive save returning “user rejected MCP tool call”
without a confirmed approval prompt, and asked where to manage MCP interactions.

Observed source and read-only evidence:

- `CommandemChat.swift:391` requires an idle supported local chat for the owner
  restart action. More than one condition can disable it; the screenshot alone
  does not establish which condition held in memory.
- `CommandemChat.swift:5230` preserves the original running turn on refused
  steering. The restart guard and retained busy state explain one possible
  disabled-action path; they do not prove this was the only blocker.
- `ChatPrivacyIssueBanner.swift:59` disables the button without rendering its
  reason. The visible text instead sends the owner to general Privacy settings.
- `CommandemWindow.swift:1151` exposes “Tool approvals” through the command
  palette, opening Needs You's Approvals tab. It is not a universal MCP console.
- A read-only `commandem approvals --json` query found zero pending approvals
  at inspection time. It does not establish whether an earlier prompt existed.
- `internal/agents/codexapproval.go:564` handles command/file approval requests
  and refuses other server request methods. Unsupported MCP interaction is a
  source-supported hypothesis, not a diagnosis of this Drive failure. The
  reported rejection string was not located in the searched Commandem paths.
- The default Ambulettes policy evaluation allowed an empty prompt. It did not
  include the rejected text, prove its classification, inspect all sessions or
  establish that a real document remained unchanged. The document-state claim
  is currently the other agent's report, not independently verified here.

## Separate concepts, shared recovery presentation

Privacy controls whether particular content may be sent to a destination.
Tool approval controls whether a particular operation may execute.
Session eligibility controls whether an explicit authorization can be applied
through this chat. These retain distinct authority and audit trails.

One request-scoped recovery card presents:

1. **What happened:** “Your correction was not sent” or “Drive save did not
   complete”; avoid technical labels as the headline.
2. **Why, with provenance:** project privacy rule, selected Profile requirement,
   recorded tool denial, missing approval support, or reason unknown. An unknown
   cause stays unknown; provider text does not become a user-decision fact.
3. **What is still happening:** the earlier reply is continuing, a tool call is
   awaiting approval, or the attempt has ended. Do not infer state from a spinner.
4. **One primary recovery action:** selected from the verified cause and actual
   capability. No invisible prerequisites behind a disabled primary button.
5. **Details:** provider, project, destination, policy source, attempt identifier,
   timestamp and decision provenance. Do not expose prompt text or credentials.

## Action table

| Verified state | Visible explanation | Primary action |
| --- | --- | --- |
| Privacy rejected a correction while the original reply is busy | “This correction was not sent. The earlier reply is continuing. Finish or stop it before starting an override session.” | Explicit “Stop reply…” confirmation, or wait; stopping never authorizes or resends |
| Idle chat supports an override, and saved project authorization exists | Explain the exact saved scope and that a session restart is required | “Review project exception…” then explicit start; manual resend |
| Override is unsupported for this chat | Explain the actual eligibility reason in user terms | Supported route only if one exists; otherwise show the limitation and keep the draft |
| A live tool approval is pending | Name the operation and affected destination | “Review request” deep-links to the exact pending approval |
| Tool request ended with a recorded owner denial | “This request was declined at [time]” with source | Review the record; retry only on a new explicit owner action |
| Provider reports rejection but there is no confirmed local decision | “Drive save was rejected. No pending approval is available here; the rejecting source is not yet known.” | Inspect attempt details; do not promise an Allow button |
| Transport cannot present the requested interaction | Name that capability gap rather than blaming the user | Explain a supported alternative if verified; otherwise record unsupported |
| Credential finding, explicit restriction or strict-mode requirement cannot be overridden | Explain the specific boundary and its source | Edit content or select an eligible destination where supported; no generic override |

Proposed new recovery actions are design, not implemented capabilities. If a
Stop confirmation is built, it must operate only on the selected chat, preserve
its draft, and disclose interruption before acting. Neither Stop nor Dismiss
confers consent. Closing a card must not destroy the evidence record.

## Make the dashboard discoverable and honest

Keep the existing Approvals destination for actionable pending requests. Add a
request-scoped link wherever a pending request really exists. A future activity
history may show pending, allowed, denied, expired, unsupported and unknown
outcomes, with the recorded actor. It must distinguish a provider rejection
from an owner click. Historical rows cannot approve an expired request.

MCP installation/configuration remains separate from permission to edit a
Google document. A privacy exception never silently approves a Drive write.
“Nothing changed” requires a verified no-write outcome or a qualified statement
of the caller's report; it cannot be inferred solely from an error string.

## Inbox visibility is a requirement

Owner follow-up: “the project encountered a privacy error that prevented it
from doing something. there's no notification about it in the in Inbox”.

Source evidence: `internal/agents/privacy.go` turns a typed refusal into chat
privacy metadata. `cmd/commandem/inbox.go:gatherInboxStatus` aggregates approvals,
runs and other established sources but does not ingest those chat privacy
occurrences or privacy receipts. A failed chat request is not necessarily a
failed agent run or a pending tool approval, so those sources cannot stand in
for it. The current source thus has no direct privacy-occurrence Inbox path.
This explains the observed gap without claiming the precise failed message
or Drive rejection was reproduced.

Required behavior:

- Publish one actionable Inbox episode when privacy prevents an attempted
  action: project, operation class, time, typed cause, session/attempt identity,
  whether the original reply continues, and the valid recovery route. No prompt,
  document body, secret, raw diagnostic or sensitive finding is persisted.
- Show a plain title such as “Ambulettes: a correction was not sent”. The
  explicit review-required / policy-blocked / check-failed classification stays
  distinct. Unknown operation or state is labelled unknown, never fabricated.
- Link to the exact chat recovery card; where unavailable, explain that and
  open the relevant project context rather than a misleading empty approval tab.
- Increment the shared actionable badge. Inbox appearance is independent of
  operating-system notification preferences; do not silently enable noisy
  notifications or claim an existing approvals-only interrupt preference allows
  every privacy alert.
- Repeated publication of one occurrence updates that episode; a new rejected
  action remains distinguishable. Review and acknowledgement never grant
  permission, retry a write or mark the action completed.
- Keep unresolved episodes until explicit acknowledgement or verified resolution.
  Only a linked success can resolve its own rejected attempt; unrelated project
  activity cannot clear it. Keep a bounded retention policy and expose read or
  persistence failures rather than showing successful emptiness.
- Respect ephemeral retention. Incognito/Strict occurrences must stay in their
  permitted lifetime and location; do not export chat identities to a permanent
  global Inbox store or repurpose audit digests as chat linkage.

### Producer placement: audit receipts cannot stand in for blocked work

A further source check found an important false-alert trap:
`internal/privacygate/gate.go:166` appends the policy's decision receipt before
calling `checkProjectOverride` at the end of `Check`. A saved, explicitly
authorized exception can therefore admit the attempt even though the audit
preserves an earlier review-required decision. Reading those audit decisions
straight into Inbox would report some successful requests as blocked. Conversely,
a failed audit append may prevent the ordinary receipt from existing at all.

Produce the actionable occurrence from the final typed chat failure, after
exception evaluation and final admission, rather than from keyword matching or
the audit receipt's decision string. Retain the separate audit-health flag.
One stable opaque occurrence ID must survive event serialization, banner,
Inbox projection and acknowledgement. Repeated publication of the same failure
must not generate another episode; a later independently rejected attempt must.

The initial lifecycle can be explicit acknowledge-only: a resolved Inbox item
means “reviewed”, not “request completed” or “permission granted”. Automatic
resolution is prohibited until a subsequent successful action can be joined to
the exact attempt. A project-wide later Allow is insufficient. Preserve any
unacknowledged blocker across ordinary refresh failures, and keep ephemeral
mode records inside their permitted lifetime rather than a global standard-mode
store. Do not infer a missing record from a failed read.

Add opposing producer controls: a policy review requirement followed by an
admitted saved override creates no blocked-work item; a final typed refusal
does; an audit-write failure stays a check-failed episode rather than becoming
an Allow or healthy empty Inbox. No request body or finding text is an input to
the episode title or storage record.

Use the Go core as the authoritative episode producer and lifecycle reader,
with native views rendering the same descriptor. Do not build a native-only
notification array that loses the event on restart or disagrees with the CLI.
The existing bounded privacy audit receipt remains evidence, not an unresolved
workflow queue: it has no complete request/recovery lifecycle. Decide the
smallest compatible record/action schema before adding contract fields.

Required first end-to-end RED: deliver a genuine typed fake-provider privacy
refusal through the chat boundary, observe its chat banner, then assert one
matching Inbox episode and its actionable badge. Today that Inbox assertion
must fail. Matching GREEN must also prove exact-chat routing, no implicit
resend/approval, acknowledgement without authorization, duplicate handling,
private-mode retention, persistence/read-error disclosure and continued original
reply state. A second ordinary successful request is the no-alert control.

## Scope and implementation order

First slice: add the typed privacy-blocked Inbox episode and recovery link;
expose the existing restart eligibility reason next to the action;
make unsent-correction and manual-resend wording explicit; link actual pending
approvals to the existing view. Preserve all authorization predicates.

Second slice: typed decision provenance and request identity through the Go
approval boundary, with consistent native presentation. Go remains the policy
source; Swift renders descriptors and invokes existing scoped commands.

Later, separately reviewed: a privacy exception review flow and tool decision
history. Do not add a one-click broad project exception as a presentation fix.

## Acceptance plan

Before product changes, add discriminating fixtures for busy versus idle local
chat, unsupported attached chat, pending versus ended tool request, recorded
owner denial versus provider-only rejection, and a non-overridable finding.
Mounted checks must prove the explanation is visible (not tooltip-only), the
primary action targets the exact request, and unavailable actions have no false
promise. Preserve drafts, images disclosure and manual resend; prove no
implicit restart, automatic resend, grant or provider call. Keyboard and
accessibility expose the same reason/action. Capture narrow and wide cards
through the existing synthetic app route after focused checks, without touching
the owner's window. No full run or live provider turn is authorized by this doc.

## Development evidence and current claim

The design is private at `a00443ef7`. The eligibility explanation is committed
privately at `0e942df35`: it renders the existing reason next to the unavailable
project override, keeps all seven eligibility gates, and preserves the owner
authorization method byte-for-byte. No privacy grant or installed App changed.

The original three-method native attempt stopped at the private Foundation-home
guard and remains instrument-invalid. A bounded Foundation-only diagnostic
reproduced a path alias. A caller-only home correction retained that guard and
identical test bytes; the corrected untreated run reached the UI and produced
two expected missing-explanation failures plus one healthy pass. The matching
patch passed all three in 166.453 seconds including compilation. Normal private
commit hooks passed; the original invalid and semantic failures remain separate.
This does not prove the exact Ambulettes runtime state or a real-window capture.

The first Inbox controls reproduce the missing item through the actual
authenticated chat handler and canonical Inbox reader. A typed startup privacy
refusal did not start the pinned fake provider, then produced zero Inbox rows.
The single run returned exit 1 in 16.489 seconds with only the preregistered
`PRIVACY_INBOX_BLOCKER_MISSING` assertion. Ordinary Allow and saved override
admission with its original RequireAck audit both passed as opposing controls.
This convicts the missing final-refusal source, not the historical Drive error.
The original three controls remain unchanged and their failure is not repaired.

The separate pure `internal/privacyrecovery` model is prepared privately. Its
eight controls plus 17 subcases passed in one count-one development run, exit 0
in 0.762 seconds, with no failure, skip or signal. The reviewed configuration
was copied byte-for-byte; source and HEAD stayed unchanged; the original process
and group were absent at closure. The initial caller's assert-optimization issue
was corrected before any invocation, with an explicit early refusal under
optimized Python; both that unrun source and its review are retained. The pure
result covers descriptor identity, captured retention, publication-state
separation and exact-ID ephemeral Reviewed semantics. It does not cover a store,
worker, final publisher, contract wire, native lifetime, UI action or Inbox fix.
Independent terminal-result review remains separate from the author grade.

## Working implementation boundaries

The private implementation follows these reviewed boundaries. Focused runtime
evidence and remaining checks are recorded below; source review alone is not
runtime or delivery proof:

- Keep the existing privacy classifier pure. Carry the complete typed failure
  through Codex steering to its final emitter instead of dropping a new
  top-level recovery field. Capture project/retention in every constructor,
  including channel errors. One failed combined dispatch owns one immutable
  recovery episode while existing per-origin turn/steer phases remain intact.
- One app-held native owner manages private episodes with pre-start chat and
  generation registrations. Proxy failure alone does not erase a notice;
  explicit private-lifetime end, purge, close or app exit does. Finite memory
  caps, conflict handling and late-callback fencing are required. Private IDs
  never enter persisted notification history, seen keys or an OS alert request.
- CLI review_total remains persistent-only. Every native actionable Inbox list
  and badge must consume one merged persistent/transient projection, with
  duplicate IDs counted once and incomplete reads disclosed. Bell counts remain
  preference-filtered and must not be described as the actionable Inbox total.
- Reviewed changes only that episode's acknowledgement. Standard review needs
  confirmed store mutation; ephemeral review supplies the full descriptor to a
  pure Go transition and checks its owning native lifetime before application.
  Neither grants, retries, stops a reply nor marks external work successful.
- Storage needs private descriptor-relative regular-file checks, one nonblocking
  lock attempt, strict bounded schema parsing, no silent unresolved eviction and
  finite worker waits. One process-wide active/unknown slot covers all recovery
  operations. No new worker starts while it is unresolved; only actual terminal
  wait releases it. Startup CLI exit ends handle ownership. A kernel-stalled
  child may be reparented, so post-exit cleanup/reaping is unconfirmed; the bound
  is per process, not global or cross-restart. No supervisor is introduced.
- Preserve explicit exact-chat-unavailable wording and Open project fallback
  until a real ID-to-chat join is reviewed. A queued message ID or caption is
  not a provider session identity. Read/persistence failures are unavailable or
  unknown, never successful emptiness, and cannot authorize an operation.

The finite store/receiver, final producer, canonical reader health and native
lifetime/count bridge now have private source and focused opposing controls.
Final integration and delivery remain separate from those development results.

### Working integration checkpoint

The Go backend was privately committed at `3e8e497de` without native files.
This follow-up adds the native private-chat lifetime, merged review counts,
Reviewed/status actions and measured detail wrapping. Results below describe
private source and owned fixtures; they do not claim an installed recovery
surface or a completed owner interaction. Normal qualification and installation
remain separate.

The original missing-Inbox failure now has a matching development result:
the three unchanged real-handler controls and five receiver/health controls
all pass. A final typed privacy refusal creates one stable blocked Inbox item;
an allowed check and an explicitly admitted override create none. The original
negative is retained. Separately, all 35 store/worker methods (92 test IDs) and
18 publisher/adapter methods (46 test IDs) pass, including held Codex steering
and both mixed-input orders. These are focused private results, not release or
installed-App claims.

The prepared native boundary owns private notices in memory until the explicit
chat lifetime ends. Ordinary Stop or proxy exit retires the stream without
erasing its notices. Saved notices use a descriptor-relative private store and
a finite process boundary; the parent holds one process-wide slot after an
unknown result until actual worker completion. This bound does not survive
parent exit and promises no reparented-child reaper.

Reviewed is acknowledgement only. A launched saved mutation with an
unconfirmed response retains the item and exposes **Check review status**.
That explicit action waits for proven worker closure and checks the exact saved
descriptor, or applies the pure private reducer while its lifetime remains
open. An ordinary empty Inbox refresh cannot acknowledge an unknown write.
Unknown or unsafe source reads retain known items and disclose lower-bound
counts. No permission, retry, external document success or provider completion
is inferred from review.

Native compilation succeeded. The first focused cohort recorded 169 passes and
three capture-path prerequisite failures; that failed result remains unchanged.
A caller-only path correction produced six captures but exposed seven failed
text-observer assertions. The reviewed modern accessibility observer and opaque
capture backing resolved the Home lower-bound and unknown-review checks. The
Inbox title and Reviewed accessibility assertions still fail, although both are
visible in the inspected light/dark captures. A one-method owned offscreen
visibility diagnostic passed every geometry/focus guard but did not resolve
those assertions. Visibility alone is therefore refuted as the cause. A broader
bounded observer still omitted the labels. The shared stock comparison exposed
SwiftUI controls in both stack variants but omitted them in both ScrollView
variants, including its required pure SwiftUI healthy control. That instrument
failed its mixed-only hypothesis; it does not convict the Inbox menu bridge or
justify a product accessibility change. A subsequent public-query comparison
reached the actual controls through a host-scoped post-render hit-test in all
four stock compositions. The reviewed Inbox fixture now uses that bounded
read-only route to supplement its original traversal. Its original title,
Reviewed, count and lower-bound assertions pass unchanged in the matching
one-method run. Both new Inbox captures were inspected. This proves the named
fixture route reaches those labels, not full VoiceOver/navigation compliance;
the prior failed receipts remain unchanged.

A separate prechange capture showed that the one-line Inbox detail hid the
Privacy settings instruction, private-chat lifetime and exact-chat fallback.
The reviewed conditional line limit now lets only typed recovery details wrap.
The identical one-method matching capture passed, and both inspected light/dark
images show all 286 characters and both actions at the tested 720-point width;
the ordinary same-text row remains one line. This is a synthetic fixture derived
from the Go presentation, not an actual provider transcript or narrower-width
qualification, and it does not resolve the separate accessibility assertions.

Nine matching Go methods now pass after an observed missing named recovery
health entry in Next and an observed stale exact timing-key expectation. Next
reports unavailable versus healthy-empty versus typed-row coverage explicitly,
retains the generic warning and preserves the existing inclusive run count.
The timing control remains strict and includes the thirteenth named source.
Both original negatives are retained. Generated-client checks matched all
40 indexed artifacts; contract tests and scoped vet passed. These focused
results are not full Go or native qualification.

The historical Drive MCP rejection and whether a provider approval prompt
existed remain unproven; this change does not invent a pending tool approval
from that error text. Full qualification, installation, owner interaction and
post-relaunch soak remain separate and unclaimed. The Mission stays in progress
until that delivery and verification are complete.
No provider/vault call, owner application action, land, push or publication has
been performed by this private integration.

Evidence roots: `codex-privacy-recovery-design-20261109-cp2bpz0e/eligibility-explanation-r1/`
and `codex-privacy-recovery-design-20261109-cp2bpz0e/inbox-refusal-controls-r1/`.
The latter retains original controls/results, all three proposal revisions and
reviews, and `pure-descriptor-controls-r1/caller-prep-r2/ROOT_GRADE.json`.
