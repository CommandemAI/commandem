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

## Combined-source checkpoint after the history rebase

The preceding content, including its JSON status block, is retained as the
earlier checkpoint. Its pending delivery and old-tree qualification limits are
historical statements, not acceptance of the later combined tree. Original
four-class R1/R2 invalid runs, the failed affected350R1 run and their raw evidence
remain unchanged. The historical incident’s exact sender/callback remains
unknown.

A private rebase combined the reviewed automatic-turn changes with the current
history implementation at source commit
`494155d6146ecf560b488cb53aa5f5a1f599fe62`, over main `9a6f2362`.
Source-preservation review retained both automatic provenance and peer history
metadata: held/local projection, readiness ordering and source cache keys were
reviewed together. Existing runtime guards, exact original payload checks and
permission boundaries were preserved. The following new selected runs were
independently accepted on that coherent committed source:

| Selected cohort | Actual result | Run elapsed seconds | Scope |
| --- | --- | --- | --- |
| Cache identity opposites | 2 passed | 330.293 | Reason/replay grouping identity and peer source-revision/flag cache identity |
| Existing history replay hooks | 12 passed | 5.210 | Nil-process ready sealing, owned-held/local projection and malformed/privacy/identity/revocation opposites |
| Eleven-method receiver sample | 11 passed | 36.432 | Existing private receiver and state predicates on the merged source |
| Four-class matching | 37 passed | 137.684 | Exact runtime predicates and four fresh row/document light/dark component captures |
| Affected regression | 350 passed | 36.163 | The unchanged selected affected cohort |

There were no failures or skips in these accepted cohorts. Counts are per cohort
and can overlap. The elapsed values are observed run durations, including build
work where present; they are not product-latency measurements. Root and an
independent reviewer inspected all four new original component images. The
37-method build criterion retained ordinary build completion plus the current
source-bound XCTest artifact observed after the accepted eleven-method sample,
without forcing a fresh compile.

History hooks run before that eleven-method artifact observation, so their
separate build does not substitute for or invalidate the later artifact binding.
Their private suites and journal override are installed before controller
construction; source UUIDs and fake executable files are owned fixture inputs.
They exercise existing controller replay/projection paths without launching a
provider or a normal App session. They do not establish continuous viewport
paging, physical scrolling or live vendor history behavior.

**Private-source Release checkpoint:** the actual six-phase gate for
`494155d6146ecf560b488cb53aa5f5a1f599fe62` completed and was independently
accepted. Debug and Release ordinary builds exited 0. The compiled driver-leak
negative exited 2 at the canonical namespace gate and 1 at the four-seam gate;
both actual Release checks exited 0. The phase exit sequence was
`0, 0, 2, 1, 0, 0`. These are bounded artifact namespace and defined-symbol
checks, including the delivered negative controls; they do not execute the built
App or certify private scenario behavior by themselves. Each original process
group joined naturally and was absent afterward; escaped descendants remain
outside the observer's coverage.

This acceptance belongs to the private source **494 only**. Main advanced after
its rebase base, and the coordinator's final Jump and NeedsYou revisions are
still pending. A future merged source, its artifacts, handbook pins and delivery
remain **UNQUALIFIED** until their own reviewed source identity and actual gates.
No private494 receipt can be substituted for that later acceptance.

The full Swift suite remains **UNQUALIFIED** under the standing focused-plus-
affected exception for the independently recorded SharedWindowReuse/AppKit
window-identity blocker. These selected source/component checks do not certify a
live provider, mounted whole-window behavior, installed runtime, OS containment
or the historical incident’s exact trigger. Installation and the ordinary push
remain pending until their own actual delivery receipts. The disconnected-EOF
follow-up remains pending and the broad Mission remains active.

```json
{
  "checkpoint": "combined_committed_source_494155d6146ecf560b488cb53aa5f5a1f599fe62",
  "cache_two": "2 passed; independently accepted",
  "history_hooks": "12 passed; independently accepted",
  "eleven_method_sample": "11 passed; independently accepted",
  "matching_four_classes": "37 passed; independently accepted",
  "fresh_component_originals": "four originals accepted by root and independent review",
  "affected_cohort": "350 passed; independently accepted",
  "release_six_phase": "PRIVATE494 accepted: phase exits 0,0,2,1,0,0; artifact/source scope only",
  "release_result_sha256": "e9c6626fcf9a060dea3202b13c17fe46d1adbe94ca7e0e60d449e74fb5a8484d",
  "release_independent_review_sha256": "451fbb676e12dac706dbb03ab393e1c082ce479e6be244c7e050e9b2a04f1368",
  "future_final_merged_source": "UNQUALIFIED; coordinator final SHA and new acceptance pending",
  "full_swift_suite": "UNQUALIFIED; standing SharedWindowReuse focused-plus-affected exception",
  "installation": "PENDING actual delivery receipt",
  "ordinary_push": "PENDING actual full-Go/remote receipt",
  "historical_sender_callback": "UNKNOWN",
  "original_negative_runs": "retained without regrade"
}
```

## Final-main rebase checkpoint — selected source and Release accepted

This is a separate checkpoint on private source
`6d2ad861c56c9c219af189f387ad975955aa47d9`, rebased over the coordinator's
released main `c5df208bc9735784749828ad69efcf5d94224ded`. The preceding private494
checkpoint and all original negative or invalid runs remain historical evidence;
none is substituted for acceptance of this later source.

Independent source review found the full peer tree outside the nineteen owned
paths unchanged, all owned added/removed lines preserved, and an exact
identity-aware roadmap union. The final selected cohorts are 50 matching methods
and 413 affected methods. The latter retains the original 350, two later-result
error/quota guards, sixty notice controls and the real-pane jump-pill control.
The cohorts are disjoint. All eleven legacy method bodies remain byte-exact;
their categorical criteria must also pass across the two actual cohort logs.

The actual matching run passed all 50 methods in 323.826 seconds, including
ordinary build completion and the existing payload, overflow, cancellation,
manual-opposite and capture predicates. A fresh test compile was observed; it
was not forced. Its current XCTest artifact was captured after the passing
checks in the same FIFO turn. The artifact receipt precedes final RESULT and
binds its exact anticipated JSON hash. This is the prospectively reviewed new
initial-build criterion, not the older eleven-before-thirty-seven prerequisite.
The root reviewer inspected all four new original light/dark row/document images.
Independent raw/source review and original-pixel review accepted this current
matching result, and the root accepted the corresponding four-original
aggregate. Runtime capture completeness alone was not used to accept pixels.

The actual affected run passed all 413 methods in 37.940 seconds with no
failures or skips. The retained legacy-eleven grader accepted all eleven exact
methods across the two disjoint actual cohorts: 22 start/pass case records,
completed/idle cases at generation one with zero frames, in-flight retry at
generation two with two frames and no-seed retry true, and exactly one
cancelled-zero/ready-two-frame witness. No assertion error or malformed fact
was accepted. The independent affected review confirmed the exact IDs and all
of those criteria.

The current-source Release gate was also independently accepted. Ordinary
Debug and Release builds exited 0 (5.525 and 256.679 seconds). The compiled
leaking control exited 2 at the canonical namespace gate and 1 at the four-seam
gate; the corresponding actual Release gates both exited 0. The six-phase exit
sequence was `0, 0, 2, 1, 0, 0`. Original process groups joined naturally and were
absent afterward; escaped descendants remain outside the observer's coverage.
These are bounded source/artifact namespace and defined-symbol checks, not
execution of the installed App.

**Still pending:** installation and the ordinary full-Go push require their own
actual delivery receipts. Selected cohort and build durations above are observed
run times, not product-latency measurements. This checkpoint qualifies source
`6d2ad861c56c9c219af189f387ad975955aa47d9`; any later runtime composition needs its
own source-preservation and applicable validation proof. Pure docs/roadmap
followthrough must retain the verified runtime bytes and does not itself prove
delivery.

The full Swift suite remains **UNQUALIFIED** under the standing focused-plus-
affected SharedWindowReuse/AppKit exception. Selected component/source checks do
not certify a live provider, physical input, whole-window behavior, installed
runtime or OS containment. The historical sender/callback remains **UNKNOWN**.
Disconnected EOF follow-up `t-cdfb1039` remains pending and the broad Mission
remains active.

```json
{
  "checkpoint": "final_main_rebased_source_6d2ad861c56c9c219af189f387ad975955aa47d9",
  "source_base": "c5df208bc9735784749828ad69efcf5d94224ded",
  "matching50": "ACTUAL 50 PASS, 0 failures/skips; independently accepted with four originals",
  "matching_elapsed_s": 323.8258109580056,
  "matching_result_sha256": "7ff954f357e1dd79bdce598ec0e8169d295ffa1e0e99d10bdd620f2823da74ac",
  "matching_compiled_artifact_receipt_sha256": "899ed1bcd975b3368dffa6bd359c32b08847e83c3cf32b591f30b48a96a28afd",
  "matching_compiled_artifact_sha256": "28d536316bec3fb5b2b4fd462604b82640573d64b6097f499e67ad609b5a8c7a",
  "root_four_original_visual_review_sha256": "0d2d9f6163b8745c40740ce6f560f7a290354e88c69f9e457f89018e9b5c8494",
  "independent_matching_acceptance": "accepted; actual b68ebed4 and root aggregate408693b3",
  "affected413": "ACTUAL 413 PASS, 0 failures/skips; independently accepted",
  "all_old11_criteria_across_actual_cohorts": "accepted: exact11 IDs/22 case rows, 0/0/2 overflow and cancel0/ready2 facts",
  "release_six_phase": "ACTUAL independent PASS; phase exits0,0,2,1,0,0",
  "installation": "PENDING actual delivery receipt",
  "ordinary_full_go_push": "PENDING actual full-Go and remote receipt",
  "full_swift_suite": "UNQUALIFIED; standing SharedWindowReuse focused-plus-affected exception",
  "historical_sender_callback": "UNKNOWN",
  "original_negative_runs": "retained without regrade",
  "disconnected_EOF_followup": "PENDING t-cdfb1039",
  "matching_independent_review_sha256": "b68ebed40d4d08ff6f1aecc1b33f9e9af4099d0bc8352a9e776f4d3d24309853",
  "matching_visual_acceptance_sha256": "408693b3085bed30cedad2a6c80d12fa9a36c98d11013c83bb906dd21aebe57d",
  "affected_elapsed_s": 37.94009404099779,
  "affected_result_sha256": "99b031d40365252468b7a12eaa84aaa8b3ff0dcbaea007d957d987f3133012df",
  "affected_independent_review_sha256": "e2aaed77dd7b887c937ba764f8351311a48e92001d23424c4af1b25fccda239a",
  "release_result_sha256": "03d774c74d857173e66e22c0a8f1d2792f381d1ebc4112fb8d90af11da190e19",
  "release_independent_review_sha256": "b41b9941ecb4ae527d053f7d18beb276ca3e281d9527e7f6b6c528d4657e1e5e"
}
```


## Disconnected send after natural EOF — source checkpoint, 2026-10-29

Follow-up `t-cdfb1039` sampled the discrepancy retained above. A real synthetic
receiver reached hello/ready, received no input and exited naturally; its
`Process` was reaped before an ordinary owner send. The untreated target retained
that exited object and one queued request. No second receiver became ready. The
explicit-stop opposite delivered the exact unlabelled payload once, and both
existing disconnected-send controls passed. Independent raw review qualified
this sole named semantic RED; earlier inconclusive EOF runs and fixture refusals
remain preserved.

The mechanism is the mismatch between the disconnected-send branch accepting an
exited proxy and `start()` requiring `process == nil`. Before that branch queues
its next request, it now retires the exited proxy's ledger binding, lifecycle,
pipes, reader and fallback task. Existing `start()` creates the next generation.
The helper does not call Stop, signal a process, create an automatic prompt or
clear held work, reason metadata or turn evidence. The named-delivery refusal
still precedes this cleanup, and composer send eligibility is unchanged.

The unchanged four-method matching sample passed: both receiver pairs joined
naturally, each replacement resumed the same synthetic session, the payload
arrived exactly once without an automatic label, and the quiet tail added no
frame. The 172 disjoint affected methods also passed, covering lifecycle and
ledger races, superseded starts, named delivery, privacy, held reasons and queue
behavior. The fake `roles --json` returned an empty object and exercised the
existing fallback. These results qualify this private stdio path; configured
tier decisions and live providers remain untested.

Evidence is retained in
`O/evidence/codex-disconnected-eof-20261029/{baseline-r1,matching-r1,affected-r1}`.
Native baseline/matching/affected receipts record natural exits 1/0/0, joined
original process groups and no remaining original group. Baseline and matching
independent reviews are `2bf6d4b0` and `e7968791`. The affected independent review
is `d6ef1b49`. Existing test assertions
and all earlier negative records remain unchanged.

This checkpoint precedes final-main reconciliation, current Debug/Release
artifact checks, App installation and the ordinary full-Go push; each requires
its own actual receipt. Full Swift remains **UNQUALIFIED** under the standing
SharedWindowReuse/AppKit focused-plus-affected exception. The historical
sender/callback remains **UNKNOWN**. No owner App action, paid provider turn,
physical-input, whole-window or OS-containment result is claimed.


## Disconnected EOF — current artifact qualification, 2026-10-29

After the source checkpoint, the private workbench rebased cleanly to
`414ac51316325de3f51c37b29fc005c28a670c48`. Independent source reconciliation
retained the actual four-method matching and 172-method affected results at
their tested `3dba8747` source. It verified 515 unchanged protected paths and
classified all 115 changed paths. The shared renderer file changed; its
exercised timestamp and row-helper declarations remained byte-identical. No
new mounted-transcript or whole-file identity claim follows from that review.

The fresh ordinary Debug and Release builds of the reconciled tree completed,
and both official artifact inspections passed with Debug positive witnesses
and Release absence checks. All four bounded phases exited naturally with
status zero, joined their original process groups, and retained unchanged
workbench source/index/modes and primary guide bytes/modes. The primary
staged diff remained empty. Current executable hashes are
recorded in `O/evidence/codex-disconnected-eof-20261029/artifacts-current-r1`.
Its independent actual review is `96fab88c`. The prior compiled
namespace/defined-symbol and four-seam leak negatives remain retained by exact
instrument and guard identity; they were not rerun.

This records current artifact qualification only. App installation and the
ordinary full-Go push remain pending their own actual receipts. The native
cohorts were not rerun after rebase; full Swift remains **UNQUALIFIED** under
the standing SharedWindowReuse/AppKit exception. The historical sender/callback
remains **UNKNOWN**. No live provider, owner App action or whole-window result
is claimed.

## Delivery closure for the accepted automatic-turn and disconnected-EOF units

The preceding sections retain their original checkpoint scope and pending
statements. Later actual receipts close delivery for those units: the automatic-
turn unit was installed and pushed at `262568938fb7df91d123e1b6b24b4298d2345a14`,
and the disconnected-EOF follow-up at
`33dcae2193ce127d7c252c1f05974991455950ea`. Each has a separately accepted
standard PRIMARY App install, ordinary full-Go push and point-in-time
main/origin/live equality. Evidence is retained in the respective
`O/evidence/codex-automatic-turn-audit-20261028/FINAL_DELIVERY.json` and
`O/evidence/codex-disconnected-eof-20261029/FINAL_DELIVERY.json`; their referenced
actual receipts were checked without rerunning product or delivery operations.

Those later delivery receipts do not regrade any earlier failed or invalid run,
change the tested source attribution of the 50+413 or 4+172 native cohorts, or
qualify a later runtime composition. The full Swift suite remains **UNQUALIFIED**
under the standing SharedWindowReuse/AppKit focused-plus-affected exception.
The historical sender/callback remains **UNKNOWN**. Neither unit restarted the
owner App or used a live provider turn. The existing CLI was preserved; the EOF
receipt expressly leaves historical modified-tree CLI provenance unqualified
and makes no aggregate `make verify-install` claim. The broad Mission remains
active; old-owner automatic-intent recovery remains a separate explicit decision.


## Specific-session fallback lifetime — matched source qualification, 2026-10-29

Follow-up `t-5c71da7c` qualified the delayed retry named in the original sender
inventory. The actual untreated receiver sample reproduced both stale edges:
the outer callback stopped an already ready replacement and launched captured
old arguments; the inner callback restarted the old session after an explicit
owner Stop. Only the two target methods failed, with eight named assertions.
Both same-generation healthy opposites passed: a transient retry recovered
the requested session, and repeated empty resume degraded without a third
launch or a manufactured prompt. Independent raw review verified all ten
receivers rather than inferring delivery from source or telemetry alone.

Each callback now checks its owning generation before acting. The outer
callback captures the failed hello's generation before its delay; after its
own Stop, the inner callback captures that new generation and also passes it
to the existing guarded start API. This preserves normal once-only retry and
degradation while respecting a later owner Stop or replacement. Delays, start
arguments, privacy ordering, held input and composer eligibility are unchanged.

The unchanged four-method sample passed, with seven actual receivers and no
assertions or invalid cases. The 65 disjoint existing affected methods also
passed, including prior EOF delivery, lifecycle, continuity, privacy and named
delivery assertions. These source results use candidate runtime `04967a0c`
and test bytes `09ddcb2c` over base `e1707160`; full source and modes were frozen
through the runs. Wrapper processes exited naturally and their original groups
were absent afterward. Individual receiver receipts distinguish production
Stop/pipe closure from finite natural completion; they are not all signal-free.

Evidence is retained in `O/evidence/codex-resume-fallback-20261029`. Independent
actual baseline, matching and affected reviews are `5094966d`, `c8a242cb` and
`b14df25c`. Original source-only fixture/grader refusals and all earlier negative
runs remain preserved. This checkpoint precedes fresh-main reconciliation,
Release checks and delivery. Full Swift remains **UNQUALIFIED** under the standing
WindowReuse exception; the historical incident callback remains **UNKNOWN**.
No live provider, owner App, physical input or whole-window result is claimed.


## Specific-session fallback lifetime — current artifact checkpoint, 2026-10-29

The normal source checkpoint `17e4ce8a345345eedd0c86963ab232099235fc42` passed
all applicable hooks and preserved the qualified source bytes and modes. Its
independent actual review is `565a8a99`. The unit then rebased to
`9536b87546632783652f5eb888d419c178b4a1b8`. Independent source reconciliation
`92b82597fca7db7efb8b0284fa65516a8570ebe9d9a1cdad748b00bc90e30246` classified the complete intervening
delta and retained the four matching and 65 disjoint affected results at their
original tested source; those native methods were not rerun after rebase.

Fresh ordinary Debug and Release builds of the reconciled composition passed,
as did the canonical namespace/defined-symbol and exact four-seam artifact
checks. All four bounded phases exited naturally with status zero, joined
their original process groups and observed ESRCH afterward. Workbench source,
index, modes and holder, plus primary guide bytes/modes and logical index,
remained unchanged. Actual artifact hashes and raw receipts are retained in
`O/evidence/codex-resume-fallback-20261029/artifacts-current-r1`; the
independent actual review is `9defa32fd9a9edb7c26d7283f08cd21d1641f66b06d88ef21e2484d345f2a275`.

The earlier compiled leak negatives remain retained by exact checker, guard
and effective instrument identity. The Makefile's separately reviewed change
affects only the uninvoked soak-preflight recipe; canonical declaration and
all surrounding global bytes remain identical. This preserves those prior
negative results without rerunning or regrading them and makes no whole-
Makefile identity claim. Original fixture/grader refusals and all earlier
failed or invalid runs remain preserved.

This records the current artifact checkpoint. The source qualification above
retains its original scope; standard PRIMARY App installation and the ordinary
full-Go push remain pending as of this checkpoint. Later external delivery
receipts must close each independently. Full Swift remains **UNQUALIFIED**
under the standing WindowReuse/AppKit focused-plus-affected exception. The
historical incident callback remains **UNKNOWN**. No live provider turn,
owner App restart/adoption, physical input, whole-window or aggregate
`make verify-install` result is claimed. The broad Mission remains active;
old-owner automatic-intent recovery stays a separate explicit decision.
