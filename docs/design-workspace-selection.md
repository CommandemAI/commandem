---
mission_id: m-9a1ead44
---

# Window workspace selection: causal record and bounded matching proof

Matching R2 satisfies the preregistered synthetic window-hosted acceptance
criteria. This record captures the pre-commit matching verdict. Normal commit, integration
and delivery receipts are recorded separately; matching alone is not delivery.
The evidence supports the bounded control/action behavior below; it does not
certify effective live stream scope or the explicitly excluded workflows.

## Trigger, observed boundary and scope

The owner reported that workspace selection did not take effect. The scoped
instrument mounts the real window-hosted `WorkspacePopoverButton`, drives its
actual accessibility actions and uses finite synthetic CLI wrappers. It does
not mount `WorkspaceMenuContent`, exercise Create & activate, access an owner
workspace store, or infer the live app's effective scope.

The qualified baseline production base is `bc89897d2a41c1e75561acc2a804b19afa416517`.
Its `menubar/Sources/CommandemMenuBar/WorkspaceSwitcher.swift` SHA256 is
`a07e7ac283b64caa4b3c1016423c381e06dd8e731c3a0fd891ddfcc7d2a5ccea`.
The qualified instrument is
`observer-state-admission-r2/WorkspaceSelectionBaselineTests.swift`, SHA256
`5c4bb32578baf30d3cd1d5679508206a39e20d481fb6165f5cfbaeed17de01db`.
Evidence paths below are relative to the retained orchestration evidence root
`codex-workspace-selection-20261022/`; no owner message or account data is used.

## Evidence chronology: preserve the invalid and negative results

1. **R3 admission failed; no product RED.** `baseline-r3-run-r1/` closed
   naturally with exit 1 in 721.228 seconds; build 698.48 seconds. All four
   methods stopped at generic readiness INVALID, with four secondary deadline
   errors. Three finite list producers returned zero and observed fixture
   children were absent. Neither healthy calibration nor a selection failure
   was qualified. The source/run remain retained.
2. **Heading observer defect measured.** `observer-diagnostic-r1-run-r1/`
   closed naturally with exit 1 in 40.330 seconds. The unchanged heading
   predicate rejected a visible fixture-owned panel whose exact `Workspaces`
   heading was in accessibilityValue, with empty label/title. The checked
   diagnostic SHA256 is
   `8126fff70ceb95ecf072530592609d4b066b3560b7423546af3e8bde8dc04185`.
   This convicts the observer getter, not the workspace product. R4 adds only
   exact AXValue as an alternative to the old exact label/title predicate.
3. **R4 did not complete calibration.** `baseline-r4-run-r1/` closed naturally
   with exit 1 in 42.161 seconds; build 27.96 seconds. The loading case reached
   its named successor-payload failure after initial Empty scope admission;
   the nil arm reached INCONCLUSIVE. Healthy and failed-use cases still stopped
   at generic readiness, without a selection marker or use invocation. These
   failures were not recast as selection REDs.
4. **Phase/identity diagnostics distinguished outcomes.**
   `observer-diagnostic-r2-run-r1/` closed naturally with exit 0 in 35.881
   seconds and its single healthy method passed. The later four-method
   `observer-diagnostic-r2-batch-r1/` closed naturally with exit 1 in 22.390
   seconds: healthy passed, loading reached `successor_payload`, failed-use
   stopped at `rows`, and nil skipped. The failed-use diagnostic shows captured
   content still is the current owned child content, but Atlas/Tide rows are
   absent and root help remains default `Workspaces`. Its diagnostic SHA256 is
   `57f45b9f95923aa0a45159d4c1cd926da05d368b996bbc2a3ce9c3de135aca9c`.
   Producer completion alone did not witness installed list State. Why the
   active-empty first-open path lacked publication remains unknown.
5. **Distinct-State admission introduced, then compile INVALID retained.**
   The populated fake now starts with non-target workspace Tide. The two
   initially populated arms require exact root help
   `Workspace: Tide — click to switch` together with the original successful
   initial list outcome inside the SAME existing five-second predicate, before
   the first popover press. No extra wait or wider budget was added. Source
   assigns items and active together without an intervening await. Active Tide
   introduces a nonempty root active dependency: it does not explain, repair or
   certify the original active-empty absence. `state-admission-baseline-r1/`
   closed naturally with exit 1 in 23.554 seconds, with zero tests because four
   escaping-closure references lacked explicit self. Its source/raw remain
   preserved. R2 changes exactly those four spellings.
6. **R2 qualifies the bounded baseline.** `state-admission-baseline-r2/`
   closed naturally with exit 1 in 44.746 seconds; build 33.44 seconds. The
   receipt records no deadline, no source-pin changes or added source files,
   and an empty owned group after direct join. Primary checkout identity was
   unchanged by the run. Raw stdout SHA256 is
   `14a96f2228b8aefaa47e22bf3754b9859f193d67f166007f4c7d9ab38f627536`.
   Root graded the exact methods and synthetic ledger as follows:

| Method suffix | Actual outcome and witness | Interpretation |
| --- | --- | --- |
| `ConfiguredBeforeMountLoadsRowsAndSuccessfulSelectionIsDelivered` | PASS, 0.318 seconds; exact Tide installed-State witness, real Atlas row press, use wrapper wait/exit-intent zero and success toast | Healthy opposite calibrated |
| `CompletedZeroProjectWorkspaceThenPathChangeReloadsActualMountedState` | Named `WORKSPACE_LOADING` failure plus secondary deadline, 4.258 seconds; installed Empty scope admitted before changing CLI path; original list zero, successor list absent | Semantic RED for the exact completed-load/path-change case |
| `FailedSelectionDoesNotClaimSuccessAtObservedBoundaryOrRetainFalseActiveState` | Two semantic assertion failures, 0.369 seconds; Tide and real rows admitted, exact Atlas use wait/exit-intent 23, immediate success toast and final active Atlas | Semantic RED for truthful failed selection |
| `NilToConfiguredArmRemainsInconclusiveWithoutFirstTaskCompletionWitness` | INCONCLUSIVE skip, 2.429 seconds; first nil task completion is unobservable | Neither healthy nor product RED |

The raw suite reports four failures, including one unexpected secondary thrown
error: the loading deadline contributes both its named failure and caught-error
entry. This is not four independent product defects. In the failed-use arm,
immediate active help was false for Atlas and that assertion passed; do not
claim the immediate active-state assertion failed. The convicted failures are
immediate false success and final false active state after the actual exit 23.

## First matching R1: closed with one observer INVALID, not full acceptance

`candidate-matching-r1/RESULT.json` records natural exit 1 in 211.979 seconds,
no runner deadline, unchanged source pins, no added source during execution,
and an empty owned group after direct join. The primary checkout identity
remained unchanged. The run used the authored product `ed223f0b…` and composed
fixture `ae4f12ba…` above. Raw stdout SHA256 is
`db9a0fc4162327a64053ed9900e0653d2f08424554f00c886c3cbe877b7aabff`.
The finite execution parser at
`author-grader-r1/PARSED_CANDIDATE_MATCHING_R1.json` reports exactly the 49
selected methods: 47 PASS, one intentional nil INCONCLUSIVE SKIP and one
failed pending-action observer. Parent classified the source/ledger boundary;
exit code or parser status alone is not a product verdict.

| Matching workspace arm | Actual R1 outcome | Claimable scope |
| --- | --- | --- |
| Healthy Atlas selection | PASS, 0.271 seconds | Real rendered/action control with installed Tide, exact use 0 and bounded success feedback |
| Completed Empty scope to changed populated path | PASS, 0.368 seconds | Original loading semantic RED now passes for this exact mounted-path case |
| Original failed Atlas selection | PASS, 0.196 seconds | Exact exit 23, all three original non-success/non-Atlas assertions pass |
| Fixed failure feedback | PASS, 0.380 seconds | Exact failing outcome gives fixed feedback and confirmed Tide help |
| Clear success | PASS, 0.288 seconds | Actual All projects action, exact --clear wait/exit-intent 0, expected toast/help within original bound |
| Clear failure | PASS, 0.997 seconds | Exact --clear wait/exit-intent 23, fixed failure/Tide help within original bound |
| Held old-path result | PASS, 2.609 seconds | Successor listing installed, gate released successfully, no obsolete Atlas publication across fixed outcome window |
| Nil arm | INCONCLUSIVE SKIP, 0.293 seconds | Unobservable first nil-task completion remains unqualified |
| Pending duplicate/create gate | OBSERVER INVALID, 3.375 seconds | Formal protocol cast failed before either disabled assertion, create check or duplicate press; behavior is not certified |

Raw stdout lines 615–617 show the pending arm failing its
`NSAccessibilityProtocol` unwrap at fixture line 672, then a GATE_INVALID
cleanup assertion and secondary cleanup throw. Its actual held payload later
reports `GATE_INVALID`, wait status 97 and exit intent 97 (720–722). The row
had been found, but formal protocol conformance was not admitted. This is not
an observed enabled/disabled value, duplicate command or product regression.
The body stopped before the row-disabled assertion, New workspace assertion,
second native action and normal gate release. Cleanup correctly retained the
invalid delivery instead of presenting it as successful treatment.

The raw suite's three failures (one unexpected) belong to that one invalid
method; they are not three additional workspace defects. The other forty
selected regression methods passed. All original sources, R1 raw/receipts and
invalid cleanup evidence remain retained. No whole-suite GREEN, installed app,
owner state or effective stream result follows from these partial passes.

The next observer-only revision at
`observer-informal-ax-r1/WorkspaceSelectionBaselineTests.swift`, SHA256
`4b9a290c5c4ac9e9023281db1c78e0fde339b608daffa5d032437686a6de92cb`,
requires the actual optional informal Objective-C enabled getter and native
press selector instead of requiring formal protocol conformance. Unsupported
access dumps owned-window diagnostics and throws INVALID; missing support is
never coerced to false. Actual false enabled is still required for both row
and create entry; false press remains a permitted disabled-action response.
All nine IDs, original four assertions, deadlines, gate and product source are
unchanged. This observer-only revision was independently statically reviewed, then
executed in matching R2 below. Its verdict comes from that separate run; it
is not inferred from R1.

## Qualified baseline source mechanism

`WorkspaceSwitcher.swift:106` starts list loading with an unkeyed `.task`.
The private loader at 180–182 assigns the returned list and active state but
captures no path provenance or cancellation check. The qualified path-change
case demonstrates that this mounted control did not load the successor CLI.
The authored candidate makes CLI-path identity drive loading and rejects
obsolete completions. Matching R2 provides the bounded mechanism coverage
recorded below.

At 123–124 the window row calls fire-and-forget `workspaceUse`, then marks its
name active, announces success and closes immediately. The dispatch wrapper
at `CommandemDispatch.swift:156–161` returns no completion outcome. The exact
exit-23 control demonstrates that the current row reports success and retains
Atlas despite the failed command. The authored candidate awaits the existing
capture result before publishing success. No permission or workspace business
logic was added to the UI. These line numbers describe the retained baseline;
the following section references the frozen candidate.

## Candidate implementation: source checked against matched file identity

The current authored production file is
`menubar/Sources/CommandemMenuBar/WorkspaceSwitcher.swift`, SHA256
`ed223f0bc343b32aaa4b9be493f07eae1b4716969b159eec561e36d625059b2c`.
First matching R1 used
`candidate-composition-r2/WorkspaceSelectionBaselineTests.swift`, SHA256
`ae4f12ba8057bc5a0d3084cc03ab81c5903cd1f398f2960b10d426231844ea97`.
Accepted matching R2 uses the observer-only revision SHA256
`4b9a290c5c4ac9e9023281db1c78e0fde339b608daffa5d032437686a6de92cb`.
These identify exact files; they are not installed-app or commit receipts.

At candidate lines 26–38, `WorkspaceStore.list` retains its existing fallback
for legacy callers. A fileprivate optional `read` exposes failed capture or
invalid JSON separately from a valid empty workspace list. The window uses
this optional result. This does not change the CLI's workspace semantics.

The window stores `loadedPath`, a UUID `loadID`, loading/failure flags, a UUID
`pendingSelection` and its task handle (105–110). `hasCurrentListing` requires a
non-nil loaded path equal to the model's current path and no load in progress
(112–115). The displayed active help/icon is derived only from such a listing.
`.task(id: model.commandemPath)` drives reload; disappearance invalidates the
load generation and cancels the owned selection publication task (123–126).

`reload` captures the path and creates a fresh generation, cancels selection,
clears loaded provenance and sets loading before awaiting the list (246–254).
After the await, it requires no cancellation, the same UUID and the same model
path (255). Only then does it publish items, active name and loaded path; an
unavailable result instead marks load failure (256–263). Generation identity
adds protection for overlapping retries or A-to-B-to-A loads even when string
path equality alone could match again. Loading and unavailable-list copy are
`Loading workspaces…` and `Couldn't load workspaces.`, with Retry (138–142).
These authored behaviors have only the bounded matching coverage below,
not exhaustive coverage of every load race, retry, nil path or malformed result.

Each rendered selection action captures the listing generation and loaded
path from the popover body (134–151). Admission requires the current listing,
no pending selection, matching captured generation/path, and either clear or a
name present in current items (218–222). It assigns one request UUID before
creating a MainActor task. Both immediately before capture and after capture,
it checks cancellation, request identity, listing generation, loaded path and
model path (225–233). It passes the captured executable to the existing
`CommandemExec.capture`, using exact `workspace use NAME` or
`workspace use --clear` arguments (228–229). No shared Dispatch API changed.

After an admitted result, selection clears pending state. A non-success result
only shows fixed `Couldn't switch workspace. Try again.` feedback and retains
the confirmed active name. A successful result assigns the selected name,
shows `Workspace: NAME` or `All projects`, and closes the popover (234–242).
There is no automatic retry or raw-stderr feedback. Cancellation suppresses
publication; it does not terminate a capture child or undo a CLI write that
already occurred. A stale result can therefore finish outside UI ownership
without being allowed to claim current selection success.

Rows are disabled without a current listing or while selection is pending
(167–174), with the admission guard providing another check. Pending selection
also disables the New workspace entry or an already open create form
(155–161). The entry and Create & activate action guard pending state before
acting (157 and 196). This prevents create interaction during this owned
selection; it does not repair create/activate completion ordering. The existing
creation dispatch and optimistic active/toast assignment remain (199–204).
Legacy `WorkspaceMenuContent` selection/loading and `CreateWorkspaceSheet`
sequencing remain outside the treatment.

## Instrument amendment and final matching R2 verdicts

Matching R2 was preregistered in `CANDIDATE_MATCHING_R2_PREREG.json` using the
same product and only the observer repair above. Its runner SHA256 is
`c4ebca3cd85ac7b096fdea7311d06b08f68a6df025ac96323f410df55b32a609`.
`candidate-matching-r2/RESULT.json` records natural exit 0 in 61.473 seconds,
no runner deadline, no source-pin changes or added source during execution,
and an empty owned group after direct join. The primary checkout identity
remained unchanged. Source freeze binds product `ed223f0b…` and test `4b9a290c…`.
Raw stdout SHA256 is
`6b2adc5827ab8117eb5f9731dc025be6c965ec2b796e0765289cac891a35c5de`.

The exact 49 expected method identities were present once each: 48 PASS, one
intentional nil INCONCLUSIVE SKIP, zero failures. The nine workspace methods
are the original four and five matching guards; the remaining forty selected
regressions also passed. Root reviewed exact method outcomes and synthetic
ledger delivery, rather than grading exit zero alone. The generic runner
RESULT field retains its initial review-pending text; this causal record
states the subsequent reviewed verdict and its supporting scope.

The original four assertion lines remain exact. One healthy observer
amendment uses only the remainder of its original two-second success window
after exact payload/PID bookkeeping. Process completion is not MainActor
feedback publication. The added observation keeps the original success
assertion and rejects positives beyond the original absolute deadline. It
adds no time budget. All earlier sources, negatives and invalid runs remain.

| Criterion | Exact matching R2 evidence | Verdict |
| --- | --- | --- |
| Exact-source inventory | Frozen product/test hashes above; all 49 expected IDs exactly once, 48 PASS/1 intentional SKIP, no missing/extra methods | PASS |
| Healthy Atlas opposite | Installed Tide, actual Atlas row action, exact use wait/exit-intent 0, success inside original action window; method PASS 0.268 seconds | PASS |
| Completed Empty-scope/path-change RED | First Empty scope installed, same mounted control changes path, successor list returns and Atlas/Tide rows appear; PASS 0.222 seconds | PASS for qualified case |
| Exit-23 truthfulness RED | Exact Atlas use wait/exit-intent 23; all three original non-success/non-Atlas assertions pass; PASS 0.345 seconds | PASS for qualified case |
| Fixed failure feedback | Actual exit 23, fixed failure toast and confirmed Tide help; PASS 0.390 seconds | PASS |
| Pending duplicate/create gate | Held-use witness, real row and New workspace entry enabled getters both false, duplicate native press attempted/accepted=false, exactly one use, valid gate release and actual result; PASS 0.297 seconds | PASS |
| Stale old-path result | Successor Empty scope listing/help installed before old use release, exact old use completes, no Atlas success or active help during full fixed two-second outcome window; PASS 2.843 seconds | PASS for tested path transition |
| Clear success | Actual All projects action, exact --clear wait/exit-intent 0, All projects toast/default help within original shared two-second deadline; PASS 0.192 seconds | PASS |
| Clear failure | Actual All projects action, exact --clear wait/exit-intent 23, fixed failure/Tide help within original shared deadline; PASS 0.773 seconds | PASS |
| Nil-first-task limitation | Explicit INCONCLUSIVE skip, 0.484 seconds; no direct first nil-task completion witness | EXPECTED INCONCLUSIVE, not workflow proof |
| Delivery/cleanup validity | No unexpected argv/GATE_INVALID or observer/cleanup failure; checked gate close/write, retained ledger/PID witnesses and empty outer owned group after direct join | PASS within finite observed ownership |

The optional FIFO gates selected synthetic use payloads. Only explicit valid
release qualifies treatment; timeout/cleanup tokens remain invalid and were
not consumed in matching R2. The five-second watchdog is safety rather than a
widened action deadline. The stale control observes absence of false
publication for its entire fixed outcome window; producer exit cannot shorten
it. The two clear controls require exact CLI outcome/PID evidence plus
in-window toast/help; they do not separately prove the precise ordering of
toast publication after wrapper exit. Buffered stdout has a tool-warning
splice in the final use wait record; the retained raw is not silently edited.
Root's ledger/source review and the method's throwing exact-outcome checks
provide the outcome witness; mere proximity of buffered lines is not used as
method association.

The bounded conclusion is that the authored window control reloads the
qualified successor path and waits for successful selection before publishing
success; the measured failed command retains confirmed selection, and the
focused pending/stale/clear guards satisfy their prospective criteria. The
earlier original active-empty first-open absence is still unexplained and is
not certified by active-Tide calibration.

| Remaining delivery step | Status at this record freeze |
| --- | --- |
| Normal repository hooks and required non-native checks | PENDING; not claimed by matching native run |
| Commit, landing and integration receipts | PENDING |
| Packaged/installed running-app verification | PENDING; no owner UI inspection or signaling in these runners |

No deployment, installation or real-stream end-to-end outcome is claimed.
Future delivery receipts must be added as they occur; matching success is not
a substitute for those steps.

## Limits and claims that stay separate

- Active-Tide calibration does not explain or certify the earlier active-empty
  first-open absence. Nil-first-task completion also remains unobservable.
- List child completion and wrapper exit are finite producer observations;
  they are not proof of every detached dispatch, future provider work or a live
  owner workspace store. Fixtures/ledgers are retained; outer owned-group
  closure is separately recorded, never inferred from an empty PID set alone.
- The sample uses synthetic data, the real window-render/action path and owned
  fake CLI children. It does not certify physical interaction, packaged app,
  owner account state, live command environment or broad performance behavior.
- CLI persistence is not necessarily effective scope: `workspace.SetActive`
  writes the persisted marker (`internal/workspace/workspace.go:141–162`), while
  `ActiveName` honors `COMMANDEM_ALL_WORKSPACES=1` or `COMMANDEM_WORKSPACE` before
  it (`113–125`). A successful use command therefore does not by itself prove
  the stream's effective scope changed. No environment precedence, stream or
  authority change is authored here.
- Legacy menu loading and create/activate sequencing remain outside scope.
  The authored pending-create gate is narrower than create completion proof.
  No provider, privacy approval, global reset, deployment, installation or
  publication is performed by this authoring unit.

## Source-only addendum: persisted selection and visible stream scope

The existing R2 limits cover environment precedence; this adds the stream
refresh mechanism. Timer/watch events call `streamTickOptionsFull`
(`cmd/commandem/status.go:1235–1249`), which requests a fresh snapshot at
1407–1408. A successful fresh fetch reapplies workspace filtering before
returning (`internal/snapshot/snapshot.go:492–496`, via 95–96 and 62–67).
`workspace.FilterProjects` resolves `Active` on each such read
(`internal/workspace/workspace.go:249–250`, 129–138). `ActiveName` first honors
`COMMANDEM_ALL_WORKSPACES` and `COMMANDEM_WORKSPACE`; otherwise it reloads the
persisted marker (116–124, through `load`/`os.ReadFile` at 59–65). Thus the
source does not require a stream restart or cache bust to observe a persisted
selection on a later successful fetch. This is source reasoning, not measured
end-to-end behavior.

A use command succeeding still does not certify the visible filter: environment
overrides can take precedence, and a fetch error emits an error while retaining
the previous stream state (`cmd/commandem/status.go:1409–1417`). Snapshots are
emitted according to the signature/keepalive decision at 1456–1467; received
changed projects update the app model except under the explicit LiveSoak owner
(`menubar/Sources/CommandemMenuBar/CommandemStream.swift:350–367`). The app's
`--interval 3s` argument (51, used at 186) is a scheduling interval, not a
three-second completed-fetch, delivery or visible-UI deadline. No such timing
promise is made. This addendum reads source only: no owner state/environment
was inspected and no end-to-end, native, installed-app or real-stream run was
performed by this author. Matching R2 has the bounded verdicts above; it supplies no integration or
installed-app verification. Those receipts are separate from this matching record. Earlier design revisions and the
separate source-only addendum remain preserved unchanged.
