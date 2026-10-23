---
mission_id: m-cbf4e861
---

# Explicit native privacy authorization and attempt disclosure

The owner approved exact-project privacy overrides. The Go runtime is already
landed as `a6c28ac3`; continuation and unknown-phase native safety landed as
`53517b2a` after host baseline 4/4 semantic failures and candidate 101/101 passes.
Those units do not prove the native app can safely initiate authorization or
identify a human composer submission. This unit supplies that narrow boundary.

## One explicit start, no inherited authority

Only the privacy banner's **Start with project privacy override** action requests
`--authorize-project-privacy --privacy-override-client=chat-v1`. The argument
pair precedes the final project positional. The default is false and the request
is never retained in `StartArgs` or automatic restart arguments. Opening a pane,
reconnecting, changing profiles and replaying historical data never authorize it.
Local stdio Claude, Codex and Gemini are the admitted adapters; attached/unix-host,
mention children and other providers refuse this entry. Existing ephemeral modes
start fresh rather than passing a forbidden resume ID. This does not satisfy or
lift an unsatisfied Strict requirement.

The native generation records only that this client requested the wire contract;
the Go constructor still reads the inert settings and captures the actual frozen
authorization. No settings are read or written by this native action. Session
start retains the editable draft and suppresses the immediate saved-text/image
resend and continuation paths. It does not submit that draft.

Only the two direct composer submission branches create a generation-bound owner
provenance token. Existing same-process routing metadata carries that token.
Restart paths drop it; an old token cannot bind a newly authorized generation.
Generic sends, even `auto: false`, held/restored sends and automatic continuations
do not manufacture human provenance. Existing per-message IDs accompany the
closed origin marker. Non-opted-in message frames keep their legacy fields.
There is no new queue, latch, persistence store or implicit first-request recovery.

## A disclosure is an attempt record

A valid `notice.privacy_override` creates a fixed local system row and an
independent dismissible pill. Classified uses name Confidential or Restricted.
The copy says authorization applied to this attempt and provider delivery is
unconfirmed: Go emits the disclosure before its provider write, so receipt of a
notice is not evidence that the write succeeded. Native rendering is asynchronous;
this unit does not establish that pixels appeared before provider egress.

The decoder accepts only the closed Go route/classification/phase combinations,
bounded opaque IDs and consistent optional top-level message identity. Startup
has no message IDs; turn has one or more; steer has exactly one. Continuation is
not a lift phase. Raw event prose never supplies disclosure copy. Invalid or
future metadata, including explicit null, produces a fixed warning without a raw
fallback. Historical metadata never creates current authorization presentation.
Exact occurrence replay is deduplicated; conflicting occurrence reuse warns.
Dismissal only affects presentation, never permission, retry or delivery state.
The row is standalone: message IDs are retained metadata, not a guessed positional
binding to the last user bubble.

## Qualification and confidence

The host packet is
`orchestration/evidence/codex-privacy-native-owner-20261022/` in the local Commandem
support directory. Criteria were written before treatment. Two baseline-compatible
files contain eight methods: five receiving failures plus the missing owner-action
failure are expected semantic RED, with ordinary-notice and generic-start healthy
opposites. Candidate-only provenance methods use new APIs and are excluded from
that baseline. A missing symbol, compilation error, undelivered AX action, invalid
fixture or unjoined child is an invalid instrument, not a product RED.

Source review corrected an unexecuted startup fixture that supplied a message ID
although the producer forbids one, and found the draft owner helper's ephemeral
resume mismatch. Both original drafts are retained in the packet; neither is
reported as an observed production regression. Candidate omission controls can
discriminate generation checks, owner-vs-generic origin, default-off starts,
ready-resend suppression and ephemeral fresh starts.

No native compile, semantic test, snapshot, normal Swift commit hook, install or
provider acceptance is claimed by this source packet. The coordinator executes
baseline RED, candidate GREEN, affected tests and dark snapshots on the host,
then commits and lands. The native task and full override task remain pending
until that acceptance. No preference writer or settings UI is included.
