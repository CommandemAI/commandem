# Resume one interrupted reply after a usage limit

Mission: `m-3a5841b3`.

## Trigger and evidence

The owner requested that an attended chat resume after its provider's usage
limit resets, without manually naming a tab and staging a deferred message.
The installed Claude 2.1.281 schema exposes `rate_limit_event` with
`rate_limit_info.status` equal to `allowed`, `allowed_warning`, or `rejected`,
and an optional Unix-seconds `resetsAt`. The unchanged-source control showed
that a canonical rejected event left the live turn unparked; the allowed
opposites passed. A reset timestamp alone also cannot prove current quota.

Evidence and retained failed controls are under
`orchestration/evidence/codex-auto-resume-limit-20261028`. The first 49-method matching Swift sample and the final 152-method focused
acceptance both passed. This document records source acceptance, not an
installed-delivery receipt.

## Behavior

An interrupted attended Claude or Codex conversation can own one cancellable
continuation. It is bound to the complete tab namespace, project, provider,
account, session, owning app address, and rejection episode. An existing tab
name is reused without rebinding. A generated name is create-only. Sending a new
instruction, stop, close, switching the binding, or opting out installs a local
cancellation barrier and attempts durable cancellation asynchronously.
A typed follow-up uses the existing held-message controls instead.

`auto_resume_after_limit` is a canonical settings preference, defaulting to
true when absent. Settings writes it immediately through the existing
coalesced persistence controller; a failed write retains the draft and offers
Retry. The tab menu's **Resume after limit (this tab)** setting can opt out and
later re-enable future episodes. Global off remains authoritative. Appearance
Reset preserves both these spend-related choices.

The pending card replaces the quota row while this intent owns recovery. If
scheduling fails, successful cleanup leaves a categorical explanation inside
the existing hold row. Explicit dismissal ends that explanation; a later hold
cannot borrow it. Cancellation uncertainty is separate and is not cleared as
though a successful cancellation had occurred. The card
states whether it is waiting for quota, reconnecting, awaiting delivery, or
unable to confirm cancellation. It provides Cancel and a per-tab opt-out.
Uncertain or already-delivered outcomes never claim successful cancellation
and never retry automatically.

## Admission and delivery

The existing announce tick checks the pending intent; there is no new polling
loop or per-message preference write. Before reset nothing starts. After
reset, checks are at most once a minute and require a fresh observation for
the exact provider and account, with finite usage below the existing 95%
threshold. An unreadable, old, wrong-account, limited, or cancelled observation
does not authorize recovery. The emergency stop remains authoritative.

Claude uses only its existing bound usage cache. The usage-harvest helper
starts a paid prompt and is deliberately not called. If no genuine post-reset
cache observation arrives, this feature remains pending rather than spending
to discover whether quota recovered. Codex uses the existing read-only
account RPC. Gemini's inspected stream exposes no structured reset usable
by this gate; support is not inferred from an error message.

The app reconnects only the same conversation, without a prompt, then checks
its actual ready provider, account, and session. Startup has a one-minute
deadline. The Go stage composes through `internal/continuation`. Before releasing that
stored text, the Go command checks usage again. Before claiming the named note, the app
checks usage and identity again. The named mailbox owns the durable claim and
pipe acknowledgment: a lost acknowledgment is uncertain, not permission to
send twice. No automatic fresh-conversation fallback is admitted.

Unattended, plugin, ephemeral, mention, and transport contexts do not stage
this recovery. The app's old reset-only continuation cannot bypass a parked
automatic intent or turn an opted-out interrupted reply into an implicit
continuation.

## Storage, races, and compatibility

Automatic records use schema 2; existing manual records remain schema 1.
Their deterministic ID is `auto-` followed by the first 16 bytes of the
SHA-256 of the UTF-8 episode, encoded as lowercase hexadecimal. Cancel can
therefore write a body-free tombstone even when a stage reply was lost. A
late stage or release cannot resurrect that cancelled episode. Terminal
named outcomes reconcile a partially completed release and unblock a later
episode without rewriting the old named receipt.

Old clients encountering a schema-2 sibling refuse it rather than treating
it as a manual note. This is fail-closed compatibility, not transparent support
for mixed old/new clients. Deploy the matching app and CLI together.

The private `announce auto-resume --json` command accepts strict, size-limited
JSON on stdin. App transport closes stdin, supplies a 12-second process
deadline, and accepts only the expected JSON reply. Its byte limit alone does
not time-bound a person leaving manual stdin open. The captured output is
checked for size after capture; bounded allocation is not claimed.

## Verification and limits

The controls cover duplicate rejection, missing reset/account, default and
per-tab opt-out, stale asynchronous completion, cancellation before stage,
lost stage/release replies, terminal reconciliation, expiry, corrupt
preferences, emergency stop, fresh usage opposites, and unchanged manual
mailbox behavior. The focused feature checks use private stores and fake backends, with no
provider turn, paid usage refresh or authentication action. These controls
do not prove that every legacy full-suite preference access is private; the
subsequent full-run contradiction below prevents that broader claim.

App-relaunch adoption is not implemented. A quit or crash can interrupt the
asynchronous durable cancellation. A surviving old-owner pending record cannot
deliver to a replacement app instance, but can block a new episode in that tab
namespace until its existing 14-day expiry. Owner inequality does not prove the
old instance is dead, so this unit never silently takes over or cancels it.
Explicit reviewed recovery using the original metadata is a follow-up.
Installed-provider execution is not established by controller tests. Final acceptance must separately record the exact native
methods, actual private pipe checks, visual samples, release checks, and
delivery identity. Retained fixture failures remain distinct from semantic
failures and from a successful delivery.

## Recorded source acceptance

| Check | Recorded result |
| --- | --- |
| Canonical rejection, unchanged production | One intended semantic failure; allowed-status healthy opposite passed |
| Affected Go normal and race | 173 top-level passes per run, one Windows-only skip; vet passed |
| Neutral cancellation audit wording | Announce-only 74 top-level passes in normal and race; vet passed |
| First native matching sample | 49 passed, zero skipped/failed |
| Private pipe and missing-disclosure sample | Six passed, sole predeclared missing-explanation failure |
| Disclosure lifetime baseline | Sole predeclared stale-explanation failure; healthy explanation control passed |
| Final native focused acceptance | 152 passed, zero skipped/failed, two isolated serial processes |
| Static component evidence | Five original PNGs retained and viewed; light, 720-point components only |

The first private capture sample did not compile because its authored test
helper used an incorrect Foundation argument label. It remains instrument-invalid,
with zero XCTest or pixel verdict. Its label-only successor produced the
predeclared semantic result. Earlier bad CLI fixtures and the concrete backend
crash/cancellation/expiry defects remain recorded separately in the evidence
root; their repaired checks do not erase those negatives.

Release, whole-suite and installed delivery checks are still pending at this
source-acceptance stage. No real provider turn was run.

The static reference checks passed 25 of 27 current Python cases and the Node
search check. Both failing current cases also fail against the unchanged HEAD:
six older controls are missing from derived search rows, and an older toolbar
owning-row declaration differs. A separately run historical metadata test also
expects an older review date/source already absent at HEAD. The two new
controls each have one correct target and search row; all 339 previous mappings
remain unchanged. Those inherited failures are disclosed, not restamped or
reported as an all-green site gate.

## Subsequent acceptance checks (2026-10-28)

Source `2333ce1ab` and reviewed handbook commit `aaa5aaf1` are committed
in the workbench, with handbook freshness passing. Current-rebase Go checks
again passed the same 173 top-level tests in normal and race modes, with one
Windows-only skip; vet passed. Ordinary Debug and Release builds passed. The
existing driver-absence gate and four new DEBUG-seam checks passed against
the actual Release binary and rejected the compiled leak control.

The unfiltered Swift run is **not accepted**. It exited naturally with status
1 after 539.542 seconds: 4,725 tests passed, 94 skipped, one WindowReuse test
started without a terminal record, and 61 later catalog entries never started.
No failed XCTest terminal or assertion diagnostic was recorded. The snapshot
test passed in 211.847 seconds. A fresh isolated run of the preceding close
control and the interrupted sibling test passed both in 6.445 seconds. That
is nonreproduction in a smaller context, not a repair or an established cause.

Independently, the microphone test's named production-domain lookup returned
a saved value despite the intended empty private profile. Its disconnected
device skip contradicted the admitted missing-private-value reason. The
identifier is not reproduced here. The value's origin and Foundation
preference isolation remain unknown; the private home contained no plist
files. No repeated production-domain probe or broadened skip was used.
Owner-preference isolation or preservation is not established by that run.

The full-run failure, isolation contradiction and passing isolated pair remain
separate evidence. The real focused-hook discriminator did not run because
the full-suite gate refused. There has been no main integration, installation
or push for this unit; the main task remains pending. Resolve these acceptance
blockers before delivery, without turning the known negative run green.

## Follow-up interruption and preference evidence (2026-10-28)

The current failed full run now has an owned-process exit-boundary
correlation: captured XCTest PID `34184` logged the AppKit/ViewBridge fault
`window lacks ID after _commonAwake; exiting` at
`2026-10-28 10:41:07.000643 UTC`, immediately after the WindowReuse sibling
test started. The retained exact-literal query and captured stdout PID agree.
This confirms the recorded AppKit exit fault for this run. Why the window ID
was missing and which preceding state caused it remain unknown; no causal
attribution to auto-resume or repair is established. The existing shared
WindowReuse investigation records the same fault and boundary in prior runs;
its `defer: true` candidate was refuted. The isolated pair's two passes remain
nonreproduction, and the original unfiltered run remains unaccepted.

A separately admitted, synthetic-only Foundation routing control completed
with qualified process and source receipts. Its direct read decoded the
owned private Boolean fixture (`direct_fixture_positive=true`), while the
explicit synthetic named-domain route and the absent wrong-name opposite were
both empty (`named_domain_empty=true`, `wrong_named_domain_empty=true`). No
production domain was queried. This case refutes the assumption that private
`HOME` plus `CFFIXED_USER_HOME` alone guarantees this named-domain API sees the
private plist. It does not identify where the earlier production lookup
resolved, establish owner-data access or preservation, or explain Foundation
service internals. The original value-origin/isolation contradiction remains.

One test-only fixture change removes that explicit production-domain lookup
from the saved-input check. The honestly named
`testOwnedSavedInputRemainsRepresentableInPicker` selects a connected catalog
input, saves its UID under the existing key in a UUID-owned preferences suite,
reads the same key back, rechecks CoreAudio resolution and asserts fresh picker
catalog membership. Diagnostics in this changed method are categorical and do
not include the UID or device name; cleanup removes only its owned UUID domain.
The all-catalog resolver method and its inherited diagnostics remain unchanged.
This is an owned in-process preference round trip, not verification of the
owner's configured selection, durable cross-process persistence, a mounted
picker or physical capture. Static source controls reject the original literal
query, accept the candidate, and reject its deliberate unsafe reintroduction;
they do not substitute for native verification or certify all preference access.

The later focused native result: 8 passed, zero skipped/failed; native exit 0 in 15.216 seconds, natural and joined with recorded original-group ESRCH; source stable. This focused result does not establish full-suite acceptance. These follow-ups
add neither a current whole-suite pass nor installed delivery. The feature
remains not shipped, and the full Swift suite is not accepted. Evidence is under
`window-reuse-stop-review-r1`, `synthetic-preferences-routing-r1`,
`mic-test-hygiene-treatment-r1` and the later focused receipt in the existing
Mission evidence root. The prior negative records above remain unchanged.

## Merged-source verification continuation (2026-10-28)

The five feature/test/documentation commits were normally rebased onto current
main, producing reviewed source `441727fc`. The composition retains the newer
theme-generation wrapper, density-scaled jump control and theme refresh callback,
plus the owned DEBUG preferences bridge. All 918 other main Missions and the
managed-guide changes were preserved. This source review is not an installed
or provider-execution claim.

The merged affected selection uses two sequential processes with separate owned
homes because the unchanged assembled-window and legacy component fixtures
require incompatible state/support paths. In the first process all 185 selected
methods passed, with natural native exit 0 and unchanged source. Its original
outer result remains refused: two known admission diagnostic rows appeared after
the XCTest summary, outside the grader's assumed interval. A source-bound
supplemental grade of those same immutable raw files checked the unique emitter,
exact keys/values and count; it changes neither the original result nor product
code. No attribution to Swift's output-buffering internals is established, and
the 185 methods were not rerun to erase that negative.

The separate fresh legacy process passed its one component-capture method in
7.77988 seconds with natural exit 0. Both processes retain their own original
process-group and source-integrity receipts; the observer covers that original
group, not detached or escaped descendants. The component images and assembled
window images are distinct evidence. The manifests retain automated state-pass
and manual visual-review requirements; an automated pass alone never accepts a
capture.

Two reviewers separately inspected all ten fresh original PNGs from the same
merged source: five actual assembled-window/Settings Form captures and five
synthetic component captures. The assembled pending view shows the recovery
heading and Cancel; the post-Cancel view removes both while retaining the paused
hold. The stage-failure view shows the scoped recovery explanation without a
pending card. The real Settings Form label and distinct on/off switch positions
are readable. The separate components show ordinary pending Cancel versus
failed-cancellation Retry cancel, the readable scoped hold failure, and distinct
checked/unchecked Settings states. Each role was checked against its opposite.
The composite accepts the exact 186 methods and these named visual contents;
it does not rewrite the original refused outer result or the manifests' separate
manual-review requirement. The Settings fixtures seed owned defaults rather
than exercising a real user toggle, and neither components nor assembled
captures establish owner-domain isolation, every accessibility property,
installed-provider recovery or the complete owner main-window chrome.

Current merged-source Go refresh passed the unchanged selection in both normal
and race modes: 173 top-level passes and 341 exact PASS events per run, with
one explicit Windows-only skip. Normal took 17.8526 seconds, race 23.5445 seconds,
and vet passed in 1.93659 seconds. The selected end-to-end contract test built
the current CLI and deep-compared `man --json` with all 169 reviewed rows in
both passes; indexed verbs were not executed. All 6,085 inputs and the clean
source/index identity stayed exact. These are focused Go results, not a full
Go-suite or installed-provider claim.

Ordinary builds of the same merged source passed: Debug in 5.72736 seconds
and Release in 243.14512 seconds. The existing test-driver absence gate and
quota-recovery DEBUG-seam gate both accepted the actual Release artifact.
Their compiled-leak opposites produced the required refusals (exit 2 and exit 1),
with the known Debug positives present. All six phases completed naturally,
joined, and recorded original-group ESRCH; source and artifact hashes stayed
exact. These are build and static binary-absence checks, not binary execution,
a full Swift-suite pass or installed delivery. The separate focused-hook
discriminator is not included in those six results.

The earlier unfiltered Swift run remains unaccepted, including its recorded
WindowReuse/AppKit exit and preference-isolation contradiction. The standing
focused-plus-affected acceptance exception is used for this continuation; it
does not turn the old full run green or establish owner-preferences isolation.
No paid provider turn, authentication action or owner App action was part of
these fake-backend checks. Main integration, installation and push for this
feature remain pending at this draft stage.
