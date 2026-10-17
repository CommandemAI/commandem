# Windows roadmap rollups

Mission `m-eced4d8a`, task `t-96e003a1`, following run history's verified
land at `3358bf49`. Work stays in the durable `codex-windows-ui` workbench.
The existing generated `RoadmapResponse` and `GetRoadmapAsync` supply the
data; no new endpoint, wire model, Go, web, Android or Swift change is needed.

## Observed baseline before changes

The unchanged native view at `3358bf49` received one successful generated
response with two project rollups and five mixed-status missions. Root
counts were deliberately independent: seven active projects and 12 of 30
missions done, versus the two returned projects' separate progress values.
Every actual native mission tag referred to the delivered payload. All
five titles, known task progress, the unfamiliar `review_hold` status and
the existing root count rendered as positive controls.

The selected Roadmap page omitted both project progress summaries, current
mission, active-project count, due date and note. The instrument passed;
the feature expectations failed. Carrier 1, wrapper 80 and natural host 0
are retained as the measured functional negative, not converted to a
passing acceptance run. Source/runtime bindings, real owner/fake task
settlement, Chat continuity and zero mutations passed. A separate fresh
resource closure verified 135 source inputs, product/fixture/runtime maps,
no remaining processes/tasks and absent real connection settings.

Evidence lives in `orchestration/evidence/codex-windows-roadmap-20261017/`:
`roadmap-r1-baseline-nativegreen-d035a35cc071478fb09101a31bd579b3`,
`ROOT_BASELINE_REVIEW.json`, and `ROADMAP_R1_RESOURCE_CLOSURE.json`.
Project ordering is descriptive evidence, not a project-contiguity
requirement. The baseline does not isolate a runtime signature bug when
due dates were never displayed.

## Presentation and acceptance criteria

Projects shows the returned project names, reported mission progress and
current mission. Missions groups Now, Next, Later, Done and Other, keeping
source order within groups. Unfamiliar statuses remain visible verbatim;
missing status and optional task progress are explicitly unavailable.
Due dates and notes remain literal server text. Null collections and
authoritative empty collections have different notices. Root summary
counts come from root fields, not the visible list or project sums.

One bounded list serves the visible Projects/Missions choice. The copied
presentation and its complete JSON key update on roadmap revisions,
including due-only and note-only responses. Separate per-view list keys
preserve unchanged rows when only the root summary or hidden view changes.
Unrelated Chat renders do not rebuild/serialize roadmap presentation.
Loading, retained stale data, failure and recovery remain distinguishable.
This view is read-only and does not request mutation authority.

Private criteria preceded the proposal. Apply follows the qualified native
baseline and its resource closure. Focused presentation/lifecycle tests
must pass, then native tests must retain all prior 525 identities and the
ARM64 Debug product/linked fixture builds must have zero warnings/errors.
Existing-controller lifecycle positives are not reported as feature REDs.

Native controls must exercise actual view selection, independent reported
counts, unknown statuses, due/note-only updates, null/empty states,
stale/recovery, connection retirement and unchanged populated Chat state.
Current typed rows, API/revision ownership, settled actual tasks and zero
mutations must be observed. Sample2 Projects/Missions requires root and
independent original/pixel review before Full4 Projects/Missions/stale/empty.
Captures must bind the loaded current page and converge on three equal
opaque native BGRA frames. Every run requires natural owned-resource and
source/runtime closure; no foreign cleanup or signals.

The 28 new presentation/lifecycle cases passed against the real Client in
a private portable .NET 10 project. An initial run passed all cases but
reported one nullable test warning; the assertion now binds a checked
non-null group list, and the repeat passed without warnings. Both runs
remain recorded. This is not native Windows or WinUI acceptance.

The candidate `d2b4e611` passed all 553 native Windows tests, retaining the
prior 525 exact test identities and names. ARM64 Debug product and treatment
fixture builds had zero warnings/errors; the exact PowerShell UI observer
also compiled. The native test recipe did not summarize compiler warnings,
and actual testhost CPU remains unmeasured.

Mounted NativeGreen passed 263 steps, including actual navigation/mode
selection, due/note-only and reused-record updates, five unchanged-row
reference controls, null/empty/fault recovery, scoped authority counts and
unchanged populated Chat. Refresh/setup and separate old-API/disposal arms
are labelled production-component operations. They are not physical-input
or invented UI-button claims. Every actual task settled; mutations were zero.

Sample2 passed root and independent original-image/native-BGRA review before
Full4. All four final Projects/Missions/stale/empty originals passed the same
review, with three equal opaque native frames per capture. Full4's 74 steps
observed the actual faulted read and successful empty response. Mission rows
below the fold were covered by native scrolling controls, not claimed visible
in every screenshot. Six unmodified originals are retained under
`orchestration/screens/windows/roadmap-20261017-d2b4e611/`.

`CONTROL_GATE_ROADMAP.json`, `SAMPLE_GATE_ROADMAP.json`,
`FULL_GATE_ROADMAP.json` and `ROOT_FINAL_CLOSURE_REVIEW.json` record the
separate verdicts. Fresh final closure verified 138 source inputs, 264 files
each for product/treatment/reference fixture, 25 private inputs and three
267-file runtime maps. Processes, tasks and unresolved owned identities were
absent, settings were checked by existence only, and no cleanup signals were
sent. A reused PID had a different birth and was left alone. The VM claim is
released. Historical baseline failure remains preserved as a failure.

This qualifies the synthetic supplied-API linked native shell at the measured
viewport. No installed Windows app, live service, smaller-window or physical
x64 acceptance is claimed. Physical-x64 release qualification remains open.
