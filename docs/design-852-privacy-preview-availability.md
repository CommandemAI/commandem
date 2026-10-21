---
mission_id: m-9a41596e
---

# Privacy preview availability is not launch permission

Task t-18aecf32 only. The coordinator approved this source-only Swift recovery;
first-request admission t-ab45a914 and scroll readiness t-37a01800 remain held.

## Trigger, source evidence and change

On baseline ccc112408f7eba34a5e3e29028f8c11548ce9a5e, PrivacyPreflight.fetch
returns nil after a failed command or unreadable response. The header then
falls back to the selected mode's ordinary label and explanation. That hides
a failed preview without bypassing the independent Go launch gate. Healthy
allow and block already have useful labels; they are preservation controls,
not newly discovered defects.

Availability now distinguishes checked, checking, unavailable CLI and failed
check. A missing CLI displays Privacy: Unavailable; a command/schema failure
displays Privacy: Check failed. Fixed failure explanations state that the gate
still checks when a message is sent. Raw stdout, stderr and decoder errors are
not copied into failure UI or diagnostic logs. A successful decoded decision
must be allow, require_ack or block; an unsupported decision is an unreadable
preview rather than a known block. Existing checked classification, posture,
retention and per-mode rules are preserved.

The extracted PrivacyPreflightHeader is the actual production chip, not a test
copy. It retains the native deferred menu, context settings action, styling,
busy disabling and checked-preview mode decisions. During a missing preview,
its mode menu retains the former nil-preview provider-capability fallback.
That is not consent or an allowsLaunch result. The selected mode, send path,
Go authority and server refusal policy are unchanged.

PrivacyPreviewState binds publication to project, provider, account, privacy
mode and CLI path, using literal UTF-8 identity and a fresh request ticket.
The visible projection checks that identity even before a replacement task
begins. Late A/B/A, old same-route and cancelled completions cannot publish
under the current route. This is preview publication control, not an exact
provider credential identity or first-request authorization mechanism.

## Criteria written before host execution

The preregistration and exact baseline source are retained under
orchestration/evidence/codex-archive-recovery-20261020/privacy-preview.
The author does not run a Swift compiler or claim native results.

1. Before treatment, mount the current DeferredMenu projection after a real
   synthetic executable receives exact read-only privacy evaluate arguments.
   Healthy allow and block must pass. Deliver their opposite responses to the
   unchanged expectations first: each must fail at PREVIEW_EXPECTATION.
   Those are instrument calibration failures, not production regressions.
2. Current-source nonzero command and malformed reply must fail the expected
   Check failed disclosure after actual receiving and native label observation.
   Compile/setup/missing-view errors are invalid, not semantic RED.
3. Apply the candidate and run PrivacyPreviewTests against the same receiving
   fixtures and extracted production header. Healthy, block and failure labels
   and warning colors must pass, with checking/missing CLI, content-free failure,
   unchanged menu capability/busy behavior and exact identity/ticket opposites.
4. A cancelled result cannot become a successful preview. A late request for
   another route, or an older ticket for a repeated route, cannot replace the
   current state. The value-state tests do not claim full ChatPane navigation
   or cancellation of the underlying subprocess.
5. Optional healthy.png, blocked.png and failed.png are synthetic NSView cache
   renders. They are not WindowServer or installed-app screenshots. Host review
   must view/grade them before an appearance claim. No owner content or provider
   session is used.
6. Read changed initializer/helper declarations and verify label order before
   handoff. Normal host hook, focused existing WorkModesTests and the complete
   Swift suite remain acceptance gates. Keep every failed/invalid attempt.

## Current verdict and limits

AUTHORED, NOT COMPILED OR EXECUTED. Failing-first controls, candidate tests and
optional images await the host; no RED/GREEN or visual acceptance is claimed.
The baseline native projection is a lower-layer DeferredMenu observation, not
normal pane navigation. Existing capture timeout/process behavior is unchanged;
this does not establish stronger subprocess bounds. No new retry, admission,
privacy acknowledgement, provider call, installation or restart is implemented.
Task t-18aecf32 remains pending until host acceptance.


## Later composer visibility review (2026-10-21)

Source review at `5bbddfd6`, after composer redesign `d895330ce`, changes the
mounting context described above. `CommandemChatPane.swift:569-578` hides the
Privacy pill while availability is checking, unavailable or failed. A checked
Standard preview without a warning is hidden too. The preview state model still
distinguishes those failures, but the current strip does not mount the pill
for them. The current header title is neutral; richer labels remain in its
accessibility/help data. This dated note preserves the
earlier qualification boundary; it does not turn a helper/header test into
current mounted disclosure evidence or change the independent launch gate.
