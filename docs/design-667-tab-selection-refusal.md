---
mission_id: m-4fe9c85f
parent_task_id: t-e6597fc4
bounded_task_id: t-db466e51
---

# Mission 667 ordinary tab selection after composer refusal

## Trigger, evidence and hypothesis

The owner requested planning and building the remaining safe source work for
Mission 667. The matching mirrored-editor transfer unit is already accepted.
This continuation concerns ordinary selection and creation in the detail pane's
chat strip; it does not repeat that unit or choose a winning draft.

Static source inspection finds that `ProjectDetailView.flushDepartingComposer`
discards the `Bool` returned by `ComposerFlushRegistry.flushIfMounted`.
`selectChatTab` then prepares the destination chat and selects it; `addChatTab`
allocates and selects a tab before preparing its chat. The existing registry
refuses divergent mirrored native buffers, unavailable snapshots and unsafe
editor scopes. The hypothesis is that these detail callbacks proceed despite
that refusal, exposing the reused-host scope boundary to unflushed drafts.

This is source evidence, not a reproduced product verdict. Only an actual
baseline failure on the intended selection/admission assertions authorizes the
minimal correction: return the flush result and guard both detail callbacks
before destination preparation or tab allocation.

## Criteria written before baseline execution or correction

| ID | Pass condition and discriminating evidence |
| --- | --- |
| C1 | A DEBUG admission returns the actual private `selectChatTab` and `addChatTab` callbacks used by the production strip. It contains no copied selection, allocation, flush or preparation logic. Healthy controls invoke each callback and observe its distinct destination admission and selected-ID change. Two real production `ComposerField` native editors mount in separate off-screen windows; native text reaches both coordinators before their debounce, and matching ordinary snapshots cause both bindings and retention hooks to update. |
| C2 | For both callbacks, distinct live UTF-8 native drafts in the same departing namespace refuse before destination admission. Both native buffers, draft bindings, retained drafts and flush/persist counts remain intact. The entire tab state, selected ID, next allocation counter and raw persisted tab bytes remain identical. The pre-existing source chat retains its instance, provider and session identity. |
| C3 | For both callbacks, matching live native text with one unavailable production snapshot (a missing retention hook) meets the same refusal and preservation criteria. The actual native coordinator must expose that missing hook; an invented registry-only condition does not qualify. |
| C4 | For both callbacks, a real reused native editor is rekeyed while old-scope typing is pending. Its coordinator must register under the departing namespace, retain the original native buffer and binding, and report an incoherent scope. A coherent mirror with matching native bytes cannot make that scope safe. Both current bindings, both retained drafts and the old-scope binding are preserved, and the same tab/allocation/admission checks refuse. |
| C5 | With no mounted editor, both callbacks continue. Selecting an existing destination preserves the tab list and high-water counter; adding a tab allocates exactly one next ID. In both cases the target chat and view state are admitted, proving a successful no-op flush still permits ordinary navigation. |
| C6 | With a selected file tab, both callbacks continue without consulting a refusing registration placed under that file's formulaic namespace. Selection and single-tab allocation/admission match C5, the file tab remains in the strip, and the trap's preflight/flush counters stay zero. |
| C7 | The compiling original baseline must pass the healthy matching, no-editor and file controls while failing the refusal placement/admission assertions. Exceptions, missing native views, undelivered callback controls, failed positives, timeouts or compiler failures are instrument/setup negatives; they do not convict the product mechanism or authorize correction. Each criterion gets an explicit verdict linked to the raw run output. |
| C8 | After an authorized minimal guard correction, the unchanged fixture must pass. A bounded guard omission must subsequently fail the intended refusal assertions with positives still passing, and exact restoration must pass. Existing transfer, composer, account-pick and relevant detail-tab controls remain required before source acceptance. No native certification, broad multiwindow coordination or installed behavior is inferred from this fixture. |

The fixture invokes the actual detail callbacks through a DEBUG-only admission
because Swift's `private` access hides them from the test target. It mounts the
production native composer, but does not mount the whole detail pane or invoke
a provider. The healthy control calibrates handler delivery; this fixture does
not claim to certify mouse hit testing, physical drag or keyboard transport.

## Scope and serialization

The production treatment is limited to the departing/select/add hunks in
`menubar/Sources/CommandemMenuBar/CommandemWindow.swift`, plus the minimal DEBUG
callback admission. The dedicated fixture is
`menubar/Tests/CommandemMenuBarTests/ChatTabSelectionRefusalTests.swift`.
No registry/composer policy, account guard, notice/banner/model, provider/session
identity, draft merge, or transfer behavior belongs to this change.

Detail gestures already guard `flushSelectedChatTab`; the close route guards
`flushIfMounted`. The outer `CommandemWindowView` Cmd+T/cycle routes separately
discard the pane-level flush result. That residual is explicitly outside this
unit and must not be silently swept into its source or completion claim.

Initial preparation is criteria plus baseline authoring only. No compiler,
native fixture, test, hook, commit, land, installed application, provider,
network, TCC, signing, restart, push or research run is authorized in that slot.
Every fixture window stays at `(-10000, -10000)` and cannot become key or main.
The root coordinator will release one bounded baseline slot after the peer's
actual terminal result. A compiler failure is corrected and retained as a
setup negative; the treatment still waits for the intended actual RED.

## Saved-source isolation review before execution

`CommandemModel.init()` constructs `NotificationCenterStore` and installs its
presentation-change callback. The notification store's initializer only reads
the seen-observation preference; its polling task starts through a separate
method. The fixture does not assign `projects`, start a stream or poll, invoke
`refreshThemes`, or mount `ProjectDetailView.body`. The DEBUG admission returns
the very private handlers referenced by the production strip. Their destination
preparation calls `ChatRegistry.chat` to allocate a never-started object; that
method does not call `CommandemChat.start`. Each admitted object is asserted
not running. These are traced source facts awaiting the fixture's actual run,
not process-monitoring evidence.

The test uses `UserDefaults.standard`, as the production tab store does. It does
not inject a separate suite, and `menubar/swiftpm.sh` does not configure one.
Standard writes belong to the main application's bundle identifier, falling
back to its process name; read search domains can additionally supply inherited
or registered values. Read-only saved metadata identifies the app as
`com.scarcrux.commandem.menubar` (`menubar/Resources/Info.plist`), the resolved
Xcode XCTest runner's embedded identifier as `com.apple.dt.xctest.tool`, and
the existing native test bundle as `menubar.CommandemMenuBarTests`. None of
those cached artifacts was executed and none certifies a newly compiled child.

Before any defaults mutation, `setUpWithError` now requires an `.xctest` test
bundle, an exact recognized XCTest runner basename and a bounded allowlist of
XCTest/package-test application domains. An app-hosted or unknown domain throws
an instrument/setup error with no fixture mutation; failed admission also makes
teardown a no-op. The future raw log reports the actual child's admitted domain
and runner, with no preference values. The installed app's domain cannot pass
the allowlist. At saved-source review, actual admission was NOT RUN. The later
baseline/sequence logs below bind the actual XCTest child identity; no separate
inspection of the installed app's persistent domain or disk writes is claimed.

After admission, setup captures the prior effective `commandem.chatTabs` object
before clearing the test store; teardown restores that exact value (or its
absence), asserts the effective value matches, and reloads the in-process
ownership index. This preserves the observed raw value, but does not certify
disk durability or the distinction between inherited/registered defaults and
an application-domain value. Refusal checks compare the exact raw JSON string
written during that case, before and after the actual handler.

Every per-case namespace contains a fresh fixture UUID. Cleanup closes only its
non-root registry namespaces and removes only preference keys belonging to that
fixture pane. After verdict assertions, native cleanup drains that editor's
pending debounce into its original probe, unregisters its own token, and closes
its off-screen window. No retained user content, provider process or app window
belongs to the fixture. The test child must run without XCTest case parallelism:
the production tab model and composer registry are process-wide singletons.
The baseline must be a fresh filtered child: reset/reload does not restore
in-process close history or backfill bookkeeping, and shared-registry admission
can reap prior-suite idle chats or evict a source object in a crowded registry.
Those are test-child setup/calibration limitations, not live-app observations
or permission to mutate registry policy. A failed healthy source-identity
control is an instrument negative and cannot authorize the treatment.

## Verdict log

Preparation checkpoint: criteria and fixture were authored before baseline
execution or treatment. Mission 667's parent task remains open; the checkpoint
did not claim runtime acceptance or task completion.

Execution-slot handoff: the root's Mission 617 source and acceptance gates
closed and whole accepted base `d368b36378b52915b1d2d860946324a01c71e877`
landed before this lane took the sole native baseline slot. Own three files
were preserved in the uniquely named stash
`commandem-codex-667-selection-refusal-before-d368b363-20261011-1`, exact
commit `805ec990851f5f86d8bdd21d8569bbcf6ebcec8c`, then restored after a
whole-base fast-forward. Their saved hashes stayed exact. Registry, native
composer, tab store, account/pick, model and accepted notice source stayed
byte-identical to that base; the window diff remains the DEBUG tuple only.

The bounded baseline invocation selects the entire
`ChatTabSelectionRefusalTests` class, with no method filter or case omission,
through normal `menubar/swiftpm.sh test --skip-update --filter
ChatTabSelectionRefusalTests`. Expected calibrated original result: six healthy
cases PASS and six refusal cases fail five selection assertions or six addition
assertions each (33 intended failures total), with no draft-content failure or
unexpected exception. Raw output goes to
`/private/tmp/commandem-667-selection-refusal.pGUqmQ/baseline-1.log`.
The compile-plus-class process is monitored with a 900-second outer ceiling;
exceeding it ends the owned process group and is an instrument failure, never
an intended RED. No second compiler/native run may overlap its actual terminal.

### Actual original baseline, before treatment

The original-handler baseline compiled, ran all twelve cases and exited
naturally with status 1. Six healthy cases passed; the six refusal cases failed
exactly the preregistered 33 placement/admission assertions (five per selection
case, six per addition case), with zero unexpected failures. Native execution
was 2.073 seconds. Actual preference admission logged
`domain=com.apple.dt.xctest.tool runner=xctest` twelve times. Every mounted-native,
pending-debounce, current registration, scope/persistence-hook delivery,
draft/binding/retention preservation and source-identity assertion passed.
Only destination preparation, selection and allocation crossed refusal.

Raw baseline SHA256:
`296b1d37e0810cf9b5558c5f367d5e9d6d6dfdc8bf7d47f52329bcb143d36443`.
The test source stayed
`10448d777132a8c6834cb6e203557f08635222a1547f733c48e5ff2728b764ce`;
the original-handler window plus DEBUG admission stayed
`d9908f7d6dcd077cec7ba23089ac107d5401ed91b4f294d00c2c062af5b1c76f`.
An existing SwiftPM native-engine deprecation warning interleaved one XCTest
assertion label; the raw log was preserved without repair. All twelve case
terminals and the explicit 33-failure/zero-unexpected suite terminal are present.
The owned tool session closed, and the subsequent read-only process census
found no remaining workbench compiler or XCTest child.

| Criterion | Original baseline verdict |
| --- | --- |
| C1 | PASS: both actual handler controls admitted their destinations and flushed both matching mounted editors. |
| C2 | FAIL (convicted): divergent native buffers were preserved, but select admitted/selected its target and add admitted/allocated/selected its new target. |
| C3 | FAIL (convicted): the real missing-retention-hook condition was delivered and drafts were preserved, but both handlers still crossed refusal. |
| C4 | FAIL (convicted): actual pending-work rekey and incoherent scope were delivered, but matching native bytes still preceded unsafe destination admission. Old/current probes and native buffers remained intact. |
| C5 | PASS: no-editor selection and exactly-one-tab allocation continued. |
| C6 | PASS: file departures continued with zero trap preflight/flush callbacks and the file retained. |
| C7 | PASS: compiled delivery/domain/mount/healthy calibration passed; only the intended 33 refusal placement/admission assertions failed. |
| C8 | NOT RUN: treatment, omission/restoration and affected suites remain pending. |

### Omission control preregistered before treatment/control execution

The authorized treatment changes only the detail helper to return its flush
`Bool`, returns true for a file departure, and makes select/add return early
when that `Bool` is false. It preserves registry/composer policy and every
provider/account/session/notice guard. The unchanged twelve-case class must
then pass, including every refusal oracle.

For the deliberate omission, replace exactly the two caller `guard` statements
with discarded-result flush calls, retaining the new Bool helper and its file
case. This removes only the enforcement being evaluated while still delivering
the registry preflight. Expected omission: healthy six PASS, refusal six fail
exactly 33 placement/admission assertions with zero content/retention or setup
failures. Restore the exact treatment window bytes before the restoration run
or any affected suite. Exact-restored twelve cases must pass. Each subsequent
command uses `/usr/bin/nice -n 15`, `--jobs 2`, the entire class filter and no
XCTest parallelization. Full normal Swift/hook acceptance is a later slot.

### Actual treatment, omission and exact restoration

All three commands compiled and terminated naturally, with the unchanged
test source SHA256 `10448d777132a8c6834cb6e203557f08635222a1547f733c48e5ff2728b764ce`.

| Phase | Actual result | Native duration | Raw log SHA256 |
| --- | --- | --- | --- |
| `treatment-1.log` | Exit 0; all 12 PASS, zero failures/unexpected | 1.273 s | `79139559cc903639a9d9d405a3af28b4adbdf19536f40649fe04f63c580aff3f` |
| `omission-1.log` | Exit 1; healthy six PASS, refusal six fail exactly 33 intended placement/admission assertions, zero unexpected | 2.646 s | `01bef678eec12c660920f2c2dc4c91d20bb45d35bb4c93caea5d920fa3a38514` |
| `restoration-1.log` | Exit 0; all 12 PASS, zero failures/unexpected | 2.054 s | `07f352eadc778bce09dd57909844a4d8178d16db5e34f361569583db05911c5b` |

All logs are under the same private evidence directory as the baseline. The
treatment window SHA256 is
`cee3a08a7e4627971e464e1227b1c80af8b624a2a18a8c6ff80a911be41ffc82`,
preserved as `treatment-window.swift` there. The two-guard omission window was
`5e24270dc9cfce3550733f7f4dc6dc35140fe46f83bf4b55b9a20aa192dbfbda`.
After the omission's actual terminal, `apply_patch` restored the guards and
`cmp` confirmed exact equality with the saved treatment before restoration
execution. No affected suite ran against the mutant. Each process closed, and
the read-only post-sequence census found no owned compiler or XCTest child.

C1-C7 now PASS for the treatment: actual handler delivery and every healthy and
refusal oracle passed. The omission discriminates the causal guard mechanism
with all six opposite controls still passing. C8's treatment/omission/restoration
portion PASS; affected suites, full normal Swift/hooks and normal land remain
pending. No installed, physical-input or live-provider behavior is certified.

### Final source base and affected suites

After all three sequence children closed, exact own files were preserved in
the second named stash
`commandem-codex-667-selection-refusal-before-1aee1d09-20261011-2`, commit
`51c0378d8ae65c33db200e0bddac376f7686b37b`, and restored after a whole-base
fast-forward to accepted `1aee1d09fcef2cddcf7b8d781834f9e1d37f6eb4`.
That incoming delta was only Mission 745's document and selected roadmap record.
Own source/test hashes remained exact, and accepted notice/model/account/pick,
composer/registry/tab sources remained unchanged.

`affected-1.log` exited naturally 0: 183 tests PASS, zero failures/unexpected
and zero skips in 43.101 seconds. The filter included whole composer, chat-tab,
Saved View tab, account-switch and close-shortcut classes, including native
click/close and the layout probe. Raw SHA256:
`d3d830c22ab7ade1bae84afcd306499b9a1258fbe62c404f04a4509f32c83132`.
Existing fake-CLI decode and SwiftUI view-update warnings remain in the raw
output; no UI failure was skipped or relabeled. The native guard fixture also
passed in this mixed affected-suite child. The broader shared-singleton caveat
still applies; no live-app in-memory preservation claim follows.

Normal `commandem roadmap` inventoried the seven original durable task IDs
and added only pending `t-db466e51` plus a causal comment within Mission 667.
Original parent `t-e6597fc4`, native-drag task `t-55b1c18a`, status `now`, all
prior task states and records remain intact. Full normal acceptance will use
the normal commit's mandatory unfiltered Swift hook once, with `nice 15`
inherited by the commit/hook. That unchanged hook does not pass `--jobs 2`;
no job-count claim or gate bypass is made for it. The post-commit hook uses its
explicit `COMMANDEM_HOOK_DRYRUN=1` posture to prevent installation. Full hook,
source commit and immediate normal land are still pending here; the bounded
task remains pending until their actual success.

Separate handbook follow-up: `gallery/docs-review.json` currently pins
`CommandemWindow.swift` to
`08a77c9bb5ce52fc42704555bb352f0958914d9ad6c3a008b80bb0f60f32af8d`.
Once this bounded source is normally accepted, that pin will be stale relative
to the accepted `cee3a08a7e4627971e464e1227b1c80af8b624a2a18a8c6ff80a911be41ffc82`.
The root has queued a distinct reviewed source-binding follow-up. This unit
does not restamp the candidate, edit gallery files, infer another lane's
consumption/acceptance, or claim public handbook freshness. That follow-up does
not broaden the source unit or close Mission 667's keyboard/physical/multiwindow
residuals.

### Actual normal source acceptance and bounded-task closeout

The normal source commit's tool session 54254 returned exit 0. Secret scan,
roadmap guard, workbench gate and the unchanged mandatory unfiltered Swift hook
all reported PASS. Go fmt/vet/mod-tidy and the shared-gesture pin reported their
normal named no-files skips; no hook was bypassed. The actual unfiltered
swift-test and XCTest child ran at nice 15, and the owned snapshot application
child was observed before its closure. Ordinary pre-commit suppresses a passed
child's detailed output, so individual full-suite case/opt-in-skip counts are
unknown here; the underlying full Swift exit 0 is the acceptance evidence.
No UI failure was skipped. The post-commit hook explicitly reported
`DRYRUN: go_changed=0 swift_changed=1`, with a proposed install command only.

Source commit `57d34783e01b3952baf60bec0bd46603a4375f04` was immediately
normally landed (exit 0). Main and this workbench then both resolved to that
whole source with clean working trees. Source commit/hook raw log SHA256:
`7835db6d081d83fb7d0dc8ab17e7c1a74d4705e7e2b99f7ea779458b386de1bd`.
Window `cee3a08a7e4627971e464e1227b1c80af8b624a2a18a8c6ff80a911be41ffc82`
and fixture `10448d777132a8c6834cb6e203557f08635222a1547f733c48e5ff2728b764ce`
are the accepted exact bytes. C8 PASS: the unchanged corrected fixture,
discriminating omission, exact restoration, affected suites and full normal
source gate/land all completed successfully.

Only after that actual land, normal `commandem roadmap` marked bounded
`t-db466e51` done and added its factual acceptance comment. Mission 667 stays
`now`; original parent `t-e6597fc4` and native-drag `t-55b1c18a` remain open.
The outer Cmd+T/cycle discarded-result routes, physical drag and broad mirrored
coordination stay outside this certificate. No draft merge/winner, core-policy,
account/session/notice change or installed-app behavior is claimed. No install,
restart, push, provider or owner-app action ran.

After the actual gate/land and before any later compiler, a read-only private
cache provenance packet pinned the contemporaneously gated arm64 test bundle,
description, debug manifest and accepted Mission 745 test/strip sources.
Packet SHA256 `650233613fd5608544e8375fdb6239d4f33d39699a391ea0ec6f4ad5d0c8f24b`;
path `cache-provenance-57d34783.md` under the private evidence directory.
No cache copy/rebuild/edit, resource-closure proof, AX query, controller or
Mission 745 native permission follows. The separately queued reviewed handbook
binding remains required; gallery files were not restamped by this unit.
