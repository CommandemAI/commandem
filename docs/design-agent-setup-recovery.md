---
mission_id: m-47844c23
---

# Agent setup and sign-in recovery

The owner could not recover the coordinator's expired Claude OAuth session
because sign-in was hidden under `/` → Model & reasoning → Account & sign-in.
The owner also requested a coherent first-time agent setup process.

The initial source inspection confirmed the navigation gap: the app already
had a native account dialog and a Go-owned setup inventory, but lacked a
dedicated first-use agent flow.
The setup flow is implemented in the isolated auth workbench. This record
keeps the design, source audit and qualification evidence separate from final
delivery. The separate Operation A1 work remains frozen.

## One setup destination

Use the same **Set up agent** destination from the selected Profile menu,
Agents & Models settings, an unconfigured first-chat surface, and error
recovery. Keep the current native provider sign-in process. Opening or
dismissing setup must not install a CLI, sign in, switch Profiles, restart a
chat, send a message, drain a queue, or retry a failed request.

Show a short progressive checklist:

1. Choose the agent.
2. Check its CLI. If missing, show reviewed installation instructions and an
   explicit Check again action.
3. Choose the inherited default or a named Profile before sign-in.
4. If sign-in is needed, start the provider's native sign-in explicitly.
5. Check the selected Profile where the provider supports a free check.
6. Choose a model or the documented provider default, then return to chat.

Applying a Profile to the current chat/project is a separate explicit action.
Setting a global default requires its own explicit action. Later/dismissal
remains available. A setup preference is not evidence that authentication works.

## Honest readiness

| Observation | Presentation and next action |
| --- | --- |
| CLI missing | Installation instructions; Check again |
| CLI availability unknown | Explain the unavailable check; never claim the CLI is missing |
| Account not checked or check failed/timed out | Not checked or Check unavailable; explicit check |
| Proven signed out | Sign in to the selected agent/Profile |
| Proven expired authentication | Sign in again to the failed Profile; preserve the occurrence and unsent work |
| Profile attribution unknown | Choose a Profile; never substitute the global/default Profile |
| Native account check succeeds | Account check passed; do not promise a future model call will succeed |
| Model catalog missing | Explain the catalog gap separately from sign-in |

Claude/Codex support their existing native status checks. Claude's built-in
model choices are not an entitlement-discovery result. Gemini configuration is
not a verified connection and has no noninteractive account-status probe.
Antigravity retains its existing flow without invented isolated CLI Profiles.
API providers and Local/Apple route to their existing setup surfaces; do not
offer subscription OAuth for them. A test completion that spends quota must
remain an explicitly disclosed action.

The Go setup inventory is the readiness authority for its supported registered
agent Profiles. Pair it with dependency observations and the existing setup
surfaces for omitted providers; a missing inventory row proves neither missing
CLI nor signed-out status. Render its closed state, reason, provider, Profile
and evidence fields. Do not infer signed-out status
from a missing named Profile, unknown probe, timeout, or an expired catalog.
Never execute a returned `fix` string as shell code. In particular,
`commandem clis --install` installs the scheduled health check, not an agent CLI.

## Profile and occurrence isolation

Presentation captures the currently selected provider, active Profile and CLI
path. The first neutral setup entry manages that selected Profile; it cannot
claim attribution to a past failed occurrence. Authentication-specific recovery
must instead bind the failure's proven provider/Profile. A pending Profile
switch is not the failed running Profile. Stale menu actions must not open
sign-in for a newly selected provider/Profile.

Account checks capture `(provider, Profile, generation)` before awaiting.
Changing or dismissing the target invalidates prior results. A late check for
A must not mark B connected, change B's catalog, or trigger a refresh for B.
Sign-in success is confirmed only by the supported explicit check, not merely
by closing a terminal. Cancellation and failure remain unconfirmed.

Known authentication failures should offer **Sign in again** next to the
failure. Unknown errors can offer the neutral **Agent setup** destination
without claiming authentication caused them. Reuse Go's existing
authentication classification and Profile attribution instead of introducing
a second broad native text classifier. Any new typed wire metadata is a
separate reviewed slice with contract regeneration.

Recovery does not automatically resend. The existing ordinary-error
`advanceQueue()` behavior needs a failing-first fixture before any auth-specific
change; a draft getter alone cannot establish no queue dispatch. No new queue,
credential store, grant, permission override, or authentication backend belongs
in this work.

## Reviewable implementation order

1. Direct setup/sign-in entry from Profile selection and a neutral **Agent
   setup** entry in generic error recovery, using the existing account dialog
   and an immutable presentation target. Preserve the existing separate
   Reconnect action. This unit adds no authentication classifier, readiness
   inventory, queue behavior, or first-use wizard.
2. A small injectable account-state controller. First reproduce late A-check
   publication after switching to B, then fix only that mechanism.
3. Reusable first-use setup presentation backed by existing dependency/setup
   observations, with explicit actions and provider-specific limits.
4. Typed authentication recovery where required, with retained message/draft
   identity and no implicit send/reconnect semantics.

Tests must distinguish missing CLI, signed out, unknown, expired authentication,
wrong Profile, cancellation, healthy return and unsupported checks. Use private
preferences, fake runners and launch/send witnesses; do not read credentials
or spend provider quota. Mount actual entry controls and review synthetic
first-use/recovery screenshots. A native build and normal commit gate remain
required before acceptance. All source-found asynchronous and queue concerns
above are hypotheses until a discriminating control reproduces them.
Pair proven-missing versus unknown CLI, Gemini configured versus verified,
stale A versus current B results, and healthy versus cancelled/failed return.
Every return case must witness zero automatic sends/retries and unchanged
draft/attachments.

## Implementation evidence and remaining acceptance — 2026-10-23

This addendum supersedes the introduction's statement that native implementation has not started and the earlier acceptance proposals' pending or stale-result-fix narrative. The setup destination and entry points are implemented; qualification and delivery are separate. The Mission remains **now**, and no installation or shipping completion is claimed. These results bind to their recorded source freezes; final source, commit-gate and delivery receipts must be appended before closing the Mission. Operation A1 remains separately frozen.

The owner could not find native sign-in during an expired Claude OAuth session. An eight-method native-menu baseline reproduced six missing direct-entry failures for Claude/Codex/Gemini at compact/wide widths while two healthy controls passed. The implementation adds the direct **Account & sign-in…** action to the selected Profile group and a neutral **Agent setup…** action beside generic Reconnect, plus **Set up agent…** in Settings Profiles and a first-chat **Set up agent / Later** invitation. The immutable selected provider/Profile target is distinct from a pending switch and does not attribute a generic error to an earlier failed occurrence. Opening setup changes no routing preference and starts no sign-in, model request, send or automatic retry. Opening the existing Account dialog can refresh local Profile/catalog metadata; **Start sign-in**, checks and any disclosed API test remain separate explicit actions. “Nothing runs on open” is not an accepted claim.

The chronological observation defect was reproduced before treatment: 15 controller controls yielded 13 passes and two intended failures. Older dependency evidence could leave CLI missing after a newer native account pass, and a newer proven missing executable could leave an older account pass current. The treatment retains raw observations, presents the latest admitted CLI evidence and retires the obsolete account pass without calling it signed out. The 17 matching controller controls pass, including unknown evidence preserving prior account evidence and later CLI availability not restoring a retired account pass. Parser/view controls keep missing, unknown, signed out, authentication failure and Gemini configuration-only evidence distinct. A nil Commandem path explains unavailable checks and does not assert that the agent executable is missing.

The hypothesized existing ProviderAccountView stale-result defect was **not reproduced**. R3–R6 were invalid observers, including missing AX environment/public nonprotocol getters, selectable-text observation and forced-teardown-layout problems. With the fixture repaired, R7's healthy current-A control and held A→default-B outcome both passed through the actual Check button. The healthy opposite saw the injected canary; after B selection/release the stale control excluded it. This refutes the preregistered displayed-stale-result hypothesis for that bounded Claude schedule. No publication guard was added. It does not prove general race freedom, other schedules, Codex catalog completion, real sign-in or provider readiness.

The focused final run completed naturally with 82 exact identities: **81 PASS, one explicit opt-in SKIP, zero FAIL**. Its finite controls include controller17, observation12, view5, entry8, card2 and native account-dialog2, alongside existing controls. The actual card tests qualify inert mounting, separate callbacks and readable/reachable native labels/actions at admitted 360- and 900-point hosts; they do not establish every width or localization. A separate full ChatPaneView Profile→setup→Done method passed once against its exact freeze. It delivered the native direct menu action and actual attached sheet/title/Done, preserved synthetic unsent draft, generation/owner, empty transcript/pending state and observed terminal registrations. The earlier no-journal assumption was refuted: the draft legitimately triggers the existing local prompt-quality lifecycle. The corrected fixture waits for that completed initial pair, then requires unchanged journal bytes through opening, Done and teardown. This is one nil-CLI offscreen nonkey in-process scenario, not real expired-OAuth recovery or installed-app acceptance.

The first broader run exposed an actual compatibility regression introduced by the new Profile-group separator: the existing contiguous-group parser stopped before the inherited default row, producing six original Profile failures and one Compact failure. The narrow treatment removed only that new separator. Original tests and expectations were retained; the matching current Profile8 controls passed. This correction does not erase the recorded seven failures or establish whole-suite success.

The canonical monolithic run was explicitly terminated after 2,144 completed methods: **2,092 PASS, 13 FAIL, 39 SKIP**. It is a partial signaled run, not a full-suite pass. SwiftPM had detached its owned XCTest process; root separately verified that process's identity, sent TERM and recorded absent/zombie closure. Runner-group absence alone was insufficient. A bounded candidate sample subsequently recorded 41 PASS/5 FAIL and preserved the same five named scroll-anchor failures. An exact unchanged-main comparison at `ffc3e5444f5a8d4612999725e3cad892c79231b3` ran 26 original methods: **21 PASS, the same five anchor methods FAIL**; all source bytes were admitted from that commit and the candidate transaction was restored exactly. That demonstrates the auth edits are unnecessary for those failures under the admitted selected-class harness. Different process ordering/context and slightly different residuals prevent a blanket geometry-equivalence, universal animation-cause or all-regressions-excluded claim. The original monolithic failures/stall remain retained.

The separate static process exited zero with unchanged source/binary/resources and 388 recorded PNG hashes. Independent original-pixel review accepted `26f-agent-setup.png` (640×720) and `26g-agent-setup-first-chat.png` (360×180) for the recorded readability/layout criteria. The model-choice container reaches the bottom crop boundary, so lower padding/scroll extent is not proven. These are synthetic standalone surfaces; static acceptance does not prove actual entry delivery, authentication or runtime inertness.

Whole LiveSnapshot remains **not accepted**: actual captures lacked compositor content and fell below the unchanged .80 completeness floor, and the Settings journey failed its actual unique-entry observer before press. Focused Settings R1/R2 likewise remain instrument INVALID: no entry press, attached sheet, Done or qualifying capture was reached. R2's complete 276-node census had 12 AXButton roles and zero native NSButtons, refuting a native-title-only correction for that census; the stored `agents` tab does not itself prove the expected pane rendered. The Settings-only AX environment experiment did not demonstrate expected-target delivery and was withdrawn, without removing the production setup entry. R3 is pending at this addendum's cutoff; its failure-only per-channel/attributed-text census and exact-owned-window capture cannot convert a failed entry lookup into acceptance. No full-live pass or unrelated existing-window gate waiver is claimed.

Canonical-domain preferences isolation was also disproved: the owned UUID probe value written under private HOME was visible from real HOME. Cleanup of that exact owned key was verified in both scopes, and canonical-domain reuse was refused. Private UUID suites and admitted application paths are used instead; system/framework temporary-directory isolation is not claimed. No real credentials, provider account authentication, model entitlement or paid request was exercised by these synthetic controls.

Remaining acceptance: append the actual R3 verdict and any justified observer successor, final source/binary binding and selected required-check results; preserve all original failures and controls; review/adopt source-bound documentation pins after the runtime commit/rebase; then perform the one authorized standard delivery and installed app/CLI identity/process checks. Until those receipts exist, the work is implemented and materially qualified, with explicit remaining gates, not shipped.

Evidence is retained under the private setup-recovery study root: `setup-final-independent-grade`, `focused-final-r2`, `presentation-hint-matching-r6`, `provider-dialog-r7-review`, `profile-group-compatibility-r1`, `isolated-sample-r1`, `unchanged-base-scroll-r1` and its run, `full-suite-r1`, `pixel-review-static-r1`, `settings-observer-diagnostic-r2`, `settings-channel-diagnostic-r3`, `runtime-shipping-static-review-r1` and `prefs-isolation-debug-r1`. Older invalid/RED runs and superseded hypotheses remain part of that chain.

### Current capture and regression qualification

The later selected run completed 98 exact methods: 97 passed and one added capture-only Profile AX admission failed. The actual native menu action, attached title and pre-capture draft/session/journal checks had passed. A warm observer then captured the exact attached sheet with native-window opacity 1.0 but measured zero selector/raw Profile identifiers across its 37-node AX tree. Independent review of that same original image clearly saw `Selected Profile: default`. This convicts a missing observation channel, not a wrong product selection. The added AX guard and its diagnostics are retained externally, not silently counted as a pass.

The succeeding capture variant records the expected Profile as fixture intent and requires separate original-pixel review. Its actual menu-to-sheet-to-Done method passed with unchanged original draft, generation, owner, pending state, terminal and completed-hint-journal assertions. The final original 540-by-620 image passed root and independent review, including the exact selected Profile, readable current actions and no overlap; its shared completeness fraction is 1.0. The lower Account copy and Models section extend outside that initial scroll viewport. These are 97 earlier core passes plus a later one-method pass, not a single 98-method green run.

The shipping live harness scripts Settings presentation through a fixed request enabled only during LiveSnapshot. The real Settings button and scripted state call the same immutable-target helper. No Settings button press is claimed. Exact parent, attached title, Done, other-parent rejection and the unchanged .80 capture floor remain; expected Profile identity requires review of the new run's original image. Whole-live results, normal commit gates, complete final inventory and delivery are still pending at this cutoff.


### Final Settings capture observation

The R3 scripted request reached a different Settings parent and was rejected.
The successor binds the request to the exact native parent window and retires
its observer on dismantle. Its build and five copy/reset smoke methods pass.
The R4 private Live run then delivered that exact parent's attached sheet,
recorded the expected immutable Claude/default selection, captured the original
540-by-564 image at the observed 1.0 completeness fraction under the unchanged .80 floor, and dismissed it
through actual Done. Root reviewed the original: the selected Profile and
current actions are legible, with a visible scroll region; the lower checklist
is outside the initial viewport. This is scripted Settings state plus actual
sheet/Done delivery, not a Settings button press or real sign-in.

The complete Live run still exits one: ten legacy captures fall below the
unchanged .80 floor, and two dependency-probe attempts are refused by the inert
CLI. The specific `deps` decode logs occur during the later System tab capture;
source traces that existing section's appearance task to CommandemDeps.fetch.
The setup controller has no on-open task, and its check is an explicit button
action. Witness records omit timestamps, so the exact dependency invocations
are not directly time-correlated. No whole-live inertness or all-capture pass
is claimed. The synthetic fixture blocks provider/sign-in/model operations;
no real account request was made. Source, binary and resources remain exact,
the fixture stream closes, and the installed owner's PID/birth set survives.


### Complete compiled-inventory accounting

The final unfiltered compiled listing contains 4,480 methods in 608 classes
across all four modules. A fresh 11-process calibration ran 46 method
invocations with no failures or skips; source and compiled binary were exact.
The six diagnostic methods that had failed earlier all passed in that new
sample. That does not identify or repair the earlier shared-process cause.

The separately bounded class-isolated run produced all 614 planned child
receipts (608 inventory classes plus six diagnostic duplicates). Main inventory
results were **4,405 PASS, 73 explicit SKIP, one FAIL and one incomplete method**.
All source and binary inputs remained exact. This is not a full-suite pass,
and it does not replace the interrupted canonical monolithic result.

The failing companion-news draft scenario exceeded its unchanged 30-second
scenario budget, finished its owned task and reported an instrument timing
failure after 60.872 seconds. Its first OCR caption and actual field-opening
controls succeeded; no later draft-loss outcome was established. The other two
methods passed. Its fixture sources are unchanged from main and mount Roadmap
views, not the new auth/setup views. The slow phase remains unconvicted; no
News assertions, deadline or production code was changed to conceal it.

The incomplete SnapshotTests method reached the runner's 180-second child
bound and its verified owned test/app processes were terminated, with no
observed survivor. The previously accepted static renderer's 388 original PNG
writes span 220.538 seconds (launch to last PNG 222.313 seconds), exceeding
that selected-class budget. A separate prospective 600-second unchanged-test
check is required; this budget correction cannot turn the original missing
terminal or signal into a pass.

The separate unchanged SnapshotTests check completed naturally with one PASS
in 227.041 seconds, exact test/app binaries and source, and no signal or
observed survivor. Its original assertions require 171 named PNGs above the
size floor plus three health text artifacts; they do not independently certify
every pixel. Combining only that previously missing terminal with the
original inventory accounts for all 4,480 unique methods: **4,406 PASS,
73 SKIP, one retained News FAIL**. No original skip/failure is replaced, and
this is not one green full run. The required real focused-hook control also
passes: the tiny passing fixture, deliberately broken RenderStorm test and
restored passing fixture were exercised through the normal selector. Its
nested synthetic hook constructs its own minimal environment; descendant-wide
HOME/TMP isolation is not claimed. Final normal commit and delivery remain.


### Normal commit and reviewed handbook closure

The normal runtime commit `6c5a390e` passed all applicable hooks, including the focused Swift gate, in 1153.460 seconds. A clean rebase onto `ffc3e544` produced `8ed85cba`; committed-object verification proved all qualified owned source bytes and every foreign main-branch file preserved. The reviewed handbook now binds that committed ancestor, adds six setup/account contracts and one Settings declaration, and preserves all original 197 reviewed keys, 336 existing surfaces and media bytes. Freshness, reference inventory/quality/search, site and package gates passed. These results do not erase the recorded News timeout or make the whole Live run green. One normal land, app/CLI install, verification and push remain pending.


### Delivered build and final verification

The source and reviewed handbook landed and were pushed at `4f2d63752`. One
standard app plus universal CLI installation completed naturally in 1057.130
seconds, without stopping or relaunching the owner's running app. Canonical
verification passed ARM64 component checks, installed/package byte identity,
deep/strict signatures, persistent signing requirements and CLI version. Both
CLI slices report the full source revision `4f2d63752` with modified=true from
the three preserved foreign guide files. The original running-app PID/birth
and guide bytes/modes survived; this does not mean the running image has
loaded the delivered UI. Relaunch once to load it, then explicitly sign in or
check the selected Profile through the new setup entry. No real sign-in,
model request or credential rotation was performed.

The private phase runner inherited umask 077 into the installer. A later
comparison against the same-role preflight convicted restrictive artifact
modes despite intact bytes/signatures. A bounded, independently reviewed
repair restored exactly 265 recorded modes across the two bundles and CLI;
all 268 manifest entries were admitted and rechecked, with three helper
entries unchanged. The two known symlinks were handled without following
them. No contents were rewritten and no second build/install occurred.
Canonical verification and a fresh whole-artifact/source/owner postcheck
passed after the repair. The original incomplete permission qualification
and its correction remain in the evidence.

The first normal push transported successfully but its fixed PATH omitted
the pre-push framework, so it was not a full-Go pass. An explicit normal
pre-push run then failed: inherited umask 077 neutralized permission fixtures,
missing physical TMPDIR invalidated temp/admission fixtures, and the
reference inventory still expected 547 identities after the new Settings
entry made 548. Four controlled environment arms discriminated the mask and
temp mechanisms. The 43 failed roots plus four healthy opposites then passed
(104 unique terminal identities). The corrected configured full Go pre-push
stage completed naturally in 935.127 seconds with its normal all-packages
command and unchanged source. Its success output suppresses individual test
counts; no uncached-all or invented test total is claimed. Subsequent normal
Git/Go phases use umask 022, a physical owned TMPDIR and the framework on PATH.
Only the two expected inventory constants changed: the new identity is the
Settings setup declaration; every original 547 identity, order, multiplicity,
assertion and mutation control is preserved.

This final test/docs/roadmap commit is metadata after the delivered build; it
does not change production or packaging inputs and needs no reinstall. The
retained native result is still the coverage union of 4,406 PASS, 73 SKIP and
one News companion instrument-timeout FAIL, not one full-green suite. The
accepted targeted setup/Settings originals do not turn the whole Live exit-one
into a pass. Evidence, prior failed runs, environment controls and independent
grades remain under the private setup-recovery evidence root.


### Normal push fixture-publication correction

The final metadata commit `72daaf5c6` passed its normal commit gates and landed,
but its normal full-Go push failed naturally after 932.098 seconds. There were
188 passing packages, 11 without tests and one failing package. The only
reported test failure was the pending-approval owner-swap scenario's late
ordinal-three receipt deadline. Owner B had already exited with an
`unexpected end of JSON input` error while the newly visible trigger's data
write was still incomplete. That timing and the polling reader strongly
implicate direct create-before-write fixture publication; the exact consumed
bytes/read site were not captured. No production-transport timeout mechanism
is established. Six unchanged target/opposite repeats passed, demonstrating
intermittency without erasing the failed full push.

The fixture's `submitAs` now uses its existing private temporary-file publisher
(sync, checked close and same-directory rename). The temporary name does not
match the consumer's submit glob, so the request appears only after complete
publication. Request/ordinal/payload semantics, all test assertions and time
limits, and production code remain unchanged. The same two actual-process
methods passed three times each after treatment, with 2,611 Go/hook/module
inputs unchanged and explicit owned-child/provider cleanup receipts. This
qualifies the narrow fixture correction, not the exact earlier read site or
the pending full push retry. The failed push is retained independently from
the preceding successful full-Go run. The installed build is still `4f2d63752`;
this additional test/docs/roadmap correction requires no rebuild or reinstall.
