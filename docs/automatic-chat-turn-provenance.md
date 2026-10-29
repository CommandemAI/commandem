# Automatic chat turns and pending work

The owner reported idle chats receiving unwanted continuations after a provider
usage window reset. The complete historical inputs contained recovered context
followed by a continuation prompt. The exact callback responsible for those
historical sends remains unknown. Reproductions in private receiving processes
identified several independently fixable paths; they do not establish that every
path caused that incident.

Pending work means an actual unsent or rejected instruction, an unfinished
authorized turn or goal, or a valid queued external instruction. A saved session,
context block, enabled preference, empty transcript, expired record, or cancelled
request does not establish pending work. A queued operator note is itself real
work, including when its recipient is idle.

## Sending and retrying

| Path | Required work and behavior |
| --- | --- |
| Generic resumed hello | Restores the session without manufacturing a turn. Existing idle eligibility may arm the ordinary bounded loop; eligibility is not elapsed idle time. |
| Quota release | Delivers genuinely held input, or continues a genuinely interrupted reply. Automatic release carries its reason through restart and readiness. Manual held-message release retains the message's original provenance. |
| Context overflow | Retries only an active user request, once under the existing retry cap. Empty and completed chats cannot fall back to a static continuation. |
| Claude reconnect | Snapshots whether admitted work was pending when the attempt ended. A session ID alone cannot generate a continuation; independently queued input still drains normally. |
| Recovered context | Is consumed only alongside meaningful original input or a usable attachment. Whitespace, marker-only input and unusable attachments cannot consume it and create a context-only turn. Existing privacy refusal still precedes attachment materialization. |
| Provider fallback | The automatic flagged-result caller supplies a provider-retry reason. The shared manual action preserves original provenance. Model-selection and refusal-loop guards are unchanged. |
| Idle continuation | Retains the existing opt-in, unfinished-work, budget, kill, quota and owner-decision gates. Provenance does not arm the loop. |
| Announce, steering and deferred notes | The valid addressed instruction is pending work. Existing ownership, cancellation, expiry, idempotence and uncertain-write rules still apply. |
| CLI nudge watch | Rechecks the latest returned reply for completion or an owner question before generating another turn. Its halt record names the returned session and leaves no next turn. |
| Explicit autopilot | Retains the authorized goal and existing completion, verification, routing and budget rules. Labels are added after follow-up assembly; escalation and returned guidance are identified as routed messages. |

The audit inventory also distinguishes relay offers from actual sends and direct
Continue, Retry, Send and approval actions from automatic triggers. It introduces
no new permission detector, approval flow or per-message preference write.

## Visible reasons and exact payloads

Automatic origin is value metadata independent of the older `auto` Boolean,
which also controls loop policy and budgets. The optional reason travels with
the actual pending payload through held sends, model switches, readiness,
refusal, restoration and transcript rendering. Both renderer variants show an
automatic caption even when sender names are hidden or messages are grouped.

The versioned wire prefix retains a reported reason through provider history:

```text
⟳ commandem automatic v1: <closed_reason>

<original body>
```

It is explanatory metadata, never consent, an approval grant, sender authority,
or proof of pending work. Live owner text stays owner-labelled even when it
looks like a marker. Historical markers are explicitly reported as unverified;
unknown forms and assistant/system literals remain literal. Rendering removes
at most one recognized outer marker. Admission can reject a chain containing
only recognized empty markers without rewriting the supplied payload.

Recovered context is composed inside the outer prefix, ahead of the original
body. Retry carriage unwraps only the matching typed prefix. The display-only
compact idle transformation cannot rewrite retry bytes. This preserves the
existing compact payload chosen by those retry paths; it does not reconstruct
an earlier full instruction from a compact display marker.

## Evidence and limits

The causal record is the synthetic/content-free evidence directory
`codex-automatic-turn-audit-20261028` under the orchestration support directory.
It retains semantic RED baselines, healthy opposites, invalid fixtures, exact
wire receipts, normal/race checks and independent reviews separately. No paid
provider turn or owner-app action is needed for these controls.

Two invalid fixtures remain explicitly negative results. A combined run's EOF
assertion was inconclusive; a paired diagnostic later observed EOF at 6.01
seconds with `Process.isRunning` false, which does not explain the original failure.
Another two-receiver test failed to end its first fixture lifecycle: EOF retains
the exited `Process` object while `start()` requires no installed object. An
explicit stop after natural join admits the independent second receiver. The
general disconnected-send discrepancy is a separate follow-up, not a runtime
repair in this unit.

Document screenshots use the production TextKit storage, bubble layout manager
and transcript view, with an explicitly painted test backing surface. Earlier
plain-text-view images omitted the bubble renderer and remain invalid. Pixels
must be inspected independently of state assertions.

Callback controls prove the invoked controller and receiving-pipe behavior;
they do not prove real provider quota recovery, eventual wall-clock timer
delivery, a mounted SwiftUI change callback, or the historical incident's exact
sender. Process receipts observe the original process group, not arbitrary
escaped descendants. Installation and final verification require their own
Mission receipts; source-level and focused-test evidence alone cannot establish
delivery.

## Later fixture corrections and scoped validation

The final four-class R1 run completed 36 methods successfully and stopped one
cancellation opposite at an instrument admission guard. Its post-cancellation
owner send correctly launched a fresh chat without `--resume` or the prior
session token; the shared observer had required a resumed launch. The actual
receiver already contained exactly the retained held payload and the new owner
instruction. The correction defaults all existing callers to their original
positive resume check, while this sole fresh-start caller explicitly requires
the absence of both resume flag and prior session. No payload equality,
readiness, receiver-join or timing predicate was relaxed. R1 remains unqualified.

The subsequent R2 run also completed 36 methods successfully, with one automatic
fallback method invalid at the compound finite quiet-tail admission guard.
The exact actor/checkpoint timing and particular false conjunct were not
captured, so that run's cause remains unknown. Its fresh-test-compile field was
also false after an earlier sample had built the same fixture. That build
observation is distinct from the semantic admission failure; neither is erased
by a successful successor.

A separate preregistered three-arm shell calibration reproduced a synthetic
receiver clock-margin mechanism. With the old integer `SECONDS` threshold of
six, a near-wall-tick arm ended about 5.357 monotonic seconds after ready; the
same old script away from the tick lasted about 6.355 seconds. The exact
threshold-seven opposite near the tick lasted about 6.318 seconds. Each arm
received one synthetic frame with stdin held open until natural exit, and an
independent review accepted its delivery and process receipts. This supports
changing three coherent clock literals in the synthetic `makeReceiver` helper
from six to seven. It does not attribute the prior native compound-guard failure
or promise scheduling behavior. Swift waits of 4, 4.5 and 4 seconds, quiet tail
of at least one second, EOF within nine seconds, and the existing terminal
receipt and payload assertions remain unchanged. The facts-only native timing
proposal remains unapplied; no extra native diagnostic is implied by the shell
calibration.

The new preregistered R3 criterion replaces the earlier fresh-compilation acceptance criterion.
After an independently accepted eleven-method R2 sample, the complete source
inputs, HEAD and index must match the 37-method run. A receipt records the
current workbench XCTest executable's SHA after that sample; its SHA must match
before and after the later run. Ordinary build completion plus this source-bound
artifact identity is required. The original fresh-compile observation remains
recorded truthfully and may be false. No source timestamp, cache cleanup or
compiler flag is changed to force compilation. All 37 selected method and
categorical runtime predicates remain required, along with four fresh component
images and separate root and independent visual review. This is a new
preregistered criterion, not a regrade of R2.

The accepted eleven-method R2 sample passed all eleven selected methods. The
same coherent old-base source then passed all 37 selected R3 methods in about
137.823 seconds, with four fresh row/document light/dark component captures
accepted by root and independent original-pixel reviews. The affected successor
passed all 350 selected methods, without failures or skips, in about 37.229
seconds. Ordinary build completion and the exact source-bound XCTest executable
SHA qualified the R3 build criterion; its fresh-compilation observation remains
false. These results do not retroactively qualify earlier failed or invalid runs.

The old affected R1 run completed 350 methods but failed seven methods with
eleven assertions. Its four later-migrated expectation sites required bytes
from before the automatic-envelope contract; the three other failed methods
had not established the active-turn preconditions now required by the convicted
overflow guard. Two earlier named-send expectations were migrated for the same
explicit transport-envelope contract. The complete legacy expectation changes
are deliberately recorded here:

| Existing check | New explicit value or fixture precondition | Retained behavior |
| --- | --- | --- |
| Bare-profile announce receipt | `operator_note` envelope before exact `[operator] bare witness` | Case-sensitive target, exact one-frame counts and untouched original body |
| Legacy ordinary-provider announce receipt | `operator_note` envelope before exact `[operator] legacy control` | Existing legacy delivery and ordinary-provider case routing |
| Named production-tick receipt | `operator_note` envelope before its existing composed `expected` body | Exact ready-tab ownership, one frame, recipient/terminal receipt and no replay |
| Named actual pipe-write receipt | `operator_note` envelope before exact `[operator] synthetic named note` | One acknowledged actual write, no steering `type`, receipt and source audit |
| Restored held queue transcript | `restored_message` envelope before `held one` and `held two` | Plain persisted held text, hold/reset fields, two unsent messages and no automatic send |
| Named quota-resume production tick | `quota_resume` envelope before the existing composed original message | One actual frame, owned recipient, delivered terminal record and no replay |
| Overflow trimmed-respawn fixture | Explicit `queued: false` user payload and `busy = true` before injected rejection | Exact `keep going` retry payload, existing retry notice and no quota hold |
| Overflow automatic-continuation fixture | Explicit nonqueued in-flight continuation and `busy = true` | Exact original continuation prompt |
| Overflow retry-cap fixture | Explicit nonqueued in-flight payload; `busy = true` before each injected rejection | Existing maximum retry count, no second respawn and final actionable error |

The three overflow fixture changes establish the condition being tested; they do
not weaken the production guard, retry limit or the idle/completed zero-frame
opposites. The nil-command unit fixtures prove controller state, while separate
fake receiving-pipe controls prove bounded generations and exact frames.

The full Swift suite remains **UNQUALIFIED** under the standing focused-plus-
affected exception for the independently recorded SharedWindowReuse/AppKit
window-identity blocker. Selected-method and component-image acceptance is not a
whole-suite pass. Release and delivery require separate receipts. These scoped
results belong to the coherent slot1 source before its prospective rebase; they
do not establish acceptance of a future composition with the peer's landed
history UI. That combined tree needs its own source reconciliation and appropriate
checks.

```json
{
  "validation_status": "selected_native_component_visual_and_private_release_receipts_accepted_delivery_pending",
  "eleven_method_r2": "11 passed; independently accepted",
  "coherent_37_method_r3": "37 passed; independently accepted",
  "fresh_r3_component_visuals": "four originals accepted by root and independent review",
  "affected_350_method_successor": "350 passed; independently accepted",
  "fresh_compile_observation": false,
  "full_swift_suite": "UNQUALIFIED; standing SharedWindowReuse focused-plus-affected exception",
  "release_build": "private pre-rebase Debug/Release and both compiled negatives/absence checks independently accepted; no install",
  "normal_commit_and_delivery": "pending",
  "future_combined_history_tree": "not accepted by these old-base receipts",
  "original_r1_r2_and_affected_r1": "unqualified results retained"
}
```

Private pre-rebase artifact verification subsequently completed all six phases with expected exits `0/0/2/1/0/0`. Both ordinary builds completed, each deliberately leaking compiled control was rejected, and the actual Release passed canonical-driver and limit-debug-seam absence checks. Independent raw/source/process review accepted the artifacts without executing or installing them. These receipts remain scoped to this pre-rebase composition; the combined history source and installed runtime remain pending.
