---
mission_id: m-bf5eb082
---

# Bounded reference coverage repair

## Trigger, evidence and mechanism

Mission 615's operator-guide review exposed two existing failures in the
actual `verify_reference.reference_errors()` function: the coverage manifest
still names source `4e727f25` while the handbook names `11249a60`, and its
`preference:SettingsWindow:openFilesIn` evidence still says `"pane"`.

The production inventory at accepted source `43f25574` contains 311 surfaces.
Inventorying the same selected source files at handbook baseline `11249a60`
proves there are no added or removed identifiers and exactly one changed
evidence tuple: `openFilesIn` now initializes to `"chat-tab"`. The accepted
change is `4ac3b262`; `FileLinkOpen.Destination.chatTab` is titled
"Commandem tab", and the resolver also falls back to that destination.
The visible appendix row `reference-preferences.html#item-102` still prints
the old initializer, so changing only its machine evidence would hide a real
documentation defect. Existing stored choices are not changed by a fallback.

The cause is drift between a baseline coherence pointer, one later source
initializer, and its authored row. This is not evidence that every handbook
source or runtime capability is current.

## Acceptance written before implementation

- Preserve all 311 identifiers and targets. Change only the coverage source
  pointer to the unchanged handbook baseline and the convicted initializer.
- Update the visible row, explain the "Commandem tab" fallback and distinguish
  stored choices. Qualify this cell with source `4ac3b262`; keep the handbook
  source/date/release metadata and broader currency claim unchanged.
- Invoke the real reference verifier, not the module's vacuous script entry
  point. Its two reproduced failures must disappear without verifier changes.
- Compare all inventoried preference rows with actual source initializers.
  A fixture restoring the obsolete initializer must make this semantic guard
  fail even if the coverage manifest itself remains valid.
- Compare the duplicate initializer summaries in the searchable reference
  index. Inspection after the first correction convicted the same obsolete
  `"pane"` value in the search result for `item-102`; its independently changed
  summary must fail a real semantic control with a valid appendix/manifest.
  Two previously authored contextual summaries resolve defaults instead of
  quoting initializer syntax. Keep their correct prose, derive their expected
  fallback from the actual helper declarations, and retain a helper-change
  negative control rather than imposing mechanical text on them.
- A real isolated fixture restoring both original manifest defects must
  produce both original verifier errors. New or changed evidence, broken
  targets and mismatched baseline metadata must still fail closed.
- Run the relevant Python/reference/control tests, local gallery build and
  source/dist link, fragment and copy-control checks. No provider, CLI state,
  native runtime, installed artifact or public deployment is in scope.
- Review only the changed appendix, search-index and coverage hash cells in
  `docs-review.json`.
  Preserve its 15 inherited source-pin failures, every other hash and all
  global metadata. Full handbook freshness and Mission 615 Task 7 remain open.

## Scope and confidence

The extraction reads declared registries, static labels and source
initializers; it never reads account state or runtime preferences. Structural
coverage and visible preference-row consistency are claimable. Conditional
controls, resolved expressions, live default routing, provider capabilities,
installation and publication remain outside this repair's evidence.

## Local acceptance evidence

The final scoped suite passes 70 tests, including the eleven new real-fixture
and visible-text controls:

```sh
PYTHONPATH=scripts python3.11 -m unittest \
  test_verify_site test_verify_docs_freshness test_615_reference_coverage_repair
```

Direct calls to `reference_errors()`, `preference_row_errors()` and
`preference_index_errors()` return no errors. All 74 preference rows and
search summaries agree with their source evidence; the two contextual
summaries additionally derive the named fallback from actual helper
declarations. All 311 coverage identifiers and targets remain unchanged.
The isolated old-source/old-initializer fixture still returns the original
two verifier errors. Independent obsolete appendix, obsolete search-summary
and changed expression-helper fixtures fail their semantic checks with valid
tuple/anchor evidence. This makes JSON-only repair distinguishable from an
actual visible-documentation repair.

The normal local gallery build writes 39 pages, and the real site verifier
passes all local references. Source/dist fragment, quality and copy-control
checks pass. The build clears inherited external registry overrides for that
command only; it does not change account configuration or publish output.

```sh
env -u COMMANDEM_RECIPE_REGISTRY -u POLARIS_RECIPE_REGISTRY \
  GOMAXPROCS=2 make gallery
python3.11 scripts/verify-site.py
```

Retained negative runs: the initial eight-test module failed five checks on
the unrepaired source. After the visible-row correction, one overly broad
test helper counted the source-citation code span as another initializer;
it now compares the actual first initializer span, while the obsolete-row
control retains the citation and still fails. The first search audit also
mistook two correct contextual summaries for mechanical initializer copies.
Their actual helper definitions convicted the test's assumption, not the
documentation. The corrected source-derived handling retains a real
`atBottomOnly` → `never` helper-change control.

`verify_docs_freshness.py` remains RED on exactly the same fifteen inherited
source files: `Makefile`, `agents.go`, `cobracmd.go`, roadmap `mission.go`,
`ProjectSavedViews.swift`, `SettingsWindow.swift`, `ChatAutoScrollPrefs.swift`,
`CommandemChatPane.swift`, `ChatTranscriptViews.swift`,
`AgentPersonaSettings.swift`, `CollaborationSyncContract.swift`,
`CollaborationAdaptersPanel.swift`, `LocalCommentsThread.swift`,
`CommandemWindow.swift` and `DirectivesSettingsPane.swift`. Only the three
reviewed coverage/appendix/index hashes change in `docs-review.json`; no
source pin or global source/date/release metadata is refreshed. These results
accept this bounded source-only repair, not whole-handbook currency or
Mission 615 Task 7 completion. No full Go/native gate, installer, restart,
provider/model call, study change or deployment was run in this lane.
