---
mission_id: m-1dc4677f
---

# Open a successfully created project

The owner reported that app creation returned to the Command Center instead of
the new project. The creation wizard completed its CLI pipeline without a
navigation callback, Add dismissed without selecting its result, and folder
drop navigation guessed a project name from the folder basename. A manifest
can register a different name or working directory, so that guess is unsafe.

The unchanged-source model fixture delivered a successful registration and a
later status snapshot with the canonical name and root. It then failed the
named `CREATED_PROJECT_HANDOFF_MISSING` assertion while three healthy controls
passed. The mounted wizard's installed create action subsequently completed
the actual fake `new`/status pipeline, but failed the complete parent/sheet
dismissal check:
`SUCCESSFUL_PROJECT_CREATION_LEFT_WIZARD_OPEN`. Failed creation passed its
healthy control and stayed in the wizard with the CLI error.

Earlier wizard runs were invalid instruments, not product failures: AX could
not discover the scroll-hosted control, then a fixture embedded a Foundation
JSON path as a Python literal with escaped slashes. The strict DEBUG installed
controller seam and the fixture-only `.withoutEscapingSlashes` amendment were
qualified separately. No test timeout or product assertion was weakened.

## Navigation contract

Successful single creation or registration hands the model an exact expected
name and absolute, Foundation-standardized root. Registration uses the actual
`add --json` receipt, never the selected folder's basename. The Go response is
`{project:{name,working_dir}}`; ordinary `add` output remains unchanged.

The model reconciles the request when `projects` changes, including a same-count
replacement. Each request has a UUID and one cancellable ten-second deadline.
Ambiguous roots, mismatched names and identity changes before delivery refuse
the handoff. A ready identity is not rebound to another project at that root.
This standardization does not assert physical symlink equivalence.

The window consumes the exact current request through its existing window
command seam, dismisses covering panes and creation sheets, reveals Projects,
and selects the returned project. Existing initial-tab and saved-pane rules
remain responsible for the detail's default state. A cached project view keeps
its existing state; creation does not invent a second tab preference policy.

Later explicit navigation cancels a pending handoff. A timeout leaves a
persistent explanation and an **Open** action, which retries the same identity
with a fresh request and one refresh. The action cannot silently retarget a
different project. The request begins at successful completion; it is not a
cancellation mechanism for a CLI creation that is still running.

Multiple imported or dropped folders open none and produce one summary. A
known existing registration or explicit repoint retains its current navigation
behavior. Failed hard steps do not dismiss the wizard or emit a successful
creation handoff. Private workspace staging retains its existing Done flow.

## Verification boundaries

Pure identity/deadline and fake-transport controls qualify the model contract.
Mounted wizard controls exercise the installed state and real create pipeline
against a fake CLI. These do not prove native button delivery, a real provider
call, or the assembled window's sidebar and Home behavior. The release build
must establish that the DEBUG probe is absent and that the window remains
within the Swift type-check budget. Named off-screen and host live captures
must establish the assembled presentation before shipping.

The navigation candidate subsequently compiled and passed all 108 preregistered
methods, with no failures, skips or INVALIDs. This includes the original six
baseline methods, 31 candidate controls and 71 affected controls; both original
named RED controls now pass. The natural run took 586.623 seconds and retained
the same 1,417 source inputs before and after execution.

The later DEBUG capture instrument binds an installed Window's generation to
its actual native host through the existing drag-area representable. Its
record-only endpoint is a temporary Guided adapter for the shared test-driver
design, not a second permanent action registry. All seven instrument methods
passed: the observation controls, mounted native host binding and component
render. The retained component PNG was independently reviewed; it shows the
fixture title and selected Roadmap tab, with the expected unavailable CLI state.
It does not establish the assembled window's Home dismissal or sidebar state.

The release build then completed successfully in 957.75 seconds on the same
1,420 inputs. The new binary contained none of the eleven checked DEBUG markers
in either symbol or string inspection, while the ordinary window anchor remained
present. A verification-wrapper defect caught its own successful `SystemExit`
and returned exit 2 after recording these successful checks. That outer failure
is retained separately; ten entrypoint controls reproduced it and qualified the
one-line exception-handler correction without repeating the build. Independent
review qualified the actual build, source stability and marker absence, while
retaining the failed wrapper result.

The first normal commit hook ran 460 tests: 457 passed, one native-binding
opt-in control skipped, and both wizard baseline methods failed before their
create actions because their diagnostic-directory environment variable was
absent. The full off-screen snapshot test passed in 225.711 seconds. The
fixture now creates diagnostics inside its own private UUID directory when
the variable is absent. Explicit invalid paths still refuse before AppKit
initialization, diagnosed failures retain their evidence, and the action,
assertion and timing bounds remain unchanged. The normal hook must verify
this fixture correction before accepting the commit.

The isolated assembled-window check subsequently qualified the bounded handoff.
The same native window and generation moved from Home to the exact synthetic
project's Roadmap, and the sidebar visibly selected that project. Both original
composited captures met the completeness floor. Independent review confirmed
the visible destination; faint old Home text remained behind the upper chrome,
so these are acceptance evidence rather than clean publication images. The
fixture pins a synthetic non-Chat default and does not certify every saved-tab
combination, a native Create gesture or a provider call.

Earlier live attempts are retained as negative results. Apple-valid plist XML
failed Python's strict parser, and Foundation used the system `/tmp` alias for
owned `/private/tmp` directories. The external launcher now uses Apple's parser
and proves the two path spellings identify the same private directories; the
app's admission guards stayed unchanged. A separate record command could miss
the existing window command handler. The DEBUG observer now captures its nonce
and exact request identity before that same handler consumes the action and
records state afterward. Six new controls plus seven existing capture controls
passed. Two fixed render settles account for the existing Home transition;
they do not retry the handoff or widen its deadline.

The accepted live process exited naturally, made three closed read-only startup
CLI calls and dispatched no creation command. Bounded defaults and registry-file
observations were unchanged. The owner's app was absent before and after this
run; an earlier stale-PID admission stopped before launching anything. These
observations do not establish an OS-wide isolation guarantee. Installation and
the owner's next app launch remain separate delivery steps.

The automatic install worker did not previously carry a two-job cap into its
launchd-owned build. Two fake-tool controls reproduced that missing cap while
six existing controls stayed healthy; all eight passed with an explicit
`COMMANDEM_SWIFT_JOBS=2` on the worker's existing build invocation. The test
worker stubs both service removal and notification calls, so its failure arm
does not invoke real launchd or AppleScript actions.
