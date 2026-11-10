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

## Current claim

The design and an eligibility-explanation patch are private. The first three-
method run stopped at the existing private-Foundation-home guard and remains
instrument-invalid. A bounded Foundation-only diagnostic reproduced a path
alias; a caller-only home-location correction retained the guard and identical
test bytes. The corrected untreated run reached the mounted UI: two expected
missing-explanation assertions failed and the existing banner control passed.
The matching patch run passed all three methods with the same command, home and
test bytes (166.453 seconds including compilation); no signal or retry-to-green
was used. The original invalid and semantic failures remain recorded separately.

The patch renders the existing eligibility reason and keeps the authorization
method byte-identical. It changes no privacy policy, grant, provider setting,
live chat, Google document or installed application. This is a three-method
mounted development result, not full qualification, a real-window capture or
proof of the Ambulettes runtime state. Inbox publication remains unimplemented.
Normal commit hooks, later review and any authorized integration are still
separate steps. Evidence: `codex-privacy-recovery-design-20261109-cp2bpz0e/eligibility-explanation-r1/`.
