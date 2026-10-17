# Windows run history and snapshot details

Mission m-eced4d8a, task t-106a678c. Owner-approved queue: discovery (actually landed f02aedc4), then this unit, then separate roadmap rollups. SAME durable codex-windows-ui workbench; no push/install/restart, paid calls, live service, Go/Swift/server/transport/generated contract changes. Normal workbench integration remains required.

## Evidence and mechanism

Current f02aedc4 P2WorkspaceView.RefreshActions drops done/failed/killed/executed, discards receipts/total/counts/readiness, and clears selection every refresh. A failed GetMutationAccess Task.WhenAll also discards a successful read-only queue snapshot. Android displays all returned rows and growing-limit history; web additionally displays independent recent receipts. Neither peer offers a separate detail API. Existing GetQueueAsync and generated QueueResponse/RunRow/ReceiptSummary suffice. Server caps only done/failed/killed history (max500), not in-flight/future/executed rows. Receipts are latest15 and HAVE NO RUN ID: do not associate a receipt with a run by project/task/name/order/time. Task/error summaries are server-capped80/200; this is not full logs.

## Pass/fail criteria

R1 Real baseline: before changing existing production behavior, deliver a mixed generated queue through the current supplied-API native Runs page. Actual visible rows must demonstrate dropped terminal/executed rows against known payload/tickets; a separate mutation-permission failure must demonstrate whether a successful queue read is hidden. Retain actual failures and their resource closure, distinguish feature absence from shipped regression. Compilation/selector failure is INVALID, not mechanism RED. No production fix before a qualifying observation.
R2 History: display all returned queue phases including terminal/executed/future, exact opaque IDs/project/task and live/error summaries. Read-only selected snapshot metadata must discriminate two runs with same project/task but different IDs/markers. No raw JSON dump/full-log claim; unknown optional metadata stays unknown.
R3 Paging: initial bounded20, grow by20 to500 using existing limit; no local cap on in-flight/future rows. Show honest returned/optional total and phase counts. Missing totals or run collection is not fabricated zero/authoritative empty. At500 clearly disclose bounded history, no endless Load more. Receipts remain separate latest15 and are not paged or joined.
R4 Read authority: successful queue read remains browsable if mutation health fails or scope is read-only. Existing Stop/Enqueue must still require fresh permission and current API identity. Finished/executed/unknown phases cannot become stoppable just because now visible. Keep prior active-run healthy mutation controls intact; native read fixture mutation methods count and throw.
R5 Identity/lifetime: preserve selected run by unique exact opaque ID across reorder/update; removed/ambiguous selection clears with explanation, never choose adjacent/name match. Receipt selection is by exact current object; refresh clears it honestly because there is no stable run identity. Old rows/API/canceled lower-limit/page-leave/disposal deliveries cannot replace current history. Duplicate reads are bounded; await actual operation/fake settlement when proving retirement.
R6 Continuity/states: filtering/paging/history/receipt selection/refresh must leave a populated actual ChatController identity, messages, draft and retry state unchanged. Distinguish not loaded/loading/no returned runs/missing run list/no receipts/stale error and healthy recovery, with generic nonsecret errors. Snapshot details are read-only; selection has no HTTP mutation.
R7 Native: zero failing/skipped current Windows native tests (preserve prior460 identities), zero-warning ARM64 product/new linked fixture builds, explicit current source/runtime/private pins and natural exits. Testhost CPU and physical x64 remain unknown/open respectively. Existing discovery/pairing behavior is preserved, not replayed as new evidence.
R8 Sample before gallery: prospective Sample2 history+selected detail, then Full4 history/detail/stale-error/authoritative empty ONLY after a source-bound root+independent original/pixel sample gate. Controls without extra screenshots cover paging, same-task wrong-ID opposite, receipt separation, missing metadata, health failure, oldAPI/cancellation. Actual current native page loaded/same epoch, <=30frames/10s, final3 equal opaque BGRA buffers match each decoded PNG. Original visual review separately by root and non-author. On any failure stop scaling. Strict source/product/fixture/private/runtime/process/task/settings-absence closure and VM release on every outcome; no signals/foreign cleanup/real settings reads.

## Partition and boundaries

New RunHistoryController/state + new RunHistoryTests/QueueApiTests; minimal Actions-page/refresh/lifetime hunks in P2WorkspaceView only; causal docs and selected Mission record. No new API/interface/contract/schema/Go/Chat/catalog/pairing/roadmap behavior. Private baseline/final supplied-API host may reuse preserved wrappers/capture helpers with new App/UiProbe and explicit new assembly/source maps. Mac post-merge worker43504 is separately deferred; this source-only packet does not acquire VM/native resources.

## R1 observed before treatment (2026-10-16)

The unchanged accepted production source `6e4b4ac4` (132 Windows/contract
inputs identical on main `f02aedc4`) was mounted in the native fixture. Both
arms entered Runs through the actual navigation selection and awaited the
production refresh loop and exact supplied API tasks. A five-row generated
queue contained running, done, failed, executed, and a future phase, with
opaque, distinct run IDs despite identical project/task text.

- Healthy read-only permission result: five returned, two actual native
  items (`running`, `future_phase`); the three terminal rows were absent.
- A faulted permission task with the identical successful queue payload:
  zero actual native items. Both queue tasks returned successfully.

Both instruments were valid, neither arm performed a mutation, every task
settled, and the host exited naturally with code 0. The functional probe
reported `FEATURE_REQUIREMENT_FAILED`; wrapper exit 80 and carrier exit 1
are retained as expected functional negatives, not converted to a passing
acceptance run. Source/runtime bindings and wrapper cleanup passed.

Evidence: `orchestration/evidence/codex-windows-runs-20261016/` phase
`runs-r1-baseline-nativegreen-72e86cb3dec24b8c843f64207ef3dbd8`, raw
controller/interactive/UI records and `BASELINE_GRADE.json`. Both actual
queue payload hashes were
`2453b710ec01f70011524a71ff896cc77be5df7effd97c4a0dd0ab4e1d2ad66d`.
No screenshots, live API, or physical input were used in this baseline.

The mechanism is confined to Actions refresh: it filters terminal phases
and combines the independent read with permission health in one failing
`Task.WhenAll` result. Treatment admission is limited to retaining all
returned phases, exposing bounded queue/receipt snapshots separately, and
isolating queue-read failure from mutation authority.

## Treatment and portable checks

After the qualifying R1 and separate fresh resource closure (source132,
product264, new fixture264, retained fixture264, private8 and runtime267;
no processes/tasks/settings left behind), the four reviewed source/test
paths were applied. A private portable .NET 10 test project compiled the
real Client/Contract references and the unchanged two new test files:
65 PASS, zero FAIL/SKIP. The earlier direct test-project override stopped
before compilation with NETSDK1100; it was a recipe refusal, not a
behavioral negative. The source commit alone did not complete the roadmap
task; native and mounted qualification followed below.

## Native qualification and constrained-height layout

The Windows native suite passed all 525 tests with zero failures/skips,
retaining the previous 460 test identities. ARM64 product and linked fixture
builds had zero warnings/errors. These results alone qualify the controller
and build; mounted UI acceptance is recorded separately below.

The first mounted attempts stopped before receipt selection. A finite
same-reference A-B-A diagnostic then isolated the allocation: the Actions
history row received 98px despite its child's existing 200px minimum.
Changing only that row's minimum from 0 to 200 and back changed its actual
slot 98→200→98 and the same receipt's UIA readiness false→true→false.
All payload, API, selection and chat identities stayed fixed; no selection
or mutation was dispatched. The diagnostic and its processes closed
naturally. Evidence is the `f101c43d5063455dbcc1cd32f1476a0e` ancestor-slot
phase under the same evidence root.

The expanded arm also overflowed its unchanged parent and displaced the
task-entry controls. It therefore does not qualify a product correction.
The private fixture reserves 98px for observer controls above the real
shell; the next qualification restores the intended product viewport
without changing production layout. Mounted GREEN and the sample/gallery
gates must still verify receipt selection and task-entry accessibility;
the diagnostic alone is not feature acceptance.

The v3 private viewport correction restored the actual 1164×1001 shell
from 1164×903, with the owned window fitting its interactive monitor's
work area. Task/Enqueue/Stop fit within the page and shell. Current native
run and receipt selection succeeded. Qualification then stopped at an
observer mismatch after a real Load more invocation returned all 24 rows
at limit 40: production correctly collapsed the exhausted button, while
the observer required that hidden button to remain in the UIA tree.
That attempt remains INVALID, with natural cleanup and zero mutations.
The next private observer checks the actual collapsed/disabled control
and its absence or disabled/offscreen UIA representation; it does not
weaken the generic lookup or mutation guards.

The v4 attempt passed those history controls and reached the final stop
confirmation controls. It stopped because the observer equated one dialog
with exactly one framework popup. Saved native state showed two popups,
while the actual dialog was loaded and the awaited refresh advanced the
history generation 25→26. This is not evidence of a missed notification.
The v5 private observer binds the current production `pendingDialog`, its
XAML root and labels, and unique native Stop/Keep buttons. It measures
fresh state on opening and closing; screenshot capture still requires
zero popups. The invalid v4 run and its natural cleanup remain retained.

## Completed qualification (2026-10-17)

Production Windows source stayed at `0e6aed45` throughout the observer
repairs. The v5 close assertion exposed an ordering window: native buttons
disappeared before `ShowAsync` finished clearing `pendingDialog`. The v6
observer waits finitely for both actual owner retirement and absent native
buttons. It observed that transition on the second close, then passed.
No speculative production layout change was retained.

- Native tests: 525 PASS, zero failures/skips, including all prior 460
  identities. The 65 new controller/API checks also passed portably.
- ARM64 Debug product and final linked fixture: zero warnings/errors.
- Mounted native controls: all 215 steps passed, including exact run and
  receipt selection, 20→40 paging, exhausted paging collapse, stale/error
  recovery, missing versus empty lists, health-check failure with the
  identical successful queue, retired identities, page-leave cancellation,
  late old-API completion, and stale stop-confirmation refusal.
- Populated production Chat state was retained across history operations.
  Every retained fake API reported zero mutations; actual owner loops,
  retained operations and fake tasks settled before natural process exit.
- Sample2 passed original-image and decoded/native BGRA review by root and
  a non-author before Full4 ran. All four full originals then passed both
  reviews: history, selected failed-run details, retained stale details,
  and authoritative empty history. Captures were opaque, popup-free and
  source-bound, with three equal final native frames per image.
- Fresh final resource closure verified 135 source inputs, 264 product
  files, 264 fixture files, 17 private inputs and all three 267-file UI
  runtime maps. No compiler, fixture, descendant or scheduled task remained;
  real connection settings were absent. No cleanup signals were sent.

Evidence under the same durable root:
`CORE_NATIVE_525_GRADE.json`, `CONTROL_GATE_V6.json`, `SAMPLE_GATE_V6.json`,
`ROOT_FULL_V6_VISUAL_REVIEW.json`, `INDEPENDENT_FULL_V6_REVIEW.json`, and
`FINAL_VM_CLOSURE_V6.json`. The passing mounted phases are
`b06c352edf1d4f79be4e1348f8734d1a` (controls),
`aa7b9cb94430470e9adf9b562620c774` (sample), and
`a6a10f4400dc4871aea6bd50e0081dcc` (full).
Unmodified gallery originals and their hash manifest are in
`orchestration/screens/windows/runs-20261016-0e6aed45/`.

Claims are limited to the supplied-API linked native shell at the qualified
1164×1001 viewport. Lists and snapshot details use bounded scroll panes;
not every returned row or detail line fits simultaneously. No installed
Windows app, live-service, smaller-window or physical-x64 acceptance is
claimed. Actual testhost CPU was not measured. Physical-x64 release
qualification and the separate roadmap-rollup unit remain open. The Mac
install/recovery was separate and was not repeated for this qualification.
